package system

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/store"
)

// JobSpec registers a built-in scheduled task.
type JobSpec struct {
	ID       string
	Name     string
	Provider string
	Interval time.Duration
	Run      func(context.Context) error
}

type jobState struct {
	spec    JobSpec
	running bool
	cancel  context.CancelFunc
	nextRun time.Time
	lastRun time.Time
	lastErr string
}

// Service exposes /api/v1/system/* endpoints, WASM custom-word warmup, and the background scheduler.
type Service struct {
	store   *store.Store
	pool    *mpcore.Pool
	logs    *LogRing
	version string
	svcCtx  context.Context

	mu         sync.Mutex
	cacheKey   string
	customList []string
	jobs            map[string]*jobState
	jobOrder        []string
	onSettingSaved  func(key string)
	onStrmToggled   func(enabled bool)
	jobEnabledCheck func(ctx context.Context, jobID string) bool
	wg              sync.WaitGroup
}

// SetOnSettingSaved registers a callback invoked after a system setting key is persisted.
func (s *Service) SetOnSettingSaved(fn func(key string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onSettingSaved = fn
}

// SetOnStrmToggled registers a callback invoked whenever ENABLE_STRM is persisted.
func (s *Service) SetOnStrmToggled(fn func(enabled bool)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onStrmToggled = fn
}

func (s *Service) notifyStrmToggled(enabled bool) {
	s.mu.Lock()
	fn := s.onStrmToggled
	s.mu.Unlock()
	if fn != nil {
		fn(enabled)
	}
}

// SetJobEnabledCheck registers a predicate determining whether a scheduled job is currently enabled.
func (s *Service) SetJobEnabledCheck(fn func(ctx context.Context, jobID string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobEnabledCheck = fn
}

// StrmEnabled reports whether the cloud drive & STRM 302 module is enabled.
// Persisted setting ENABLE_STRM takes precedence over env YOMUSE_ENABLE_STRM; default is true.
func (s *Service) StrmEnabled(ctx context.Context) bool {
	if s != nil && s.store != nil {
		if raw, ok, err := s.store.GetSetting(ctx, "ENABLE_STRM"); err == nil && ok {
			trimmed := strings.TrimSpace(raw)
			if trimmed != "" {
				return !(strings.EqualFold(trimmed, "false") || trimmed == "0")
			}
		}
	}
	if env := strings.TrimSpace(os.Getenv("YOMUSE_ENABLE_STRM")); env != "" {
		return !(strings.EqualFold(env, "false") || env == "0")
	}
	return true
}

// SetStrmEnabled persists the ENABLE_STRM module toggle.
func (s *Service) SetStrmEnabled(ctx context.Context, enabled bool) error {
	val := "false"
	if enabled {
		val = "true"
	}
	if err := s.store.SetSetting(ctx, "ENABLE_STRM", val); err != nil {
		return err
	}
	s.notifyStrmToggled(enabled)
	return nil
}

func New(ctx context.Context, st *store.Store, pool *mpcore.Pool, version string, logs *LogRing) *Service {
	if logs == nil {
		logs = NewLogRing(500)
	}
	s := &Service{
		store:   st,
		pool:    pool,
		logs:    logs,
		version: version,
		svcCtx:  ctx,
		jobs:    map[string]*jobState{},
	}
	s.ReloadIdentifiers(ctx)
	return s
}

// WaitJobs waits for any running scheduler goroutines during coordinated shutdown.
func (s *Service) WaitJobs() { s.wg.Wait() }

// Version returns the running YoMuse build version.
func (s *Service) Version() string { return s.version }

// CacheKey returns the active WASM custom-identifier cache key.
func (s *Service) CacheKey() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cacheKey
}

func parseStringList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var list []string
	if err := json.Unmarshal([]byte(raw), &list); err == nil {
		return list
	}
	for _, line := range strings.Split(raw, "\n") {
		if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "#") {
			list = append(list, t)
		}
	}
	return list
}

