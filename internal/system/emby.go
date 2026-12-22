package system

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

// MediaServerConfig represents an enabled media server entry from settings.
type MediaServerConfig struct {
	Name          string
	Type          string
	Host          string
	PlayHost      string
	APIKey        string
	SyncLibraries []string
}

// MediaServerStatistic holds real counts reported by a configured Emby/Jellyfin server.
type MediaServerStatistic struct {
	MovieCount   int
	TVCount      int
	EpisodeCount int
	UserCount    int
}

type embyCacheEntry struct {
	fetchedAt time.Time
	stat      MediaServerStatistic
	ok        bool
}

var (
	embyStatMu    sync.Mutex
	embyStatCache = map[string]embyCacheEntry{}
)

func (s *Service) configuredMediaServers(ctx context.Context) []MediaServerConfig {
	if s == nil || s.store == nil {
		return nil
	}
	var out []MediaServerConfig
	hasModernConfig := false
	if raw, ok, _ := s.store.GetSetting(ctx, "MediaServers"); ok && strings.TrimSpace(raw) != "" {
		var list []struct {
			Name          string   `json:"name"`
			Type          string   `json:"type"`
			Enabled       *bool    `json:"enabled"`
			SyncLibraries []string `json:"sync_libraries"`
			Config        struct {
				Host     string `json:"host"`
				PlayHost string `json:"play_host"`
				APIKey   string `json:"apikey"`
			} `json:"config"`
		}
		if json.Unmarshal([]byte(raw), &list) == nil && len(list) > 0 {
			hasModernConfig = true
			for _, item := range list {
				if item.Enabled != nil && !*item.Enabled {
					continue
				}
				host := normalizeServerURL(item.Config.Host)
				if host == "" {
					continue
				}
				playHost := normalizeServerURL(item.Config.PlayHost)
				if playHost == "" {
					playHost = host
				}
				name := strings.TrimSpace(item.Name)
				if name == "" {
					name = "Emby"
				}
				stype := strings.ToLower(strings.TrimSpace(item.Type))
				if stype == "" {
					stype = "emby"
				}
				out = append(out, MediaServerConfig{
					Name:          name,
					Type:          stype,
					Host:          host,
					PlayHost:      playHost,
					APIKey:        strings.TrimSpace(item.Config.APIKey),
					SyncLibraries: item.SyncLibraries,
				})
			}
		}
	}
	if len(out) == 0 && !hasModernConfig {
		host, ok, _ := s.store.GetSetting(ctx, "EMBY_HOST")
		host = normalizeServerURL(host)
		if ok && host != "" {
			apiKey, _, _ := s.store.GetSetting(ctx, "EMBY_API_KEY")
			playHost, _, _ := s.store.GetSetting(ctx, "EMBY_PLAY_HOST")
			playHost = normalizeServerURL(playHost)
			if playHost == "" {
				playHost = host
			}
			out = append(out, MediaServerConfig{
				Name:          "Emby",
				Type:          "emby",
				Host:          host,
				PlayHost:      playHost,
				APIKey:        strings.TrimSpace(apiKey),
				SyncLibraries: []string{"all"},
			})
		}
	}
	return out
}

func normalizeServerURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	return strings.TrimRight(s, "/")
}

func (s *Service) findMediaServer(ctx context.Context, name string) (MediaServerConfig, bool) {
	servers := s.configuredMediaServers(ctx)
	if len(servers) == 0 {
		return MediaServerConfig{}, false
	}
	target := strings.TrimSpace(name)
	if target != "" {
		for _, srv := range servers {
			if strings.EqualFold(srv.Name, target) {
				return srv, true
			}
		}
	}
	return servers[0], true
}

