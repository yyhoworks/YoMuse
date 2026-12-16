package system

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

type embySearchItem struct {
	ID             string            `json:"Id"`
	Name           string            `json:"Name"`
	Type           string            `json:"Type"`
	ProductionYear int               `json:"ProductionYear"`
	ProviderIds    map[string]string `json:"ProviderIds"`
}

func (c MediaServerConfig) findItemByTMDBOrTitle(ctx context.Context, tmdbID, title, year, mtype string) (embySearchItem, bool) {
	includeTypes := "Movie,Series"
	switch strings.ToLower(strings.TrimSpace(mtype)) {
	case "电影", "movie":
		includeTypes = "Movie"
	case "电视剧", "tv":
		includeTypes = "Series"
	}

	var resp struct {
		Items []embySearchItem `json:"Items"`
	}
	cleanID := strings.TrimPrefix(strings.TrimSpace(tmdbID), "tmdb:")
	if cleanID != "" && cleanID != "0" {
		ep := fmt.Sprintf("/Items?Recursive=true&AnyProviderIdEquals=tmdb.%s&IncludeItemTypes=%s&Fields=ProviderIds,ProductionYear&Limit=5",
			url.QueryEscape(cleanID), includeTypes)
		if err := c.getJSON(ctx, ep, &resp); err == nil && len(resp.Items) > 0 {
			for _, it := range resp.Items {
				if strings.EqualFold(strings.TrimSpace(it.ProviderIds["Tmdb"]), cleanID) {
					return it, true
				}
			}
			return resp.Items[0], true
		}
		// Concrete TMDB ID missed: do NOT fall back to fuzzy title matching to avoid false positives.
		return embySearchItem{}, false
	}

	wantTitle := strings.TrimSpace(title)
	if wantTitle == "" {
		return embySearchItem{}, false
	}
	wantYear, _ := strconv.Atoi(strings.TrimSpace(year))
	ep := fmt.Sprintf("/Items?Recursive=true&SearchTerm=%s&IncludeItemTypes=%s&Fields=ProviderIds,ProductionYear&Limit=10",
		url.QueryEscape(wantTitle), includeTypes)
	if err := c.getJSON(ctx, ep, &resp); err == nil {
		for _, it := range resp.Items {
			if !strings.EqualFold(strings.TrimSpace(it.Name), wantTitle) {
				continue
			}
			if wantYear > 0 && it.ProductionYear > 0 && it.ProductionYear != wantYear {
				continue
			}
			return it, true
		}
	}
	return embySearchItem{}, false
}

func (c MediaServerConfig) fetchSeriesEpisodes(ctx context.Context, seriesID string) (map[int]map[int]string, error) {
	var resp struct {
		Items []struct {
			ID                string `json:"Id"`
			ParentIndexNumber int    `json:"ParentIndexNumber"`
			IndexNumber       int    `json:"IndexNumber"`
			IndexNumberEnd    int    `json:"IndexNumberEnd"`
		} `json:"Items"`
	}
	ep := fmt.Sprintf("/Shows/%s/Episodes?Fields=IndexNumber,IndexNumberEnd,ParentIndexNumber", url.PathEscape(seriesID))
	if err := c.getJSON(ctx, ep, &resp); err != nil {
		return nil, err
	}
	out := map[int]map[int]string{}
	for _, it := range resp.Items {
		if it.IndexNumber <= 0 {
			continue
		}
		season := it.ParentIndexNumber
		if out[season] == nil {
			out[season] = map[int]string{}
		}
		endEp := it.IndexNumber
		if it.IndexNumberEnd > endEp && it.IndexNumberEnd-endEp <= 50 {
			endEp = it.IndexNumberEnd
		}
		for n := it.IndexNumber; n <= endEp; n++ {
			out[season][n] = it.ID
		}
	}
	return out, nil
}

func (s *Service) handleMediaServerExists(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	tmdbID := firstNonEmptyStr(q.Get("tmdbid"), q.Get("tmdb_id"), q.Get("media_id"))
	title := strings.TrimSpace(q.Get("title"))
	year := strings.TrimSpace(q.Get("year"))
	mtype := strings.TrimSpace(q.Get("mtype"))
	if tmdbID == "" && title == "" {
		httpx.OK(w, map[string]any{"item": nil})
		return
	}
	for _, srv := range s.configuredMediaServers(ctx) {
		if srv.APIKey == "" {
			continue
		}
		if item, found := srv.findItemByTMDBOrTitle(ctx, tmdbID, title, year, mtype); found {
			httpx.OK(w, map[string]any{
				"item": map[string]any{
					"id":     item.ID,
					"server": srv.Name,
					"title":  item.Name,
					"year":   item.ProductionYear,
					"type":   mapEmbyItemType(item.Type),
				},
			})
			return
		}
	}
	httpx.OK(w, map[string]any{"item": nil})
}

func (s *Service) handleMediaServerEpisodes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	itemID := strings.TrimSpace(r.URL.Query().Get("itemid"))
	if itemID == "" {
		httpx.OK(w, map[string]any{})
		return
	}
	srv, ok := s.findMediaServer(ctx, r.URL.Query().Get("server"))
	if !ok || srv.APIKey == "" {
		httpx.OK(w, map[string]any{})
		return
	}
	eps, err := srv.fetchSeriesEpisodes(ctx, itemID)
	if err != nil {
		httpx.OK(w, map[string]any{})
		return
	}
	httpx.OK(w, eps)
}

