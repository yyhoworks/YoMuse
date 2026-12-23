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
	Hash               string        `json:"hash"`
	Name               string        `json:"name"`
	State              string        `json:"state"`
	Progress           float64       `json:"progress"`
	Size               int64         `json:"size"`
	DlSpeed            int64         `json:"dlspeed"`
	UpSpeed            int64         `json:"upspeed"`
	Ratio              float64       `json:"ratio"`
	SeedingTime        int64         `json:"seeding_time"`
	CompletionOn       int64         `json:"completion_on"`
	Tags               string        `json:"tags"`
	Category           string        `json:"category"`
	SavePath           string        `json:"save_path"`
	ContentPath        string        `json:"content_path"`
	AddedOn            int64         `json:"added_on"`
	Tracker            string        `json:"tracker"`
	Downloader         string        `json:"downloader,omitempty"`
	MagnetURI          string        `json:"magnet_uri,omitempty"`
	Files              []TorrentFile `json:"files,omitempty"`
	TagsMissing        bool          `json:"-"`
	SeedingTimeMissing bool          `json:"-"`
	RatioMissing       bool          `json:"-"`
}

func (t *Torrent) UnmarshalJSON(data []byte) error {
	type torrentAlias Torrent
	var alias torrentAlias
	if err := json.Unmarshal(data, &alias); err != nil {
		return err
	}
	*t = Torrent(alias)
	var raw map[string]json.RawMessage
	if json.Unmarshal(data, &raw) == nil {
		if v, ok := raw["tags"]; !ok || strings.TrimSpace(string(v)) == "null" {
			t.TagsMissing = true
		}
		if v, ok := raw["seeding_time"]; !ok || strings.TrimSpace(string(v)) == "null" {
			t.SeedingTimeMissing = true
		}
		if v, ok := raw["ratio"]; !ok || strings.TrimSpace(string(v)) == "null" {
			t.RatioMissing = true
		}
	}
	return nil
}

// Service talks directly to qBittorrent WebUI v2 and embeds QB 任务管家 (QBAutoClean + tagging) and TrackerEditor.
type Service struct {
	store        *store.Store
	siteProvider SiteProvider
	mu           sync.Mutex
	client       *http.Client
	authed       bool

	runMu      sync.Mutex
	recordsMu  sync.Mutex
	tagOpsMu   sync.Mutex
	recentTags map[string]time.Time

	verifierMu sync.Mutex
	verifier   *SiteHRVerifier

	baseCtx context.Context
	bgWG    sync.WaitGroup
	onAdded func(ctx context.Context, ev TorrentAddedEvent)
}

func New(st *store.Store) *Service {
	jar, _ := cookiejar.New(nil)
	return &Service{
		store:      st,
		client:     &http.Client{Timeout: 15 * time.Second, Jar: jar},
		recentTags: map[string]time.Time{},
		baseCtx:    context.Background(),
	}
}

// SetBaseContext binds background async verification tasks to the process lifecycle context.
func (s *Service) SetBaseContext(ctx context.Context) {
	if ctx != nil {
		s.baseCtx = ctx
	}
}

// Wait blocks until all bounded background detail-verification tasks exit.
func (s *Service) Wait() {
	s.bgWG.Wait()
}

// SetSiteProvider wires sanitized PT site directory and credential lookups from internal/site.
func (s *Service) SetSiteProvider(p SiteProvider) {
	s.siteProvider = p
	s.ClearSiteVerifyCache()
}

// ClearSiteVerifyCache drops cached site myhr.php/hnr.php snapshots (e.g., on config reload).
func (s *Service) ClearSiteVerifyCache() {
	s.verifierMu.Lock()
	defer s.verifierMu.Unlock()
	if s.verifier != nil {
		s.verifier.ClearCache()
	}
}