// ReloadIdentifiers loads CustomIdentifiers, CustomReleaseGroups, and Customization into all WASM workers.
func (s *Service) ReloadIdentifiers(ctx context.Context) int {
	rawWords, _, _ := s.store.GetSetting(ctx, "CustomIdentifiers")
	rawGroups, _, _ := s.store.GetSetting(ctx, "CustomReleaseGroups")
	rawCustom, _, _ := s.store.GetSetting(ctx, "Customization")

	words := parseStringList(rawWords)
	groups := parseStringList(rawGroups)
	customs := parseStringList(rawCustom)

	opts := mpcore.MetaOptions{
		CustomWords:           words,
		ReleaseGroups:         strings.Join(groups, "|"),
		CustomizationPatterns: customs,
	}
	b, _ := json.Marshal(opts)
	sum := sha256.Sum256(b)
	key := "cw-" + hex.EncodeToString(sum[:8])

	s.mu.Lock()
	s.customList = words
	s.cacheKey = key
	s.mu.Unlock()
	if s.pool != nil {
		if err := s.pool.WarmupOptions(ctx, key, opts); err != nil {
			s.logs.Add("WARN", "mpcore", "识别词预热失败: "+err.Error())
		} else {
			s.logs.Add("INFO", "mpcore", fmt.Sprintf("已预热 %d 条识别词 / %d 制作组 / %d 自定义占位 (key=%s)", len(words), len(groups), len(customs), key))
		}
	}
	return len(words)
}

// SyncRemoteIdentifiers fetches remote custom-identifier word lists (replacing RemoteIdentifiers plugin).
func (s *Service) SyncRemoteIdentifiers(ctx context.Context) error {
	raw, ok, err := s.store.GetSetting(ctx, "RemoteIdentifiersURLs")
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var urls []string
	if json.Unmarshal([]byte(raw), &urls) != nil {
		for _, line := range strings.Split(raw, "\n") {
			if u := strings.TrimSpace(line); strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
				urls = append(urls, u)
			}
		}
	}
	client := &http.Client{Timeout: 20 * time.Second}
	seen := map[string]bool{}
	merged := []string{}
	s.mu.Lock()
	for _, w := range s.customList {
		if !seen[w] {
			seen[w] = true
			merged = append(merged, w)
		}
	}
	s.mu.Unlock()

	for _, u := range urls {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		_ = resp.Body.Close()
		for _, line := range strings.Split(string(body), "\n") {
			t := strings.TrimSpace(line)
			if t == "" || strings.HasPrefix(t, "#") || seen[t] {
				continue
			}
			seen[t] = true
			merged = append(merged, t)
		}
	}
	b, _ := json.Marshal(merged)
	if err := s.store.SetSetting(ctx, "CustomIdentifiers", string(b)); err != nil {
		return err
	}
	s.ReloadIdentifiers(ctx)
	return nil
}

// RegisterRoutes mounts /api/v1/system/* endpoints.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/system/global", s.handleGlobal)
	mux.HandleFunc("GET /api/v1/system/global/user", s.handleGlobalUser)
	mux.HandleFunc("GET /api/v1/system/env", s.handleGetEnv)
	mux.HandleFunc("POST /api/v1/system/env", s.handleSetEnv)
	mux.HandleFunc("GET /api/v1/system/setting/{key}", s.handleGetSetting)
	mux.HandleFunc("POST /api/v1/system/setting/{key}", s.handleSetSetting)
	mux.HandleFunc("GET /api/v1/system/name_test", s.handleNameTest)
	mux.HandleFunc("POST /api/v1/system/rule_test", s.handleRuleTest)
	mux.HandleFunc("GET /api/v1/system/ruletest", s.handleRuleTest)
	mux.HandleFunc("GET /api/v1/system/scheduler", s.handleScheduler)
	mux.HandleFunc("POST /api/v1/system/runscheduler", s.handleRunScheduler)
	mux.HandleFunc("GET /api/v1/system/logging", s.handleLogging)
	mux.HandleFunc("GET /api/v1/system/logging/download/{filename}", s.handleLoggingDownload)
	s.registerCompatRoutes(mux)
}

