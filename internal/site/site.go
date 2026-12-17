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
	"strconv"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/store"
)

// FlexID unmarshals both JSON numbers (e.g. MP3 frontend id: 0) and strings into a canonical string ID.
type FlexID string

func (f *FlexID) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" || s == "0" || s == `""` {
		*f = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		*f = FlexID(strings.TrimSpace(str))
		return nil
	}
	var n int64
	if err := json.Unmarshal(b, &n); err == nil {
		if n <= 0 {
			*f = ""
		} else {
			*f = FlexID(strconv.FormatInt(n, 10))
		}
		return nil
	}
	return fmt.Errorf("invalid site id: %s", s)
}

// FlexBoolInt unmarshals both JSON booleans (from SiteAddEditDialog switches) and 0/1 ints.
type FlexBoolInt int

func (f *FlexBoolInt) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	switch s {
	case "", "null", "false", "0", `"0"`, `"false"`:
		*f = 0
		return nil
	case "true", "1", `"1"`, `"true"`:
		*f = 1
		return nil
	}
	var n int
	if err := json.Unmarshal(b, &n); err == nil {
		if n != 0 {
			*f = 1
		} else {
			*f = 0
		}
		return nil
	}
	return fmt.Errorf("invalid bool/int flag: %s", s)
}

// Site describes a configured PT/indexer site (Prowlarr, direct RSS, or thin generic NexusPHP).
type Site struct {
	ID            FlexID      `json:"id"`
	Name          string      `json:"name"`
	Domain        string      `json:"domain,omitempty"`
	URL           string      `json:"url,omitempty"`
	Pri           int         `json:"pri"`
	Kind          string      `json:"kind"` // "prowlarr" | "rss" | "nexusphp"
	RSSURL        string      `json:"rss"`
	Cookie        string      `json:"cookie,omitempty"`
	UA            *string     `json:"ua,omitempty"`
	APIKey        *string     `json:"apikey,omitempty"`
	Token         *string     `json:"token,omitempty"`
	Proxy         FlexBoolInt `json:"proxy"`
	Filter        *string     `json:"filter,omitempty"`
	Render        FlexBoolInt `json:"render"`
	Public        FlexBoolInt `json:"public"`
	Timeout       int         `json:"timeout"`
	LimitInterval *int        `json:"limit_interval,omitempty"`
	LimitCount    *int        `json:"limit_count,omitempty"`
	LimitSeconds  *int        `json:"limit_seconds,omitempty"`
	Downloader    *string     `json:"downloader,omitempty"`
	HRHours       int         `json:"hr_hours"`
	MinRatio      float64     `json:"min_ratio"`
	IsActive      bool        `json:"is_active"`
	SignInNote    string      `json:"signin_note,omitempty"`
}

// SiteStat holds lightweight NexusPHP traffic statistics.
type SiteStat struct {
	SiteID   string `json:"site_id"`
	SiteName string `json:"site_name"`
	Uploaded string `json:"uploaded"`
	Download string `json:"download"`
	Ratio    string `json:"ratio"`
	Bonus    string `json:"bonus"`
	SignedIn bool   `json:"signed_in"`
	Checked  int64  `json:"checked"`
}

// Service manages sites, CookieCloud sync, and thin generic NexusPHP signin/stats (ZERO OCR/Playwright).
type Service struct {
	store  *store.Store
	client *http.Client
}

func New(st *store.Store) *Service {
	return &Service{
		store:  st,
		client: &http.Client{Timeout: 15 * time.Second},
	}
}

type siteMetaPayload struct {
	Domain        string `json:"domain,omitempty"`
	URL           string `json:"url"`
	Cookie        string `json:"cookie"`
	UA            string `json:"ua"`
	APIKey        string `json:"apikey,omitempty"`
	Token         string `json:"token,omitempty"`
	Filter        string `json:"filter,omitempty"`
	Downloader    string `json:"downloader,omitempty"`
	Proxy         bool   `json:"proxy"`
	Render        int    `json:"render,omitempty"`
	Public        int    `json:"public,omitempty"`
	Timeout       int    `json:"timeout,omitempty"`
	Pri           int    `json:"pri,omitempty"`
	LimitInterval *int   `json:"limit_interval,omitempty"`
	LimitCount    *int   `json:"limit_count,omitempty"`
	LimitSeconds  *int   `json:"limit_seconds,omitempty"`
}

