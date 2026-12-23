package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// TrackerDetail captures full tracker status & error messages from qBittorrent /api/v2/torrents/trackers.
type TrackerDetail struct {
	URL    string `json:"url"`
	Status int    `json:"status"`
	Msg    string `json:"msg"`
}

// TorrentAddedEvent carries sanitized push details for asynchronous event hooks (e.g. JS script tools).
type TorrentAddedEvent struct {
	Title    string   `json:"title"`
	Site     string   `json:"site"`
	Category string   `json:"category"`
	Tags     []string `json:"tags"`
	IsHR     bool     `json:"is_hr"`
	SavePath string   `json:"save_path"`
}

// SetOnTorrentAdded registers an optional callback invoked after a torrent is successfully added to qBittorrent.
func (s *Service) SetOnTorrentAdded(fn func(ctx context.Context, ev TorrentAddedEvent)) {
	s.mu.Lock()
	s.onAdded = fn
	s.mu.Unlock()
}

// ListTorrentTrackerDetails queries /api/v2/torrents/trackers including status and response messages.
func (s *Service) ListTorrentTrackerDetails(ctx context.Context, hash string) ([]TrackerDetail, error) {
	h := strings.TrimSpace(hash)
	if h == "" {
		return nil, errors.New("种子哈希不能为空")
	}
	host, err := s.ensureAuth(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+"/api/v2/torrents/trackers?hash="+url.QueryEscape(h), nil)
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
		return nil, fmt.Errorf("qBittorrent trackers HTTP %d", resp.StatusCode)
	}
	var items []TrackerDetail
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&items); err != nil {
		return nil, err
	}
	out := make([]TrackerDetail, 0, len(items))
	for _, it := range items {
		u := strings.TrimSpace(it.URL)
		if u == "" || strings.HasPrefix(u, "**") {
			continue
		}
		it.URL = u
		it.Msg = strings.TrimSpace(it.Msg)
		out = append(out, it)
	}
	return out, nil
}

// DeleteTorrents removes one or more torrents from qBittorrent (native Go engine only, never exposed to JS).
func (s *Service) DeleteTorrents(ctx context.Context, hashes []string, deleteFiles bool) error {
	clean := normalizeHashes(hashes)
	if len(clean) == 0 {
		return nil
	}
	df := "false"
	if deleteFiles {
		df = "true"
	}
	_, _, err := s.postForm(ctx, "/api/v2/torrents/delete", url.Values{
		"hashes":      {strings.Join(clean, "|")},
		"deleteFiles": {df},
	})
	return err
}

// SetTorrentCategory updates the qBittorrent category on one or more torrents,
// automatically creating the category if qBittorrent responds with 409 Conflict.
func (s *Service) SetTorrentCategory(ctx context.Context, hashes []string, category string) error {
	clean := normalizeHashes(hashes)
	if len(clean) == 0 {
		return nil
	}
	cat := strings.TrimSpace(category)
	form := url.Values{
		"hashes":   {strings.Join(clean, "|")},
		"category": {cat},
	}
	_, code, err := s.postForm(ctx, "/api/v2/torrents/setCategory", form)
	if err != nil && code == http.StatusConflict && cat != "" {
		_, _, _ = s.postForm(ctx, "/api/v2/torrents/createCategory", url.Values{
			"category": {cat},
			"savePath": {""},
		})
		_, _, err = s.postForm(ctx, "/api/v2/torrents/setCategory", form)
	}
	return err
}

// RemoveTorrentTags detaches one or more tags from matching torrents.
func (s *Service) RemoveTorrentTags(ctx context.Context, hashes, tags []string) error {
	cleanHashes := normalizeHashes(hashes)
	cleanTags := dedupStringsCI(tags)
	if len(cleanHashes) == 0 || len(cleanTags) == 0 {
		return nil
	}
	s.tagOpsMu.Lock()
	defer s.tagOpsMu.Unlock()
	_, _, err := s.postForm(ctx, "/api/v2/torrents/removeTags", url.Values{
		"hashes": {strings.Join(cleanHashes, "|")},
		"tags":   {strings.Join(cleanTags, ",")},
	})
	return err
}

// PauseTorrents stops/pauses matching torrents (supports qB v5 /stop with v4 /pause fallback).
func (s *Service) PauseTorrents(ctx context.Context, hashes []string) error {
	clean := normalizeHashes(hashes)
	if len(clean) == 0 {
		return nil
	}
	form := url.Values{"hashes": {strings.Join(clean, "|")}}
	_, code, err := s.postForm(ctx, "/api/v2/torrents/stop", form)
	if err != nil && code == http.StatusNotFound {
		_, _, err = s.postForm(ctx, "/api/v2/torrents/pause", form)
	}
	return err
}