func (s *Service) siteVerifier() *SiteHRVerifier {
	s.verifierMu.Lock()
	defer s.verifierMu.Unlock()
	if s.verifier == nil {
		loader := func(ctx context.Context, domain, name string) (*SiteCreds, bool) {
			if s.siteProvider == nil {
				return nil, false
			}
			return s.siteProvider.ResolveSiteCreds(ctx, domain, name)
		}
		proxyFn := func(ctx context.Context) string {
			if s.store == nil {
				return ""
			}
			v, _, _ := s.store.GetSetting(ctx, "PROXY_HOST")
			return v
		}
		s.verifier = NewSiteHRVerifier(loader, proxyFn)
	}
	return s.verifier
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

// TorrentAddInput carries torrent URL plus optional detail-page metadata for H&R tracking.
type TorrentAddInput struct {
	TorrentURL string
	PageURL    string
	Title      string
	SavePath   string
	Category   string
	Downloader string
	SiteTag    string
	SiteDomain string
	MediaTag   string
	IsHR       bool
}

// AddWithTags adds a torrent URL/magnet using the unified QB 任务管家 tagging policy.
func (s *Service) AddWithTags(ctx context.Context, torrentURL, savePath, category, siteTag, mediaTag string, isHR ...bool) error {
	hr := len(isHR) > 0 && isHR[0]
	return s.AddTorrentWithMeta(ctx, TorrentAddInput{
		TorrentURL: torrentURL,
		SavePath:   savePath,
		Category:   category,
		SiteTag:    siteTag,
		MediaTag:   mediaTag,
		IsHR:       hr,
	})
}

// AddTorrentWithMeta pushes a torrent to the default downloader (qBittorrent or Transmission)
// and hooks H&R record + optional detail-page verification.
func (s *Service) AddTorrentWithMeta(ctx context.Context, in TorrentAddInput) error {
	hr := in.IsHR
	if !hr && s.siteHasGlobalHR(ctx, in.SiteTag) {
		hr = true
	}
	pol := s.LoadAutoCleanPolicy(ctx)
	tags, resolvedCategory := buildPushTorrentTags(pol, in.Category, in.SiteTag, in.MediaTag, hr)
	var targetEP DownloaderEndpoint
	var hasTarget bool
	if reqDL := strings.TrimSpace(in.Downloader); reqDL != "" {
		for _, ep := range s.ListConfiguredDownloaders(ctx) {
			if strings.EqualFold(ep.Name, reqDL) || strings.EqualFold(ep.Type, reqDL) {
				targetEP = ep
				hasTarget = true
				break
			}
		}
	}
	if !hasTarget {
		targetEP, hasTarget = s.DefaultDownloaderEndpoint(ctx)
	}
	if hasTarget && targetEP.Type == "transmission" {
		in.Category = resolvedCategory
		return s.addTorrentToTransmission(ctx, targetEP, in, tags, hr)
	}
	form := url.Values{
		"urls": {in.TorrentURL},
	}
	if len(tags) > 0 {
		form.Set("tags", strings.Join(tags, ","))
	}
	if in.SavePath != "" {
		form.Set("savepath", in.SavePath)
	}
	if resolvedCategory != "" {
		form.Set("category", resolvedCategory)
	}
	var err error
	if hasTarget && strings.TrimSpace(in.Downloader) != "" && targetEP.Host != "" {
		_, err = s.postQBEndpointForm(ctx, targetEP, "/api/v2/torrents/add", form)
	} else {
		_, _, err = s.postForm(ctx, "/api/v2/torrents/add", form)
	}
	if err == nil {
		if len(tags) > 0 {
			s.tagOpsMu.Lock()
			s.markRecentTagsUnlocked(tags, time.Now())
			s.tagOpsMu.Unlock()
		}
		log.Printf("qb push torrent: site=%s hr=%v tags=%s category=%s", strings.TrimSpace(in.SiteTag), hr, strings.Join(tags, ","), resolvedCategory)
		in.IsHR = hr
		s.onTorrentAdded(ctx, in)
		s.mu.Lock()
		cb := s.onAdded
		s.mu.Unlock()
		if cb != nil {
			cb(ctx, TorrentAddedEvent{
				Title:    strings.TrimSpace(in.Title),
				Site:     strings.TrimSpace(in.SiteTag),
				Category: resolvedCategory,
				Tags:     append([]string(nil), tags...),
				IsHR:     hr,
				SavePath: in.SavePath,
			})
		}
	}
	return err
}

// ReplaceTracker implements built-in TrackerEditor across all matching torrents.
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
