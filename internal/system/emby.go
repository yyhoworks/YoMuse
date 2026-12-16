package system

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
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

func mapEmbyCollectionType(ct string) string {
	switch strings.ToLower(strings.TrimSpace(ct)) {
	case "movies":
		return "电影"
	case "tvshows":
		return "电视剧"
	case "music":
		return "音乐"
	default:
		return "未知"
	}
}

func mapEmbyItemType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "movie":
		return "电影"
	case "series", "episode", "season":
		return "电视剧"
	default:
		return "其他"
	}
}

func (c MediaServerConfig) allowsLibrary(libID, libName string) bool {
	if len(c.SyncLibraries) == 0 {
		return true
	}
	for _, entry := range c.SyncLibraries {
		e := strings.TrimSpace(entry)
		if e == "" || strings.EqualFold(e, "all") {
			return true
		}
		if strings.EqualFold(e, libID) || strings.EqualFold(e, libName) {
			return true
		}
	}
	return false
}

func (s *Service) handleMediaServerLibrary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	srv, ok := s.findMediaServer(ctx, r.URL.Query().Get("server"))
	if !ok || srv.APIKey == "" {
		httpx.OK(w, []any{})
		return
	}
	userID, _, err := srv.fetchPrimaryUserAndCount(ctx)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, "无法连接媒体服务器")
		return
	}
	serverID := srv.fetchServerID(ctx)

	var viewsResp struct {
		Items []struct {
			ID             string            `json:"Id"`
			Name           string            `json:"Name"`
			CollectionType string            `json:"CollectionType"`
			Path           string            `json:"Path"`
			ImageTags      map[string]string `json:"ImageTags"`
		} `json:"Items"`
	}
	if err := srv.getJSON(ctx, fmt.Sprintf("/Users/%s/Views", url.PathEscape(userID)), &viewsResp); err != nil {
		httpx.Fail(w, http.StatusBadGateway, "获取媒体库列表失败")
		return
	}

	// Configuration requests pass ?server=<name> to populate the full library picker.
	includeAllLibraries := strings.TrimSpace(r.URL.Query().Get("server")) != ""
	out := make([]map[string]any, 0, len(viewsResp.Items))
	for _, v := range viewsResp.Items {
		ct := strings.ToLower(strings.TrimSpace(v.CollectionType))
		if ct == "playlists" || ct == "boxsets" || ct == "music" {
			continue
		}
		if !includeAllLibraries && !srv.allowsLibrary(v.ID, v.Name) {
			continue
		}
		itemCount := -1
		var countResp struct {
			TotalRecordCount int `json:"TotalRecordCount"`
			Items            []struct {
				ID        string            `json:"Id"`
				ImageTags map[string]string `json:"ImageTags"`
			} `json:"Items"`
		}
		q := fmt.Sprintf(
			"/Users/%s/Items?ParentId=%s&Recursive=true&IncludeItemTypes=Movie,Series&SortBy=DateCreated&SortOrder=Descending&Limit=4",
			url.PathEscape(userID), url.QueryEscape(v.ID),
		)
		var imageList []string
		if srv.getJSON(ctx, q, &countResp) == nil {
			itemCount = countResp.TotalRecordCount
			for _, it := range countResp.Items {
				if tag := it.ImageTags["Primary"]; tag != "" {
					imageList = append(imageList, srv.imageURL(it.ID, tag, 320))
				}
			}
		}

		primaryImg := ""
		if tag := v.ImageTags["Primary"]; tag != "" {
			primaryImg = srv.imageURL(v.ID, tag, 640)
		}
		entry := map[string]any{
			"id":          v.ID,
			"item_id":     v.ID,
			"server":      srv.Name,
			"server_id":   serverID,
			"name":        v.Name,
			"path":        v.Path,
			"type":        mapEmbyCollectionType(v.CollectionType),
			"image":       primaryImg,
			"image_list":  imageList,
			"link":        srv.libraryLink(v.ID, serverID),
			"server_type": srv.Type,
		}
		if itemCount >= 0 {
			entry["item_count"] = itemCount
		}
		out = append(out, entry)
	}
	httpx.OK(w, out)
}

