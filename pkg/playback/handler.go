package playback

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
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

// PlayEvent records one playback / 302 redirect / Range proxy request outcome.
type PlayEvent struct {
	MediaID    string
	MediaName  string
	AccountID  string
	Path       string
	Method     string
	Mode       string
	Outcome    string // "redirected" | "proxied" | "metadata" | "failed"
	CacheHit   bool
	HTTPStatus int
	Millis     int64
	ClientIP   string
	UserAgent  string
	Error      string
}

// Service implements signed /play/{id}?k={sig} 302 redirect, bounded HEAD, Range proxy, and probe diagnostics.
type Service struct {
	PlayKey []byte
	Store   MediaLookup
	Clouds  cloud.Clouds
	Cache   *Cache
	OnEvent func(PlayEvent)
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
	start := time.Now()
	emit := func(ev PlayEvent) {
		if s.OnEvent == nil {
			return
		}
		ev.MediaID = id
		ev.Method = r.Method
		ev.Millis = time.Since(start).Milliseconds()
		ev.ClientIP = requestClientIP(r)
		ev.UserAgent = r.UserAgent()
		s.OnEvent(ev)
	}

	if !VerifySignature(s.PlayKey, id, r.URL.Query().Get("k")) {
		http.Error(w, "播放链接签名无效", http.StatusForbidden)
		emit(PlayEvent{Outcome: "failed", HTTPStatus: http.StatusForbidden, Error: "播放链接签名无效"})
		return
	}
	m, err := s.Store.Media(id)
	if err != nil {
		http.Error(w, "媒体索引不存在", http.StatusNotFound)
		emit(PlayEvent{Outcome: "failed", HTTPStatus: http.StatusNotFound, Error: "媒体索引不存在"})
		return
	}
	ctx := cloud.WithPan115UserAgent(r.Context(), r.UserAgent())
	target, cacheHit, err := s.Resolve(ctx, m, false)
	if err != nil {
		http.Error(w, "播放地址获取失败，请稍后重试或运行取流自检", http.StatusBadGateway)
		emit(PlayEvent{
			MediaName:  m.Name,
			AccountID:  m.Account,
			Path:       m.Path,
			Outcome:    "failed",
			CacheHit:   cacheHit,
			HTTPStatus: http.StatusBadGateway,
			Error:      err.Error(),
		})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-YoMovie-Mode", target.Mode)
	if target.Mode == "proxy-required" {
		http.Error(w, "此账号的原文件地址需要配套请求头；请在账号设置允许服务器中转", http.StatusConflict)
		emit(PlayEvent{
			MediaName:  m.Name,
			AccountID:  m.Account,
			Path:       m.Path,
			Mode:       target.Mode,
			Outcome:    "failed",
			CacheHit:   cacheHit,
			HTTPStatus: http.StatusConflict,
			Error:      "需要服务器中转但账号未开启",
		})
		return
	}
	if target.Mode == "302" {
		if r.Method == http.MethodHead {
			ok := s.serveHead(w, r, target, m.Size)
			outcome, code, errMsg := "metadata", http.StatusOK, ""
			if !ok {
				outcome, code, errMsg = "failed", http.StatusBadGateway, "HEAD 预检失败"
			}
			emit(PlayEvent{
				MediaName:  m.Name,
				AccountID:  m.Account,
				Path:       m.Path,
				Mode:       "302",
				Outcome:    outcome,
				CacheHit:   cacheHit,
				HTTPStatus: code,
				Error:      errMsg,
			})
			return
		}
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusFound)
		emit(PlayEvent{
			MediaName:  m.Name,
			AccountID:  m.Account,
			Path:       m.Path,
			Mode:       "302",
			Outcome:    "redirected",
			CacheHit:   cacheHit,
			HTTPStatus: http.StatusFound,
		})
		return
	}
	status, errMsg := s.serveProxy(w, r, target)
	outcome := "proxied"
	if status >= 400 || errMsg != "" {
		outcome = "failed"
	}
	emit(PlayEvent{
		MediaName:  m.Name,
		AccountID:  m.Account,
		Path:       m.Path,
		Mode:       target.Mode,
		Outcome:    outcome,
		CacheHit:   cacheHit,
		HTTPStatus: status,
		Error:      errMsg,
	})
}

func requestClientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if parts := strings.Split(xff, ","); len(parts) > 0 {
			return strings.TrimSpace(parts[0])
		}
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (s *Service) serveHead(w http.ResponseWriter, r *http.Request, target cloud.PlaybackTarget, fallbackSize int64) bool {
	probe := ProbeTarget(r.Context(), target)
	if !probe.OK {
		http.Error(w, "HEAD 预检失败", http.StatusBadGateway)
		return false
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
	return true
}

func (s *Service) serveProxy(w http.ResponseWriter, r *http.Request, target cloud.PlaybackTarget) (int, string) {
	client := SafeMediaClient()
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target.URL, nil)
	if err != nil {
		http.Error(w, "下载地址无效", http.StatusBadGateway)
		return http.StatusBadGateway, "下载地址无效"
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
		return http.StatusBadGateway, "原文件中转连接失败: " + err.Error()
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	var copyErr error
	if r.Method != http.MethodHead {
		_, copyErr = io.Copy(w, resp.Body)
	}
	if resp.StatusCode >= 400 {
		return resp.StatusCode, fmt.Sprintf("上游中转返回 HTTP %d", resp.StatusCode)
	}
	if copyErr != nil && r.Context().Err() == nil {
		return http.StatusBadGateway, "中转传输中断: " + copyErr.Error()
	}
	return resp.StatusCode, ""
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
