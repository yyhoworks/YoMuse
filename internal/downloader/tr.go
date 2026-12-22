package downloader

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DownloaderEndpoint describes one enabled qBittorrent or Transmission downloader instance.
type DownloaderEndpoint struct {
	Name    string `json:"name"`
	Type    string `json:"type"` // "qbittorrent" | "transmission"
	Host    string `json:"host"`
	User    string `json:"-"`
	Pass    string `json:"-"`
	Default bool   `json:"default"`
}

// ListConfiguredDownloaders returns all enabled qBittorrent and Transmission instances
// from settings["Downloaders"] with legacy QB_HOST / TR_HOST fallbacks.
func (s *Service) ListConfiguredDownloaders(ctx context.Context) []DownloaderEndpoint {
	var out []DownloaderEndpoint
	seen := map[string]bool{}
	add := func(ep DownloaderEndpoint) {
		ep.Type = strings.ToLower(strings.TrimSpace(ep.Type))
		ep.Host = strings.TrimRight(strings.TrimSpace(ep.Host), "/")
		if ep.Host == "" || (ep.Type != "qbittorrent" && ep.Type != "transmission") {
			return
		}
		if !strings.Contains(ep.Host, "://") {
			ep.Host = "http://" + ep.Host
		}
		if strings.TrimSpace(ep.Name) == "" {
			if ep.Type == "transmission" {
				ep.Name = "Transmission"
			} else {
				ep.Name = "qBittorrent"
			}
		}
		key := ep.Type + "|" + strings.ToLower(ep.Host)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, ep)
	}

	if s.store != nil {
		if raw, ok, _ := s.store.GetSetting(ctx, "Downloaders"); ok && strings.TrimSpace(raw) != "" {
			var dls []struct {
				Name    string         `json:"name"`
				Type    string         `json:"type"`
				Enabled bool           `json:"enabled"`
				Default bool           `json:"default"`
				Config  map[string]any `json:"config"`
			}
			if json.Unmarshal([]byte(raw), &dls) == nil {
				for _, d := range dls {
					if !d.Enabled {
						continue
					}
					h, _ := d.Config["host"].(string)
					u, _ := d.Config["username"].(string)
					p, _ := d.Config["password"].(string)
					if strings.TrimSpace(h) != "" {
						add(DownloaderEndpoint{
							Name:    strings.TrimSpace(d.Name),
							Type:    d.Type,
							Host:    h,
							User:    strings.TrimSpace(u),
							Pass:    p,
							Default: d.Default,
						})
					}
				}
			}
		}
		// Legacy QB_HOST fallback
		if h, ok, _ := s.store.GetSetting(ctx, "QB_HOST"); ok && strings.TrimSpace(h) != "" {
			u, _, _ := s.store.GetSetting(ctx, "QB_USER")
			p, _, _ := s.store.GetSetting(ctx, "QB_PASSWORD")
			add(DownloaderEndpoint{Name: "qBittorrent", Type: "qbittorrent", Host: h, User: u, Pass: p, Default: len(out) == 0})
		}
		// Optional TR_HOST fallback
		if h, ok, _ := s.store.GetSetting(ctx, "TR_HOST"); ok && strings.TrimSpace(h) != "" {
			u, _, _ := s.store.GetSetting(ctx, "TR_USER")
			p, _, _ := s.store.GetSetting(ctx, "TR_PASSWORD")
			add(DownloaderEndpoint{Name: "Transmission", Type: "transmission", Host: h, User: u, Pass: p, Default: len(out) == 0})
		}
	}
	return out
}

// ---------- Transmission RPC Client ----------

type trTracker struct {
	ID       int    `json:"id"`
	Tier     int    `json:"tier"`
	Announce string `json:"announce"`
}

type trFile struct {
	Name   string `json:"name"`
	Length int64  `json:"length"`
}

type trTorrent struct {
	ID          int         `json:"id"`
	HashString  string      `json:"hashString"`
	Name        string      `json:"name"`
	DownloadDir string      `json:"downloadDir"`
	Status      int         `json:"status"`
	Labels      []string    `json:"labels"`
	Files       []trFile    `json:"files"`
	Trackers    []trTracker `json:"trackers"`
}

