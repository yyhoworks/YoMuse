package toolbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	maxScriptHTTPRequests         = 30
	maxScriptExtendedHTTPRequests = 200
	maxScriptHTTPBody             = 2 << 20 // 2 MiB
	maxScriptKVBytes              = 1 << 20 // 1 MiB
	maxScriptLogLines             = 200
)

// TorrentBrief is the sanitized qBittorrent task view exposed to sandboxed JS tools.
type TorrentBrief struct {
	Hash         string  `json:"hash"`
	Name         string  `json:"name"`
	State        string  `json:"state"`
	Category     string  `json:"category"`
	Tags         string  `json:"tags"`
	Tracker      string  `json:"tracker"`
	Ratio        float64 `json:"ratio"`
	Size         int64   `json:"size"`
	Progress     float64 `json:"progress"`
	SeedingTime  int64   `json:"seeding_time"`
	AddedOn      int64   `json:"added_on"`
	CompletionOn int64   `json:"completion_on"`
}

// SubscribeBrief is the sanitized subscription view exposed to sandboxed JS tools.
type SubscribeBrief struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Year         string `json:"year"`
	Type         string `json:"type"`
	TMDBID       int    `json:"tmdbid"`
	Season       int    `json:"season"`
	State        string `json:"state"`
	TotalEpisode int    `json:"total_episode"`
	LackEpisode  int    `json:"lack_episode"`
	LastUpdate   string `json:"last_update"`
}

// MediaStatsBrief is the aggregate media server statistic exposed to sandboxed JS tools.
type MediaStatsBrief struct {
	MovieCount   int `json:"movie_count"`
	TVCount      int `json:"tv_count"`
	EpisodeCount int `json:"episode_count"`
	UserCount    int `json:"user_count"`
}

// SiteTrafficBrief is the sanitized site ratio & traffic view exposed to scripts.
type SiteTrafficBrief struct {
	Domain    string  `json:"domain"`
	Name      string  `json:"name"`
	Upload    int64   `json:"upload"`
	Download  int64   `json:"download"`
	Ratio     float64 `json:"ratio"`
	Seeding   int     `json:"seeding"`
	Bonus     float64 `json:"bonus"`
	UpdatedAt string  `json:"updated_at"`
}

// TransferBrief is a read-only transfer history entry exposed to scripts.
type TransferBrief struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Year     string `json:"year"`
	Type     string `json:"type"`
	TmdbID   int    `json:"tmdb_id"`
	Season   int    `json:"season"`
	Episode  int    `json:"episode"`
	SrcPath  string `json:"src_path"`
	DestPath string `json:"dest_path"`
	Status   int    `json:"status"`
}

// TMDBSearchItem is a normalized TMDB search hit exposed to scripts.
type TMDBSearchItem struct {
	ID            int     `json:"id"`
	MediaType     string  `json:"media_type"`
	Name          string  `json:"name"`
	OriginalTitle string  `json:"original_title"`
	Year          string  `json:"year"`
	VoteAverage   float64 `json:"vote_average"`
	PosterPath    string  `json:"poster_path"`
}

// CreateSubscribeInput is the sanitized payload accepted by ctx.subscribes.create().
type CreateSubscribeInput struct {
	TmdbID      int    `json:"tmdb_id"`
	Type        string `json:"type"` // "电影" | "电视剧" | "movie" | "tv"
	Name        string `json:"name"`
	Year        string `json:"year"`
	Season      int    `json:"season"`
	BestVersion bool   `json:"best_version"`
	Filter      string `json:"filter"`
	SavePath    string `json:"save_path"`
}

// TRTorrentBrief is the sanitized Transmission task view exposed to sandboxed JS tools.
type TRTorrentBrief struct {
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

// AddTorrentInput describes a controlled torrent push request from a sandboxed JS tool.
type AddTorrentInput struct {
	Downloader string   `json:"downloader"`
	URL        string   `json:"url"`
	SavePath   string   `json:"save_path"`
	Category   string   `json:"category"`
	Tags       []string `json:"tags"`
	Paused     bool     `json:"paused"`
}

// UpdateSubscribeInput holds the whitelisted mutable fields for ctx.subscribes.update().
type UpdateSubscribeInput struct {
	FilterRule   *string `json:"filter_rule,omitempty"`
	SavePath     *string `json:"save_path,omitempty"`
	BestVersion  *bool   `json:"best_version,omitempty"`
	TotalEpisode *int    `json:"total_episode,omitempty"`
}

// SiteBrief is the non-secret site view exposed to sandboxed JS tools (never includes cookies/tokens).
type SiteBrief struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Domain   string `json:"domain"`
	Kind     string `json:"kind"`
	Pri      int    `json:"pri"`
	IsActive bool   `json:"is_active"`
}