func (s *Service) handleGlobal(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, map[string]any{
		"APP_NAME":         "YOMUSE",
		"FRONTEND_VERSION": s.version,
		"BACKEND_DEV":      true,
		"RECOGNIZE_SOURCE": "themoviedb",
		"SEARCH_SOURCE":    "themoviedb",
		"AUTH_SITE":        "prowlarr",
		"USER_AUTH":        true,
		"ENABLE_STRM":      s.StrmEnabled(r.Context()),
		"MUSIC_ENABLE":     false,
	})
}

func (s *Service) handleGlobalUser(w http.ResponseWriter, r *http.Request) {
	s.handleGlobal(w, r)
}

var (
	envBoolKeys = map[string]bool{
		"ENABLE_STRM":              true,
		"COOKIECLOUD_ENABLE_LOCAL": true,
		"DOWNLOAD_SUBTITLE":        true,
		"SCRAP_FOLLOW_TMDB":        true,
		"LOCAL_EXISTS_SEARCH":      true,
		"DOH_ENABLE":               true,
		"SUBSCRIBE_SEARCH":         true,
		"BIG_MEMORY_MODE":          true,
		"DEBUG":                    true,
	}
	envIntKeys = map[string]bool{
		"COOKIECLOUD_INTERVAL":        true,
		"SUBSCRIBE_RSS_INTERVAL":      true,
		"SUBSCRIBE_SEARCH_INTERVAL":   true,
		"WALLPAPER_ROTATION_INTERVAL": true,
		"LINKED_DELETE_DELAY_SECONDS": true,
	}
	readableEnvKeys = []string{
		"APP_DOMAIN", "API_TOKEN", "WALLPAPER", "WALLPAPER_ROTATION_INTERVAL", "WALLPAPER_IMAGE_URL", "CUSTOMIZE_WALLPAPER_API_URL",
		"RECOGNIZE_SOURCE", "SEARCH_SOURCE", "TMDB_API_DOMAIN", "TMDB_IMAGE_DOMAIN", "PROXY_HOST", "GITHUB_PROXY",
		"STRM_BASE_URL", "ENABLE_STRM", "QB_HOST", "EMBY_HOST", "PROWLARR_HOST",
		"COOKIECLOUD_HOST", "COOKIECLOUD_KEY", "COOKIECLOUD_PASSWORD", "COOKIECLOUD_AUTH_HEADER",
		"COOKIECLOUD_INTERVAL", "COOKIECLOUD_ENABLE_LOCAL", "COOKIECLOUD_BLACKLIST",
		"MOVIE_RENAME_FORMAT", "TV_RENAME_FORMAT", "ANIME_GENREIDS",
		"SUBSCRIBE_MODE", "SUBSCRIBE_RSS_INTERVAL", "SUBSCRIBE_SEARCH", "SUBSCRIBE_SEARCH_INTERVAL",
		"DOWNLOAD_SUBTITLE", "SCRAP_FOLLOW_TMDB", "LOCAL_EXISTS_SEARCH", "DOH_ENABLE",
		"LINKED_DELETE_DELAY_SECONDS", "TORRENT_TAG",
		"LLM_PROVIDER", "LLM_BASE_URL", "LLM_MODEL",
	}
)

func decodeEnvValue(key, raw string) any {
	trimmed := strings.TrimSpace(raw)
	if envBoolKeys[key] {
		return strings.EqualFold(trimmed, "true") || trimmed == "1"
	}
	if envIntKeys[key] {
		if n, err := strconv.Atoi(trimmed); err == nil {
			return n
		}
	}
	return raw
}

