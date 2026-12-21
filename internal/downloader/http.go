package downloader

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

// RegisterRoutes mounts /api/v1/download/* endpoints.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/download/", s.handleList)
	mux.HandleFunc("POST /api/v1/download/", s.handleAdd)
	mux.HandleFunc("POST /api/v1/download/add", s.handleAdd)
	mux.HandleFunc("GET /api/v1/download/start/{hash}", s.handleStart)
	mux.HandleFunc("GET /api/v1/download/stop/{hash}", s.handleStop)
	mux.HandleFunc("DELETE /api/v1/download/{hash}", s.handleDelete)
	mux.HandleFunc("POST /api/v1/download/tracker-replace", s.handleTrackerReplace)
	mux.HandleFunc("POST /api/v1/download/clean-seeding", s.handleCleanSeeding)
	mux.HandleFunc("GET /api/v1/download/butler/status", s.handleButlerStatus)
	mux.HandleFunc("POST /api/v1/download/butler/dry-run", s.handleButlerDryRun)
	mux.HandleFunc("POST /api/v1/download/butler/run", s.handleButlerRun)
	mux.HandleFunc("POST /api/v1/download/butler/refresh-site-cache", s.handleButlerRefreshSiteCache)
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) {
	list, err := s.ListTorrents(r.Context())
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	cards := make([]map[string]any, 0, len(list))
	for _, tr := range list {
		state := "downloading"
		if isPausedOrStoppedState(tr.State) {
			state = "paused"
		} else if tr.Progress >= 0.999 {
			state = "seeding"
		}
		cards = append(cards, map[string]any{
			"hash":     tr.Hash,
			"title":    tr.Name,
			"name":     tr.Name,
			"state":    state,
			"progress": tr.Progress * 100,
			"size":     tr.Size,
			"dlspeed":  formatSpeed(tr.DlSpeed),
			"upspeed":  formatSpeed(tr.UpSpeed),
			"tags":     tr.Tags,
			"category": tr.Category,
			"path":     tr.SavePath,
		})
	}
	httpx.OK(w, cards)
}

func (s *Service) handleAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL       string `json:"enclosure"`
		PageURL   string `json:"page_url"`
		Title     string `json:"title"`
		SavePath  string `json:"save_path"`
		Category  string `json:"category"`
		SiteTag   string `json:"site_name"`
		MediaTag  string `json:"media_type"`
		HitAndRun bool   `json:"hit_and_run"`
		TorrentIn *struct {
			Enclosure string `json:"enclosure"`
			PageURL   string `json:"page_url"`
			Title     string `json:"title"`
			SiteName  string `json:"site_name"`
			HitAndRun bool   `json:"hit_and_run"`
		} `json:"torrent_in"`
		MediaIn *struct {
			Type string `json:"type"`
		} `json:"media_in"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的下载请求体")
		return
	}
	isHR := body.HitAndRun
	if body.TorrentIn != nil {
		if body.URL == "" {
			body.URL = body.TorrentIn.Enclosure
		}
		if body.PageURL == "" {
			body.PageURL = body.TorrentIn.PageURL
		}
		if body.Title == "" {
			body.Title = body.TorrentIn.Title
		}
		if body.SiteTag == "" {
			body.SiteTag = body.TorrentIn.SiteName
		}
		if body.TorrentIn.HitAndRun {
			isHR = true
		}
	}
	if body.MediaIn != nil && strings.TrimSpace(body.MediaIn.Type) != "" {
		if body.MediaTag == "" {
			body.MediaTag = body.MediaIn.Type
		}
		if body.Category == "" {
			body.Category = body.MediaIn.Type
		}
	}
	if body.URL == "" {
		httpx.Fail(w, http.StatusBadRequest, "缺少种子链接")
		return
	}
	if err := s.AddTorrentWithMeta(r.Context(), TorrentAddInput{
		TorrentURL: body.URL,
		PageURL:    body.PageURL,
		Title:      body.Title,
		SavePath:   body.SavePath,
		Category:   body.Category,
		SiteTag:    body.SiteTag,
		MediaTag:   body.MediaTag,
		IsHR:       isHR,
	}); err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OKMessage(w, "已推送到 qBittorrent", map[string]any{"added": true, "hit_and_run": isHR})
}

func (s *Service) handleStart(w http.ResponseWriter, r *http.Request) {
	form := url.Values{"hashes": {r.PathValue("hash")}}
	// Support qBittorrent v5 (/start) with fallback to v4 (/resume).
	_, code, err := s.postForm(r.Context(), "/api/v2/torrents/start", form)
	if err != nil && code == http.StatusNotFound {
		_, _, err = s.postForm(r.Context(), "/api/v2/torrents/resume", form)
	}
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"started": true})
}

func (s *Service) handleStop(w http.ResponseWriter, r *http.Request) {
	form := url.Values{"hashes": {r.PathValue("hash")}}
	// Support qBittorrent v5 (/stop) with fallback to v4 (/pause).
	_, code, err := s.postForm(r.Context(), "/api/v2/torrents/stop", form)
	if err != nil && code == http.StatusNotFound {
		_, _, err = s.postForm(r.Context(), "/api/v2/torrents/pause", form)
	}
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"stopped": true})
}

func (s *Service) handleDelete(w http.ResponseWriter, r *http.Request) {
	if _, _, err := s.postForm(r.Context(), "/api/v2/torrents/delete", url.Values{"hashes": {r.PathValue("hash")}, "deleteFiles": {"true"}}); err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"deleted": true})
}

func (s *Service) handleTrackerReplace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Orig string `json:"orig_url"`
		New  string `json:"new_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效请求")
		return
	}
	n, err := s.ReplaceTracker(r.Context(), body.Orig, body.New)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"updated": n})
}

func (s *Service) handleCleanSeeding(w http.ResponseWriter, r *http.Request) {
	var pol AutoCleanPolicy
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&pol); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的保种清理策略 JSON，已拒绝执行")
		return
	}
	rep, err := s.RunAutoClean(r.Context(), pol)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OK(w, rep)
}
