package playback

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/yyhoworks/YoMuse/pkg/cloud"
)

// MediaLookup resolves a media ID to its stored metadata and owning account.
type MediaLookup interface {
	Media(id string) (cloud.Media, error)
	Account(id string) (cloud.Account, error)
}

// ProbeResult captures diagnostics for one resolved playback target.
type ProbeResult struct {
	OK          bool   `json:"ok"`
	Status      int    `json:"status"`
	Mode        string `json:"mode"`
	ContentType string `json:"content_type,omitempty"`
	Length      int64  `json:"length,omitempty"`
	Millis      int64  `json:"millis"`
	Error       string `json:"error,omitempty"`
}

// Service implements signed /play/{id}?k={sig} 302 redirect, bounded HEAD, Range proxy, and probe diagnostics.
type Service struct {
	PlayKey []byte
	Store   MediaLookup
	Clouds  cloud.Clouds
	Cache   *Cache
}

// NewService constructs a playback Service with a fresh target cache.
func NewService(playKey []byte, store MediaLookup, clouds cloud.Clouds) *Service {
	return &Service{
		PlayKey: playKey,
		Store:   store,
		Clouds:  clouds,
		Cache:   NewCache(),
	}
}

// Resolve fetches a cached or fresh PlaybackTarget for media m.
func (s *Service) Resolve(ctx context.Context, m cloud.Media, force bool) (cloud.PlaybackTarget, bool, error) {
	a, err := s.Store.Account(m.Account)
	if err != nil || a.Disabled {
		return cloud.PlaybackTarget{}, false, &cloud.CloudError{Kind: "configuration", Code: "account_disabled", Message: "媒体所属网盘不可用或已停用，请先启用"}
	}
	raw, _ := json.Marshal(a)
	digest := sha256.Sum256(raw)
	baseKey := ResolveKey(m.ID, hex.EncodeToString(digest[:]), a.Provider, cloud.Download115UA(ctx))
	return s.Cache.Resolve(ctx, baseKey, force, func(resolveCtx context.Context) (cloud.PlaybackTarget, error) {
		return s.Clouds.Resolve(resolveCtx, m)
	})
}

// ServePlay serves GET/HEAD /play/{id}?k={sig} using 302 redirect or SSRF-safe Range proxy.
func (s *Service) ServePlay(w http.ResponseWriter, r *http.Request, id string) {
	if !VerifySignature(s.PlayKey, id, r.URL.Query().Get("k")) {
		http.Error(w, "播放链接签名无效", http.StatusForbidden)
		return
	}
	m, err := s.Store.Media(id)
	if err != nil {
		http.Error(w, "媒体索引不存在", http.StatusNotFound)
		return
	}
	ctx := cloud.WithPan115UserAgent(r.Context(), r.UserAgent())
	target, _, err := s.Resolve(ctx, m, false)
	if err != nil {
		http.Error(w, "播放地址获取失败，请稍后重试或运行取流自检", http.StatusBadGateway)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-YoMovie-Mode", target.Mode)
	if target.Mode == "proxy-required" {
		http.Error(w, "此账号的原文件地址需要配套请求头；请在账号设置允许服务器中转", http.StatusConflict)
		return
	}
	if target.Mode == "302" {
		if r.Method == http.MethodHead {
			s.serveHead(w, r, target, m.Size)
			return
		}
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusFound)
		return
	}
	s.serveProxy(w, r, target)
}

func (s *Service) serveHead(w http.ResponseWriter, r *http.Request, target cloud.PlaybackTarget, fallbackSize int64) {
	probe := ProbeTarget(r.Context(), target)
	if !probe.OK {
		http.Error(w, "HEAD 预检失败", http.StatusBadGateway)
		return
	}
	if probe.ContentType != "" {
		w.Header().Set("Content-Type", probe.ContentType)
	}
	size := probe.Length
	if size <= 0 {
		size = fallbackSize
	}
	if size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.WriteHeader(http.StatusOK)
}

func (s *Service) serveProxy(w http.ResponseWriter, r *http.Request, target cloud.PlaybackTarget) {
	client := SafeMediaClient()
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target.URL, nil)
	if err != nil {
		http.Error(w, "下载地址无效", http.StatusBadGateway)
		return
	}
	if target.Headers != nil {
		req.Header = target.Headers.Clone()
	}
	for _, h := range []string{"Range", "If-Range", "If-None-Match", "If-Modified-Since"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "原文件中转连接失败", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, resp.Body)
	}
}

// ProbeTarget performs a bounded 1-byte Range GET to verify upstream playability without downloading the file.
func ProbeTarget(ctx context.Context, target cloud.PlaybackTarget) ProbeResult {
	started := time.Now()
	res := ProbeResult{Mode: target.Mode}
	client := SafeMediaClient()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.URL, nil)
	if err != nil {
		res.Error = "下载地址无效"
		res.Millis = time.Since(started).Milliseconds()
		return res
	}
	if target.Headers != nil {
		req.Header = target.Headers.Clone()
	}
	req.Header.Set("Range", "bytes=0-0")
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	res.Millis = time.Since(started).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	res.Status = resp.StatusCode
	res.ContentType = resp.Header.Get("Content-Type")
	res.Length = resp.ContentLength
	res.OK = resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent
	if !res.OK {
		res.Error = "上游返回非 200/206 状态码"
	}
	return res
}