// DownloaderClientBrief is the non-secret downloader summary exposed to sandboxed JS tools.
type DownloaderClientBrief struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Enabled bool   `json:"enabled"`
	Default bool   `json:"default"`
}

// RemoveTorrentOptions configures optional flags for ctx.qb.remove / ctx.tr.remove.
type RemoveTorrentOptions struct {
	DeleteFiles bool `json:"delete_files"`
	RespectHR   bool `json:"respect_hr"`
}

// RemoveTorrentResult summarizes one sandbox removal call.
type RemoveTorrentResult struct {
	Deleted       []string `json:"deleted"`
	SkippedHR     []string `json:"skipped_hr"`
	SkippedExempt []string `json:"skipped_exempt"`
	NotFound      []string `json:"not_found"`
	DeleteFiles   bool     `json:"delete_files"`
	RespectHR     bool     `json:"respect_hr"`
	DryRun        bool     `json:"dry_run"`
}

// HRCheckResult is returned by ctx.qb.isHRProtected / ctx.tr.isHRProtected.
type HRCheckResult struct {
	Protected bool   `json:"protected"`
	Reason    string `json:"reason"`
}

// ScriptDeps defines the whitelisted internal capabilities exposed to sandboxed scripts.
type ScriptDeps struct {
	Version              func() string
	StrmEnabled          func(ctx context.Context) bool
	SendNotify           func(ctx context.Context, title, text string) error
	ListDownloadClients  func(ctx context.Context) []DownloaderClientBrief
	ListTorrents         func(ctx context.Context) ([]TorrentBrief, error)
	QBSetCategory        func(ctx context.Context, hashes []string, category string) error
	QBAddTags            func(ctx context.Context, hashes, tags []string) error
	QBRemoveTags         func(ctx context.Context, hashes, tags []string) error
	QBPause              func(ctx context.Context, hashes []string) error
	QBResume             func(ctx context.Context, hashes []string) error
	QBSetLimit           func(ctx context.Context, hashes []string, dlLimit, upLimit int64) error
	TRListTorrents       func(ctx context.Context) ([]TRTorrentBrief, error)
	TRSetLabels          func(ctx context.Context, hashes, labels []string) error
	TRPause              func(ctx context.Context, hashes []string) error
	TRResume             func(ctx context.Context, hashes []string) error
	TRSetLimit           func(ctx context.Context, hashes []string, dlLimit, upLimit int64) error
	AddTorrent           func(ctx context.Context, in AddTorrentInput) error
	RemoveTorrents       func(ctx context.Context, downloaderTarget string, hashes []string, opts RemoveTorrentOptions, scriptID string) (RemoveTorrentResult, error)
	CheckHRProtected     func(ctx context.Context, downloaderTarget, hash string) (HRCheckResult, error)
	ListSubscribes       func(ctx context.Context) ([]SubscribeBrief, error)
	CreateSubscribe      func(ctx context.Context, in CreateSubscribeInput) (SubscribeBrief, error)
	UpdateSubscribeState func(ctx context.Context, id, state string) error
	UpdateSubscribe      func(ctx context.Context, id string, patch UpdateSubscribeInput) error
	DeleteSubscribe      func(ctx context.Context, id string) error
	ListSites            func(ctx context.Context) ([]SiteBrief, error)
	SetSiteEnabled       func(ctx context.Context, id string, enabled bool) error
	ListSiteTraffic      func(ctx context.Context) ([]SiteTrafficBrief, error)
	ListTransferHistory  func(ctx context.Context, limit int) ([]TransferBrief, error)
	TMDBSearch           func(ctx context.Context, query, mediaType string) ([]TMDBSearchItem, error)
	TMDBGet              func(ctx context.Context, path string, query map[string]string) (map[string]any, error)
	EmbyStats            func(ctx context.Context) MediaStatsBrief
	EmbyGet              func(ctx context.Context, endpoint string) (any, error)
	EmbyPost             func(ctx context.Context, endpoint string, body any) (any, error)
	EmbyRefresh          func(ctx context.Context, path string) error
	HTTPClient           *http.Client // optional override for unit tests
}

type scriptLogEntry struct {
	Level   string
	Message string
}

