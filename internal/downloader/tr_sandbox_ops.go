package downloader

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// TRTorrentSummary is the sanitized Transmission task summary exposed to sandboxed JS scripts.
type TRTorrentSummary struct {
	Hash          string   `json:"hash"`
	Name          string   `json:"name"`
	Status        int      `json:"status"`
	Labels        []string `json:"labels"`
	DownloadDir   string   `json:"download_dir"`
	Ratio         float64  `json:"ratio"`
	Size          int64    `json:"size"`
	Progress      float64  `json:"progress"`
	DownloadSpeed int64    `json:"dl_speed"`
	UploadSpeed   int64    `json:"up_speed"`
	Tracker       string   `json:"tracker"`
}

// SandboxAddTorrentInput describes one controlled torrent submission from a sandboxed JS script.
type SandboxAddTorrentInput struct {
	Downloader string   // "qbittorrent" | "transmission" | specific endpoint name
	URL        string
	SavePath   string
	Category   string
	Tags       []string
	Paused     bool
}

func (s *Service) firstTREndpoint(ctx context.Context) (DownloaderEndpoint, error) {
	for _, ep := range s.ListConfiguredDownloaders(ctx) {
		if ep.Type == "transmission" {
			return ep, nil
		}
	}
	return DownloaderEndpoint{}, errors.New("未配置已启用的 Transmission 下载器")
}

// TRListTorrents returns sanitized torrent summaries from the enabled Transmission instance.
func (s *Service) TRListTorrents(ctx context.Context) ([]TRTorrentSummary, error) {
	ep, err := s.firstTREndpoint(ctx)
	if err != nil {
		return nil, err
	}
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
			Trackers     []trTracker `json:"trackers"`
		} `json:"torrents"`
	}
	fields := []string{"hashString", "name", "status", "labels", "downloadDir", "uploadRatio", "totalSize", "percentDone", "rateDownload", "rateUpload", "trackers"}
	if err := tc.call(ctx, "torrent-get", map[string]any{"fields": fields}, &resp); err != nil {
		return nil, err
	}
	out := make([]TRTorrentSummary, 0, len(resp.Torrents))
	for _, t := range resp.Torrents {
		tk := ""
		if len(t.Trackers) > 0 {
			tk = t.Trackers[0].Announce
		}
		labels := t.Labels
		if labels == nil {
			labels = []string{}
		}
		out = append(out, TRTorrentSummary{
			Hash:          t.HashString,
			Name:          t.Name,
			Status:        t.Status,
			Labels:        labels,
			DownloadDir:   t.DownloadDir,
			Ratio:         t.UploadRatio,
			Size:          t.TotalSize,
			Progress:      t.PercentDone,
			DownloadSpeed: t.RateDownload,
			UploadSpeed:   t.RateUpload,
			Tracker:       tk,
		})
	}
	return out, nil
}

// TRSetLabels updates labels on matching Transmission torrents.
func (s *Service) TRSetLabels(ctx context.Context, hashes, labels []string) error {
	clean := normalizeHashes(hashes)
	if len(clean) == 0 {
		return nil
	}
	ep, err := s.firstTREndpoint(ctx)
	if err != nil {
		return err
	}
	cleanLabels := dedupStringsCI(labels)
	tc := newTRClient(ep, s.client.Transport)
	return tc.call(ctx, "torrent-set", map[string]any{
		"ids":    clean,
		"labels": cleanLabels,
	}, nil)
}

// TRPauseTorrents stops matching Transmission torrents.
func (s *Service) TRPauseTorrents(ctx context.Context, hashes []string) error {
	clean := normalizeHashes(hashes)
	if len(clean) == 0 {
		return nil
	}
	ep, err := s.firstTREndpoint(ctx)
	if err != nil {
		return err
	}
	return newTRClient(ep, s.client.Transport).stopTorrents(ctx, clean)
}

// TRResumeTorrents starts matching Transmission torrents.
func (s *Service) TRResumeTorrents(ctx context.Context, hashes []string) error {
	clean := normalizeHashes(hashes)
	if len(clean) == 0 {
		return nil
	}
	ep, err := s.firstTREndpoint(ctx)
	if err != nil {
		return err
	}
	return newTRClient(ep, s.client.Transport).call(ctx, "torrent-start", map[string]any{"ids": clean}, nil)
}

// TRSetLimits sets Transmission per-torrent speed limits (bytes/sec; <0 unchanged, 0 unlimited, >0 ceil KB/s).
func (s *Service) TRSetLimits(ctx context.Context, hashes []string, dlLimit, upLimit int64) error {
	clean := normalizeHashes(hashes)
	if len(clean) == 0 {
		return nil
	}
	args := map[string]any{"ids": clean}
	if dlLimit == 0 {
		args["downloadLimited"] = false
	} else if dlLimit > 0 {
		args["downloadLimited"] = true
		args["downloadLimit"] = int64(math.Ceil(float64(dlLimit) / 1024.0))
	}
	if upLimit == 0 {
		args["uploadLimited"] = false
	} else if upLimit > 0 {
		args["uploadLimited"] = true
		args["uploadLimit"] = int64(math.Ceil(float64(upLimit) / 1024.0))
	}
	if len(args) == 1 {
		return nil
	}
	ep, err := s.firstTREndpoint(ctx)
	if err != nil {
		return err
	}
	return newTRClient(ep, s.client.Transport).call(ctx, "torrent-set", args, nil)
}