func (s *Service) handleMediaServerLatest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	srv, ok := s.findMediaServer(ctx, r.URL.Query().Get("server"))
	if !ok || srv.APIKey == "" {
		httpx.OK(w, []any{})
		return
	}
	limit := 16
	if raw := strings.TrimSpace(r.URL.Query().Get("count")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 40 {
			limit = n
		}
	}
	userID, _, err := srv.fetchPrimaryUserAndCount(ctx)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, "无法连接媒体服务器")
		return
	}
	serverID := srv.fetchServerID(ctx)

	var items []struct {
		ID                    string            `json:"Id"`
		Name                  string            `json:"Name"`
		Type                  string            `json:"Type"`
		SeriesID              string            `json:"SeriesId"`
		SeriesName            string            `json:"SeriesName"`
		SeriesPrimaryImageTag string            `json:"SeriesPrimaryImageTag"`
		ParentIndexNumber     int               `json:"ParentIndexNumber"`
		IndexNumber           int               `json:"IndexNumber"`
		ProductionYear        int               `json:"ProductionYear"`
		CommunityRating       float64           `json:"CommunityRating"`
		ImageTags             map[string]string `json:"ImageTags"`
	}
	endpoint := fmt.Sprintf(
		"/Users/%s/Items/Latest?Limit=%d&Fields=ProductionYear,CommunityRating,DateCreated&IncludeItemTypes=Movie,Series,Episode&GroupItems=true",
		url.PathEscape(userID), limit,
	)
	if err := srv.getJSON(ctx, endpoint, &items); err != nil {
		httpx.Fail(w, http.StatusBadGateway, "获取最近添加失败")
		return
	}

	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		title := it.Name
		subtitle := ""
		imgItemID := it.ID
		imgTag := it.ImageTags["Primary"]

		if strings.EqualFold(it.Type, "Episode") && it.SeriesName != "" {
			title = it.SeriesName
			if it.ParentIndexNumber > 0 && it.IndexNumber > 0 {
				subtitle = fmt.Sprintf("S%02dE%02d · %s", it.ParentIndexNumber, it.IndexNumber, it.Name)
			} else {
				subtitle = it.Name
			}
			if it.SeriesID != "" {
				imgItemID = it.SeriesID
				imgTag = it.SeriesPrimaryImageTag
			}
		} else if it.ProductionYear > 0 {
			if it.CommunityRating > 0 {
				subtitle = fmt.Sprintf("%d · ★ %.1f", it.ProductionYear, it.CommunityRating)
			} else {
				subtitle = strconv.Itoa(it.ProductionYear)
			}
		}

		out = append(out, map[string]any{
			"id":          it.ID,
			"item_id":     it.ID,
			"server":      srv.Name,
			"server_id":   serverID,
			"title":       title,
			"subtitle":    subtitle,
			"year":        it.ProductionYear,
			"type":        mapEmbyItemType(it.Type),
			"image":       srv.imageURL(imgItemID, imgTag, 460),
			"link":        srv.itemLink(it.ID, serverID),
			"server_type": srv.Type,
		})
	}
	httpx.OK(w, out)
}

func (s *Service) handleMediaServerPlaying(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	srv, ok := s.findMediaServer(ctx, r.URL.Query().Get("server"))
	if !ok || srv.APIKey == "" {
		httpx.OK(w, []any{})
		return
	}
	serverID := srv.fetchServerID(ctx)

	var sessions []struct {
		UserName   string `json:"UserName"`
		DeviceName string `json:"DeviceName"`
		PlayState  struct {
			PositionTicks int64 `json:"PositionTicks"`
		} `json:"PlayState"`
		NowPlayingItem *struct {
			ID                    string            `json:"Id"`
			Name                  string            `json:"Name"`
			Type                  string            `json:"Type"`
			SeriesID              string            `json:"SeriesId"`
			SeriesName            string            `json:"SeriesName"`
			SeriesPrimaryImageTag string            `json:"SeriesPrimaryImageTag"`
			ParentIndexNumber     int               `json:"ParentIndexNumber"`
			IndexNumber           int               `json:"IndexNumber"`
			RunTimeTicks          int64             `json:"RunTimeTicks"`
			ProductionYear        int               `json:"ProductionYear"`
			ImageTags             map[string]string `json:"ImageTags"`
		} `json:"NowPlayingItem"`
	}
	if err := srv.getJSON(ctx, "/Sessions", &sessions); err != nil {
		httpx.Fail(w, http.StatusBadGateway, "获取正在播放会话失败")
		return
	}

	out := make([]map[string]any, 0, 4)
	for _, sess := range sessions {
		item := sess.NowPlayingItem
		if item == nil {
			continue
		}
		title := item.Name
		imgID := item.ID
		imgTag := item.ImageTags["Primary"]
		epTag := ""
		if strings.EqualFold(item.Type, "Episode") && item.SeriesName != "" {
			title = item.SeriesName
			if item.ParentIndexNumber > 0 && item.IndexNumber > 0 {
				epTag = fmt.Sprintf("S%02dE%02d", item.ParentIndexNumber, item.IndexNumber)
			}
			if item.SeriesID != "" {
				imgID = item.SeriesID
				imgTag = item.SeriesPrimaryImageTag
			}
		}
		parts := []string{}
		if epTag != "" {
			parts = append(parts, epTag)
		}
		if sess.UserName != "" {
			parts = append(parts, sess.UserName)
		}
		if sess.DeviceName != "" {
			parts = append(parts, sess.DeviceName)
		}
		percent := 0.0
		if item.RunTimeTicks > 0 && sess.PlayState.PositionTicks > 0 {
			percent = float64(sess.PlayState.PositionTicks) / float64(item.RunTimeTicks) * 100
			if percent > 100 {
				percent = 100
			}
		}
		out = append(out, map[string]any{
			"id":          item.ID,
			"item_id":     item.ID,
			"server":      srv.Name,
			"server_id":   serverID,
			"title":       title,
			"subtitle":    strings.Join(parts, " · "),
			"year":        item.ProductionYear,
			"type":        mapEmbyItemType(item.Type),
			"image":       srv.imageURL(imgID, imgTag, 460),
			"link":        srv.itemLink(item.ID, serverID),
			"percent":     percent,
			"server_type": srv.Type,
		})
	}
	httpx.OK(w, out)
}
