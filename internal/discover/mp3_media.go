package discover

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

const settingKeyMediaMappings = "MediaMappings"

// MediaMapping matches MoviePilot v3 & web/src/api/types.ts MediaMapping contract 1:1.
type MediaMapping struct {
	MediaSource string `json:"media_source"`
	MediaID     string `json:"media_id"`
	Type        string `json:"type"`        // "movie" | "tv"
	Season      *int   `json:"season"`      // null for movies or unspecified season
	TmdbID      int    `json:"tmdb_id"`
	TmdbType    string `json:"tmdb_type"`   // "movie" | "tv"
	TmdbSeason  *int   `json:"tmdb_season"` // null for movies or unspecified season
	Title       string `json:"title,omitempty"`
	Year        string `json:"year,omitempty"`
}

func mappingMediaTypeCode(mt string) string {
	switch strings.ToLower(strings.TrimSpace(mt)) {
	case "电视剧", "tv", "series":
		return "tv"
	default:
		return "movie"
	}
}

// handleMediaGroups translates MP3 v3 GET /api/v1/media/groups/{tmdbid} (TMDB /tv/{id}/episode_groups).
func (s *Service) handleMediaGroups(w http.ResponseWriter, r *http.Request) {
	rawID := strings.TrimSpace(strings.TrimPrefix(r.PathValue("id"), "tmdb:"))
	tmdbID, err := strconv.Atoi(rawID)
	if err != nil || tmdbID <= 0 {
		httpx.OK(w, []any{})
		return
	}
	raw, err := s.tmdbGet(r.Context(), fmt.Sprintf("/tv/%d/episode_groups", tmdbID), nil)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	results, _ := raw["results"].([]any)
	out := make([]map[string]any, 0, len(results))
	for _, item := range results {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, map[string]any{
			"id":            m["id"],
			"name":          m["name"],
			"description":   m["description"],
			"episode_count": m["episode_count"],
			"group_count":   m["group_count"],
			"type":          m["type"],
			"network":       m["network"],
		})
	}
	httpx.OK(w, out)
}

// handleMediaGroupSeasons translates MP3 v3 GET /api/v1/media/group/seasons/{episode_group}
// and tmdbapi.py::get_tv_group_seasons (merging episodes sharing the same order and renumbering from 1).
func (s *Service) handleMediaGroupSeasons(w http.ResponseWriter, r *http.Request) {
	groupID := strings.TrimSpace(r.PathValue("id"))
	if groupID == "" {
		httpx.OK(w, []any{})
		return
	}
	seasons, err := s.FetchTMDBGroupSeasons(r.Context(), groupID)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	httpx.OK(w, seasons)
}

// FetchTMDBGroupSeasons queries TMDB /tv/episode_group/{group_id} and normalizes seasons 1:1 with MP3 v3.
func (s *Service) FetchTMDBGroupSeasons(ctx context.Context, groupID string) ([]map[string]any, error) {
	raw, err := s.tmdbGet(ctx, "/tv/episode_group/"+url.PathEscape(groupID), nil)
	if err != nil {
		return nil, err
	}
	groups, _ := raw["groups"].([]any)
	out := make([]map[string]any, 0, len(groups))
	for _, item := range groups {
		g, ok := item.(map[string]any)
		if !ok {
			continue
		}
		orderF, _ := g["order"].(float64)
		name, _ := g["name"].(string)
		rawEps, _ := g["episodes"].([]any)
		merged := mergeGroupEpisodes(rawEps)
		airDate := ""
		overview := ""
		if len(merged) > 0 {
			airDate, _ = merged[0]["air_date"].(string)
			overview, _ = merged[0]["overview"].(string)
		}
		out = append(out, map[string]any{
			"id":            g["id"],
			"season_number": int(orderF),
			"order":         int(orderF),
			"name":          name,
			"episode_count": len(merged),
			"air_date":      airDate,
			"overview":      overview,
			"episodes":      merged,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i]["season_number"].(int) < out[j]["season_number"].(int)
	})
	return out, nil
}

// mergeGroupEpisodes translates MP3 tmdbapi.py::_merge_group_episodes: groups by episode order & renumbers 1..N.
func mergeGroupEpisodes(rawEps []any) []map[string]any {
	type bucket struct {
		order int
		ep    map[string]any
	}
	byOrder := map[int]*bucket{}
	var orderList []int
	for idx, item := range rawEps {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		ord := idx
		if o, ok := m["order"].(float64); ok {
			ord = int(o)
		}
		if _, exists := byOrder[ord]; !exists {
			cp := make(map[string]any, len(m))
			for k, v := range m {
				cp[k] = v
			}
			byOrder[ord] = &bucket{order: ord, ep: cp}
			orderList = append(orderList, ord)
		}
	}
	sort.Ints(orderList)
	out := make([]map[string]any, 0, len(orderList))
	for i, ord := range orderList {
		ep := byOrder[ord].ep
		ep["episode_number"] = i + 1
		out = append(out, ep)
	}
	return out
}

