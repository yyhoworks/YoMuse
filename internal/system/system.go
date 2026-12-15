package system

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMovie/internal/mpcore"
	"github.com/yyhoworks/YoMovie/internal/store"
)

// JobSpec registers a built-in scheduled task (RSS, Subscribe, AutoSignIn, QBAutoClean, STRM sync, etc.).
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
	nextRun time.Time
	lastErr string
}

// LogRing stores recent structured operational logs for /api/v1/system/logging.
type LogRing struct {
	mu    sync.Mutex
	lines []string
	cap   int
}

func NewLogRing(capacity int) *LogRing {
	if capacity <= 0 {
		capacity = 500
	}
	return &LogRing{cap: capacity, lines: make([]string, 0, capacity)}
}

func (l *LogRing) Add(level, module, msg string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry := fmt.Sprintf("[%s] [%s] [%s] %s", time.Now().Format("2006-01-02 15:04:05"), level, module, msg)
	if len(l.lines) >= l.cap {
		l.lines = append(l.lines[1:], entry)
	} else {
		l.lines = append(l.lines, entry)
	}
}

func (l *LogRing) Snapshot(limit int) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if limit <= 0 || limit >= len(l.lines) {
		out := make([]string, len(l.lines))
		copy(out, l.lines)
		return out
	}
	out := make([]string, limit)
	copy(out, l.lines[len(l.lines)-limit:])
	return out
}

// Service exposes /api/v1/system/* endpoints, WASM custom-word warmup, and the background scheduler.
type Service struct {
	store   *store.Store
	pool    *mpcore.Pool
	logs    *LogRing
	version string

	mu         sync.Mutex
	cacheKey   string
	customList []string
	jobs       map[string]*jobState
	jobOrder   []string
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
		jobs:    map[string]*jobState{},
	}
	s.ReloadIdentifiers(ctx)
	return s
}

// CacheKey returns the active WASM custom-identifier cache key for ParseMeta calls.
func (s *Service) CacheKey() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cacheKey
}

// ReloadIdentifiers loads CustomIdentifiers from SQLite and warms all WASM workers.
func (s *Service) ReloadIdentifiers(ctx context.Context) int {
	raw, ok, err := s.store.GetSetting(ctx, "CustomIdentifiers")
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return 0
	}
	var words []string
	if err := json.Unmarshal([]byte(raw), &words); err != nil {
		for _, line := range strings.Split(raw, "\n") {
			if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "#") {
				words = append(words, t)
			}
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(words, "\n")))
	key := "cw-" + hex.EncodeToString(sum[:8])
	s.mu.Lock()
	s.customList = words
	s.cacheKey = key
	s.mu.Unlock()
	if s.pool != nil {
		if err := s.pool.WarmupOptions(ctx, key, mpcore.MetaOptions{CustomWords: words}); err != nil {
			s.logs.Add("WARN", "mpcore", "识别词预热失败: "+err.Error())
		} else {
			s.logs.Add("INFO", "mpcore", fmt.Sprintf("已预热 %d 条自定义识别词 (key=%s)", len(words), key))
		}
	}
	return len(words)
}

// RegisterJob adds a scheduled background job to the registry.
func (s *Service) RegisterJob(spec JobSpec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.jobs[spec.ID]; !exists {
		s.jobOrder = append(s.jobOrder, spec.ID)
	}
	next := time.Now().Add(spec.Interval)
	if spec.Interval <= 0 {
		next = time.Time{}
	}
	s.jobs[spec.ID] = &jobState{spec: spec, nextRun: next}
}

// StartScheduler runs registered interval jobs until ctx is cancelled.
func (s *Service) StartScheduler(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				s.runDueJobs(ctx, now)
			}
		}
	}()
}

func (s *Service) runDueJobs(ctx context.Context, now time.Time) {
	s.mu.Lock()
	var due []string
	for _, id := range s.jobOrder {
		st := s.jobs[id]
		if st.spec.Interval > 0 && !st.running && !st.nextRun.IsZero() && !now.Before(st.nextRun) {
			due = append(due, id)
		}
	}
	s.mu.Unlock()
	for _, id := range due {
		_, _ = s.TriggerJob(ctx, id)
	}
}

// TriggerJob runs one registered scheduler job asynchronously with single-flight protection.
func (s *Service) TriggerJob(ctx context.Context, id string) (bool, error) {
	s.mu.Lock()
	st, ok := s.jobs[id]
	if !ok {
		s.mu.Unlock()
		return false, fmt.Errorf("未找到定时任务 %s", id)
	}
	if st.running {
		s.mu.Unlock()
		return false, nil
	}
	st.running = true
	spec := st.spec
	s.mu.Unlock()

	go func() {
		runCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		err := spec.Run(runCtx)
		s.mu.Lock()
		st.running = false
		if spec.Interval > 0 {
			st.nextRun = time.Now().Add(spec.Interval)
		}
		if err != nil {
			st.lastErr = err.Error()
			s.logs.Add("ERROR", "scheduler", fmt.Sprintf("%s 执行失败: %v", spec.Name, err))
		} else {
			st.lastErr = ""
			s.logs.Add("INFO", "scheduler", fmt.Sprintf("%s 执行完成", spec.Name))
		}
		s.mu.Unlock()
	}()
	return true, nil
}

