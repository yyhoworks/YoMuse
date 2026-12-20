package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/internal/dashboard"
	"github.com/yyhoworks/YoMuse/internal/store"
)

// TorrentFile describes one file inside a qBittorrent torrent.
type TorrentFile struct {
	Name     string  `json:"name"`
	Size     int64   `json:"size"`
	Progress float64 `json:"progress"`
	Priority int     `json:"priority"`
}

// Torrent represents a raw qBittorrent WebUI v2 transfer entry.
type Torrent struct {
	Hash         string        `json:"hash"`
	Name         string        `json:"name"`
	State        string        `json:"state"`
	Progress     float64       `json:"progress"`
	Size         int64         `json:"size"`
	DlSpeed      int64         `json:"dlspeed"`
	UpSpeed      int64         `json:"upspeed"`
	Ratio        float64       `json:"ratio"`
	SeedingTime  int64         `json:"seeding_time"`
	CompletionOn int64         `json:"completion_on"`
	Tags         string        `json:"tags"`
	Category     string        `json:"category"`
	SavePath     string        `json:"save_path"`
	ContentPath  string        `json:"content_path"`
	AddedOn      int64         `json:"added_on"`
	Tracker      string        `json:"tracker"`
	Files        []TorrentFile `json:"files,omitempty"`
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
	if h, ok, _ := s.store.GetSetting(ctx, "QB_HOST"); ok && strings.TrimSpace(h) != "" {
		u, _, _ := s.store.GetSetting(ctx, "QB_USER")
		p, _, _ := s.store.GetSetting(ctx, "QB_PASSWORD")
		return strings.TrimRight(strings.TrimSpace(h), "/"), strings.TrimSpace(u), p, nil
	}
	// Compatibility fallback: read MP3 frontend Downloaders JSON array.
	if raw, ok, _ := s.store.GetSetting(ctx, "Downloaders"); ok && raw != "" {
		var dls []struct {
			Type    string         `json:"type"`
			Enabled bool           `json:"enabled"`
			Config  map[string]any `json:"config"`
		}
		if json.Unmarshal([]byte(raw), &dls) == nil {
			for _, d := range dls {
				if d.Enabled && strings.EqualFold(d.Type, "qbittorrent") {
					h, _ := d.Config["host"].(string)
					u, _ := d.Config["username"].(string)
					p, _ := d.Config["password"].(string)
					if strings.TrimSpace(h) != "" {
						return strings.TrimRight(strings.TrimSpace(h), "/"), strings.TrimSpace(u), p, nil
					}
				}
			}
		}
	}
	return "", "", "", errors.New("未配置 qBittorrent 地址 (QB_HOST / Downloaders)")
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

func (s *Service) postForm(ctx context.Context, path string, form url.Values) ([]byte, int, error) {
	host, err := s.ensureAuth(ctx)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, host+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode == http.StatusForbidden {
		s.mu.Lock()
		s.authed = false
		s.mu.Unlock()
		return body, resp.StatusCode, errors.New("qBittorrent 会话失效，请重试")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return body, resp.StatusCode, fmt.Errorf("qBittorrent %s 返回 HTTP %d", path, resp.StatusCode)
	}
	return body, resp.StatusCode, nil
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
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qBittorrent list HTTP %d", resp.StatusCode)
	}
	var out []Torrent
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListTorrentFiles returns the file manifest for one qBittorrent torrent hash.
func (s *Service) ListTorrentFiles(ctx context.Context, hash string) ([]TorrentFile, error) {
	host, err := s.ensureAuth(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+"/api/v2/torrents/files?hash="+url.QueryEscape(strings.TrimSpace(hash)), nil)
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
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qBittorrent files HTTP %d", resp.StatusCode)
	}
	var out []TorrentFile
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// Stats returns live speeds and free disk space for the dashboard Speed card.
func (s *Service) Stats(ctx context.Context) dashboard.DownloaderStats {
	host, err := s.ensureAuth(ctx)
	if err != nil {
		return dashboard.DownloaderStats{}
	}
	// Stream-scan /api/v2/sync/maindata?rid=0 to decode only server_state without buffering huge torrent lists.
	if req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, host+"/api/v2/sync/maindata?rid=0", nil); rerr == nil {
		if resp, derr := s.client.Do(req); derr == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				if stats, ok := decodeQBMaindataServerState(io.LimitReader(resp.Body, 64<<20)); ok {
					return stats
				}
			}
		}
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

func decodeQBMaindataServerState(r io.Reader) (dashboard.DownloaderStats, bool) {
	dec := json.NewDecoder(r)
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return dashboard.DownloaderStats{}, false
	}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return dashboard.DownloaderStats{}, false
		}
		key, _ := keyTok.(string)
		if key == "server_state" {
			var ss struct {
				DlSpeed   int64 `json:"dl_info_speed"`
				UpSpeed   int64 `json:"up_info_speed"`
				DlData    int64 `json:"dl_info_data"`
				UpData    int64 `json:"up_info_data"`
				AlltimeDl int64 `json:"alltime_dl"`
				AlltimeUl int64 `json:"alltime_ul"`
				FreeSpace int64 `json:"free_space_on_disk"`
			}
			if err := dec.Decode(&ss); err != nil {
				return dashboard.DownloaderStats{}, false
			}
			dlTotal := ss.AlltimeDl
			if dlTotal <= 0 {
				dlTotal = ss.DlData
			}
			ulTotal := ss.AlltimeUl
			if ulTotal <= 0 {
				ulTotal = ss.UpData
			}
			return dashboard.DownloaderStats{
				DownloadSpeed: ss.DlSpeed,
				UploadSpeed:   ss.UpSpeed,
				DownloadSize:  dlTotal,
				UploadSize:    ulTotal,
				FreeSpace:     ss.FreeSpace,
			}, true
		}
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return dashboard.DownloaderStats{}, false
		}
	}
	return dashboard.DownloaderStats{}, false
}

