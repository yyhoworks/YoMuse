package indexer

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
)

var (
	reMetaPix    = regexp.MustCompile(`(?i)\b(2160p|4k|1080p|1080i|720p|480p)\b`)
	reMetaType   = regexp.MustCompile(`(?i)\b(REMUX|Blu-?Ray|WEB-?DL|WEBRip|HDTV|DVDRip|BDRip)\b`)
	reMetaCodec  = regexp.MustCompile(`(?i)\b(H\.?265|x265|HEVC|H\.?264|x264|AVC|AV1|VP9)\b`)
	reMetaSE     = regexp.MustCompile(`(?i)\b(S\d{1,2}(?:E\d{1,3}(?:-E?\d{1,3})?)?|E\d{1,3}(?:-E?\d{1,3})?)\b`)
	reMetaTeam   = regexp.MustCompile(`-([A-Za-z0-9@]{2,20})(?:\.[a-z0-9]{2,4})?$`)
	reCleanSplit = regexp.MustCompile(`(?i)\b(S\d{1,2}(?:E\d{1,3})?|(?:19|20)\d{2}|2160p|4k|1080p|720p|WEB-?DL|Blu-?Ray|REMUX|HDTV)\b`)
)

func fallbackCleanTitle(raw string) string {
	s := strings.TrimSpace(raw)
	if loc := reCleanSplit.FindStringIndex(s); loc != nil && loc[0] > 0 {
		s = s[:loc[0]]
	}
	s = strings.NewReplacer(".", " ", "_", " ").Replace(s)
	s = strings.Trim(strings.TrimSpace(s), "-–—:|/()[]")
	if s == "" {
		return strings.TrimSpace(raw)
	}
	return strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
}

func formatMetaSeasonEpisode(mr mpcore.MetaResult) string {
	var parts []string
	if mr.BeginSeason != nil && *mr.BeginSeason > 0 {
		if mr.EndSeason != nil && *mr.EndSeason > *mr.BeginSeason {
			parts = append(parts, fmt.Sprintf("S%02d-S%02d", *mr.BeginSeason, *mr.EndSeason))
		} else {
			parts = append(parts, fmt.Sprintf("S%02d", *mr.BeginSeason))
		}
	}
	if mr.BeginEpisode != nil && *mr.BeginEpisode > 0 {
		if mr.EndEpisode != nil && *mr.EndEpisode > *mr.BeginEpisode {
			parts = append(parts, fmt.Sprintf("E%02d-E%02d", *mr.BeginEpisode, *mr.EndEpisode))
		} else {
			parts = append(parts, fmt.Sprintf("E%02d", *mr.BeginEpisode))
		}
	}
	return strings.Join(parts, " ")
}

func buildMetaInfo(r SearchResult, parsed *mpcore.MetaResult) map[string]any {
	pix := ""
	resType := ""
	edition := ""
	codec := ""
	audio := ""
	webSrc := ""
	se := ""
	team := ""
	year := ""
	mtype := ""
	cnName := ""
	enName := ""
	cleanName := ""

	if parsed != nil {
		cnName = strings.TrimSpace(parsed.CNName)
		enName = strings.TrimSpace(parsed.ENName)
		cleanName = cnName
		if cleanName == "" {
			cleanName = enName
		}
		year = strings.TrimSpace(parsed.Year)
		mtype = strings.TrimSpace(parsed.MediaType)
		pix = strings.TrimSpace(parsed.ResourcePix)
		resType = strings.TrimSpace(parsed.ResourceType)
		if eff := strings.TrimSpace(parsed.ResourceEffect); eff != "" && resType != "" {
			edition = resType + " " + eff
		} else if resType != "" {
			edition = resType
		} else {
			edition = eff
		}
		codec = strings.TrimSpace(parsed.VideoEncode)
		audio = strings.TrimSpace(parsed.AudioEncode)
		webSrc = strings.TrimSpace(parsed.WebSource)
		team = strings.TrimSpace(parsed.ResourceTeam)
		se = formatMetaSeasonEpisode(*parsed)
	}

	if cleanName == "" {
		cleanName = fallbackCleanTitle(r.Title)
	}
	if pix == "" {
		if m := reMetaPix.FindStringSubmatch(r.Title); len(m) == 2 {
			pix = strings.ToLower(m[1])
			if pix == "4k" {
				pix = "2160p"
			}
		}
	}
	if resType == "" {
		if m := reMetaType.FindStringSubmatch(r.Title); len(m) == 2 {
			resType = m[1]
		}
	}
	if edition == "" {
		edition = resType
	}
	if codec == "" {
		if m := reMetaCodec.FindStringSubmatch(r.Title); len(m) == 2 {
			codec = strings.ToUpper(m[1])
		}
	}
	if se == "" {
		if m := reMetaSE.FindStringSubmatch(r.Title); len(m) == 2 {
			se = strings.ToUpper(m[1])
		}
	}
	if team == "" {
		if m := reMetaTeam.FindStringSubmatch(strings.TrimSpace(r.Title)); len(m) == 2 {
			team = m[1]
		}
	}

	return map[string]any{
		"isfile":         false,
		"org_string":     r.Title,
		"name":           cleanName,
		"title":          cleanName,
		"cn_name":        cnName,
		"en_name":        enName,
		"year":           year,
		"type":           mtype,
		"subtitle":       r.Description,
		"resource_pix":   pix,
		"resource_type":  resType,
		"video_encode":   codec,
		"audio_encode":   audio,
		"web_source":     webSrc,
		"season_episode": se,
		"resource_team":  team,
		"edition":        edition,
	}
}