func normalizeDomain(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	return strings.TrimPrefix(h, "www.")
}

func (s *Service) loadSiteMeta(ctx context.Context, id string) siteMetaPayload {
	var meta siteMetaPayload
	if raw, ok, _ := s.store.GetSetting(ctx, "site_meta:"+id); ok && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &meta)
	}
	if u, ok, _ := s.store.GetSetting(ctx, "SITE_URL_"+id); ok && strings.TrimSpace(u) != "" {
		meta.URL = strings.TrimSpace(u)
	}
	if ck, ok, _ := s.store.GetSetting(ctx, "SITE_COOKIE_"+id); ok && strings.TrimSpace(ck) != "" {
		meta.Cookie = strings.TrimSpace(ck)
	}
	return meta
}

func (s *Service) hydrateMeta(ctx context.Context, st *Site, includeSecrets bool) {
	meta := s.loadSiteMeta(ctx, string(st.ID))
	if meta.URL != "" {
		st.URL = meta.URL
	}
	if strings.TrimSpace(meta.Domain) != "" {
		st.Domain = normalizeDomain(meta.Domain)
	} else if st.URL != "" {
		if parsed, err := url.Parse(st.URL); err == nil && parsed.Hostname() != "" {
			st.Domain = normalizeDomain(parsed.Hostname())
		}
	} else if st.RSSURL != "" {
		if parsed, err := url.Parse(st.RSSURL); err == nil && parsed.Hostname() != "" {
			st.Domain = normalizeDomain(parsed.Hostname())
		}
	}
	if meta.UA != "" {
		v := meta.UA
		st.UA = &v
	}
	if meta.Proxy {
		st.Proxy = 1
	}
	if meta.Filter != "" {
		v := meta.Filter
		st.Filter = &v
	}
	if meta.Downloader != "" {
		v := meta.Downloader
		st.Downloader = &v
	}
	st.Render = FlexBoolInt(meta.Render)
	st.Public = FlexBoolInt(meta.Public)
	if meta.Timeout > 0 {
		st.Timeout = meta.Timeout
	} else {
		st.Timeout = 15
	}
	st.Pri = meta.Pri
	st.LimitInterval = meta.LimitInterval
	st.LimitCount = meta.LimitCount
	st.LimitSeconds = meta.LimitSeconds
	if includeSecrets {
		st.Cookie = meta.Cookie
		if meta.APIKey != "" {
			v := meta.APIKey
			st.APIKey = &v
		}
		if meta.Token != "" {
			v := meta.Token
			st.Token = &v
		}
	}
}

func (s *Service) List(ctx context.Context) ([]Site, error) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, name, kind, rss_url, hr_hours, min_ratio, enabled FROM sites ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Site{}
	for rows.Next() {
		var id string
		var st Site
		var en int
		if err := rows.Scan(&id, &st.Name, &st.Kind, &st.RSSURL, &st.HRHours, &st.MinRatio, &en); err != nil {
			return nil, err
		}
		st.ID = FlexID(id)
		st.IsActive = en == 1
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		s.hydrateMeta(ctx, &out[i], false)
	}
	s.sortSitesByPriority(ctx, out)
	return out, nil
}

func (s *Service) GetByID(ctx context.Context, id string) (Site, error) {
	var st Site
	var rawID string
	var en int
	trimmed := strings.TrimSpace(id)
	altID := trimmed
	if trimmed != "" && !strings.HasPrefix(trimmed, "mp3-site-") {
		altID = "mp3-site-" + trimmed
	}
	err := s.store.DB().QueryRowContext(ctx, `SELECT id, name, kind, rss_url, hr_hours, min_ratio, enabled FROM sites WHERE id = ? OR id = ? LIMIT 1`, trimmed, altID).
		Scan(&rawID, &st.Name, &st.Kind, &st.RSSURL, &st.HRHours, &st.MinRatio, &en)
	if err != nil {
		return st, err
	}
	st.ID = FlexID(rawID)
	st.IsActive = en == 1
	s.hydrateMeta(ctx, &st, true)
	return st, nil
}