// handleMediaSeasons translates MP3 v3 GET /api/v1/media/seasons (by media_source+media_id or title+year).
func (s *Service) handleMediaSeasons(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	source := strings.ToLower(strings.TrimSpace(q.Get("media_source")))
	mediaID := strings.TrimSpace(q.Get("media_id"))
	title := strings.TrimSpace(q.Get("title"))
	year := strings.TrimSpace(q.Get("year"))
	seasonFilterStr := strings.TrimSpace(q.Get("season"))
	hasSeasonFilter := seasonFilterStr != ""
	seasonFilter, _ := strconv.Atoi(seasonFilterStr)

	var tmdbID int
	switch {
	case (source == "themoviedb" || source == "tmdb" || source == "") && mediaID != "":
		tmdbID, _ = strconv.Atoi(strings.TrimPrefix(mediaID, "tmdb:"))
	case source != "" && mediaID != "":
		if mapped, ok := s.getCachedMediaMapping(r.Context(), source, mediaID, seasonFilter); ok && mapped.TmdbID > 0 {
			tmdbID = mapped.TmdbID
		}
	}
	if tmdbID <= 0 && title != "" {
		if rec, err := s.RecognizeMedia(r.Context(), title, title, "", year, "电视剧", 0); err == nil && rec.TmdbID > 0 {
			tmdbID = rec.TmdbID
		}
	}
	if tmdbID <= 0 {
		httpx.OK(w, []any{})
		return
	}

	raw, err := s.tmdbGet(r.Context(), fmt.Sprintf("/tv/%d", tmdbID), nil)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	rawSeasons, _ := raw["seasons"].([]any)
	out := make([]map[string]any, 0, len(rawSeasons))
	for _, item := range rawSeasons {
		sm, ok := item.(map[string]any)
		if !ok {
			continue
		}
		snF, _ := sm["season_number"].(float64)
		sn := int(snF)
		if hasSeasonFilter && sn != seasonFilter {
			continue
		}
		poster, _ := sm["poster_path"].(string)
		if poster != "" && !strings.HasPrefix(poster, "http") {
			poster = "https://image.tmdb.org/t/p/w500" + poster
		}
		out = append(out, map[string]any{
			"id":            sm["id"],
			"season_number": sn,
			"name":          sm["name"],
			"episode_count": sm["episode_count"],
			"air_date":      sm["air_date"],
			"overview":      sm["overview"],
			"poster_path":   poster,
			"vote_average":  sm["vote_average"],
		})
	}
	httpx.OK(w, out)
}

// handleMediaMapping translates MP3 v3 GET /api/v1/media/mapping (cache-only lookup, returns null on miss).
func (s *Service) handleMediaMapping(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	source := strings.ToLower(strings.TrimSpace(q.Get("media_source")))
	mediaID := strings.TrimSpace(q.Get("media_id"))
	season, _ := strconv.Atoi(strings.TrimSpace(q.Get("season")))
	if source == "" || mediaID == "" {
		httpx.OK(w, nil)
		return
	}
	if m, ok := s.getCachedMediaMapping(r.Context(), source, mediaID, season); ok {
		httpx.OK(w, m)
		return
	}
	httpx.OK(w, nil)
}