func normalizedOrigin(u *url.URL) string {
	if u == nil {
		return ""
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if scheme == "" || host == "" {
		return ""
	}
	port := strings.TrimSpace(u.Port())
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return scheme + "://" + host + ":" + port
}

func (s *Service) matchConfiguredMediaServerByURL(ctx context.Context, target *url.URL) (MediaServerConfig, bool) {
	wantOrigin := normalizedOrigin(target)
	if wantOrigin == "" {
		return MediaServerConfig{}, false
	}
	for _, srv := range s.configuredMediaServers(ctx) {
		for _, candidate := range []string{srv.Host, srv.PlayHost} {
			if cu, err := url.Parse(candidate); err == nil && normalizedOrigin(cu) == wantOrigin {
				return srv, true
			}
		}
	}
	return MediaServerConfig{}, false
}

func (c MediaServerConfig) apiPrefix() string {
	if c.Type == "jellyfin" {
		return ""
	}
	return "/emby"
}

func (c MediaServerConfig) getJSON(ctx context.Context, endpoint string, out any) error {
	if c.Host == "" || c.APIKey == "" {
		return fmt.Errorf("media server host or apikey missing")
	}
	fullURL := c.Host + c.apiPrefix() + endpoint
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Emby-Token", c.APIKey)
	req.Header.Set("Accept", "application/json")

	origin := normalizedOrigin(req.URL)
	client := &http.Client{
		Timeout: 6 * time.Second,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 3 || normalizedOrigin(next.URL) != origin {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("emby status %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c MediaServerConfig) imageURL(itemID, primaryTag string, maxWidth int) string {
	if strings.TrimSpace(itemID) == "" {
		return ""
	}
	if maxWidth <= 0 {
		maxWidth = 500
	}
	u := fmt.Sprintf("%s%s/Items/%s/Images/Primary?maxWidth=%d&quality=82", c.Host, c.apiPrefix(), url.PathEscape(itemID), maxWidth)
	if strings.TrimSpace(primaryTag) != "" {
		u += "&tag=" + url.QueryEscape(primaryTag)
	}
	return u
}

func (c MediaServerConfig) itemLink(itemID, serverID string) string {
	if c.PlayHost == "" || itemID == "" {
		return ""
	}
	if c.Type == "jellyfin" {
		if serverID != "" {
			return fmt.Sprintf("%s/web/index.html#!/details?id=%s&serverId=%s", c.PlayHost, url.QueryEscape(itemID), url.QueryEscape(serverID))
		}
		return fmt.Sprintf("%s/web/index.html#!/details?id=%s", c.PlayHost, url.QueryEscape(itemID))
	}
	if serverID != "" {
		return fmt.Sprintf("%s/web/index.html#!/item?id=%s&serverId=%s", c.PlayHost, url.QueryEscape(itemID), url.QueryEscape(serverID))
	}
	return fmt.Sprintf("%s/web/index.html#!/item?id=%s", c.PlayHost, url.QueryEscape(itemID))
}

func (c MediaServerConfig) libraryLink(itemID, serverID string) string {
	if c.PlayHost == "" || itemID == "" {
		return ""
	}
	if c.Type == "jellyfin" {
		return fmt.Sprintf("%s/web/index.html#!/list.html?parentId=%s&serverId=%s", c.PlayHost, url.QueryEscape(itemID), url.QueryEscape(serverID))
	}
	return fmt.Sprintf("%s/web/index.html#!/videos?serverId=%s&parentId=%s", c.PlayHost, url.QueryEscape(serverID), url.QueryEscape(itemID))
}

type embyUser struct {
	ID     string `json:"Id"`
	Name   string `json:"Name"`
	Policy struct {
		IsAdministrator bool `json:"IsAdministrator"`
	} `json:"Policy"`
}

func (c MediaServerConfig) fetchPrimaryUserAndCount(ctx context.Context) (userID string, count int, err error) {
	var users []embyUser
	if err := c.getJSON(ctx, "/Users", &users); err != nil {
		return "", 0, err
	}
	if len(users) == 0 {
		return "", 0, fmt.Errorf("no emby users")
	}
	for _, u := range users {
		if u.Policy.IsAdministrator && u.ID != "" {
			return u.ID, len(users), nil
		}
	}
	return users[0].ID, len(users), nil
}

func (c MediaServerConfig) fetchServerID(ctx context.Context) string {
	var info struct {
		ID string `json:"Id"`
	}
	if err := c.getJSON(ctx, "/System/Info", &info); err == nil {
		return info.ID
	}
	return ""
}

// QueryMediaServerJSON performs an authenticated read-only GET against the primary Emby/Jellyfin server.
// Only relative API paths starting with a single "/" without path traversal are accepted.
func (s *Service) QueryMediaServerJSON(ctx context.Context, endpoint string) (any, error) {
	ep, err := validateMediaServerEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	srv, ok := s.findMediaServer(ctx, "")
	if !ok || srv.APIKey == "" {
		return nil, fmt.Errorf("未配置 Emby / Jellyfin 媒体服务器")
	}
	var out any
	if err := srv.getJSON(ctx, ep, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// PostMediaServerJSON performs an authenticated JSON POST against the primary Emby/Jellyfin server
// for permission-gated scripts (e.g. metadata/tags/collections localization) without exposing API keys.
func (s *Service) PostMediaServerJSON(ctx context.Context, endpoint string, body any) (any, error) {
	ep, err := validateMediaServerEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	srv, ok := s.findMediaServer(ctx, "")
	if !ok || srv.APIKey == "" {
		return nil, fmt.Errorf("未配置 Emby / Jellyfin 媒体服务器")
	}
	var payload []byte
	if body != nil {
		b, merr := json.Marshal(body)
		if merr != nil {
			return nil, fmt.Errorf("请求体 JSON 序列化失败: %w", merr)
		}
		payload = b
	}
	fullURL := srv.Host + srv.apiPrefix() + ep
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Emby-Token", srv.APIKey)
	req.Header.Set("Accept", "application/json")
	if len(payload) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	origin := normalizedOrigin(req.URL)
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 3 || normalizedOrigin(next.URL) != origin {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("emby post status %d", resp.StatusCode)
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return map[string]any{"ok": true, "status": resp.StatusCode}, nil
	}
	var out any
	if err := json.Unmarshal(trimmed, &out); err != nil {
		return map[string]any{"ok": true, "status": resp.StatusCode, "text": string(trimmed)}, nil
	}
	return out, nil
}

func validateMediaServerEndpoint(endpoint string) (string, error) {
	ep := strings.TrimSpace(endpoint)
	if !strings.HasPrefix(ep, "/") || strings.HasPrefix(ep, "//") || strings.ContainsAny(ep, "\r\n") || strings.Contains(ep, "..") {
		return "", fmt.Errorf("仅允许以单个 / 开头的合法相对路径")
	}
	return ep, nil
}

// FetchMediaServerStatistic returns live movie/tv/episode/user counts from the first enabled Emby/Jellyfin server.
func (s *Service) FetchMediaServerStatistic(ctx context.Context) (MediaServerStatistic, bool) {
	srv, ok := s.findMediaServer(ctx, "")
	if !ok || srv.APIKey == "" {
		return MediaServerStatistic{}, false
	}
	cacheKey := srv.Host + "|" + srv.Name
	embyStatMu.Lock()
	if cached, hit := embyStatCache[cacheKey]; hit && time.Since(cached.fetchedAt) < 45*time.Second {
		embyStatMu.Unlock()
		return cached.stat, cached.ok
	}
	embyStatMu.Unlock()

	var counts struct {
		MovieCount   int `json:"MovieCount"`
		SeriesCount  int `json:"SeriesCount"`
		EpisodeCount int `json:"EpisodeCount"`
	}
	if err := srv.getJSON(ctx, "/Items/Counts", &counts); err != nil {
		if ctx.Err() == nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			embyStatMu.Lock()
			embyStatCache[cacheKey] = embyCacheEntry{fetchedAt: time.Now(), ok: false}
			embyStatMu.Unlock()
		}
		return MediaServerStatistic{}, false
	}
	_, userCnt, _ := srv.fetchPrimaryUserAndCount(ctx)
	if userCnt <= 0 {
		userCnt = 1
	}
	stat := MediaServerStatistic{
		MovieCount:   counts.MovieCount,
		TVCount:      counts.SeriesCount,
		EpisodeCount: counts.EpisodeCount,
		UserCount:    userCnt,
	}
	embyStatMu.Lock()
	embyStatCache[cacheKey] = embyCacheEntry{fetchedAt: time.Now(), stat: stat, ok: true}
	embyStatMu.Unlock()
	return stat, true
}

func (s *Service) handleMediaServerPlay(w http.ResponseWriter, r *http.Request) {
	itemID := strings.TrimSpace(r.PathValue("id"))
	if itemID == "" {
		httpx.Fail(w, http.StatusBadRequest, "缺少媒体条目 ID")
		return
	}
	serverName := strings.TrimSpace(r.URL.Query().Get("server"))
	srv, ok := s.findMediaServer(r.Context(), serverName)
	if !ok {
		httpx.Fail(w, http.StatusNotFound, "未配置可用的媒体服务器")
		return
	}
	playHost := strings.TrimRight(strings.TrimSpace(srv.PlayHost), "/")
	if playHost == "" {
		playHost = strings.TrimRight(strings.TrimSpace(srv.Host), "/")
	}
	serverID := ""
	var pubInfo struct {
		ID string `json:"Id"`
	}
	if srv.getJSON(r.Context(), "/System/Info/Public", &pubInfo) == nil {
		serverID = strings.TrimSpace(pubInfo.ID)
	}
	serverType := strings.ToLower(strings.TrimSpace(srv.Type))
	if serverType == "" {
		serverType = "emby"
	}
	playURL := fmt.Sprintf("%s/web/index.html#!/item?id=%s", playHost, url.QueryEscape(itemID))
	if serverID != "" {
		playURL += "&serverId=" + url.QueryEscape(serverID)
	}
	httpx.OK(w, map[string]any{
		"item_id":     itemID,
		"server_id":   serverID,
		"server_type": serverType,
		"url":         playURL,
	})
}