func (s *Service) Save(ctx context.Context, st *Site) error {
	if st.ID == "" {
		st.ID = FlexID(fmt.Sprintf("site-%d", time.Now().UnixNano()))
	}
	if st.Kind == "" {
		if st.RSSURL != "" {
			st.Kind = "rss"
		} else {
			st.Kind = "prowlarr"
		}
	}
	en := 0
	if st.IsActive {
		en = 1
	}
	_, err := s.store.DB().ExecContext(ctx, `
		INSERT INTO sites(id, name, kind, rss_url, hr_hours, min_ratio, enabled, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name, kind = excluded.kind, rss_url = excluded.rss_url,
			hr_hours = excluded.hr_hours, min_ratio = excluded.min_ratio,
			enabled = excluded.enabled, updated_at = CURRENT_TIMESTAMP
	`, string(st.ID), st.Name, st.Kind, st.RSSURL, st.HRHours, st.MinRatio, en)
	if err != nil {
		return err
	}
	if st.Cookie != "" {
		_ = s.store.SetSetting(ctx, "SITE_COOKIE_"+string(st.ID), st.Cookie)
	}
	if st.URL != "" {
		_ = s.store.SetSetting(ctx, "SITE_URL_"+string(st.ID), st.URL)
	}
	meta := s.loadSiteMeta(ctx, string(st.ID))
	if st.Domain != "" {
		meta.Domain = normalizeDomain(st.Domain)
	}
	if st.URL != "" {
		meta.URL = st.URL
	}
	if st.Cookie != "" {
		meta.Cookie = st.Cookie
	}
	if st.UA != nil {
		meta.UA = strings.TrimSpace(*st.UA)
	}
	if st.APIKey != nil {
		meta.APIKey = strings.TrimSpace(*st.APIKey)
	}
	if st.Token != nil {
		meta.Token = strings.TrimSpace(*st.Token)
	}
	if st.Filter != nil {
		meta.Filter = strings.TrimSpace(*st.Filter)
	}
	if st.Downloader != nil {
		meta.Downloader = strings.TrimSpace(*st.Downloader)
	}
	meta.Proxy = st.Proxy != 0
	meta.Render = int(st.Render)
	meta.Public = int(st.Public)
	if st.Timeout > 0 {
		meta.Timeout = st.Timeout
	}
	meta.Pri = st.Pri
	meta.LimitInterval = st.LimitInterval
	meta.LimitCount = st.LimitCount
	meta.LimitSeconds = st.LimitSeconds
	if b, err := json.Marshal(meta); err == nil {
		_ = s.store.SetSetting(ctx, "site_meta:"+string(st.ID), string(b))
	}
	return nil
}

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