// DownloadSiteTagConfig configures built-in DownloadSiteTag behavior.
type DownloadSiteTagConfig struct {
	Enabled     bool   `json:"enabled"`
	BaseTag     string `json:"base_tag"`
	AddSiteTag  bool   `json:"add_site_tag"`
	AddMediaTag bool   `json:"add_media_tag"`
	AddHRTag    bool   `json:"add_hr_tag"`
	HRTag       string `json:"hr_tag"`
	SetCategory bool   `json:"set_category"`
}

func (s *Service) loadDownloadSiteTagConfig(ctx context.Context) DownloadSiteTagConfig {
	cfg := DownloadSiteTagConfig{
		Enabled:     true,
		BaseTag:     "YoMuse",
		AddSiteTag:  true,
		AddMediaTag: true,
		AddHRTag:    true,
		HRTag:       "HR",
		SetCategory: true,
	}
	if s.store == nil {
		return cfg
	}
	if raw, ok, err := s.store.GetSetting(ctx, "TORRENT_TAG"); err == nil && ok {
		if trimmed := strings.TrimSpace(strings.Trim(raw, `"`)); trimmed != "" {
			cfg.BaseTag = trimmed
		}
	}
	if raw, ok, err := s.store.GetSetting(ctx, "ToolDownloadSiteTag"); err == nil && ok && strings.TrimSpace(raw) != "" {
		// Unmarshal over defaults so legacy saved JSON without add_hr_tag/hr_tag retains HR tagging defaults.
		saved := cfg
		if json.Unmarshal([]byte(raw), &saved) == nil {
			cfg = saved
			if strings.TrimSpace(cfg.BaseTag) == "" {
				cfg.BaseTag = "YoMuse"
			}
			if strings.TrimSpace(cfg.HRTag) == "" {
				cfg.HRTag = "HR"
			}
		}
	}
	return cfg
}

// buildTorrentTags resolves final qBittorrent tags and category honoring DownloadSiteTagConfig.
func buildTorrentTags(cfg DownloadSiteTagConfig, category, siteTag, mediaTag string, isHR bool) ([]string, string) {
	if !cfg.Enabled {
		return nil, ""
	}
	var tags []string
	seen := map[string]bool{}
	addTag := func(raw string) {
		for _, part := range strings.Split(raw, ",") {
			t := strings.TrimSpace(part)
			if t == "" {
				continue
			}
			key := strings.ToLower(t)
			if !seen[key] {
				seen[key] = true
				tags = append(tags, t)
			}
		}
	}
	addTag(cfg.BaseTag)
	if cfg.AddSiteTag {
		addTag(siteTag)
	}
	if cfg.AddMediaTag {
		addTag(mediaTag)
	}
	if isHR && cfg.AddHRTag {
		hrTag := strings.TrimSpace(cfg.HRTag)
		if hrTag == "" {
			hrTag = "HR"
		}
		addTag(hrTag)
	}
	outCategory := ""
	if cfg.SetCategory {
		outCategory = strings.TrimSpace(category)
	}
	return tags, outCategory
}

func (s *Service) siteHasGlobalHR(ctx context.Context, siteName string) bool {
	if s.store == nil || strings.TrimSpace(siteName) == "" {
		return false
	}
	var hrHours int
	var minRatio float64
	err := s.store.DB().QueryRowContext(
		ctx,
		`SELECT hr_hours, min_ratio FROM sites WHERE LOWER(name) = LOWER(?) LIMIT 1`,
		strings.TrimSpace(siteName),
	).Scan(&hrHours, &minRatio)
	return err == nil && (hrHours > 0 || minRatio > 0)
}

// AddWithTags adds a torrent URL/magnet with built-in DownloadSiteTag (site + media + HR tags + QB category).
func (s *Service) AddWithTags(ctx context.Context, torrentURL, savePath, category, siteTag, mediaTag string, isHR ...bool) error {
	hr := len(isHR) > 0 && isHR[0]
	if !hr && s.siteHasGlobalHR(ctx, siteTag) {
		hr = true
	}
	cfg := s.loadDownloadSiteTagConfig(ctx)
	tags, resolvedCategory := buildTorrentTags(cfg, category, siteTag, mediaTag, hr)
	form := url.Values{
		"urls": {torrentURL},
	}
	if len(tags) > 0 {
		form.Set("tags", strings.Join(tags, ","))
	}
	if savePath != "" {
		form.Set("savepath", savePath)
	}
	if resolvedCategory != "" {
		form.Set("category", resolvedCategory)
	}
	_, _, err := s.postForm(ctx, "/api/v2/torrents/add", form)
	if err == nil {
		log.Printf("qb push torrent: site=%s hr=%v tags=%s category=%s", strings.TrimSpace(siteTag), hr, strings.Join(tags, ","), resolvedCategory)
	}
	return err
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
		if _, _, err := s.postForm(ctx, "/api/v2/torrents/editTracker", url.Values{
			"hash":    {tr.Hash},
			"origUrl": {tr.Tracker},
			"newUrl":  {next},
		}); err == nil {
			updated++
		}
	}
	return updated, nil
}

func formatSpeed(bps int64) string {
	switch {
	case bps >= 1<<20:
		return fmt.Sprintf("%.2f MB/s", float64(bps)/(1<<20))
	case bps >= 1<<10:
		return fmt.Sprintf("%.1f KB/s", float64(bps)/(1<<10))
	default:
		return fmt.Sprintf("%d B/s", bps)
	}
}