type trClient struct {
	endpoint string
	user     string
	pass     string
	client   *http.Client

	mu        sync.Mutex
	sessionID string
}

func newTRClient(ep DownloaderEndpoint, transport http.RoundTripper) *trClient {
	rpcURL := strings.TrimRight(strings.TrimSpace(ep.Host), "/")
	if !strings.HasSuffix(strings.ToLower(rpcURL), "/transmission/rpc") {
		rpcURL += "/transmission/rpc"
	}
	return &trClient{
		endpoint: rpcURL,
		user:     ep.User,
		pass:     ep.Pass,
		client:   &http.Client{Timeout: 20 * time.Second, Transport: transport},
	}
}

func (c *trClient) call(ctx context.Context, method string, arguments map[string]any, out any) error {
	payload, err := json.Marshal(map[string]any{
		"method":    method,
		"arguments": arguments,
	})
	if err != nil {
		return err
	}

	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		if c.user != "" || c.pass != "" {
			req.SetBasicAuth(c.user, c.pass)
		}
		c.mu.Lock()
		sid := c.sessionID
		c.mu.Unlock()
		if sid != "" {
			req.Header.Set("X-Transmission-Session-Id", sid)
		}

		resp, err := c.client.Do(req)
		if err != nil {
			return err
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		_ = resp.Body.Close()
		if rerr != nil {
			return rerr
		}
		if resp.StatusCode == http.StatusConflict {
			nextSID := strings.TrimSpace(resp.Header.Get("X-Transmission-Session-Id"))
			if nextSID == "" {
				return errors.New("Transmission 409 响应缺少 X-Transmission-Session-Id")
			}
			c.mu.Lock()
			c.sessionID = nextSID
			c.mu.Unlock()
			continue
		}
		if resp.StatusCode == http.StatusUnauthorized {
			return errors.New("Transmission 认证失败 (HTTP 401)")
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("Transmission RPC HTTP %d", resp.StatusCode)
		}
		var env struct {
			Result    string          `json:"result"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			return err
		}
		if env.Result != "success" {
			return fmt.Errorf("Transmission RPC %s 失败: %s", method, env.Result)
		}
		if out != nil && len(env.Arguments) > 0 {
			return json.Unmarshal(env.Arguments, out)
		}
		return nil
	}
	return errors.New("Transmission Session 握手失败")
}

func (c *trClient) listTorrents(ctx context.Context, withFiles bool) ([]trTorrent, error) {
	fields := []string{"id", "hashString", "name", "downloadDir", "status", "labels", "trackers"}
	if withFiles {
		fields = append(fields, "files")
	}
	var resp struct {
		Torrents []trTorrent `json:"torrents"`
	}
	if err := c.call(ctx, "torrent-get", map[string]any{"fields": fields}, &resp); err != nil {
		return nil, err
	}
	return resp.Torrents, nil
}

func (c *trClient) sessionRPCVersion(ctx context.Context) int {
	var resp struct {
		RPCVersion int `json:"rpc-version"`
	}
	if err := c.call(ctx, "session-get", map[string]any{"fields": []string{"rpc-version"}}, &resp); err != nil {
		return 0
	}
	return resp.RPCVersion
}

func (c *trClient) setTrackerList(ctx context.Context, torrentID int, trackerList string) error {
	return c.call(ctx, "torrent-set", map[string]any{
		"ids":         []int{torrentID},
		"trackerList": trackerList,
	}, nil)
}

func (c *trClient) replaceTracker(ctx context.Context, torrentID, trackerID int, newURL string) error {
	return c.call(ctx, "torrent-set", map[string]any{
		"ids":            []int{torrentID},
		"trackerReplace": [][]any{{trackerID, newURL}},
	}, nil)
}

func (c *trClient) stopTorrents(ctx context.Context, hashes []string) error {
	if len(hashes) == 0 {
		return nil
	}
	return c.call(ctx, "torrent-stop", map[string]any{"ids": hashes}, nil)
}

func (c *trClient) removeTorrents(ctx context.Context, hashes []string, deleteLocalData bool) error {
	if len(hashes) == 0 {
		return nil
	}
	return c.call(ctx, "torrent-remove", map[string]any{
		"ids":               hashes,
		"delete-local-data": deleteLocalData,
	}, nil)
}

// ---------- Ephemeral per-endpoint qBittorrent client (supports multi-QB cleanly) ----------

type qbEndpointClient struct {
	host   string
	user   string
	pass   string
	client *http.Client
}

func newQBEndpointClient(ep DownloaderEndpoint, transport http.RoundTripper) *qbEndpointClient {
	jar, _ := cookiejar.New(nil)
	return &qbEndpointClient{
		host:   strings.TrimRight(ep.Host, "/"),
		user:   ep.User,
		pass:   ep.Pass,
		client: &http.Client{Timeout: 20 * time.Second, Jar: jar, Transport: transport},
	}
}

func (q *qbEndpointClient) login(ctx context.Context) error {
	form := url.Values{"username": {q.user}, "password": {q.pass}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.host+"/api/v2/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := q.client.Do(req)
	if err != nil {
		return err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.Contains(strings.ToLower(string(body)), "fails") {
		return fmt.Errorf("qBittorrent 认证失败 (HTTP %d)", resp.StatusCode)
	}
	return nil
}

func (q *qbEndpointClient) listTorrents(ctx context.Context) ([]Torrent, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.host+"/api/v2/torrents/info", nil)
	if err != nil {
		return nil, err
	}
	resp, err := q.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qBittorrent torrents/info HTTP %d", resp.StatusCode)
	}
	var list []Torrent
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&list); err != nil {
		return nil, err
	}
	return list, nil
}

func (q *qbEndpointClient) listTrackers(ctx context.Context, hash string) ([]TrackerDetail, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.host+"/api/v2/torrents/trackers?hash="+url.QueryEscape(hash), nil)
	if err != nil {
		return nil, err
	}
	resp, err := q.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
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
		out = append(out, it)
	}
	return out, nil
}

func (q *qbEndpointClient) editTracker(ctx context.Context, hash, origURL, newURL string) error {
	form := url.Values{"hash": {hash}, "origUrl": {origURL}, "newUrl": {newURL}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.host+"/api/v2/torrents/editTracker", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := q.client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("editTracker HTTP %d", resp.StatusCode)
	}
	return nil
}

type qbFileEntry struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (q *qbEndpointClient) listFiles(ctx context.Context, hash string) ([]qbFileEntry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.host+"/api/v2/torrents/files?hash="+url.QueryEscape(hash), nil)
	if err != nil {
		return nil, err
	}
	resp, err := q.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qBittorrent files HTTP %d", resp.StatusCode)
	}
	var files []qbFileEntry
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&files); err != nil {
		return nil, err
	}
	return files, nil
}

func (q *qbEndpointClient) pauseTorrents(ctx context.Context, hashes []string) error {
	if len(hashes) == 0 {
		return nil
	}
	form := url.Values{"hashes": {strings.Join(hashes, "|")}}
	for _, ep := range []string{"/api/v2/torrents/stop", "/api/v2/torrents/pause"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.host+ep, strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := q.client.Do(req)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("qBittorrent pause HTTP %d", resp.StatusCode)
		}
		return nil
	}
	return errors.New("qBittorrent 暂停接口不可用")
}

func (q *qbEndpointClient) deleteTorrents(ctx context.Context, hashes []string, deleteFiles bool) error {
	if len(hashes) == 0 {
		return nil
	}
	df := "false"
	if deleteFiles {
		df = "true"
	}
	form := url.Values{"hashes": {strings.Join(hashes, "|")}, "deleteFiles": {df}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.host+"/api/v2/torrents/delete", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := q.client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("qBittorrent delete HTTP %d", resp.StatusCode)
	}
	return nil
}

func joinCleanSlash(base, rel string) string {
	b := strings.ReplaceAll(strings.TrimSpace(base), "\\", "/")
	r := strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/")
	if b == "" {
		return filepath.ToSlash(filepath.Clean(r))
	}
	return filepath.ToSlash(filepath.Clean(strings.TrimRight(b, "/") + "/" + strings.TrimLeft(r, "/")))
}
