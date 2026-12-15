package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMovie/internal/dashboard"
	"github.com/yyhoworks/YoMovie/internal/store"
)

// Torrent represents a qBittorrent transfer entry exposed to /api/v1/download/.
type Torrent struct {
	Hash        string  `json:"hash"`
	Name        string  `json:"name"`
	State       string  `json:"state"`
	Progress    float64 `json:"progress"`
	Size        int64   `json:"size"`
	DlSpeed     int64   `json:"dlspeed"`
	UpSpeed     int64   `json:"upspeed"`
	Ratio       float64 `json:"ratio"`
	SeedingTime int64   `json:"seeding_time"`
	Tags        string  `json:"tags"`
	Category    string  `json:"category"`
	SavePath    string  `json:"save_path"`
	AddedOn     int64   `json:"added_on"`
	Tracker     string  `json:"tracker"`
}

// AutoCleanPolicy configures built-in QBAutoClean safety guards.
type AutoCleanPolicy struct {
	MPOnly           bool     `json:"mponly"`
	SkipPaused       bool     `json:"skip_paused"`
	ExcludeTags      []string `json:"exclude_tags"`
	MaxDeletePerRun  int      `json:"max_delete_per_run"`
	MinSeedingHours  int      `json:"min_seeding_hours"`
	MinRatio         float64  `json:"min_ratio"`
	DeleteFiles      bool     `json:"delete_files"`
	DryRun           bool     `json:"dry_run"`
}

// AutoCleanReport summarizes one QBAutoClean pass.
type AutoCleanReport struct {
	Scanned   int      `json:"scanned"`
	SkippedHR int      `json:"skipped_hr"`
	Candidates []string `json:"candidates"`
	Deleted   int      `json:"deleted"`
	DryRun    bool     `json:"dry_run"`
}

// Service talks directly to qBittorrent WebUI v2 and embeds DownloadSiteTag, QBAutoClean, and TrackerEditor.
type Service struct {
	store  *store.Store
	mu     sync.Mutex
	client *http.Client
	authed bool
}

func New(st *store.Store) *Service {
	jar, _ := cookiejar.New(nil)
	return &Service{
		store:  st,
		client: &http.Client{Timeout: 15 * time.Second, Jar: jar},
	}
}

func (s *Service) config(ctx context.Context) (host, user, pass string, err error) {
	h, ok, _ := s.store.GetSetting(ctx, "QB_HOST")
	if !ok || strings.TrimSpace(h) == "" {
		return "", "", "", errors.New("未配置 qBittorrent 地址 (QB_HOST)")
	}
	u, _, _ := s.store.GetSetting(ctx, "QB_USER")
	p, _, _ := s.store.GetSetting(ctx, "QB_PASSWORD")
	return strings.TrimRight(strings.TrimSpace(h), "/"), strings.TrimSpace(u), p, nil
}

