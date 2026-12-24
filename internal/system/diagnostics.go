package system

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
)

type netTestTarget struct {
	ID       string `json:"id"`
	Icon     string `json:"icon"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	UseProxy bool   `json:"-"`
}

func (s *Service) registerDiagnosticsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/system/nettest/targets", s.handleNetTestTargets)
	mux.HandleFunc("GET /api/v1/system/nettest", s.handleNetTest)
	mux.HandleFunc("GET /api/v1/system/modulelist", s.handleModuleList)
	mux.HandleFunc("GET /api/v1/system/moduletest/{id}", s.handleModuleTest)

	mux.HandleFunc("GET /api/v1/torrent/cache", s.handleGetTorrentCache)
	mux.HandleFunc("DELETE /api/v1/torrent/cache", s.handleClearTorrentCache)
	mux.HandleFunc("POST /api/v1/torrent/cache/refresh", s.handleRefreshTorrentCache)
	mux.HandleFunc("POST /api/v1/torrent/cache/reidentify/{domain}/{hash}", s.handleReidentifyTorrentCacheItem)
	mux.HandleFunc("DELETE /api/v1/torrent/cache/{domain}/{hash}", s.handleDeleteTorrentCacheItem)
	mux.HandleFunc("GET /api/v1/tmdb/cache", s.handleGetTmdbCache)
	mux.HandleFunc("DELETE /api/v1/tmdb/cache", s.handleClearTmdbCache)
	mux.HandleFunc("DELETE /api/v1/tmdb/cache/{key}", s.handleClearTmdbCache)
}

func (s *Service) buildNetTestTargets(ctx context.Context) []netTestTarget {
	tmdbAPI, _, _ := s.store.GetSetting(ctx, "TMDB_API_DOMAIN")
	tmdbAPI = strings.TrimSpace(tmdbAPI)
	if tmdbAPI == "" {
		tmdbAPI = "api.themoviedb.org"
	}
	tmdbImg, _, _ := s.store.GetSetting(ctx, "TMDB_IMAGE_DOMAIN")
	tmdbImg = strings.TrimSpace(tmdbImg)
	if tmdbImg == "" {
		tmdbImg = "image.tmdb.org"
	}
	targets := []netTestTarget{
		{ID: "tmdb_api", Icon: "tmdb", Name: "TMDB API", Address: "https://" + strings.TrimPrefix(strings.TrimPrefix(tmdbAPI, "https://"), "http://") + "/3/configuration", UseProxy: true},
		{ID: "tmdb_img", Icon: "tmdb", Name: "TMDB 图片源", Address: "https://" + strings.TrimPrefix(strings.TrimPrefix(tmdbImg, "https://"), "http://"), UseProxy: true},
		{ID: "douban", Icon: "douban", Name: "豆瓣片单", Address: "https://m.douban.com/", UseProxy: false},
		{ID: "bangumi", Icon: "bangumi", Name: "Bangumi", Address: "https://api.bgm.tv/v0/subjects/1", UseProxy: true},
		{ID: "telegram", Icon: "telegram", Name: "Telegram Bot API", Address: "https://api.telegram.org/", UseProxy: true},
	}
	if srvs := s.configuredMediaServers(ctx); len(srvs) > 0 && srvs[0].Host != "" {
		targets = append(targets, netTestTarget{
			ID:       "emby",
			Icon:     srvs[0].Type,
			Name:     srvs[0].Name + " 媒体服务器",
			Address:  srvs[0].Host + srvs[0].apiPrefix() + "/System/Ping",
			UseProxy: false,
		})
	}
	if qbHost, ok, _ := s.store.GetSetting(ctx, "QB_HOST"); ok && strings.TrimSpace(qbHost) != "" {
		targets = append(targets, netTestTarget{
			ID:       "qbittorrent",
			Icon:     "qbittorrent",
			Name:     "qBittorrent 下载器",
			Address:  strings.TrimRight(strings.TrimSpace(qbHost), "/") + "/api/v2/app/version",
			UseProxy: false,
		})
	}
	return targets
}

func (s *Service) handleNetTestTargets(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, s.buildNetTestTargets(r.Context()))
}

func (s *Service) probeHTTP(ctx context.Context, rawURL string, useProxy bool, headers map[string]string) (time.Duration, int, error) {
	proxyFunc := http.ProxyFromEnvironment
	if !useProxy {
		proxyFunc = nil
	} else if proxyHost, _, _ := s.store.GetSetting(ctx, "PROXY_HOST"); strings.TrimSpace(proxyHost) != "" {
		if pu := resolveImageProxyURL(proxyHost); pu != nil {
			proxyFunc = http.ProxyURL(pu)
		}
	}
	client := &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			Proxy: proxyFunc,
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; YoMuse/0.2)")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	start := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(start)
	if err != nil {
		return elapsed, 0, err
	}
	_ = resp.Body.Close()
	return elapsed, resp.StatusCode, nil
}

func (s *Service) handleNetTest(w http.ResponseWriter, r *http.Request) {
	targetID := strings.TrimSpace(r.URL.Query().Get("target_id"))
	var target *netTestTarget
	for _, cand := range s.buildNetTestTargets(r.Context()) {
		if cand.ID == targetID {
			cp := cand
			target = &cp
			break
		}
	}
	if target == nil {
		httpx.Fail(w, http.StatusBadRequest, "未知测试目标")
		return
	}
	headers := map[string]string{}
	if target.ID == "tmdb_api" {
		if apiKey, _, _ := s.store.GetSetting(r.Context(), "TMDB_API_KEY"); strings.TrimSpace(apiKey) != "" {
			if u, err := url.Parse(target.Address); err == nil {
				q := u.Query()
				q.Set("api_key", strings.TrimSpace(apiKey))
				u.RawQuery = q.Encode()
				target.Address = u.String()
			}
		}
	}
	elapsed, code, err := s.probeHTTP(r.Context(), target.Address, target.UseProxy, headers)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, "连接失败: "+err.Error())
		return
	}
	// Accept 2xx/3xx/401/403/404 for reachability probes (e.g. root image host or auth-protected qB).
	if code >= 500 {
		httpx.Fail(w, http.StatusBadGateway, fmt.Sprintf("服务端返回 HTTP %d", code))
		return
	}
	httpx.OK(w, map[string]any{
		"time":   fmt.Sprintf("%d ms", elapsed.Milliseconds()),
		"status": code,
	})
}

func (s *Service) handleModuleList(w http.ResponseWriter, _ *http.Request) {
	httpx.OK(w, map[string]any{
		"modules": []map[string]string{
			{"id": "wasm", "name": "Rust WASM 识别引擎"},
			{"id": "sqlite", "name": "SQLite 本地存储"},
			{"id": "tmdb", "name": "TMDB 元数据服务"},
			{"id": "emby", "name": "Emby / Jellyfin 媒体服务器"},
			{"id": "qbittorrent", "name": "qBittorrent 下载器"},
			{"id": "telegram", "name": "Telegram 通知渠道"},
			{"id": "wechat", "name": "企业微信通知渠道"},
			{"id": "cloud_strm", "name": "网盘 STRM 与 302 引擎"},
			{"id": "llm", "name": "LLM 识别兜底服务"},
		},
	})
}

func moduleDisabled(w http.ResponseWriter) {
	// Empty business failure message maps to "未启用" in ModuleTestView.vue.
	httpx.RawJSON(w, http.StatusOK, map[string]any{"success": false, "message": ""})
}

func moduleError(w http.ResponseWriter, msg string) {
	httpx.RawJSON(w, http.StatusOK, map[string]any{"success": false, "message": msg})
}

func (s *Service) handleModuleTest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimSpace(r.PathValue("id"))
	switch id {
	case "wasm":
		if s.pool == nil {
			moduleError(w, "WASM 实例池未初始化")
			return
		}
		httpx.OK(w, map[string]any{"ok": true})
	case "sqlite":
		var one int
		if err := s.store.DB().QueryRowContext(ctx, `SELECT 1`).Scan(&one); err != nil {
			moduleError(w, "SQLite 不可用: "+err.Error())
			return
		}
		httpx.OK(w, map[string]any{"ok": true})
	case "tmdb":
		key, ok, _ := s.store.GetSetting(ctx, "TMDB_API_KEY")
		if !ok || strings.TrimSpace(key) == "" {
			moduleDisabled(w)
			return
		}
		domain, _, _ := s.store.GetSetting(ctx, "TMDB_API_DOMAIN")
		domain = strings.TrimSpace(domain)
		if domain == "" {
			domain = "api.themoviedb.org"
		}
		_, code, err := s.probeHTTP(ctx, "https://"+domain+"/3/configuration?api_key="+url.QueryEscape(strings.TrimSpace(key)), true, nil)
		if err != nil || code >= 400 {
			moduleError(w, fmt.Sprintf("TMDB 检测失败 (HTTP %d, %v)", code, err))
			return
		}
		httpx.OK(w, map[string]any{"ok": true})
	case "emby":
		srvs := s.configuredMediaServers(ctx)
		if len(srvs) == 0 || srvs[0].APIKey == "" {
			moduleDisabled(w)
			return
		}
		if _, _, err := srvs[0].fetchPrimaryUserAndCount(ctx); err != nil {
			moduleError(w, "媒体服务器连接失败: "+err.Error())
			return
		}
		httpx.OK(w, map[string]any{"ok": true})
	case "qbittorrent":
		host, ok, _ := s.store.GetSetting(ctx, "QB_HOST")
		if !ok || strings.TrimSpace(host) == "" {
			moduleDisabled(w)
			return
		}
		_, code, err := s.probeHTTP(ctx, strings.TrimRight(strings.TrimSpace(host), "/")+"/api/v2/app/version", false, nil)
		if err != nil || code >= 500 {
			moduleError(w, fmt.Sprintf("qBittorrent 不可达 (HTTP %d, %v)", code, err))
			return
		}
		httpx.OK(w, map[string]any{"ok": true})
	case "telegram":
		hasTG := false
		for _, ch := range s.loadNotificationRecords(ctx) {
			if ch.Enabled && strings.EqualFold(ch.Type, "telegram") {
				hasTG = true
				break
			}
		}
		if !hasTG {
			moduleDisabled(w)
			return
		}
		_, code, err := s.probeHTTP(ctx, "https://api.telegram.org/", true, nil)
		if err != nil || code >= 500 {
			moduleError(w, fmt.Sprintf("Telegram API 不可达: %v", err))
			return
		}
		httpx.OK(w, map[string]any{"ok": true})
	case "wechat":
		proxyURL := ""
		hasWX := false
		for _, ch := range s.loadNotificationRecords(ctx) {
			if ch.Enabled && strings.EqualFold(ch.Type, "wechat") {
				hasWX = true
				if v, ok := ch.Config["WECHAT_PROXY"]; ok && v != nil {
					proxyURL = strings.TrimRight(strings.TrimSpace(fmt.Sprint(v)), "/")
				}
				break
			}
		}
		if !hasWX {
			moduleDisabled(w)
			return
		}
		if proxyURL == "" {
			proxyURL = "https://qyapi.weixin.qq.com"
		}
		_, code, err := s.probeHTTP(ctx, proxyURL+"/cgi-bin/gettoken", false, nil)
		if err != nil || code >= 500 {
			moduleError(w, fmt.Sprintf("企业微信接口不可达: %v", err))
			return
		}
		httpx.OK(w, map[string]any{"ok": true})
	case "cloud_strm":
		accounts, err := s.store.ListAccounts(ctx)
		if err != nil || len(accounts) == 0 {
			moduleDisabled(w)
			return
		}
		httpx.OK(w, map[string]any{"ok": true})
	case "llm":
		baseURL, apiKey, model := s.resolveLLMCredentials(ctx, nil)
		if apiKey == "" || model == "" {
			moduleDisabled(w)
			return
		}
		if err := s.testOpenAIConnection(ctx, baseURL, apiKey, model); err != nil {
			moduleError(w, err.Error())
			return
		}
		httpx.OK(w, map[string]any{"ok": true})
	default:
		moduleDisabled(w)
	}
}

func (s *Service) handleGetTorrentCache(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.DB().QueryContext(r.Context(), `
		SELECT item_key, sub_id, seen_at FROM rss_seen ORDER BY seen_at DESC LIMIT 200
	`)
	if err != nil {
		httpx.OK(w, map[string]any{"total": 0, "count": 0, "sites": 0, "site_names": []string{}, "data": []any{}})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0, 64)
	for rows.Next() {
		var key, subID string
		var seenAt int64
		if rows.Scan(&key, &subID, &seenAt) != nil {
			continue
		}
		items = append(items, map[string]any{
			"hash":       key,
			"domain":     "rss",
			"title":      key,
			"size":       0,
			"site_name":  "RSS 缓存",
			"media_name": subID,
			"pubdate":    time.Unix(seenAt, 0).Format("2006-01-02 15:04:05"),
		})
	}
	sites := 0
	siteNames := []string{}
	if len(items) > 0 {
		sites = 1
		siteNames = []string{"RSS 缓存"}
	}
	httpx.OK(w, map[string]any{
		"total":      len(items),
		"count":      len(items),
		"sites":      sites,
		"site_names": siteNames,
		"data":       items,
	})
}

func (s *Service) handleClearTorrentCache(w http.ResponseWriter, r *http.Request) {
	_, _ = s.store.DB().ExecContext(r.Context(), `DELETE FROM rss_seen`)
	httpx.OKMessage(w, "种子缓存已清空", map[string]any{"cleared": true})
}

func (s *Service) handleRefreshTorrentCache(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	fn := s.torrentCacheRefresher
	s.mu.Unlock()
	if fn == nil {
		httpx.Fail(w, http.StatusServiceUnavailable, "种子缓存刷新服务未初始化")
		return
	}
	fetched, err := fn(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, "种子缓存刷新失败: "+err.Error())
		return
	}
	httpx.OKMessage(w, fmt.Sprintf("种子缓存已刷新，拉取 %d 条 RSS 资源", fetched), map[string]any{
		"refreshed": true,
		"fetched":   fetched,
	})
}

func (s *Service) handleDeleteTorrentCacheItem(w http.ResponseWriter, r *http.Request) {
	hash := strings.TrimSpace(r.PathValue("hash"))
	_, _ = s.store.DB().ExecContext(r.Context(), `DELETE FROM rss_seen WHERE item_key = ?`, hash)
	httpx.OK(w, map[string]any{"deleted": true})
}

func (s *Service) handleReidentifyTorrentCacheItem(w http.ResponseWriter, r *http.Request) {
	hash := strings.TrimSpace(decodePathParam(r, "hash"))
	if hash == "" {
		httpx.Fail(w, http.StatusBadRequest, "缺少缓存标识")
		return
	}
	mediaSource := strings.TrimSpace(r.URL.Query().Get("media_source"))
	mediaID := strings.TrimSpace(r.URL.Query().Get("media_id"))
	label := ""
	if mediaSource != "" && mediaID != "" {
		label = mediaSource + ":" + mediaID
	} else if s.pool != nil {
		if metas, err := s.pool.ParseMetaBatch(r.Context(), []mpcore.MetaItem{{Title: hash}}); err == nil && len(metas) > 0 {
			meta := metas[0]
			if strings.TrimSpace(meta.CNName) != "" {
				label = strings.TrimSpace(meta.CNName)
			} else if strings.TrimSpace(meta.ENName) != "" {
				label = strings.TrimSpace(meta.ENName)
			}
		}
	}
	if label != "" && s.store != nil {
		_, _ = s.store.DB().ExecContext(r.Context(), `UPDATE rss_seen SET sub_id = ?, seen_at = ? WHERE item_key = ?`, label, time.Now().Unix(), hash)
	}
	httpx.OKMessage(w, "缓存项已重新识别", map[string]any{
		"hash":       hash,
		"media_name": label,
	})
}

func (s *Service) handleGetTmdbCache(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.DB().QueryContext(r.Context(), `
		SELECT tmdb_id, title, year, media_type, poster, backdrop FROM subscriptions WHERE tmdb_id > 0
		UNION
		SELECT tmdb_id, title, year, media_type, image, '' FROM transfer_history WHERE tmdb_id > 0
		LIMIT 300
	`)
	if err != nil {
		httpx.OK(w, map[string]any{"count": 0, "recognized": 0, "unrecognized": 0, "shared_recognized": 0, "shared_recognize_enabled": false, "data": []any{}})
		return
	}
	defer rows.Close()
	seen := map[string]bool{}
	items := make([]map[string]any, 0, 128)
	for rows.Next() {
		var tmdbID int
		var title, year, mtype, poster, backdrop string
		if rows.Scan(&tmdbID, &title, &year, &mtype, &poster, &backdrop) != nil {
			continue
		}
		key := fmt.Sprintf("tmdb:%d:%s", tmdbID, mtype)
		if seen[key] {
			continue
		}
		seen[key] = true
		items = append(items, map[string]any{
			"key":            key,
			"tmdb_id":        tmdbID,
			"recognition_id": strconv.Itoa(tmdbID),
			"title":          title,
			"year":           year,
			"media_type":     mtype,
			"poster_path":    poster,
			"backdrop_path":  backdrop,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		return fmt.Sprint(items[i]["title"]) < fmt.Sprint(items[j]["title"])
	})
	httpx.OK(w, map[string]any{
		"count":                    len(items),
		"recognized":               len(items),
		"unrecognized":             0,
		"shared_recognized":        0,
		"shared_recognize_enabled": false,
		"data":                     items,
	})
}

func (s *Service) handleClearTmdbCache(w http.ResponseWriter, _ *http.Request) {
	embyStatMu.Lock()
	embyStatCache = map[string]embyCacheEntry{}
	embyStatMu.Unlock()
	httpx.OKMessage(w, "识别与媒体库内存缓存已清理", map[string]any{"cleared": true})
}
