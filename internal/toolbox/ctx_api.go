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
	maxScriptHTTPRequests = 30
	maxScriptHTTPBody     = 2 << 20 // 2 MiB
	maxScriptKVBytes      = 64 << 10
	maxScriptLogLines     = 200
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

// ScriptDeps defines the whitelisted internal capabilities exposed to sandboxed scripts.
type ScriptDeps struct {
	Version        func() string
	StrmEnabled    func(ctx context.Context) bool
	SendNotify     func(ctx context.Context, title, text string) error
	ListTorrents   func(ctx context.Context) ([]TorrentBrief, error)
	ListSubscribes func(ctx context.Context) ([]SubscribeBrief, error)
	EmbyStats      func(ctx context.Context) MediaStatsBrief
	EmbyGet        func(ctx context.Context, endpoint string) (any, error)
	HTTPClient     *http.Client // optional override for unit tests
}

type scriptLogEntry struct {
	Level   string
	Message string
}

type scriptExecEnv struct {
	ctx      context.Context
	scriptID string
	deps     ScriptDeps
	svc      *Service

	mu        sync.Mutex
	httpCount int
	logs      []scriptLogEntry
	kv        map[string]any
	kvLoaded  bool
	kvDirty   bool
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
		return fmt.Errorf("脚本 KV 存储超出上限（64KB）")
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
		return fmt.Errorf("脚本 KV 存储超出上限（64KB）")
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
		Proxy: http.ProxyFromEnvironment,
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
	e.mu.Lock()
	if e.httpCount >= maxScriptHTTPRequests {
		e.mu.Unlock()
		return nil, fmt.Errorf("单次执行 HTTP 请求次数超出上限（%d 次）", maxScriptHTTPRequests)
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