// ListJobs returns MP3-compatible scheduler job rows for dashboard & service views.
func (s *Service) ListJobs() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]map[string]any, 0, len(s.jobOrder))
	for _, id := range s.jobOrder {
		st := s.jobs[id]
		status := "等待"
		if st.running {
			status = "正在运行"
		}
		next := ""
		if !st.nextRun.IsZero() {
			next = st.nextRun.Format("2006-01-02 15:04:05")
		}
		out = append(out, map[string]any{
			"id":       st.spec.ID,
			"name":     st.spec.Name,
			"provider": st.spec.Provider,
			"status":   status,
			"next_run": next,
			"last_err": st.lastErr,
		})
	}
	return out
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
	mux.HandleFunc("GET /api/v1/system/env", s.handleEnv)
	mux.HandleFunc("GET /api/v1/system/setting/{key}", s.handleGetSetting)
	mux.HandleFunc("POST /api/v1/system/setting/{key}", s.handleSetSetting)
	mux.HandleFunc("GET /api/v1/system/name_test", s.handleNameTest)
	mux.HandleFunc("POST /api/v1/system/rule_test", s.handleRuleTest)
	mux.HandleFunc("GET /api/v1/system/scheduler", s.handleScheduler)
	mux.HandleFunc("POST /api/v1/system/runscheduler", s.handleRunScheduler)
	mux.HandleFunc("GET /api/v1/system/logging", s.handleLogging)
}

func (s *Service) handleGlobal(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"APP_NAME":         "YoMovie",
		"FRONTEND_VERSION": s.version,
		"BACKEND_DEV":      true,
		"RECOGNIZE_SOURCE": "themoviedb",
		"SEARCH_SOURCE":    "themoviedb",
		"AUTH_SITE":        "prowlarr",
		"USER_AUTH":        true,
		"ENABLE_STRM":      true,
	})
}

func (s *Service) handleGlobalUser(w http.ResponseWriter, r *http.Request) {
	s.handleGlobal(w, r)
}

func (s *Service) handleEnv(w http.ResponseWriter, r *http.Request) {
	keys := []string{"RECOGNIZE_SOURCE", "SEARCH_SOURCE", "TMDB_API_DOMAIN", "STRM_BASE_URL", "QB_HOST", "EMBY_HOST", "PROWLARR_HOST"}
	data := map[string]any{"APP_VERSION": s.version}
	for _, k := range keys {
		if v, ok, err := s.store.GetSetting(r.Context(), k); err == nil && ok {
			data[k] = v
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": data})
}

func (s *Service) handleGetSetting(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	raw, ok, err := s.store.GetSetting(r.Context(), key)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"value": nil}})
		return
	}
	var val any
	if json.Unmarshal([]byte(raw), &val) != nil {
		val = raw
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"value": val}})
}

func (s *Service) handleSetSetting(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var payload any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "无效的设置值"})
		return
	}
	var stored string
	if str, ok := payload.(string); ok {
		stored = str
	} else {
		b, _ := json.Marshal(payload)
		stored = string(b)
	}
	if err := s.store.SetSetting(r.Context(), key, stored); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	if key == "CustomIdentifiers" {
		s.ReloadIdentifiers(r.Context())
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Service) handleNameTest(w http.ResponseWriter, r *http.Request) {
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	subtitle := strings.TrimSpace(r.URL.Query().Get("subtitle"))
	if title == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "请输入测试标题"})
		return
	}
	if s.pool == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "message": "WASM 识别引擎未加载"})
		return
	}
	batch, err := s.pool.ParseMetaBatch(r.Context(), []mpcore.MetaItem{{
		Title:    title,
		Subtitle: subtitle,
	}})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	var res any
	if len(batch) > 0 {
		res = batch[0]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"meta_info": res,
		},
	})
}

func (s *Service) handleRuleTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title    string   `json:"title"`
		Subtitle string   `json:"subtitle"`
		Rules    []string `json:"rules"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Title == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "请输入标题与过滤规则"})
		return
	}
	if s.pool == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "message": "WASM 过滤引擎未加载"})
		return
	}
	ruleStr := strings.Join(body.Rules, " > ")
	res, err := s.pool.FilterTorrents(
		r.Context(),
		[]mpcore.FilterGroup{{Name: "test", RuleString: ruleStr}},
		nil,
		[]mpcore.TorrentInput{{Title: body.Title, Description: body.Subtitle}},
		nil,
		true,
	)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": res})
}

func (s *Service) handleScheduler(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.ListJobs())
}

func (s *Service) handleRunScheduler(w http.ResponseWriter, r *http.Request) {
	jobID := strings.TrimSpace(r.URL.Query().Get("jobid"))
	if jobID == "" {
		var body struct {
			JobID string `json:"jobid"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		jobID = body.JobID
	}
	started, err := s.TriggerJob(r.Context(), jobID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "message": err.Error()})
		return
	}
	msg := "任务已触发"
	if !started {
		msg = "任务已在运行中"
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": msg})
}

func (s *Service) handleLogging(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(strings.Join(s.logs.Snapshot(200), "\n")))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