// AutoSignIn performs standard HTTP attendance.php checkin on NexusPHP sites (no OCR/captcha solver).
func (s *Service) AutoSignIn(ctx context.Context) ([]map[string]any, error) {
	sites, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	excluded := s.loadExcludedSignInSites(ctx)
	results := []map[string]any{}
	signed, failed, skipped := 0, 0, 0
	for _, st := range sites {
		if !st.IsActive || st.Kind == "prowlarr" {
			continue
		}
		if excluded[strings.ToLower(strings.TrimSpace(st.Name))] {
			skipped++
			results = append(results, map[string]any{
				"site":    st.Name,
				"status":  "ignored",
				"ok":      false,
				"skipped": true,
				"ignored": true,
				"message": "已手动忽略签到",
			})
			continue
		}
		meta := s.loadSiteMeta(ctx, string(st.ID))
		if meta.URL == "" || meta.Cookie == "" {
			skipped++
			results = append(results, map[string]any{
				"site":    st.Name,
				"status":  "skipped",
				"ok":      false,
				"skipped": true,
				"message": "未配置站点网址或 Cookie，已跳过",
			})
			continue
		}
		siteCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		msg, status := s.signInNexusPHPStatus(siteCtx, strings.TrimRight(meta.URL, "/")+"/attendance.php", meta.Cookie, meta.UA)
		cancel()
		switch status {
		case "ok":
			signed++
			results = append(results, map[string]any{"site": st.Name, "status": "ok", "ok": true, "message": msg})
		case "no_page":
			skipped++
			results = append(results, map[string]any{"site": st.Name, "status": "no_page", "ok": false, "skipped": true, "message": msg})
		default:
			failed++
			results = append(results, map[string]any{"site": st.Name, "status": "failed", "ok": false, "message": msg})
		}
		log.Printf("site signin [%s]: status=%s msg=%s", st.Name, status, msg)
	}
	log.Printf("site signin summary: total=%d signed=%d failed=%d skipped=%d", len(results), signed, failed, skipped)
	return results, nil
}

func (s *Service) signInNexusPHPStatus(ctx context.Context, endpoint, cookie, ua string) (string, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err.Error(), "failed"
	}
	req.Header.Set("Cookie", cookie)
	if strings.TrimSpace(ua) == "" {
		ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0 Safari/537.36"
	}
	req.Header.Set("User-Agent", ua)
	resp, err := s.client.Do(req)
	if err != nil {
		return err.Error(), "failed"
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	text := string(body)
	if resp.StatusCode == http.StatusNotFound {
		return "无标准 attendance.php 签到页（HTTP 404）", "no_page"
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Sprintf("HTTP %d", resp.StatusCode), "failed"
	}
	if strings.Contains(text, "签到已得") || strings.Contains(text, "这是您的第") || strings.Contains(text, "已经签到") {
		return "签到成功", "ok"
	}
	return "已完成访问（未识别标准签到文案，请人工核对）", "ok"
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
			ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0 Safari/537.36"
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

// RegisterRoutes mounts /api/v1/site/* endpoints aligned with MoviePilot v3.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/site/", s.handleList)
	mux.HandleFunc("POST /api/v1/site/", s.handleSave)
	mux.HandleFunc("PUT /api/v1/site/", s.handleSave)
	mux.HandleFunc("GET /api/v1/site/media/{media_type}", s.handleListByMedia)
	mux.HandleFunc("GET /api/v1/site/rss", s.handleListRSS)
	mux.HandleFunc("GET /api/v1/site/mapping", s.handleSiteMapping)
	mux.HandleFunc("GET /api/v1/site/supporting", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{})
	})
	mux.HandleFunc("GET /api/v1/site/auth", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{})
	})
	mux.HandleFunc("GET /api/v1/site/test/{id}", s.handleTest)
	mux.HandleFunc("GET /api/v1/site/icon/{id}", s.handleSiteIcon)
	mux.HandleFunc("GET /api/v1/site/userdata/latest", s.handleUserDataLatest)
	mux.HandleFunc("GET /api/v1/site/userdata/{id}", s.handleSiteUserData)
	mux.HandleFunc("POST /api/v1/site/userdata/{id}", s.handleRefreshUserData)
	mux.HandleFunc("POST /api/v1/site/cookie/{id}/set", s.handleSetCookie)
	mux.HandleFunc("GET /api/v1/site/category/{id}", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/site/domain/{domain}", s.handleGetByDomain)
	mux.HandleFunc("POST /api/v1/site/priorities", s.handleSavePriorities)
	mux.HandleFunc("POST /api/v1/site/signin", s.handleSignIn)
	mux.HandleFunc("GET /api/v1/site/statistic", s.handleStatisticList)
	mux.HandleFunc("GET /api/v1/site/statistic/{domain}", s.handleStatisticByDomain)
	mux.HandleFunc("GET /api/v1/site/cookiecloud", s.handleCookieCloud)
	mux.HandleFunc("POST /api/v1/site/cookiecloud", s.handleCookieCloud)
	mux.HandleFunc("GET /api/v1/site/{id}", s.handleGetOne)
	mux.HandleFunc("DELETE /api/v1/site/{id}", s.handleDelete)
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) {
	sites, err := s.List(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, sites)
}