type scriptExecEnv struct {
	ctx         context.Context
	scriptID    string
	deps        ScriptDeps
	svc         *Service
	permissions map[string]bool
	dryRun      bool

	mu        sync.Mutex
	httpCount int
	logs      []scriptLogEntry
	kv        map[string]any
	kvLoaded  bool
	kvDirty   bool
}

func (e *scriptExecEnv) hasPerm(perm string) bool {
	return e.permissions != nil && e.permissions[perm]
}

func (e *scriptExecEnv) requirePerm(perm string) error {
	if e.hasPerm(perm) {
		return nil
	}
	return fmt.Errorf("权限不足：请在 exports.meta.permissions 中显式声明 %q", perm)
}

func (e *scriptExecEnv) maxHTTPRequests() int {
	if e.hasPerm(PermHTTPExtended) {
		return maxScriptExtendedHTTPRequests
	}
	return maxScriptHTTPRequests
}

func (e *scriptExecEnv) appendLog(level, msg string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.logs) >= maxScriptLogLines {
		return
	}
	e.logs = append(e.logs, scriptLogEntry{Level: level, Message: strings.TrimSpace(msg)})
}

func (e *scriptExecEnv) snapshotLogs() []scriptLogEntry {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]scriptLogEntry, len(e.logs))
	copy(out, e.logs)
	return out
}

func cloneJSONValue(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (e *scriptExecEnv) ensureKVLoaded() {
	if e.kvLoaded {
		return
	}
	e.kv = map[string]any{}
	e.kvLoaded = true
	if e.svc == nil || e.svc.store == nil || e.scriptID == "" {
		return
	}
	raw, ok, err := e.svc.store.GetSetting(e.ctx, settingPrefixScriptKV+e.scriptID)
	if err == nil && ok && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &e.kv)
	}
}

func (e *scriptExecEnv) kvGet(key string) any {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureKVLoaded()
	cloned, err := cloneJSONValue(e.kv[key])
	if err != nil {
		return nil
	}
	return cloned
}

func (e *scriptExecEnv) kvSet(key string, val any) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return fmt.Errorf("kv key 不能为空")
	}
	cloned, err := cloneJSONValue(val)
	if err != nil {
		return fmt.Errorf("kv 值不可序列化: %w", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureKVLoaded()
	prev, existed := e.kv[key]
	e.kv[key] = cloned
	b, err := json.Marshal(e.kv)
	if err != nil || len(b) > maxScriptKVBytes {
		if existed {
			e.kv[key] = prev
		} else {
			delete(e.kv, key)
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("脚本 KV 存储超出上限（1MB）")
	}
	e.kvDirty = true
	return nil
}

func (e *scriptExecEnv) kvDel(key string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureKVLoaded()
	if _, ok := e.kv[key]; ok {
		delete(e.kv, key)
		e.kvDirty = true
	}
}

func (e *scriptExecEnv) flushKV(ctx context.Context) error {
	e.mu.Lock()
	if !e.kvDirty || e.svc == nil || e.svc.store == nil || e.scriptID == "" {
		e.mu.Unlock()
		return nil
	}
	b, err := json.Marshal(e.kv)
	e.kvDirty = false
	e.mu.Unlock()
	if err != nil {
		return fmt.Errorf("脚本 KV 序列化失败: %w", err)
	}
	if len(b) > maxScriptKVBytes {
		return fmt.Errorf("脚本 KV 存储超出上限（1MB）")
	}
	return e.svc.store.SetSetting(ctx, settingPrefixScriptKV+e.scriptID, string(b))
}

func checkBlockedMetadataIP(addr netip.Addr) error {
	if !addr.IsValid() {
		return nil
	}
	unmapped := addr.WithZone("").Unmap()
	if unmapped.IsLinkLocalUnicast() || unmapped.IsLinkLocalMulticast() {
		return fmt.Errorf("安全策略拒绝访问链路本地元数据地址: %s", unmapped.String())
	}
	s := unmapped.String()
	if s == "169.254.169.254" || s == "169.254.170.2" || s == "fd00:ec2::254" {
		return fmt.Errorf("安全策略拒绝访问云元数据地址: %s", s)
	}
	return nil
}

// isBlockedMetadataHost validates URL syntax, scheme, known metadata hostnames, and literal IPs
// (including scoped IPv6 zones like fe80::1%eth0) while preserving legitimate LAN NAS access.
func isBlockedMetadataHost(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("无效 URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("仅支持 http/https 协议: %q", u.Scheme)
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return fmt.Errorf("URL 缺少主机名")
	}
	if host == "metadata.google.internal" || host == "metadata.goog" || host == "169.254.169.254" || host == "169.254.170.2" {
		return fmt.Errorf("安全策略拒绝访问云元数据地址: %s", host)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return checkBlockedMetadataIP(addr)
	}
	if zoneIdx := strings.IndexByte(host, '%'); zoneIdx > 0 {
		if addr, err := netip.ParseAddr(host[:zoneIdx]); err == nil {
			return checkBlockedMetadataIP(addr)
		}
	}
	return nil
}

func newPinnedSafeTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Transport{
		// Explicitly disable env proxies so target DNS resolution & metadata IP checks cannot be bypassed.
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			// Literal IP check (with optional IPv6 zone).
			if parsed, perr := netip.ParseAddr(host); perr == nil {
				if err := checkBlockedMetadataIP(parsed); err != nil {
					return nil, err
				}
				return dialer.DialContext(ctx, network, addr)
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("无法解析主机名: %s", host)
			}
			var allowed []string
			for _, ipAddr := range ips {
				parsed, ok := netip.AddrFromSlice(ipAddr.IP)
				if !ok {
					continue
				}
				if err := checkBlockedMetadataIP(parsed); err != nil {
					return nil, err
				}
				allowed = append(allowed, net.JoinHostPort(parsed.Unmap().String(), port))
			}
			if len(allowed) == 0 {
				return nil, fmt.Errorf("无可用目标地址: %s", host)
			}
			var lastErr error
			for _, target := range allowed {
				conn, derr := dialer.DialContext(ctx, network, target)
				if derr == nil {
					return conn, nil
				}
				lastErr = derr
			}
			return nil, lastErr
		},
	}
}

