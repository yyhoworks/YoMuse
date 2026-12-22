package site

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

func (s *Service) loadExcludedSignInSites(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	if s.store == nil {
		return out
	}
	raw, ok, err := s.store.GetSetting(ctx, "ToolSignInExcludedSites")
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return out
	}
	var names []string
	if json.Unmarshal([]byte(raw), &names) == nil {
		for _, n := range names {
			if k := strings.ToLower(strings.TrimSpace(n)); k != "" {
				out[k] = true
			}
		}
	}
	return out
}

func (s *Service) httpClientForSignIn(ctx context.Context, useProxy bool, timeoutSec int) *http.Client {
	timeout := 15 * time.Second
	if timeoutSec > 0 && timeoutSec <= 60 {
		timeout = time.Duration(timeoutSec) * time.Second
	}
	if !useProxy || s.store == nil {
		return &http.Client{Timeout: timeout, Transport: s.client.Transport}
	}
	proxyHost, ok, _ := s.store.GetSetting(ctx, "PROXY_HOST")
	raw := strings.TrimSpace(proxyHost)
	if !ok || raw == "" {
		return &http.Client{Timeout: timeout, Transport: s.client.Transport}
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	pu, err := url.Parse(raw)
	if err != nil || pu.Host == "" {
		return &http.Client{Timeout: timeout, Transport: s.client.Transport}
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{Proxy: http.ProxyURL(pu)},
	}
}

func selectionMatchesSite(selected []string, st Site) bool {
	if len(selected) == 0 {
		return false
	}
	id := string(st.ID)
	name := strings.ToLower(strings.TrimSpace(st.Name))
	dom := strings.ToLower(strings.TrimSpace(st.Domain))
	for _, s := range selected {
		if strings.EqualFold(s, autoSignInAllSitesToken) {
			return true
		}
		if s == id || strings.ToLower(strings.TrimSpace(s)) == name || (dom != "" && strings.ToLower(strings.TrimSpace(s)) == dom) {
			return true
		}
	}
	return false
}

// AutoSignIn executes scheduled signin + login keep-alive respecting daily cache & retry keywords.
func (s *Service) AutoSignIn(ctx context.Context) ([]map[string]any, error) {
	return s.RunAutoSignIn(ctx, "", false)
}

// RunAutoSignIn executes batch or single-site signin/login with bounded concurrency, daily cache, history & notification.
func (s *Service) RunAutoSignIn(ctx context.Context, onlySiteID string, force bool) ([]map[string]any, error) {
	cfg := s.LoadAutoSignInConfig(ctx)
	sites, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	excluded := s.loadExcludedSignInSites(ctx)
	today := time.Now().Format("2006-01-02")

	var retryRe *regexp.Regexp
	if cfg.RetryKeyword != "" {
		retryRe, _ = regexp.Compile(cfg.RetryKeyword)
	}

	// Build today's cache map from persisted 14-day history.
	todayCache := map[string]SignInHistoryRecord{}
	if cfg.DailyCache && !force {
		for _, rec := range s.LoadSignInHistory(ctx) {
			if rec.Date == today {
				todayCache[rec.SiteID+"|"+rec.Mode] = rec
			}
		}
	}

	type workItem struct {
		site    Site
		mode    string // "signin" | "login"
		adapter string
	}
	var tasks []workItem
	var skippedResults []map[string]any

	for _, st := range sites {
		if !st.IsActive || st.Kind == "prowlarr" {
			continue
		}
		if onlySiteID != "" && string(st.ID) != onlySiteID {
			continue
		}
		if onlySiteID == "" && excluded[strings.ToLower(strings.TrimSpace(st.Name))] {
			skippedResults = append(skippedResults, map[string]any{
				"site_id": string(st.ID),
				"site":    st.Name,
				"mode":    "signin",
				"status":  "ignored",
				"ok":      false,
				"skipped": true,
				"ignored": true,
				"message": "已手动忽略签到",
			})
			continue
		}
		wantSign := onlySiteID != "" || selectionMatchesSite(cfg.SignSites, st)
		wantLogin := onlySiteID == "" && selectionMatchesSite(cfg.LoginSites, st)
		if !wantSign && !wantLogin {
			continue
		}
		if wantSign {
			proto := cfg.SiteAdapters[string(st.ID)]
			tasks = append(tasks, workItem{site: st, mode: "signin", adapter: proto})
		}
		if wantLogin {
			tasks = append(tasks, workItem{site: st, mode: "login", adapter: "login_only"})
		}
	}

	results := make([]map[string]any, 0, len(tasks)+len(skippedResults))
	results = append(results, skippedResults...)
	historyBatch := make([]SignInHistoryRecord, 0, len(tasks))

	var mu sync.Mutex
	sem := make(chan struct{}, cfg.Concurrency)
	var wg sync.WaitGroup

	signed, loginOK, failed, skipped := 0, 0, 0, len(skippedResults)

	for _, task := range tasks {
		if ctx.Err() != nil {
			break
		}
		cacheKey := string(task.site.ID) + "|" + task.mode
		if cached, hit := todayCache[cacheKey]; hit && cached.OK {
			if retryRe == nil || !retryRe.MatchString(cached.Message) {
				mu.Lock()
				if cached.Status == "login_ok" {
					loginOK++
				} else {
					signed++
				}
				results = append(results, map[string]any{
					"site_id": string(task.site.ID),
					"site":    task.site.Name,
					"mode":    task.mode,
					"adapter": cached.Adapter,
					"status":  cached.Status,
					"ok":      true,
					"cached":  true,
					"message": cached.Message + "（命中当日缓存）",
				})
				mu.Unlock()
				continue
			}
		}

		meta := s.loadSiteMeta(ctx, string(task.site.ID))
		if strings.TrimSpace(meta.URL) == "" || (strings.TrimSpace(meta.Cookie) == "" && strings.TrimSpace(meta.APIKey) == "" && strings.TrimSpace(meta.Token) == "") {
			mu.Lock()
			skipped++
			rec := SignInHistoryRecord{
				Date: today, Time: time.Now().Format("15:04:05"),
				SiteID: string(task.site.ID), SiteName: task.site.Name, Domain: task.site.Domain,
				Mode: task.mode, Adapter: DescribeAdapterProtocol(task.adapter, false),
				Status: "skipped", OK: false, Message: "未配置站点网址或凭据，已跳过",
			}
			historyBatch = append(historyBatch, rec)
			results = append(results, map[string]any{
				"site_id": rec.SiteID, "site": rec.SiteName, "mode": rec.Mode, "adapter": rec.Adapter,
				"status": rec.Status, "ok": false, "skipped": true, "message": rec.Message,
			})
			mu.Unlock()
			continue
		}

		wg.Add(1)
		sem <- struct{}{}
		go func(w workItem, m siteMetaPayload) {
			defer wg.Done()
			defer func() { <-sem }()

			useProxy := cfg.UseProxy && (int(w.site.Proxy) != 0 || m.Proxy)
			client := s.httpClientForSignIn(ctx, useProxy, w.site.Timeout)
			siteCtx, cancel := context.WithTimeout(ctx, 18*time.Second)
			defer cancel()

			var out signInOutcome
			if w.mode == "login" {
				out = executeSiteLogin(siteCtx, client, m.URL, m)
			} else {
				out = executeSiteSignIn(siteCtx, client, m.URL, m, w.adapter)
			}

			rec := SignInHistoryRecord{
				Date:     today,
				Time:     time.Now().Format("15:04:05"),
				SiteID:   string(w.site.ID),
				SiteName: w.site.Name,
				Domain:   w.site.Domain,
				Mode:     w.mode,
				Adapter:  out.Adapter,
				Status:   out.Status,
				OK:       out.OK,
				Message:  out.Message,
			}

			mu.Lock()
			historyBatch = append(historyBatch, rec)
			switch out.Status {
			case "ok":
				signed++
			case "login_ok":
				loginOK++
			case "no_page", "skipped", "ignored":
				skipped++
			default:
				failed++
			}
			results = append(results, map[string]any{
				"site_id": rec.SiteID,
				"site":    rec.SiteName,
				"mode":    rec.Mode,
				"adapter": rec.Adapter,
				"status":  rec.Status,
				"ok":      rec.OK,
				"skipped": out.Status == "no_page" || out.Status == "skipped",
				"message": rec.Message,
			})
			mu.Unlock()
			log.Printf("site signin [%s] (%s/%s): status=%s msg=%s", w.site.Name, w.mode, out.Adapter, out.Status, out.Message)
		}(task, meta)
	}
	wg.Wait()

	s.upsertSignInHistory(ctx, historyBatch)
	log.Printf("site signin summary: total=%d signed=%d login_ok=%d failed=%d skipped=%d", len(results), signed, loginOK, failed, skipped)

	if cfg.Notify && onlySiteID == "" && len(historyBatch) > 0 {
		s.mu.Lock()
		nfn := s.notifyFn
		s.mu.Unlock()
		if nfn != nil {
			var lines []string
			lines = append(lines, fmt.Sprintf("签到成功 %d · 模拟登录 %d · 异常 %d · 跳过 %d", signed, loginOK, failed, skipped))
			for _, rec := range historyBatch {
				if !rec.OK && rec.Status != "skipped" && rec.Status != "no_page" {
					lines = append(lines, fmt.Sprintf("- %s：%s", rec.SiteName, rec.Message))
				}
			}
			nfn(ctx, "YOMUSE 站点自动签到完成", strings.Join(lines, "\n"))
		}
	}
	return results, nil
}

func (s *Service) handleSignInStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg := s.LoadAutoSignInConfig(ctx)
	sites, err := s.List(ctx)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	excluded := s.loadExcludedSignInSites(ctx)
	siteOpts := make([]map[string]any, 0, len(sites))
	for _, st := range sites {
		if st.Kind == "prowlarr" {
			continue
		}
		meta := s.loadSiteMeta(ctx, string(st.ID))
		hasToken := strings.TrimSpace(meta.APIKey) != "" || strings.TrimSpace(meta.Token) != ""
		hasCred := strings.TrimSpace(meta.Cookie) != "" || hasToken
		proto := cfg.SiteAdapters[string(st.ID)]
		siteOpts = append(siteOpts, map[string]any{
			"id":            string(st.ID),
			"name":          st.Name,
			"domain":        st.Domain,
			"is_active":     st.IsActive,
			"has_cred":      hasCred,
			"ignored":       excluded[strings.ToLower(strings.TrimSpace(st.Name))],
			"adapter":       proto,
			"adapter_label": DescribeAdapterProtocol(proto, hasToken),
		})
	}
	history := s.LoadSignInHistory(ctx)
	today := time.Now().Format("2006-01-02")
	var todayOK, todayLogin, todayFailed, todayExpired, todaySkipped int
	for _, h := range history {
		if h.Date != today {
			continue
		}
		switch h.Status {
		case "ok":
			todayOK++
		case "login_ok":
			todayLogin++
		case "cookie_expired":
			todayExpired++
		case "failed":
			todayFailed++
		default:
			todaySkipped++
		}
	}
	randPts := s.getOrCreateRandomSchedule(ctx, time.Now())
	randStrs := make([]string, 0, len(randPts))
	for _, pt := range randPts {
		randStrs = append(randStrs, pt.Format("15:04"))
	}
	nextRun := s.NextAutoSignInRun(ctx, time.Now())
	nextStr := ""
	if !nextRun.IsZero() {
		nextStr = nextRun.Format("2006-01-02 15:04")
	}
	httpx.OK(w, map[string]any{
		"config":       cfg,
		"sites":        siteOpts,
		"history":      history,
		"random_times": randStrs,
		"next_run":     nextStr,
		"today_stats": map[string]int{
			"signed":         todayOK,
			"login_ok":       todayLogin,
			"failed":         todayFailed,
			"cookie_expired": todayExpired,
			"skipped":        todaySkipped,
		},
	})
}