func (s *Service) handleGetEnv(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{
		"APP_VERSION": s.version,
		"ENABLE_STRM": s.StrmEnabled(r.Context()),
	}
	for _, k := range readableEnvKeys {
		if v, ok, err := s.store.GetSetting(r.Context(), k); err == nil && ok {
			data[k] = decodeEnvValue(k, v)
		}
	}
	llmKey, _, _ := s.store.GetSetting(r.Context(), "LLM_API_KEY")
	trimmedKey := strings.TrimSpace(llmKey)
	data["LLM_API_KEY_CONFIGURED"] = trimmedKey != "" && trimmedKey != "null"
	whKey, _, _ := s.store.GetSetting(r.Context(), "WEBHOOK_SECRET")
	trimmedWH := strings.TrimSpace(whKey)
	data["WEBHOOK_SECRET_CONFIGURED"] = trimmedWH != "" && trimmedWH != "null"
	httpx.OK(w, data)
}

var secretEnvKeys = map[string]bool{
	"API_TOKEN": true, "TMDB_API_KEY": true, "QB_PASSWORD": true,
	"EMBY_API_KEY": true, "PROWLARR_API_KEY": true,
	"COOKIECLOUD_PASSWORD": true, "COOKIECLOUD_AUTH_HEADER": true,
	"GITHUB_TOKEN": true, "WEBHOOK_SECRET": true,
	"TELEGRAM_TOKEN": true, "WECHAT_WEBHOOK_URL": true, "WEBHOOK_URL": true,
	"LLM_API_KEY": true,
}

var allowedEnvKeys = map[string]bool{
	"APP_DOMAIN": true, "API_TOKEN": true, "WALLPAPER": true, "WALLPAPER_ROTATION_INTERVAL": true, "WALLPAPER_IMAGE_URL": true, "CUSTOMIZE_WALLPAPER_API_URL": true,
	"RECOGNIZE_SOURCE": true, "SEARCH_SOURCE": true, "TMDB_API_DOMAIN": true, "TMDB_IMAGE_DOMAIN": true, "TMDB_API_KEY": true, "PROXY_HOST": true, "GITHUB_PROXY": true,
	"STRM_BASE_URL": true, "ENABLE_STRM": true, "QB_HOST": true, "QB_USER": true, "QB_PASSWORD": true,
	"EMBY_HOST": true, "EMBY_API_KEY": true, "PROWLARR_HOST": true, "PROWLARR_API_KEY": true,
	"COOKIECLOUD_HOST": true, "COOKIECLOUD_KEY": true, "COOKIECLOUD_PASSWORD": true, "COOKIECLOUD_AUTH_HEADER": true,
	"COOKIECLOUD_INTERVAL": true, "COOKIECLOUD_ENABLE_LOCAL": true, "COOKIECLOUD_BLACKLIST": true,
	"MOVIE_RENAME_FORMAT": true, "TV_RENAME_FORMAT": true, "ANIME_GENREIDS": true,
	"SUBSCRIBE_MODE": true, "SUBSCRIBE_RSS_INTERVAL": true, "SUBSCRIBE_SEARCH": true, "SUBSCRIBE_SEARCH_INTERVAL": true,
	"DOWNLOAD_SUBTITLE": true, "SCRAP_FOLLOW_TMDB": true, "LOCAL_EXISTS_SEARCH": true, "DOH_ENABLE": true,
	"GITHUB_TOKEN": true, "WEBHOOK_SECRET": true, "LINKED_DELETE_DELAY_SECONDS": true,
	"TELEGRAM_TOKEN": true, "TELEGRAM_CHAT_ID": true, "WECHAT_WEBHOOK_URL": true, "WEBHOOK_URL": true,
	"LLM_PROVIDER": true, "LLM_BASE_URL": true, "LLM_API_KEY": true, "LLM_MODEL": true,
}

