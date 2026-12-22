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
	"path/filepath"
	"strings"
	"time"
)

// DefaultDownloaderEndpoint returns the default enabled downloader (marked default=true, else first enabled).
func (s *Service) DefaultDownloaderEndpoint(ctx context.Context) (DownloaderEndpoint, bool) {
	eps := s.ListConfiguredDownloaders(ctx)
	if len(eps) == 0 {
		return DownloaderEndpoint{}, false
	}
	for _, ep := range eps {
		if ep.Default {
			return ep, true
		}
	}
	return eps[0], true
}

func (s *Service) addTorrentToTransmission(ctx context.Context, ep DownloaderEndpoint, in TorrentAddInput, tags []string, hr bool) error {
	tc := newTRClient(ep, s.client.Transport)
	args := map[string]any{
		"filename": in.TorrentURL,
	}
	if strings.TrimSpace(in.SavePath) != "" {
		args["download-dir"] = strings.TrimSpace(in.SavePath)
	}
	labels := dedupStringsCI(append(append([]string(nil), tags...), strings.TrimSpace(in.Category)))
	if len(labels) > 0 {
		args["labels"] = labels
	}
	var addResp struct {
		TorrentAdded     *struct{ HashString string `json:"hashString"` } `json:"torrent-added"`
		TorrentDuplicate *struct{ HashString string `json:"hashString"` } `json:"torrent-duplicate"`
	}
	if err := tc.call(ctx, "torrent-add", args, &addResp); err != nil {
		return err
	}
	// Transmission versions < 4.0 ignore labels in torrent-add; apply explicitly via torrent-set when hash is returned.
	if len(labels) > 0 {
		var h string
		if addResp.TorrentAdded != nil && addResp.TorrentAdded.HashString != "" {
			h = addResp.TorrentAdded.HashString
		} else if addResp.TorrentDuplicate != nil && addResp.TorrentDuplicate.HashString != "" {
			h = addResp.TorrentDuplicate.HashString
		}
		if h != "" {
			_ = tc.call(ctx, "torrent-set", map[string]any{
				"ids":    []string{h},
				"labels": labels,
			}, nil)
		}
	}
	log.Printf("tr push torrent: site=%s hr=%v labels=%s", strings.TrimSpace(in.SiteTag), hr, strings.Join(labels, ","))
	s.mu.Lock()
	cb := s.onAdded
	s.mu.Unlock()
	if cb != nil {
		cb(ctx, TorrentAddedEvent{
			Title:    strings.TrimSpace(in.Title),
			Site:     strings.TrimSpace(in.SiteTag),
			Category: strings.TrimSpace(in.Category),
			Tags:     labels,
			IsHR:     hr,
			SavePath: in.SavePath,
		})
	}
	return nil
}

// trStatusToState maps Transmission RPC numeric status codes to unified qB-compatible state strings
// so auto-transfer, download list UI, and Subscribe Guard v2 handle Transmission seamlessly.
// Transmission status: 0=stopped, 1=check-wait, 2=checking, 3=dl-wait, 4=downloading, 5=seed-wait, 6=seeding.
func trStatusToState(status int, progress float64) string {
	switch status {
	case 0:
		if progress >= 1.0 {
			return "pausedUP"
		}
		return "pausedDL"
	case 1, 2:
		return "checkingDL"
	case 3:
		return "queuedDL"
	case 4:
		return "downloading"
	case 5:
		return "queuedUP"
	case 6:
		return "uploading"
	default:
		if progress >= 1.0 {
			return "stalledUP"
		}
		return "downloading"
	}
}