// handleMatchMediaMapping translates MP3 v3 POST /api/v1/media/mapping/match:
// checks cache first, otherwise resolves Douban/Bangumi detail -> scored TMDB match -> persists mapping.
func (s *Service) handleMatchMediaMapping(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MediaSource string `json:"media_source"`
		MediaID     string `json:"media_id"`
		MediaType   string `json:"media_type"`
		Type        string `json:"type"`
		Season      int    `json:"season"`
		Title       string `json:"title"`
		Year        string `json:"year"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的媒体映射查询参数")
		return
	}
	source := strings.ToLower(strings.TrimSpace(body.MediaSource))
	mediaID := strings.TrimSpace(body.MediaID)
	mt := firstNonEmptyStr(body.MediaType, body.Type)
	if source == "" || mediaID == "" {
		httpx.OK(w, nil)
		return
	}
	if cached, ok := s.getCachedMediaMapping(r.Context(), source, mediaID, body.Season); ok {
		httpx.OK(w, cached)
		return
	}

	title := strings.TrimSpace(body.Title)
	year := strings.TrimSpace(body.Year)
	origTitle := ""
	if title == "" {
		switch source {
		case "douban":
			if det, err := s.fetchDoubanDetail(r.Context(), mediaID, mt); err == nil {
				title, _ = det["title"].(string)
				origTitle, _ = det["original_title"].(string)
				year, _ = det["year"].(string)
				if mt == "" {
					mt, _ = det["type"].(string)
				}
			}
		case "bangumi":
			if det, err := s.fetchBangumiDetail(r.Context(), mediaID); err == nil {
				title, _ = det["title"].(string)
				origTitle, _ = det["original_title"].(string)
				year, _ = det["year"].(string)
				if mt == "" {
					mt = "电视剧"
				}
			}
		}
	}
	if title == "" {
		httpx.OK(w, nil)
		return
	}
	rec, err := s.RecognizeMedia(r.Context(), title, title, origTitle, year, mt, 0)
	if err != nil || rec.TmdbID <= 0 {
		httpx.OK(w, nil)
		return
	}
	mtCode := mappingMediaTypeCode(rec.MediaType)
	var seasonPtr *int
	if body.Season > 0 {
		sv := body.Season
		seasonPtr = &sv
	}
	m := MediaMapping{
		MediaSource: source,
		MediaID:     mediaID,
		Type:        mtCode,
		Season:      seasonPtr,
		TmdbID:      rec.TmdbID,
		TmdbType:    mtCode,
		TmdbSeason:  seasonPtr,
		Title:       rec.Title,
		Year:        rec.Year,
	}
	s.saveMediaMapping(r.Context(), m)
	httpx.OK(w, m)
}

func mediaMappingKey(source, mediaID string, season int) string {
	return fmt.Sprintf("%s:%s:%d", strings.ToLower(strings.TrimSpace(source)), strings.TrimSpace(mediaID), season)
}

func (s *Service) getCachedMediaMapping(ctx context.Context, source, mediaID string, season int) (MediaMapping, bool) {
	if s.store == nil {
		return MediaMapping{}, false
	}
	s.mappingMu.Lock()
	defer s.mappingMu.Unlock()
	raw, ok, _ := s.store.GetSetting(ctx, settingKeyMediaMappings)
	if !ok || strings.TrimSpace(raw) == "" {
		return MediaMapping{}, false
	}
	var table map[string]MediaMapping
	if json.Unmarshal([]byte(raw), &table) != nil {
		return MediaMapping{}, false
	}
	if m, exists := table[mediaMappingKey(source, mediaID, season)]; exists && m.TmdbID > 0 {
		return m, true
	}
	if season != 0 {
		if m, exists := table[mediaMappingKey(source, mediaID, 0)]; exists && m.TmdbID > 0 {
			return m, true
		}
	}
	return MediaMapping{}, false
}

func (s *Service) saveMediaMapping(ctx context.Context, m MediaMapping) {
	if s.store == nil || m.TmdbID <= 0 {
		return
	}
	s.mappingMu.Lock()
	defer s.mappingMu.Unlock()
	table := map[string]MediaMapping{}
	if raw, ok, _ := s.store.GetSetting(ctx, settingKeyMediaMappings); ok && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &table)
	}
	seasonVal := 0
	if m.Season != nil {
		seasonVal = *m.Season
	}
	table[mediaMappingKey(m.MediaSource, m.MediaID, seasonVal)] = m
	if b, err := json.Marshal(table); err == nil {
		_ = s.store.SetSetting(ctx, settingKeyMediaMappings, string(b))
	}
}

// handleBangumiCredits translates MP3 v3 GET /api/v1/bangumi/credits/{bangumiid}
// and bangumi.py::_credit_people (fetching /v0/subjects/{id}/characters -> first actor per character).
func (s *Service) handleBangumiCredits(w http.ResponseWriter, r *http.Request) {
	bid := strings.TrimSpace(r.PathValue("id"))
	if bid == "" {
		httpx.OK(w, []any{})
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 {
		page = 1
	}
	count, _ := strconv.Atoi(r.URL.Query().Get("count"))
	if count <= 0 || count > 100 {
		count = 20
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, fmt.Sprintf("https://api.bgm.tv/v0/subjects/%s/characters", url.PathEscape(bid)), nil)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	req.Header.Set("User-Agent", "YoMuse/1.0 (https://github.com/yyhoworks/YoMuse)")
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		httpx.OK(w, []any{})
		return
	}
	var chars []struct {
		ID     int    `json:"id"`
		Name   string `json:"name"`
		Actors []struct {
			ID     int               `json:"id"`
			Name   string            `json:"name"`
			Images map[string]string `json:"images"`
		} `json:"actors"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&chars); err != nil {
		httpx.OK(w, []any{})
		return
	}
	people := make([]map[string]any, 0, len(chars))
	for _, ch := range chars {
		if ch.ID <= 0 || len(ch.Actors) == 0 {
			continue
		}
		actor := ch.Actors[0]
		avatar := firstNonEmptyStr(actor.Images["large"], actor.Images["medium"], actor.Images["grid"], actor.Images["small"])
		people = append(people, map[string]any{
			"source":       "bangumi",
			"id":           actor.ID,
			"name":         actor.Name,
			"career":       []string{ch.Name},
			"character":    ch.Name,
			"images":       actor.Images,
			"profile_path": avatar,
			"avatar":       avatar,
		})
	}
	start := (page - 1) * count
	if start >= len(people) {
		httpx.OK(w, []any{})
		return
	}
	end := start + count
	if end > len(people) {
		end = len(people)
	}
	httpx.OK(w, people[start:end])
}

// FetchSeasonDetail returns raw TMDB /tv/{id}/season/{season} payload for MP3-aligned episode/season scraping.
func (s *Service) FetchSeasonDetail(ctx context.Context, tmdbID, season int) (map[string]any, error) {
	if tmdbID <= 0 {
		return nil, fmt.Errorf("invalid tmdb id")
	}
	return s.tmdbGet(ctx, fmt.Sprintf("/tv/%d/season/%d", tmdbID, season), nil)
}