func (s *Service) toContextCards(ctx context.Context, list []SearchResult) []map[string]any {
	var parsedBatch []mpcore.MetaResult
	if s.pool != nil && len(list) > 0 {
		items := make([]mpcore.MetaItem, len(list))
		for i, r := range list {
			items[i] = mpcore.MetaItem{
				Title:    r.Title,
				Subtitle: r.Description,
				IsFile:   false,
			}
		}
		if batch, err := s.pool.ParseMetaBatch(ctx, items); err == nil && len(batch) == len(list) {
			parsedBatch = batch
		}
	}

	out := make([]map[string]any, 0, len(list))
	for i, r := range list {
		if r.VolumeFactor == "" {
			r.VolumeFactor = formatVolumeFactor(r.DownloadVolume, r.UploadVolume)
		}
		var parsed *mpcore.MetaResult
		if i < len(parsedBatch) {
			parsed = &parsedBatch[i]
		}
		out = append(out, map[string]any{
			"torrent_info": r,
			"meta_info":    buildMetaInfo(r, parsed),
			"media_info":   map[string]any{},
		})
	}
	return out
}

// RegisterRoutes mounts /api/v1/search/* endpoints (JSON + SSE stream).
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/search/title", s.handleSearchTitle)
	mux.HandleFunc("GET /api/v1/search/title/stream", s.handleSearchTitleStream)
	mux.HandleFunc("GET /api/v1/search/media/{id}", s.handleSearchMedia)
	mux.HandleFunc("GET /api/v1/search/media/{id}/stream", s.handleSearchMediaStream)
	mux.HandleFunc("GET /api/v1/search/last", s.handleSearchLast)
	mux.HandleFunc("GET /api/v1/search/last/context", s.handleSearchLastContext)
	mux.HandleFunc("GET /api/v1/site/resource/{id}", s.handleBrowseSiteResources)
}

func (s *Service) handleSearchTitle(w http.ResponseWriter, r *http.Request) {
	kw := strings.TrimSpace(r.URL.Query().Get("keyword"))
	if kw == "" {
		httpx.OK(w, []any{})
		return
	}
	mt := strings.TrimSpace(r.URL.Query().Get("mtype"))
	sites := strings.TrimSpace(r.URL.Query().Get("sites"))
	res, err := s.SearchAll(r.Context(), kw, mt, 0, sites, nil)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	res, err = s.ApplySearchRules(r.Context(), res)
	if err != nil {
		httpx.Fail(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	s.setLastWithParams(res, map[string]any{
		"keyword":     kw,
		"mtype":       mt,
		"sites":       sites,
		"result_type": "torrent",
	})
	httpx.OK(w, s.toContextCards(r.Context(), res))
}

func (s *Service) handleSearchMedia(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(r.PathValue("id"), "tmdb:")
	tmdbID, _ := strconv.Atoi(idStr)
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	mt := r.URL.Query().Get("mtype")
	sites := strings.TrimSpace(r.URL.Query().Get("sites"))
	if season := strings.TrimSpace(r.URL.Query().Get("season")); season != "" && season != "0" {
		if n, err := strconv.Atoi(season); err == nil && n > 0 {
			title = fmt.Sprintf("%s S%02d", title, n)
		}
	}
	res, err := s.SearchAll(r.Context(), title, mt, tmdbID, sites, nil)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	res, err = s.ApplySearchRules(r.Context(), res)
	if err != nil {
		httpx.Fail(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	s.setLastWithParams(res, map[string]any{
		"media_id":    idStr,
		"tmdbid":      tmdbID,
		"title":       title,
		"mtype":       mt,
		"sites":       sites,
		"result_type": "torrent",
	})
	httpx.OK(w, s.toContextCards(r.Context(), res))
}

func (s *Service) setLastWithParams(res []SearchResult, params map[string]any) {
	s.mu.Lock()
	s.lastResult = append([]SearchResult(nil), res...)
	s.lastParams = params
	s.mu.Unlock()
}

func (s *Service) handleSearchLastContext(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cp := make([]SearchResult, len(s.lastResult))
	copy(cp, s.lastResult)
	params := map[string]any{}
	for k, v := range s.lastParams {
		params[k] = v
	}
	s.mu.Unlock()
	cards := s.toContextCards(r.Context(), cp)
	httpx.OK(w, map[string]any{
		"params":  params,
		"results": cards,
		"diagnostics": map[string]any{
			"total": len(cards),
		},
	})
}

func (s *Service) handleSearchLast(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cp := make([]SearchResult, len(s.lastResult))
	copy(cp, s.lastResult)
	s.mu.Unlock()
	httpx.OK(w, s.toContextCards(r.Context(), cp))
}

func (s *Service) handleBrowseSiteResources(w http.ResponseWriter, r *http.Request) {
	siteID := strings.TrimSpace(r.PathValue("id"))
	kw := strings.TrimSpace(r.URL.Query().Get("keyword"))
	if siteID == "" {
		httpx.OK(w, []any{})
		return
	}
	sites := s.loadSearchSites(r.Context(), siteID)
	if len(sites) == 0 {
		httpx.OK(w, []any{})
		return
	}
	siteCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	items, err := s.searchOneSite(siteCtx, sites[0], kw, "")
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	for i := range items {
		if items[i].VolumeFactor == "" {
			items[i].VolumeFactor = formatVolumeFactor(items[i].DownloadVolume, items[i].UploadVolume)
		}
	}
	httpx.OK(w, items)
}

func (s *Service) setLast(res []SearchResult) {
	s.mu.Lock()
	s.lastResult = res
	s.mu.Unlock()
}