func (s *Service) listTRAsTorrents(ctx context.Context, ep DownloaderEndpoint) ([]Torrent, error) {
	tc := newTRClient(ep, s.client.Transport)
	var resp struct {
		Torrents []struct {
			HashString   string      `json:"hashString"`
			Name         string      `json:"name"`
			Status       int         `json:"status"`
			Labels       []string    `json:"labels"`
			DownloadDir  string      `json:"downloadDir"`
			UploadRatio  float64     `json:"uploadRatio"`
			TotalSize    int64       `json:"totalSize"`
			PercentDone  float64     `json:"percentDone"`
			RateDownload int64       `json:"rateDownload"`
			RateUpload   int64       `json:"rateUpload"`
			AddedDate    int64       `json:"addedDate"`
			DoneDate     int64       `json:"doneDate"`
			Trackers     []trTracker `json:"trackers"`
		} `json:"torrents"`
	}
	fields := []string{
		"hashString", "name", "status", "labels", "downloadDir",
		"uploadRatio", "totalSize", "percentDone", "rateDownload",
		"rateUpload", "addedDate", "doneDate", "trackers",
	}
	if err := tc.call(ctx, "torrent-get", map[string]any{"fields": fields}, &resp); err != nil {
		return nil, err
	}
	nowUnix := time.Now().Unix()
	out := make([]Torrent, 0, len(resp.Torrents))
	for _, t := range resp.Torrents {
		tk := ""
		if len(t.Trackers) > 0 {
			tk = t.Trackers[0].Announce
		}
		var seedTime int64
		if t.DoneDate > 0 && nowUnix > t.DoneDate {
			seedTime = nowUnix - t.DoneDate
		}
		cat := ""
		if len(t.Labels) > 0 {
			cat = t.Labels[0]
		}
		contentPath := ""
		if strings.TrimSpace(t.DownloadDir) != "" && strings.TrimSpace(t.Name) != "" {
			contentPath = filepath.Join(t.DownloadDir, t.Name)
		}
		out = append(out, Torrent{
			Hash:         t.HashString,
			Name:         t.Name,
			State:        trStatusToState(t.Status, t.PercentDone),
			Progress:     t.PercentDone,
			Size:         t.TotalSize,
			DlSpeed:      t.RateDownload,
			UpSpeed:      t.RateUpload,
			SavePath:     t.DownloadDir,
			ContentPath:  contentPath,
			Tags:         strings.Join(t.Labels, ", "),
			Category:     cat,
			Tracker:      tk,
			Ratio:        t.UploadRatio,
			SeedingTime:  seedTime,
			AddedOn:      t.AddedDate,
			CompletionOn: t.DoneDate,
		})
	}
	return out, nil
}

func (s *Service) newQBEndpointClient(ctx context.Context, ep DownloaderEndpoint) (*http.Client, error) {
	jar, _ := cookiejar.New(nil)
	cli := &http.Client{Timeout: 20 * time.Second, Transport: s.client.Transport, Jar: jar}
	if strings.TrimSpace(ep.User) != "" || ep.Pass != "" {
		form := url.Values{"username": {ep.User}, "password": {ep.Pass}}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.Host+"/api/v2/auth/login", strings.NewReader(form.Encode()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := cli.Do(req)
		if err != nil {
			return nil, err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || strings.Contains(strings.ToLower(string(body)), "fails") {
			return nil, fmt.Errorf("qBittorrent 登录失败 (%s HTTP %d)", ep.Name, resp.StatusCode)
		}
	}
	return cli, nil
}

func (s *Service) listQBEndpointTorrents(ctx context.Context, ep DownloaderEndpoint) ([]Torrent, error) {
	cli, err := s.newQBEndpointClient(ctx, ep)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep.Host+"/api/v2/torrents/info", nil)
	if err != nil {
		return nil, err
	}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qBittorrent HTTP %d (%s)", resp.StatusCode, ep.Name)
	}
	var list []Torrent
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&list); err != nil {
		return nil, err
	}
	return list, nil
}

func (s *Service) postQBEndpointForm(ctx context.Context, ep DownloaderEndpoint, path string, form url.Values) (int, error) {
	cli, err := s.newQBEndpointClient(ctx, ep)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.Host+path, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := cli.Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("qBittorrent %s HTTP %d", path, resp.StatusCode)
	}
	return resp.StatusCode, nil
}