func (s *Service) ensureAuth(ctx context.Context) (string, error) {
	host, user, pass, err := s.config(ctx)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.authed {
		return host, nil
	}
	form := url.Values{"username": {user}, "password": {pass}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, host+"/api/v2/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "Ok." {
		return "", fmt.Errorf("qBittorrent 登录失败: HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	s.authed = true
	return host, nil
}

func (s *Service) postForm(ctx context.Context, path string, form url.Values) ([]byte, error) {
	host, err := s.ensureAuth(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, host+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		s.mu.Lock()
		s.authed = false
		s.mu.Unlock()
		return nil, errors.New("qBittorrent 会话失效，请重试")
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

// ListTorrents returns all qBittorrent torrents.
func (s *Service) ListTorrents(ctx context.Context) ([]Torrent, error) {
	host, err := s.ensureAuth(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+"/api/v2/torrents/info", nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		s.mu.Lock()
		s.authed = false
		s.mu.Unlock()
		return nil, errors.New("qBittorrent 认证过期")
	}
	var out []Torrent
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// Stats returns live speeds for the dashboard Speed card.
func (s *Service) Stats(ctx context.Context) dashboard.DownloaderStats {
	host, err := s.ensureAuth(ctx)
	if err != nil {
		return dashboard.DownloaderStats{}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+"/api/v2/transfer/info", nil)
	if err != nil {
		return dashboard.DownloaderStats{}
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return dashboard.DownloaderStats{}
	}
	defer resp.Body.Close()
	var info struct {
		DlSpeed int64 `json:"dl_info_speed"`
		UpSpeed int64 `json:"up_info_speed"`
		DlData  int64 `json:"dl_info_data"`
		UpData  int64 `json:"up_info_data"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info)
	return dashboard.DownloaderStats{
		DownloadSpeed: info.DlSpeed,
		UploadSpeed:   info.UpSpeed,
		DownloadSize:  info.DlData,
		UploadSize:    info.UpData,
	}
}

// AddWithTags adds a torrent URL/magnet with built-in DownloadSiteTag (site + media tags + QB category).
func (s *Service) AddWithTags(ctx context.Context, torrentURL, savePath, category, siteTag, mediaTag string) error {
	tags := []string{"YoMovie"}
	if t := strings.TrimSpace(siteTag); t != "" {
		tags = append(tags, t)
	}
	if t := strings.TrimSpace(mediaTag); t != "" {
		tags = append(tags, t)
	}
	form := url.Values{
		"urls": {torrentURL},
		"tags": {strings.Join(tags, ",")},
	}
	if savePath != "" {
		form.Set("savepath", savePath)
	}
	if category != "" {
		form.Set("category", category)
	}
	_, err := s.postForm(ctx, "/api/v2/torrents/add", form)
	return err
}

// EvaluateAutoClean evaluates torrents against QBAutoClean safety guards (mponly, skip_paused, exclude_tags, HR lock, max_delete_per_run).
func EvaluateAutoClean(torrents []Torrent, hrHoursBySite map[string]int, pol AutoCleanPolicy) AutoCleanReport {
	rep := AutoCleanReport{DryRun: pol.DryRun}
	exclude := map[string]bool{}
	for _, t := range pol.ExcludeTags {
		if v := strings.ToLower(strings.TrimSpace(t)); v != "" {
			exclude[v] = true
		}
	}
	maxDel := pol.MaxDeletePerRun
	if maxDel <= 0 {
		maxDel = 10
	}
	for _, tr := range torrents {
		rep.Scanned++
		if tr.Progress < 0.999 {
			continue
		}
		if pol.SkipPaused && strings.Contains(strings.ToLower(tr.State), "paused") {
			continue
		}
		tagSet := map[string]bool{}
		for _, raw := range strings.Split(tr.Tags, ",") {
			if t := strings.ToLower(strings.TrimSpace(raw)); t != "" {
				tagSet[t] = true
			}
		}
		if pol.MPOnly && !tagSet["yomovie"] && !tagSet["moviepilot"] {
			continue
		}
		excluded := false
		for t := range tagSet {
			if exclude[t] {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}
		// HR safety lock: never clean before required site HR hours have elapsed.
		hrBlocked := false
		for siteName, hours := range hrHoursBySite {
			if hours <= 0 {
				continue
			}
			sn := strings.ToLower(siteName)
			if (tagSet[sn] || strings.Contains(strings.ToLower(tr.Tracker), sn)) && tr.SeedingTime < int64(hours*3600) {
				hrBlocked = true
				break
			}
		}
		if hrBlocked {
			rep.SkippedHR++
			continue
		}
		if pol.MinSeedingHours > 0 && tr.SeedingTime < int64(pol.MinSeedingHours*3600) {
			continue
		}
		if pol.MinRatio > 0 && tr.Ratio < pol.MinRatio {
			continue
		}
		rep.Candidates = append(rep.Candidates, tr.Hash)
		if len(rep.Candidates) >= maxDel {
			break
		}
	}
	return rep
}

// RunAutoClean runs QBAutoClean against live qBittorrent honoring all safety guards.
func (s *Service) RunAutoClean(ctx context.Context, pol AutoCleanPolicy) (AutoCleanReport, error) {
	torrents, err := s.ListTorrents(ctx)
	if err != nil {
		return AutoCleanReport{}, err
	}
	hrMap := map[string]int{}
	if rows, qerr := s.store.DB().QueryContext(ctx, `SELECT name, hr_hours FROM sites WHERE hr_hours > 0`); qerr == nil {
		defer rows.Close()
		for rows.Next() {
			var name string
			var hrs int
			if rows.Scan(&name, &hrs) == nil {
				hrMap[name] = hrs
			}
		}
	}
	rep := EvaluateAutoClean(torrents, hrMap, pol)
	if pol.DryRun || len(rep.Candidates) == 0 {
		return rep, nil
	}
	delFiles := "false"
	if pol.DeleteFiles {
		delFiles = "true"
	}
	_, err = s.postForm(ctx, "/api/v2/torrents/delete", url.Values{
		"hashes":      {strings.Join(rep.Candidates, "|")},
		"deleteFiles": {delFiles},
	})
	if err != nil {
		return rep, err
	}
	rep.Deleted = len(rep.Candidates)
	return rep, nil
}

// ReplaceTracker implements built-in TrackerEditor across all matching torrents.
func (s *Service) ReplaceTracker(ctx context.Context, origSubstring, newSubstring string) (int, error) {
	if origSubstring == "" || newSubstring == "" {
		return 0, errors.New("原 Tracker 与目标 Tracker 均不能为空")
	}
	torrents, err := s.ListTorrents(ctx)
	if err != nil {
		return 0, err
	}
	updated := 0
	for _, tr := range torrents {
		if !strings.Contains(tr.Tracker, origSubstring) {
			continue
		}
		next := strings.ReplaceAll(tr.Tracker, origSubstring, newSubstring)
		_, err := s.postForm(ctx, "/api/v2/torrents/editTracker", url.Values{
			"hash":    {tr.Hash},
			"origUrl": {tr.Tracker},
			"newUrl":  {next},
		})
		if err == nil {
			updated++
		}
	}
	return updated, nil
}

// RegisterRoutes mounts /api/v1/download/* endpoints.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/download/", s.handleList)
	mux.HandleFunc("POST /api/v1/download/", s.handleAdd)
	mux.HandleFunc("GET /api/v1/download/start/{hash}", s.handleStart)
	mux.HandleFunc("GET /api/v1/download/stop/{hash}", s.handleStop)
	mux.HandleFunc("DELETE /api/v1/download/{hash}", s.handleDelete)
	mux.HandleFunc("POST /api/v1/download/tracker-replace", s.handleTrackerReplace)
	mux.HandleFunc("POST /api/v1/download/clean-seeding", s.handleCleanSeeding)
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) {
	list, err := s.ListTorrents(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, []Torrent{})
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Service) handleAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL      string `json:"enclosure"`
		SavePath string `json:"save_path"`
		Category string `json:"category"`
		SiteTag  string `json:"site_name"`
		MediaTag string `json:"media_type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.URL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "缺少种子链接"})
		return
	}
	if err := s.AddWithTags(r.Context(), body.URL, body.SavePath, body.Category, body.SiteTag, body.MediaTag); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Service) handleStart(w http.ResponseWriter, r *http.Request) {
	_, err := s.postForm(r.Context(), "/api/v2/torrents/resume", url.Values{"hashes": {r.PathValue("hash")}})
	writeJSON(w, http.StatusOK, map[string]any{"success": err == nil})
}

func (s *Service) handleStop(w http.ResponseWriter, r *http.Request) {
	_, err := s.postForm(r.Context(), "/api/v2/torrents/pause", url.Values{"hashes": {r.PathValue("hash")}})
	writeJSON(w, http.StatusOK, map[string]any{"success": err == nil})
}

func (s *Service) handleDelete(w http.ResponseWriter, r *http.Request) {
	_, err := s.postForm(r.Context(), "/api/v2/torrents/delete", url.Values{"hashes": {r.PathValue("hash")}, "deleteFiles": {"true"}})
	writeJSON(w, http.StatusOK, map[string]any{"success": err == nil})
}

func (s *Service) handleTrackerReplace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Orig string `json:"orig_url"`
		New  string `json:"new_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "无效请求"})
		return
	}
	n, err := s.ReplaceTracker(r.Context(), body.Orig, body.New)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "updated": n})
}

func (s *Service) handleCleanSeeding(w http.ResponseWriter, r *http.Request) {
	var pol AutoCleanPolicy
	_ = json.NewDecoder(r.Body).Decode(&pol)
	rep, err := s.RunAutoClean(r.Context(), pol)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": rep})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