func (s *Service) handleGetOne(w http.ResponseWriter, r *http.Request) {
	st, err := s.GetByID(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "未找到该站点")
		return
	}
	httpx.OK(w, st)
}

func (s *Service) handleSave(w http.ResponseWriter, r *http.Request) {
	var st Site
	if err := json.NewDecoder(r.Body).Decode(&st); err != nil || strings.TrimSpace(st.Name) == "" {
		httpx.Fail(w, http.StatusBadRequest, "站点名称不能为空或参数无效")
		return
	}
	if err := s.Save(r.Context(), &st); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	st.Cookie = ""
	httpx.OKMessage(w, "站点已保存", st)
}

func (s *Service) handleDelete(w http.ResponseWriter, r *http.Request) {
	if _, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM sites WHERE id = ?`, r.PathValue("id")); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"deleted": true})
}

func (s *Service) handleTest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	meta := s.loadSiteMeta(r.Context(), id)
	u := meta.URL
	if u == "" {
		_ = s.store.DB().QueryRowContext(r.Context(), `SELECT rss_url FROM sites WHERE id = ?`, id).Scan(&u)
	}
	if u == "" {
		httpx.Fail(w, http.StatusBadRequest, "该站点未配置 URL 或 RSS 地址")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u, nil)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if meta.Cookie != "" {
		req.Header.Set("Cookie", meta.Cookie)
	}
	ua := meta.UA
	if strings.TrimSpace(ua) == "" {
		ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0 Safari/537.36"
	}
	req.Header.Set("User-Agent", ua)
	started := time.Now()
	domain := normalizeDomain(meta.Domain)
	if domain == "" {
		if parsed, perr := url.Parse(u); perr == nil {
			domain = normalizeDomain(parsed.Hostname())
		}
	}
	resp, err := s.client.Do(req)
	elapsed := int64(time.Since(started).Seconds())
	if err != nil {
		s.RecordStatistic(r.Context(), domain, false, elapsed)
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		s.RecordStatistic(r.Context(), domain, false, elapsed)
		httpx.Fail(w, http.StatusBadGateway, fmt.Sprintf("HTTP %d", resp.StatusCode))
		return
	}
	s.RecordStatistic(r.Context(), domain, true, elapsed)
	httpx.OKMessage(w, fmt.Sprintf("连接正常 (HTTP %d)", resp.StatusCode), map[string]any{"status": resp.StatusCode})
}

func (s *Service) handleSignIn(w http.ResponseWriter, r *http.Request) {
	res, err := s.AutoSignIn(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	signed, failed, skipped, noPage := 0, 0, 0, 0
	for _, item := range res {
		st, _ := item["status"].(string)
		switch st {
		case "ok":
			signed++
		case "no_page":
			noPage++
			skipped++
		case "ignored", "skipped":
			skipped++
		default:
			failed++
		}
	}
	parts := []string{fmt.Sprintf("成功 %d 个", signed)}
	if noPage > 0 {
		parts = append(parts, fmt.Sprintf("无签到页 %d 个", noPage))
	}
	if otherSkip := skipped - noPage; otherSkip > 0 {
		parts = append(parts, fmt.Sprintf("跳过 %d 个", otherSkip))
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("失败 %d 个", failed))
	}
	msg := "签到完成：" + strings.Join(parts, "，")
	if len(res) == 0 {
		msg = "暂无已启用的标准 NexusPHP 站点可签到（Prowlarr 索引器不参与签到）"
	}
	httpx.OKMessage(w, msg, map[string]any{
		"results": res,
		"signed":  signed,
		"failed":  failed,
		"skipped": skipped,
		"no_page": noPage,
	})
}