func (s *Service) handleSetEnv(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的系统配置载荷")
		return
	}
	saved := 0
	for k, v := range body {
		if !allowedEnvKeys[k] {
			continue
		}
		if v == nil {
			if secretEnvKeys[k] {
				continue
			}
			if err := s.store.SetSetting(r.Context(), k, ""); err != nil {
				httpx.Fail(w, http.StatusInternalServerError, err.Error())
				return
			}
			saved++
			continue
		}
		strVal, ok := v.(string)
		if !ok {
			b, _ := json.Marshal(v)
			strVal = string(b)
		}
		if secretEnvKeys[k] {
			trimmed := strings.TrimSpace(strVal)
			if trimmed == "" || trimmed == "null" || strings.Contains(trimmed, "***") || strings.HasPrefix(trimmed, "••") {
				continue
			}
		}
		if err := s.store.SetSetting(r.Context(), k, strVal); err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		if k == "ENABLE_STRM" {
			enabled := !(strings.EqualFold(strings.TrimSpace(strVal), "false") || strings.TrimSpace(strVal) == "0")
			s.notifyStrmToggled(enabled)
		}
		saved++
	}
	httpx.OKMessage(w, "系统配置已保存", map[string]any{"saved": saved})
}

func isRestrictedScriptSettingKey(key string) bool {
	k := strings.TrimSpace(key)
	return strings.HasPrefix(k, "ToolScriptConfig:") ||
		strings.HasPrefix(k, "ToolScriptKV:") ||
		strings.HasPrefix(k, "ToolScriptWebhookToken:") ||
		k == "ToolSubscribeGuardState"
}

func (s *Service) handleGetSetting(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if isRestrictedScriptSettingKey(key) {
		httpx.Fail(w, http.StatusForbidden, "脚本工具配置与状态请通过工具箱接口读写")
		return
	}
	raw, ok, err := s.store.GetSetting(r.Context(), key)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		httpx.OK(w, map[string]any{"value": nil})
		return
	}
	var val any
	if json.Unmarshal([]byte(raw), &val) != nil {
		val = raw
	}
	httpx.OK(w, map[string]any{"value": val})
}

