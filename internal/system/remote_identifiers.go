package system

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

const (
	SettingRemoteIdentifiersConfig = "ToolRemoteIdentifiers"
	SettingRemoteIdentifiersStatus = "ToolRemoteIdentifiersStatus"

	remoteIdentifiersMarker       = "#========以下识别词由 RemoteIdentifiers 同步========#"
	remoteIdentifiersLegacyMarker = "RemoteIdentifiers"
)

var recommendedRemoteIdentifierURLs = []string{
	"https://raw.githubusercontent.com/Putarku/MoviePilot-Help/main/Words/TV.txt",
	"https://raw.githubusercontent.com/Putarku/MoviePilot-Help/main/Words/anime.txt",
}

// RemoteIdentifiersConfig mirrors upstream RemoteIdentifiers v2.4.1 settings.
type RemoteIdentifiersConfig struct {
	Enabled     bool   `json:"enabled"`
	Cron        string `json:"cron"`
	FilterBlank bool   `json:"filter_blank"`
	UseProxy    bool   `json:"use_proxy"`
	RetryCount  int    `json:"retry_count"`
	FileURLs    string `json:"file_urls"`
}

// RemoteIdentifierSourceResult records the latest fetch result of one URL or JSON mapping entry.
type RemoteIdentifierSourceResult struct {
	URL        string `json:"url"`
	Name       string `json:"name,omitempty"`
	Count      int    `json:"count"`
	OK         bool   `json:"ok"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

// RemoteIdentifiersStatus persists the last synchronization summary.
type RemoteIdentifiersStatus struct {
	LastSyncAt  string                         `json:"last_sync_at"`
	LastError   string                         `json:"last_error,omitempty"`
	SourceCount int                            `json:"source_count"`
	RemoteCount int                            `json:"remote_count"`
	LocalCount  int                            `json:"local_count"`
	CacheKey    string                         `json:"cache_key"`
	Sources     []RemoteIdentifierSourceResult `json:"sources"`
}

// RemoteIdentifiersPreview splits CustomIdentifiers into local hand-written lines and remote synced lines.
type RemoteIdentifiersPreview struct {
	Marker      string   `json:"marker"`
	LocalWords  []string `json:"local_words"`
	RemoteWords []string `json:"remote_words"`
	CacheKey    string   `json:"cache_key"`
}

func defaultRemoteIdentifiersConfig() RemoteIdentifiersConfig {
	return RemoteIdentifiersConfig{
		Enabled:     true,
		Cron:        "30 4 * * *",
		FilterBlank: true,
		UseProxy:    true,
		RetryCount:  3,
		FileURLs:    "",
	}
}

func normalizeRemoteIdentifiersConfig(cfg RemoteIdentifiersConfig) RemoteIdentifiersConfig {
	cfg.Cron = strings.TrimSpace(cfg.Cron)
	if cfg.Cron == "" {
		cfg.Cron = "30 4 * * *"
	}
	if cfg.RetryCount < 1 {
		cfg.RetryCount = 1
	}
	if cfg.RetryCount > 5 {
		cfg.RetryCount = 5
	}
	cfg.FileURLs = strings.TrimSpace(strings.ReplaceAll(cfg.FileURLs, "\r\n", "\n"))
	return cfg
}

// LoadRemoteIdentifiersConfig reads ToolRemoteIdentifiers with backward-compatible fallback to RemoteIdentifiersURLs.
func (s *Service) LoadRemoteIdentifiersConfig(ctx context.Context) RemoteIdentifiersConfig {
	cfg := defaultRemoteIdentifiersConfig()
	if s.store == nil {
		return cfg
	}
	if raw, ok, err := s.store.GetSetting(ctx, SettingRemoteIdentifiersConfig); err == nil && ok && strings.TrimSpace(raw) != "" {
		var saved RemoteIdentifiersConfig
		if json.Unmarshal([]byte(raw), &saved) == nil {
			return normalizeRemoteIdentifiersConfig(saved)
		}
	}
	// Legacy fallback: read old RemoteIdentifiersURLs setting (JSON array or newline text).
	if raw, ok, err := s.store.GetSetting(ctx, "RemoteIdentifiersURLs"); err == nil && ok && strings.TrimSpace(raw) != "" {
		var list []string
		if json.Unmarshal([]byte(raw), &list) == nil && len(list) > 0 {
			cfg.FileURLs = strings.Join(list, "\n")
		} else {
			cfg.FileURLs = strings.TrimSpace(raw)
		}
	}
	return normalizeRemoteIdentifiersConfig(cfg)
}

// SaveRemoteIdentifiersConfig validates and persists ToolRemoteIdentifiers and reschedules the cron job.
func (s *Service) SaveRemoteIdentifiersConfig(ctx context.Context, cfg RemoteIdentifiersConfig) (RemoteIdentifiersConfig, error) {
	cfg = normalizeRemoteIdentifiersConfig(cfg)
	if _, err := cron.ParseStandard(cfg.Cron); err != nil {
		return cfg, fmt.Errorf("无效的 5 位 Cron 表达式: %w", err)
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return cfg, err
	}
	if err := s.store.SetSetting(ctx, SettingRemoteIdentifiersConfig, string(b)); err != nil {
		return cfg, err
	}
	// Keep legacy RemoteIdentifiersURLs synchronized for compatibility.
	_ = s.store.SetSetting(ctx, "RemoteIdentifiersURLs", cfg.FileURLs)
	s.RescheduleJob("remote_identifiers")
	return cfg, nil
}

// NextRemoteIdentifiersRun returns the next cron execution time based on saved config.
func (s *Service) NextRemoteIdentifiersRun(ctx context.Context, now time.Time) time.Time {
	cfg := s.LoadRemoteIdentifiersConfig(ctx)
	if !cfg.Enabled {
		return time.Time{}
	}
	sched, err := cron.ParseStandard(cfg.Cron)
	if err != nil {
		return now.Add(24 * time.Hour)
	}
	return sched.Next(now)
}

func (s *Service) loadRemoteIdentifiersStatus(ctx context.Context) RemoteIdentifiersStatus {
	st := RemoteIdentifiersStatus{
		CacheKey: s.CacheKey(),
		Sources:  []RemoteIdentifierSourceResult{},
	}
	if s.store == nil {
		return st
	}
	if raw, ok, err := s.store.GetSetting(ctx, SettingRemoteIdentifiersStatus); err == nil && ok && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &st)
	}
	if st.Sources == nil {
		st.Sources = []RemoteIdentifierSourceResult{}
	}
	st.CacheKey = s.CacheKey()
	return st
}

func (s *Service) saveRemoteIdentifiersStatus(ctx context.Context, st RemoteIdentifiersStatus) {
	if s.store == nil {
		return
	}
	if b, err := json.Marshal(st); err == nil {
		_ = s.store.SetSetting(ctx, SettingRemoteIdentifiersStatus, string(b))
	}
}

// SplitIdentifierLines splits CustomIdentifiers at the RemoteIdentifiers marker.
func SplitIdentifierLines(lines []string) (localPart []string, remotePart []string) {
	idx := -1
	for i, line := range lines {
		if strings.Contains(line, remoteIdentifiersLegacyMarker) {
			idx = i
			break
		}
	}
	if idx < 0 {
		out := append([]string(nil), lines...)
		return out, []string{}
	}
	localPart = append([]string(nil), lines[:idx]...)
	if idx+1 < len(lines) {
		remotePart = append([]string(nil), lines[idx+1:]...)
	} else {
		remotePart = []string{}
	}
	return localPart, remotePart
}

func parseIdentifierRawLines(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []string{}
	}
	var arr []string
	if json.Unmarshal([]byte(trimmed), &arr) == nil {
		return arr
	}
	return strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
}

// RemoteIdentifiersPreviewData returns the partitioned local vs remote preview from persisted CustomIdentifiers.
func (s *Service) RemoteIdentifiersPreviewData(ctx context.Context) RemoteIdentifiersPreview {
	raw, _, _ := s.store.GetSetting(ctx, "CustomIdentifiers")
	localPart, remotePart := SplitIdentifierLines(parseIdentifierRawLines(raw))
	return RemoteIdentifiersPreview{
		Marker:      remoteIdentifiersMarker,
		LocalWords:  localPart,
		RemoteWords: remotePart,
		CacheKey:    s.CacheKey(),
	}
}

func validateRemoteIdentifierURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("无效 URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("不支持的协议 %q（仅允许 http/https）", u.Scheme)
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return errors.New("URL 缺少主机名")
	}
	if host == "169.254.169.254" || host == "metadata.google.internal" || host == "metadata" {
		return errors.New("禁止访问云元数据地址")
	}
	return nil
}

func (s *Service) httpClientForRemoteIdentifiers(ctx context.Context, useProxy bool) *http.Client {
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("重定向次数过多")
			}
			return validateRemoteIdentifierURL(req.URL.String())
		},
	}
	if !useProxy || s.store == nil {
		return client
	}
	proxyHost, ok, _ := s.store.GetSetting(ctx, "PROXY_HOST")
	raw := strings.TrimSpace(proxyHost)
	if !ok || raw == "" {
		return client
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	if pu, err := url.Parse(raw); err == nil && pu.Host != "" {
		client.Transport = &http.Transport{Proxy: http.ProxyURL(pu)}
	}
	return client
}

func normalizeRemoteIdentifierURL(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	low := strings.ToLower(u)
	if strings.Contains(low, "etherpad") && !strings.Contains(low, "export") {
		return strings.TrimRight(u, "/") + "/export/txt"
	}
	return u
}

func fetchRemoteIdentifierText(ctx context.Context, client *http.Client, targetURL string, retries int) (string, error) {
	realURL := normalizeRemoteIdentifierURL(targetURL)
	if err := validateRemoteIdentifierURL(realURL); err != nil {
		return "", err
	}
	if retries < 1 {
		retries = 1
	}
	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(1<<uint(attempt-1)) * time.Second
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(backoff):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, realURL, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", "YOMUSE-RemoteIdentifiers/1.0")
		if strings.Contains(strings.ToLower(realURL), "github") {
			req.Header.Set("Accept", "application/vnd.github.v3.raw, text/plain, */*")
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if rerr != nil {
			lastErr = rerr
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		text := string(body)
		low := strings.ToLower(text)
		if strings.Contains(low, "<!doctype html") || strings.Contains(low, "<html") {
			lastErr = errors.New("返回内容为 HTML 网页而非纯文本词表，请确认使用 raw 地址")
			continue
		}
		if strings.Contains(low, "try again later") {
			lastErr = errors.New("远端触发限流 (try again later)")
			continue
		}
		return text, nil
	}
	if lastErr == nil {
		lastErr = errors.New("未知拉取错误")
	}
	return "", lastErr
}

func parseRemoteURLList(raw string) []string {
	var urls []string
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		u := strings.TrimSpace(line)
		if u == "" || strings.HasPrefix(u, "#") {
			continue
		}
		if !(strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) {
			continue
		}
		if !seen[u] {
			seen[u] = true
			urls = append(urls, u)
		}
	}
	return urls
}

// SyncRemoteIdentifiers fetches remote custom-identifier lists (TXT, JSON mapping, Etherpad)
// and replaces only the partitioned remote section in CustomIdentifiers before reloading WASM.
func (s *Service) SyncRemoteIdentifiers(ctx context.Context) error {
	_, err := s.SyncRemoteIdentifiersDetailed(ctx)
	return err
}

// SyncRemoteIdentifiersDetailed runs synchronization and returns detailed per-source status.
func (s *Service) SyncRemoteIdentifiersDetailed(ctx context.Context) (RemoteIdentifiersStatus, error) {
	cfg := s.LoadRemoteIdentifiersConfig(ctx)
	urls := parseRemoteURLList(cfg.FileURLs)

	rawExisting, _, _ := s.store.GetSetting(ctx, "CustomIdentifiers")
	localPart, _ := SplitIdentifierLines(parseIdentifierRawLines(rawExisting))

	status := RemoteIdentifiersStatus{
		LastSyncAt:  time.Now().Format("2006-01-02 15:04:05"),
		SourceCount: len(urls),
		LocalCount:  len(localPart),
		Sources:     make([]RemoteIdentifierSourceResult, 0, len(urls)),
	}

	if len(urls) == 0 {
		status.CacheKey = s.CacheKey()
		s.saveRemoteIdentifiersStatus(ctx, status)
		return status, nil
	}

	client := s.httpClientForRemoteIdentifiers(ctx, cfg.UseProxy)
	remoteLines := make([]string, 0, 128)
	okSources := 0
	var errs []string

	appendTextLines := func(text string) int {
		added := 0
		for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
			clean := strings.TrimRight(line, "\r")
			if cfg.FilterBlank && strings.TrimSpace(clean) == "" {
				continue
			}
			remoteLines = append(remoteLines, clean)
			added++
		}
		return added
	}

	for _, u := range urls {
		started := time.Now()
		if strings.HasSuffix(strings.ToLower(strings.Split(u, "?")[0]), ".json") {
			text, err := fetchRemoteIdentifierText(ctx, client, u, cfg.RetryCount)
			if err != nil {
				msg := fmt.Sprintf("索引 %s 拉取失败: %v", u, err)
				errs = append(errs, msg)
				status.Sources = append(status.Sources, RemoteIdentifierSourceResult{
					URL: u, OK: false, Error: err.Error(), DurationMs: time.Since(started).Milliseconds(),
				})
				continue
			}
			var mapping map[string]string
			if err := json.Unmarshal([]byte(text), &mapping); err != nil {
				msg := fmt.Sprintf("索引 %s 不是合法 JSON 对象: %v", u, err)
				errs = append(errs, msg)
				status.Sources = append(status.Sources, RemoteIdentifierSourceResult{
					URL: u, OK: false, Error: "JSON 映射格式无效（应为 词表名 -> URL）", DurationMs: time.Since(started).Milliseconds(),
				})
				continue
			}
			keys := make([]string, 0, len(mapping))
			for k := range mapping {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, name := range keys {
				subURL := strings.TrimSpace(mapping[name])
				if subURL == "" {
					continue
				}
				subStart := time.Now()
				subText, serr := fetchRemoteIdentifierText(ctx, client, subURL, cfg.RetryCount)
				if serr != nil {
					errs = append(errs, fmt.Sprintf("%s: %v", name, serr))
					status.Sources = append(status.Sources, RemoteIdentifierSourceResult{
						URL: subURL, Name: name, OK: false, Error: serr.Error(), DurationMs: time.Since(subStart).Milliseconds(),
					})
					continue
				}
				n := appendTextLines(subText)
				okSources++
				status.Sources = append(status.Sources, RemoteIdentifierSourceResult{
					URL: subURL, Name: name, Count: n, OK: true, DurationMs: time.Since(subStart).Milliseconds(),
				})
			}
			continue
		}

		text, err := fetchRemoteIdentifierText(ctx, client, u, cfg.RetryCount)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", u, err))
			status.Sources = append(status.Sources, RemoteIdentifierSourceResult{
				URL: u, OK: false, Error: err.Error(), DurationMs: time.Since(started).Milliseconds(),
			})
			continue
		}
		n := appendTextLines(text)
		okSources++
		status.Sources = append(status.Sources, RemoteIdentifierSourceResult{
			URL: u, Count: n, OK: true, DurationMs: time.Since(started).Milliseconds(),
		})
	}

	status.SourceCount = len(status.Sources)
	// Fail-closed: if ALL configured sources failed, keep previous CustomIdentifiers intact rather than wiping remote words!
	if okSources == 0 && len(errs) > 0 {
		status.LastError = strings.Join(errs, "; ")
		status.CacheKey = s.CacheKey()
		s.saveRemoteIdentifiersStatus(ctx, status)
		return status, errors.New(status.LastError)
	}

	merged := make([]string, 0, len(localPart)+1+len(remoteLines))
	merged = append(merged, localPart...)
	merged = append(merged, remoteIdentifiersMarker)
	merged = append(merged, remoteLines...)

	b, err := json.Marshal(merged)
	if err != nil {
		return status, err
	}
	if err := s.store.SetSetting(ctx, "CustomIdentifiers", string(b)); err != nil {
		return status, err
	}
	s.ReloadIdentifiers(ctx)

	status.RemoteCount = len(remoteLines)
	status.CacheKey = s.CacheKey()
	if len(errs) > 0 {
		status.LastError = strings.Join(errs, "; ")
	}
	s.saveRemoteIdentifiersStatus(ctx, status)
	s.logs.Add("INFO", "mpcore", fmt.Sprintf("远程识别词同步完成：本地保留 %d 条，远端更新 %d 条（%d 个源成功）", len(localPart), len(remoteLines), okSources))
	return status, nil
}

func (s *Service) handleGetRemoteIdentifiers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	httpx.OK(w, map[string]any{
		"config":           s.LoadRemoteIdentifiersConfig(ctx),
		"status":           s.loadRemoteIdentifiersStatus(ctx),
		"preview":          s.RemoteIdentifiersPreviewData(ctx),
		"recommended_urls": recommendedRemoteIdentifierURLs,
	})
}

func (s *Service) handleSaveRemoteIdentifiersConfig(w http.ResponseWriter, r *http.Request) {
	var cfg RemoteIdentifiersConfig
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&cfg); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的远程识别词配置 JSON")
		return
	}
	saved, err := s.SaveRemoteIdentifiersConfig(r.Context(), cfg)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OKMessage(w, "远程识别词配置已保存", map[string]any{
		"config":  saved,
		"preview": s.RemoteIdentifiersPreviewData(r.Context()),
	})
}

func (s *Service) handleSyncRemoteIdentifiers(w http.ResponseWriter, r *http.Request) {
	st, err := s.SyncRemoteIdentifiersDetailed(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OKMessage(w, fmt.Sprintf("已同步 %d 条远端识别词并热加载 WASM", st.RemoteCount), map[string]any{
		"status":  st,
		"preview": s.RemoteIdentifiersPreviewData(r.Context()),
	})
}