func (s *Service) handleSaveSignInConfig(w http.ResponseWriter, r *http.Request) {
	var cfg AutoSignInConfig
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&cfg); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的签到配置 JSON")
		return
	}
	saved, err := s.SaveAutoSignInConfig(r.Context(), cfg)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OKMessage(w, "站点自动签到策略已保存", map[string]any{"config": saved})
}

func (s *Service) handleRunSignInCustom(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SiteID string `json:"site_id"`
		Force  bool   `json:"force"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body)
	}
	res, err := s.RunAutoSignIn(r.Context(), strings.TrimSpace(body.SiteID), body.Force)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"results": res})
}

func (s *Service) handleClearSignInCache(w http.ResponseWriter, r *http.Request) {
	removed := s.ClearTodaySignInCache(r.Context())
	httpx.OKMessage(w, fmt.Sprintf("已清理本日 %d 条签到缓存", removed), map[string]any{"removed": removed})
}

var (
	reRatio  = regexp.MustCompile(`(?:分享率|Ratio)[^0-9]*([0-9]+(?:\.[0-9]+)?|Inf)`)
	reUpload = regexp.MustCompile(`(?:上传量|Uploaded)[^0-9]*([0-9]+(?:\.[0-9]+)?\s*[KMGTP]?i?B)`)
	reDown   = regexp.MustCompile(`(?:下载量|Downloaded)[^0-9]*([0-9]+(?:\.[0-9]+)?\s*[KMGTP]?i?B)`)
	reBonus  = regexp.MustCompile(`(?:魔力值|Bonus)[^0-9]*([0-9,]+(?:\.[0-9]+)?)`)
)

// FetchStatistics parses lightweight NexusPHP index metrics for enabled NexusPHP sites.
func (s *Service) FetchStatistics(ctx context.Context) ([]SiteStat, error) {
	sites, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []SiteStat{}
	for _, st := range sites {
		if !st.IsActive || st.Kind == "prowlarr" {
			continue
		}
		meta := s.loadSiteMeta(ctx, string(st.ID))
		if meta.URL == "" || meta.Cookie == "" {
			continue
		}
		stat := SiteStat{SiteID: string(st.ID), SiteName: st.Name, Checked: time.Now().Unix()}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(meta.URL, "/")+"/index.php", nil)
		if err != nil {
			continue
		}
		req.Header.Set("Cookie", meta.Cookie)
		ua := meta.UA
		if strings.TrimSpace(ua) == "" {
			ua = defaultSignInUA
		}
		req.Header.Set("User-Agent", ua)
		resp, err := s.client.Do(req)
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		_ = resp.Body.Close()
		html := string(raw)
		if m := reUpload.FindStringSubmatch(html); len(m) > 1 {
			stat.Uploaded = m[1]
		}
		if m := reDown.FindStringSubmatch(html); len(m) > 1 {
			stat.Download = m[1]
		}
		if m := reRatio.FindStringSubmatch(html); len(m) > 1 {
			stat.Ratio = m[1]
		}
		if m := reBonus.FindStringSubmatch(html); len(m) > 1 {
			stat.Bonus = m[1]
		}
		out = append(out, stat)
	}
	return out, nil
}