func (s *Service) handleSetSetting(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if isRestrictedScriptSettingKey(key) {
		httpx.Fail(w, http.StatusForbidden, "脚本工具配置与状态请通过工具箱接口读写")
		return
	}
	var payload any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的设置值")
		return
	}
	var stored string
	if str, ok := payload.(string); ok {
		stored = str
	} else {
		b, _ := json.Marshal(payload)
		stored = string(b)
	}
	if key == "ToolQBAutoClean" {
		if err := validateAutoCleanSetting(stored); err != nil {
			httpx.Fail(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := s.store.SetSetting(r.Context(), key, stored); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if key == "ToolQBAutoClean" {
		var tagSync struct {
			BaseTag string `json:"base_tag"`
		}
		if json.Unmarshal([]byte(stored), &tagSync) == nil && strings.TrimSpace(tagSync.BaseTag) != "" {
			_ = s.store.SetSetting(r.Context(), "TORRENT_TAG", strings.TrimSpace(tagSync.BaseTag))
		}
	}
	if key == "CustomIdentifiers" || key == "CustomReleaseGroups" || key == "Customization" {
		s.ReloadIdentifiers(r.Context())
	}
	s.mu.Lock()
	cb := s.onSettingSaved
	s.mu.Unlock()
	if cb != nil {
		cb(key)
	}
	httpx.OK(w, map[string]any{"saved": true})
}

func validateAutoCleanSetting(raw string) error {
	var pol struct {
		MaxDeletePerRun      int     `json:"max_delete_per_run"`
		AfterCompleteMinutes int     `json:"after_complete_minutes"`
		MinSeedingHours      int     `json:"min_seeding_hours"`
		MinRatio             float64 `json:"min_ratio"`
		DefaultHRHours       int     `json:"default_hr_hours"`
		HRBufferHours        float64 `json:"hr_buffer_hours"`
		DefaultHRRatio       float64 `json:"default_hr_ratio"`
		HRMode               string  `json:"hr_mode"`
		HRUnknownSitePolicy  string  `json:"hr_unknown_site_policy"`
	}
	if err := json.Unmarshal([]byte(raw), &pol); err != nil {
		return fmt.Errorf("保种清理策略格式无效（整数字段不允许小数）: %w", err)
	}
	if pol.MaxDeletePerRun < 0 || pol.AfterCompleteMinutes < 0 || pol.MinSeedingHours < 0 || pol.DefaultHRHours < 0 || pol.HRBufferHours < 0 || pol.MinRatio < 0 || pol.DefaultHRRatio < 0 {
		return fmt.Errorf("保种清理策略数值不能为负数")
	}
	if pol.HRMode != "" && pol.HRMode != "any" && pol.HRMode != "all" && pol.HRMode != "or" && pol.HRMode != "and" {
		return fmt.Errorf("不支持的 HR 判定模式: %s", pol.HRMode)
	}
	if pol.HRUnknownSitePolicy != "" && pol.HRUnknownSitePolicy != "default_rule" && pol.HRUnknownSitePolicy != "never_delete" {
		return fmt.Errorf("不支持的未知站点 HR 策略: %s", pol.HRUnknownSitePolicy)
	}
	return nil
}

func (s *Service) handleNameTest(w http.ResponseWriter, r *http.Request) {
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	subtitle := strings.TrimSpace(r.URL.Query().Get("subtitle"))
	if title == "" {
		httpx.Fail(w, http.StatusBadRequest, "请输入测试标题")
		return
	}
	if s.pool == nil {
		httpx.Fail(w, http.StatusServiceUnavailable, "WASM 识别引擎未加载")
		return
	}
	batch, err := s.pool.ParseMetaBatch(r.Context(), []mpcore.MetaItem{{
		Title:    title,
		Subtitle: subtitle,
	}})
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	var res any
	if len(batch) > 0 {
		res = batch[0]
	}
	httpx.OK(w, map[string]any{"meta_info": res})
}

func (s *Service) handleRuleTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title         string   `json:"title"`
		Subtitle      string   `json:"subtitle"`
		Rules         []string `json:"rules"`
		RuleGroupName string   `json:"rulegroup_name"`
	}
	if r.Method == http.MethodGet {
		body.Title = strings.TrimSpace(r.URL.Query().Get("title"))
		body.Subtitle = strings.TrimSpace(r.URL.Query().Get("subtitle"))
		body.RuleGroupName = strings.TrimSpace(r.URL.Query().Get("rulegroup_name"))
	} else if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "请输入标题与过滤规则")
		return
	}
	if body.Title == "" {
		httpx.Fail(w, http.StatusBadRequest, "请输入标题与过滤规则")
		return
	}
	if s.pool == nil {
		httpx.Fail(w, http.StatusServiceUnavailable, "WASM 过滤引擎未加载")
		return
	}
	ruleStr := strings.Join(body.Rules, " > ")
	groupName := "test"
	if ruleStr == "" && body.RuleGroupName != "" {
		groupName = body.RuleGroupName
		if raw, ok, _ := s.store.GetSetting(r.Context(), "FilterRuleGroups"); ok && raw != "" {
			var groups []struct {
				Name       string `json:"name"`
				RuleString string `json:"rule_string"`
			}
			if json.Unmarshal([]byte(raw), &groups) == nil {
				for _, g := range groups {
					if strings.EqualFold(strings.TrimSpace(g.Name), body.RuleGroupName) {
						ruleStr = g.RuleString
						break
					}
				}
			}
		}
	}
	res, err := s.pool.FilterTorrents(
		r.Context(),
		[]mpcore.FilterGroup{{Name: groupName, RuleString: ruleStr}},
		map[string]mpcore.RuleSpec{},
		[]mpcore.TorrentInput{{Title: body.Title, Description: body.Subtitle}},
		nil,
		true,
	)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, res)
}