// AddTorrentSandbox submits a torrent URL/magnet to a configured qBittorrent or Transmission instance.
func (s *Service) AddTorrentSandbox(ctx context.Context, in SandboxAddTorrentInput) error {
	rawURL := strings.TrimSpace(in.URL)
	if rawURL == "" {
		return errors.New("种子地址不能为空")
	}
	low := strings.ToLower(rawURL)
	if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "magnet:") {
		return errors.New("仅允许 http://、https:// 或 magnet: 种子链接")
	}
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		if err := validateSandboxTorrentHTTPURL(ctx, rawURL); err != nil {
			return err
		}
	}

	target := strings.TrimSpace(in.Downloader)
	endpoints := s.ListConfiguredDownloaders(ctx)
	var chosen *DownloaderEndpoint
	for i := range endpoints {
		ep := &endpoints[i]
		if target == "" {
			if ep.Default || chosen == nil {
				chosen = ep
			}
			continue
		}
		if strings.EqualFold(ep.Name, target) || strings.EqualFold(ep.Type, target) {
			chosen = ep
			break
		}
	}
	if chosen == nil {
		return fmt.Errorf("未找到匹配的已启用下载器 %q", target)
	}

	if chosen.Type == "transmission" {
		args := map[string]any{
			"filename": rawURL,
			"paused":   in.Paused,
		}
		if sp := strings.TrimSpace(in.SavePath); sp != "" {
			args["download-dir"] = sp
		}
		if labels := dedupStringsCI(in.Tags); len(labels) > 0 {
			args["labels"] = labels
		}
		return newTRClient(*chosen, s.client.Transport).call(ctx, "torrent-add", args, nil)
	}

	// qBittorrent /api/v2/torrents/add
	qc := newQBEndpointClient(*chosen, s.client.Transport)
	if err := qc.login(ctx); err != nil {
		return err
	}
	form := url.Values{"urls": {rawURL}}
	if sp := strings.TrimSpace(in.SavePath); sp != "" {
		form.Set("savepath", sp)
	}
	if cat := strings.TrimSpace(in.Category); cat != "" {
		form.Set("category", cat)
	}
	if tags := dedupStringsCI(in.Tags); len(tags) > 0 {
		form.Set("tags", strings.Join(tags, ","))
	}
	if in.Paused {
		form.Set("paused", "true")
		form.Set("stopped", "true")
	}
	req, err := qc.newPostFormRequest(ctx, "/api/v2/torrents/add", form)
	if err != nil {
		return err
	}
	resp, err := qc.client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("qBittorrent 推种失败 (HTTP %d)", resp.StatusCode)
	}
	return nil
}

func validateSandboxTorrentHTTPURL(ctx context.Context, rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || strings.TrimSpace(u.Hostname()) == "" {
		return errors.New("无效的种子 HTTP 地址")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "metadata.google.internal" || host == "metadata.goog" || host == "metadata" ||
		host == "169.254.169.254" || host == "169.254.170.2" {
		return errors.New("禁止推送云元数据地址")
	}
	checkAddr := func(addr netip.Addr) error {
		if !addr.IsValid() {
			return nil
		}
		unmapped := addr.WithZone("").Unmap()
		if unmapped.IsLinkLocalUnicast() || unmapped.IsLinkLocalMulticast() {
			return fmt.Errorf("禁止推送链路本地/云元数据地址: %s", unmapped.String())
		}
		s := unmapped.String()
		if s == "169.254.169.254" || s == "169.254.170.2" || s == "fd00:ec2::254" {
			return fmt.Errorf("禁止推送云元数据地址: %s", s)
		}
		return nil
	}
	if parsed, perr := netip.ParseAddr(host); perr == nil {
		return checkAddr(parsed)
	}
	if zi := strings.IndexByte(host, '%'); zi > 0 {
		if parsed, perr := netip.ParseAddr(host[:zi]); perr == nil {
			return checkAddr(parsed)
		}
	}
	// Resolve hostnames to catch DNS aliases pointing to cloud metadata or link-local addresses.
	if ips, rerr := net.DefaultResolver.LookupIPAddr(ctx, host); rerr == nil {
		for _, ip := range ips {
			if addr, ok := netip.AddrFromSlice(ip.IP); ok {
				if err := checkAddr(addr); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (q *qbEndpointClient) newPostFormRequest(ctx context.Context, path string, form url.Values) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.host+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req, nil
}