var sharedScriptHTTPTransport = newPinnedSafeTransport()

func (e *scriptExecEnv) doHTTP(method, rawURL string, body any, headers map[string]string, timeoutSec int) (map[string]any, error) {
	if err := e.ctx.Err(); err != nil {
		return nil, err
	}
	limit := e.maxHTTPRequests()
	e.mu.Lock()
	if e.httpCount >= limit {
		e.mu.Unlock()
		return nil, fmt.Errorf("单次执行 HTTP 请求次数超出上限（%d 次）", limit)
	}
	e.httpCount++
	e.mu.Unlock()

	if err := isBlockedMetadataHost(rawURL); err != nil {
		return nil, err
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodGet
	}
	if e.dryRun {
		e.appendLog("info", fmt.Sprintf("[DRY-RUN] %s %s", method, rawURL))
		return map[string]any{
			"status":  200,
			"ok":      true,
			"text":    `{"dry_run":true}`,
			"json":    map[string]any{"dry_run": true, "code": 200},
			"headers": map[string]string{},
		}, nil
	}
	if timeoutSec <= 0 || timeoutSec > 20 {
		timeoutSec = 15
	}

	var bodyReader io.Reader
	hasContentType := false
	for k := range headers {
		if strings.EqualFold(k, "Content-Type") {
			hasContentType = true
			break
		}
	}
	if body != nil {
		switch v := body.(type) {
		case string:
			bodyReader = strings.NewReader(v)
		default:
			b, err := json.Marshal(v)
			if err != nil {
				return nil, fmt.Errorf("序列化请求体失败: %w", err)
			}
			bodyReader = bytes.NewReader(b)
			if !hasContentType {
				if headers == nil {
					headers = map[string]string{}
				}
				headers["Content-Type"] = "application/json"
			}
		}
	}

	reqCtx, cancel := context.WithTimeout(e.ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, method, rawURL, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "YoMuse-ScriptTool/1.0")
	for k, v := range headers {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}

	client := e.deps.HTTPClient
	if client == nil {
		client = &http.Client{
			Transport: sharedScriptHTTPTransport,
			Timeout:   time.Duration(timeoutSec) * time.Second,
			CheckRedirect: func(next *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return fmt.Errorf("重定向次数过多")
				}
				return isBlockedMetadataHost(next.URL.String())
			},
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, maxScriptHTTPBody))
	if err != nil {
		return nil, err
	}
	respHeaders := make(map[string]string, len(resp.Header))
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			respHeaders[strings.ToLower(k)] = vals[0]
		}
	}
	var parsedJSON any
	if len(rawBody) > 0 {
		_ = json.Unmarshal(rawBody, &parsedJSON)
	}
	return map[string]any{
		"ok":      resp.StatusCode >= 200 && resp.StatusCode < 300,
		"status":  resp.StatusCode,
		"headers": respHeaders,
		"text":    string(rawBody),
		"json":    parsedJSON,
	}, nil
}