// ListAllTorrents merges active & completed torrents across all enabled qBittorrent and Transmission instances.
func (s *Service) ListAllTorrents(ctx context.Context) ([]Torrent, error) {
	eps := s.ListConfiguredDownloaders(ctx)
	if len(eps) == 0 {
		return s.ListTorrents(ctx)
	}
	var merged []Torrent
	seen := map[string]bool{}
	var firstErr error
	var succeeded bool

	firstQB := true
	for _, ep := range eps {
		var list []Torrent
		var err error
		switch ep.Type {
		case "qbittorrent":
			if firstQB {
				firstQB = false
				list, err = s.ListTorrents(ctx)
			} else {
				list, err = s.listQBEndpointTorrents(ctx, ep)
			}
		case "transmission":
			list, err = s.listTRAsTorrents(ctx, ep)
		default:
			continue
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		succeeded = true
		for _, tr := range list {
			k := strings.ToLower(strings.TrimSpace(tr.Hash))
			if k == "" || !seen[k] {
				seen[k] = true
				if tr.Downloader == "" {
					tr.Downloader = ep.Name
				}
				merged = append(merged, tr)
			}
		}
	}
	if !succeeded && firstErr != nil {
		return nil, firstErr
	}
	return merged, nil
}

func (s *Service) endpointHasHash(ctx context.Context, ep DownloaderEndpoint, targetHash string, isFirstQB bool) bool {
	var list []Torrent
	var err error
	switch ep.Type {
	case "qbittorrent":
		if isFirstQB {
			list, err = s.ListTorrents(ctx)
		} else {
			list, err = s.listQBEndpointTorrents(ctx, ep)
		}
	case "transmission":
		list, err = s.listTRAsTorrents(ctx, ep)
	default:
		return false
	}
	if err != nil {
		return false
	}
	for _, t := range list {
		if strings.EqualFold(strings.TrimSpace(t.Hash), targetHash) {
			return true
		}
	}
	return false
}

// ControlTorrent locates the owning downloader endpoint for hash (preventing cross-client mis-deletions
// when multiple downloaders are configured) and executes "start" | "stop" | "delete" only on that endpoint.
func (s *Service) ControlTorrent(ctx context.Context, hash, action string, deleteFiles bool) error {
	h := strings.TrimSpace(hash)
	if h == "" {
		return errors.New("缺少种子 Hash")
	}
	eps := s.ListConfiguredDownloaders(ctx)
	if len(eps) == 0 {
		return s.controlQBDefault(ctx, h, action, deleteFiles)
	}

	// Single configured downloader: act directly without extra list roundtrip.
	if len(eps) == 1 {
		return s.controlEndpoint(ctx, eps[0], h, action, deleteFiles, true)
	}

	// Multi-downloader setup: resolve the exact owning endpoint(s) first so delete never hits the wrong client.
	firstQBSeen := false
	matched := 0
	var lastErr error
	for _, ep := range eps {
		isFirstQB := false
		if ep.Type == "qbittorrent" && !firstQBSeen {
			firstQBSeen = true
			isFirstQB = true
		}
		if !s.endpointHasHash(ctx, ep, h, isFirstQB) {
			continue
		}
		matched++
		if err := s.controlEndpoint(ctx, ep, h, action, deleteFiles, isFirstQB); err != nil {
			lastErr = err
		}
	}
	if matched == 0 {
		return fmt.Errorf("未在任何已启用的下载器中找到种子 %s", h)
	}
	return lastErr
}

func (s *Service) controlEndpoint(ctx context.Context, ep DownloaderEndpoint, h, action string, deleteFiles, isFirstQB bool) error {
	if ep.Type == "transmission" {
		tc := newTRClient(ep, s.client.Transport)
		switch action {
		case "start":
			return tc.call(ctx, "torrent-start", map[string]any{"ids": []string{h}}, nil)
		case "stop":
			return tc.call(ctx, "torrent-stop", map[string]any{"ids": []string{h}}, nil)
		case "delete":
			return tc.call(ctx, "torrent-remove", map[string]any{"ids": []string{h}, "delete-local-data": deleteFiles}, nil)
		default:
			return fmt.Errorf("不支持的下载器控制操作: %s", action)
		}
	}
	if isFirstQB {
		return s.controlQBDefault(ctx, h, action, deleteFiles)
	}
	form := url.Values{"hashes": {h}}
	switch action {
	case "start":
		code, err := s.postQBEndpointForm(ctx, ep, "/api/v2/torrents/start", form)
		if err != nil && code == http.StatusNotFound {
			_, err = s.postQBEndpointForm(ctx, ep, "/api/v2/torrents/resume", form)
		}
		return err
	case "stop":
		code, err := s.postQBEndpointForm(ctx, ep, "/api/v2/torrents/stop", form)
		if err != nil && code == http.StatusNotFound {
			_, err = s.postQBEndpointForm(ctx, ep, "/api/v2/torrents/pause", form)
		}
		return err
	case "delete":
		delFlag := "false"
		if deleteFiles {
			delFlag = "true"
		}
		_, err := s.postQBEndpointForm(ctx, ep, "/api/v2/torrents/delete", url.Values{"hashes": {h}, "deleteFiles": {delFlag}})
		return err
	default:
		return fmt.Errorf("不支持的下载器控制操作: %s", action)
	}
}

func (s *Service) controlQBDefault(ctx context.Context, h, action string, deleteFiles bool) error {
	form := url.Values{"hashes": {h}}
	switch action {
	case "start":
		_, code, err := s.postForm(ctx, "/api/v2/torrents/start", form)
		if err != nil && code == http.StatusNotFound {
			_, _, err = s.postForm(ctx, "/api/v2/torrents/resume", form)
		}
		return err
	case "stop":
		_, code, err := s.postForm(ctx, "/api/v2/torrents/stop", form)
		if err != nil && code == http.StatusNotFound {
			_, _, err = s.postForm(ctx, "/api/v2/torrents/pause", form)
		}
		return err
	case "delete":
		delFlag := "false"
		if deleteFiles {
			delFlag = "true"
		}
		_, _, err := s.postForm(ctx, "/api/v2/torrents/delete", url.Values{"hashes": {h}, "deleteFiles": {delFlag}})
		return err
	default:
		return fmt.Errorf("不支持的下载器控制操作: %s", action)
	}
}