// ResumeTorrents starts/resumes matching torrents (supports qB v5 /start with v4 /resume fallback).
func (s *Service) ResumeTorrents(ctx context.Context, hashes []string) error {
	clean := normalizeHashes(hashes)
	if len(clean) == 0 {
		return nil
	}
	form := url.Values{"hashes": {strings.Join(clean, "|")}}
	_, code, err := s.postForm(ctx, "/api/v2/torrents/start", form)
	if err != nil && code == http.StatusNotFound {
		_, _, err = s.postForm(ctx, "/api/v2/torrents/resume", form)
	}
	return err
}

// SetTorrentLimits sets download and/or upload speed limits (bytes/sec; negative means leave unchanged, 0 means unlimited).
func (s *Service) SetTorrentLimits(ctx context.Context, hashes []string, dlLimit, upLimit int64) error {
	clean := normalizeHashes(hashes)
	if len(clean) == 0 {
		return nil
	}
	joined := strings.Join(clean, "|")
	if dlLimit >= 0 {
		if _, _, err := s.postForm(ctx, "/api/v2/torrents/setDownloadLimit", url.Values{
			"hashes": {joined},
			"limit":  {strconv.FormatInt(dlLimit, 10)},
		}); err != nil {
			return err
		}
	}
	if upLimit >= 0 {
		if _, _, err := s.postForm(ctx, "/api/v2/torrents/setUploadLimit", url.Values{
			"hashes": {joined},
			"limit":  {strconv.FormatInt(upLimit, 10)},
		}); err != nil {
			return err
		}
	}
	return nil
}

func normalizeHashes(hashes []string) []string {
	out := make([]string, 0, len(hashes))
	seen := map[string]bool{}
	for _, h := range hashes {
		t := strings.TrimSpace(h)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

// IsTorrentHRProtected checks persisted H&R records, site H&R rules, exclude tags, and exclude domains
// so native engines (like Subscribe Guard v2) never delete H&R torrents even if auto-tagging is disabled.
func (s *Service) IsTorrentHRProtected(ctx context.Context, tr Torrent) (string, bool) {
	pol := s.LoadAutoCleanPolicy(ctx)
	dbSiteRules := s.loadSiteTableHRRules(ctx)
	hrCfg, _ := s.compileHRConfig(pol, dbSiteRules)

	// 1. Check explicit H&R / exclude tags on torrent.
	if tag := matchAnyTagCI(tr.Tags, append(append([]string(nil), hrCfg.Tags...), pol.ExcludeTags...)); tag != "" {
		return "保护标签 " + tag, true
	}

	// 2. Check persisted H&R records by hash or title.
	s.recordsMu.Lock()
	records := s.loadHRRecordsUnlocked(ctx)
	s.recordsMu.Unlock()
	trHash := strings.ToLower(strings.TrimSpace(tr.Hash))
	trName := strings.ToLower(strings.TrimSpace(tr.Name))
	for _, rec := range records {
		if !rec.ExplicitHR && rec.DetailStatus != "hr" && rec.DetailStatus != "error" && !rec.DetailVerifying {
			continue
		}
		if trHash != "" && strings.EqualFold(strings.TrimSpace(rec.Hash), trHash) {
			return "持久化 H&R 记录", true
		}
		if trName != "" && strings.TrimSpace(rec.Title) != "" && strings.EqualFold(strings.TrimSpace(rec.Title), trName) {
			return "持久化 H&R 记录", true
		}
	}

	// 3. Check tracker domains against exclude_domains and site H&R rules (fail-closed if tracker lookup fails).
	_, hosts, _, rpcFailed := s.extractTorrentTrackers(ctx, tr, true)
	if rpcFailed && len(hosts) == 0 {
		return "Tracker 查询失败（保守跳过）", true
	}
	for _, host := range hosts {
		lo := strings.ToLower(strings.TrimSpace(host))
		for _, dom := range pol.ExcludeDomains {
			d := strings.ToLower(strings.TrimSpace(dom))
			if d != "" && (lo == d || strings.HasSuffix(lo, "."+d)) {
				return "排除域名 " + dom, true
			}
		}
		for _, rule := range hrCfg.SiteRules {
			if rule.Pattern != "" && (lo == rule.Pattern || strings.HasSuffix(lo, "."+rule.Pattern)) {
				return "站方 H&R 规则 " + rule.Pattern, true
			}
		}
	}
	return "", false
}

func matchAnyTagCI(rawTags string, targets []string) string {
	if strings.TrimSpace(rawTags) == "" || len(targets) == 0 {
		return ""
	}
	set := make(map[string]string, len(targets))
	for _, t := range targets {
		lo := strings.ToLower(strings.TrimSpace(t))
		if lo != "" {
			set[lo] = strings.TrimSpace(t)
		}
	}
	for _, part := range strings.Split(rawTags, ",") {
		lo := strings.ToLower(strings.TrimSpace(part))
		if orig, ok := set[lo]; ok {
			return orig
		}
	}
	return ""
}