func (s *Service) collectMediaExistsAcrossServers(ctx context.Context, tmdbID, title, year, mtype string) (foundAny bool, isMovie bool, epSet map[int]map[int]bool) {
	epSet = map[int]map[int]bool{}
	for _, srv := range s.configuredMediaServers(ctx) {
		if srv.APIKey == "" {
			continue
		}
		item, found := srv.findItemByTMDBOrTitle(ctx, tmdbID, title, year, mtype)
		if !found {
			continue
		}
		foundAny = true
		if strings.EqualFold(item.Type, "Movie") {
			isMovie = true
			continue
		}
		if eps, err := srv.fetchSeriesEpisodes(ctx, item.ID); err == nil {
			for season, epMap := range eps {
				if epSet[season] == nil {
					epSet[season] = map[int]bool{}
				}
				for n := range epMap {
					epSet[season][n] = true
				}
			}
		}
	}
	return foundAny, isMovie, epSet
}

func (s *Service) handleMediaServerExistsRemote(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		TmdbID  any    `json:"tmdb_id"`
		MediaID string `json:"media_id"`
		Title   string `json:"title"`
		Year    string `json:"year"`
		Type    string `json:"type"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&body)
	tmdbID := normalizeBodyTMDBID(body.TmdbID, body.MediaID)
	foundAny, isMovie, epSet := s.collectMediaExistsAcrossServers(ctx, tmdbID, body.Title, body.Year, body.Type)
	out := map[int][]int{}
	if !foundAny {
		httpx.OK(w, out)
		return
	}
	if isMovie {
		out[0] = []int{1}
		httpx.OK(w, out)
		return
	}
	for season, epMap := range epSet {
		nums := make([]int, 0, len(epMap))
		for n := range epMap {
			nums = append(nums, n)
		}
		sort.Ints(nums)
		out[season] = nums
	}
	httpx.OK(w, out)
}

func (s *Service) handleMediaServerNotExists(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		TmdbID     any              `json:"tmdb_id"`
		MediaID    string           `json:"media_id"`
		Title      string           `json:"title"`
		Year       string           `json:"year"`
		Type       string           `json:"type"`
		Seasons    map[string][]int `json:"seasons"`
		SeasonInfo []struct {
			SeasonNumber int `json:"season_number"`
			EpisodeCount int `json:"episode_count"`
		} `json:"season_info"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&body)
	tmdbID := normalizeBodyTMDBID(body.TmdbID, body.MediaID)
	foundAny, isMovie, epSet := s.collectMediaExistsAcrossServers(ctx, tmdbID, body.Title, body.Year, body.Type)

	// Build expected seasons map: seasonNum -> expected episode numbers.
	expected := map[int][]int{}
	for _, si := range body.SeasonInfo {
		if si.SeasonNumber <= 0 || si.EpisodeCount <= 0 {
			continue
		}
		eps := make([]int, 0, si.EpisodeCount)
		for i := 1; i <= si.EpisodeCount; i++ {
			eps = append(eps, i)
		}
		expected[si.SeasonNumber] = eps
	}
	for sKey, eps := range body.Seasons {
		sNum, err := strconv.Atoi(sKey)
		if err != nil || sNum <= 0 {
			continue
		}
		if _, exists := expected[sNum]; !exists {
			expected[sNum] = eps
		}
	}

	if len(expected) == 0 {
		// Movie or media without season breakdown.
		if foundAny && isMovie {
			httpx.OK(w, []any{})
			return
		}
		if !foundAny && (strings.EqualFold(body.Type, "movie") || body.Type == "电影") {
			httpx.OK(w, []map[string]any{{
				"season":        0,
				"episodes":      []int{},
				"total_episode": 1,
				"start_episode": 1,
			}})
			return
		}
		httpx.OK(w, []any{})
		return
	}

	seasonNums := make([]int, 0, len(expected))
	for sNum := range expected {
		seasonNums = append(seasonNums, sNum)
	}
	sort.Ints(seasonNums)

	missing := make([]map[string]any, 0, len(seasonNums))
	for _, sNum := range seasonNums {
		wantEps := expected[sNum]
		total := len(wantEps)
		startEp := 1
		if total > 0 {
			startEp = wantEps[0]
		}
		haveMap := epSet[sNum]
		if !foundAny || len(haveMap) == 0 {
			missing = append(missing, map[string]any{
				"season":        sNum,
				"episodes":      []int{},
				"total_episode": total,
				"start_episode": startEp,
			})
			continue
		}
		var lack []int
		for _, epNum := range wantEps {
			if !haveMap[epNum] {
				lack = append(lack, epNum)
			}
		}
		if len(lack) > 0 {
			missing = append(missing, map[string]any{
				"season":        sNum,
				"episodes":      lack,
				"total_episode": total,
				"start_episode": startEp,
			})
		}
	}
	httpx.OK(w, missing)
}

func normalizeBodyTMDBID(raw any, fallback string) string {
	if raw != nil {
		if s := strings.TrimSpace(fmt.Sprint(raw)); s != "" && s != "0" && s != "<nil>" {
			return s
		}
	}
	return strings.TrimSpace(fallback)
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
