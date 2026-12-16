package discover

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

func (s *Service) handleMediaDetail(w http.ResponseWriter, r *http.Request) {
	rawID := strings.TrimSpace(r.PathValue("id"))
	source := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("media_source")))
	if source == "" {
		source = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("source")))
	}
	mt := strings.TrimSpace(r.URL.Query().Get("type_name"))
	titleHint := strings.TrimSpace(r.URL.Query().Get("title"))
	yearHint := strings.TrimSpace(r.URL.Query().Get("year"))

	switch {
	case strings.HasPrefix(rawID, "douban:"):
		source = "douban"
		rawID = strings.TrimPrefix(rawID, "douban:")
	case strings.HasPrefix(rawID, "bangumi:"):
		source = "bangumi"
		rawID = strings.TrimPrefix(rawID, "bangumi:")
	case strings.HasPrefix(rawID, "tmdb:"):
		source = "themoviedb"
		rawID = strings.TrimPrefix(rawID, "tmdb:")
	case strings.HasPrefix(rawID, "themoviedb:"):
		source = "themoviedb"
		rawID = strings.TrimPrefix(rawID, "themoviedb:")
	}

	if source == "douban" {
		detail, err := s.fetchDoubanDetail(r.Context(), rawID, mt)
		if err != nil {
			httpx.Fail(w, http.StatusNotFound, err.Error())
			return
		}
		httpx.OK(w, detail)
		return
	}

	if source == "bangumi" {
		detail, err := s.fetchBangumiDetail(r.Context(), rawID)
		if err != nil {
			httpx.Fail(w, http.StatusNotFound, err.Error())
			return
		}
		httpx.OK(w, detail)
		return
	}

	ep := "/movie/" + url.PathEscape(rawID)
	label := "电影"
	if mt == "电视剧" || strings.EqualFold(mt, "tv") {
		ep = "/tv/" + url.PathEscape(rawID)
		label = "电视剧"
	}
	raw, err := s.tmdbGet(r.Context(), ep, url.Values{"append_to_response": {"credits,external_ids"}})
	if err != nil {
		// Never interpret an explicit themoviedb ID as a Douban subject ID.
		if titleHint != "" {
			httpx.OK(w, map[string]any{
				"source":       "themoviedb",
				"media_source": "themoviedb",
				"media_id":     rawID,
				"title":        titleHint,
				"year":         yearHint,
				"type":         label,
				"overview":     "",
			})
			return
		}
		httpx.Fail(w, http.StatusNotFound, err.Error())
		return
	}
	raw["source"] = "themoviedb"
	raw["media_source"] = "themoviedb"
	raw["media_id"] = rawID
	raw["tmdb_id"], _ = strconv.Atoi(rawID)
	raw["type"] = label
	httpx.OK(w, raw)
}

func (s *Service) fetchDoubanDetail(ctx context.Context, id, mediaType string) (map[string]any, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("missing douban id")
	}
	endpoints := []string{"movie", "tv"}
	if mediaType == "电视剧" || strings.EqualFold(mediaType, "tv") {
		endpoints = []string{"tv", "movie"}
	}
	var lastErr error
	for _, kind := range endpoints {
		apiURL := fmt.Sprintf("https://m.douban.com/rexxar/api/v2/%s/%s", kind, url.PathEscape(id))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Referer", "https://m.douban.com/movie/")
		req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148")
		resp, err := s.client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if rerr != nil || resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("douban %s detail HTTP %d", kind, resp.StatusCode)
			continue
		}
		var d struct {
			ID            string   `json:"id"`
			Title         string   `json:"title"`
			OriginalTitle string   `json:"original_title"`
			Year          string   `json:"year"`
			Type          string   `json:"type"`
			Intro         string   `json:"intro"`
			CardSubtitle  string   `json:"card_subtitle"`
			Genres        []string `json:"genres"`
			Countries     []string `json:"countries"`
			Languages     []string `json:"languages"`
			Pubdate       []string `json:"pubdate"`
			Durations     []string `json:"durations"`
			AKA           []string `json:"aka"`
			EpisodesCount int      `json:"episodes_count"`
			Rating        struct {
				Value float64 `json:"value"`
			} `json:"rating"`
			Pic struct {
				Large  string `json:"large"`
				Normal string `json:"normal"`
			} `json:"pic"`
			CoverURL string `json:"cover_url"`
			Actors   []struct {
				Name string `json:"name"`
			} `json:"actors"`
			Directors []struct {
				Name string `json:"name"`
			} `json:"directors"`
		}
		if err := json.Unmarshal(body, &d); err != nil || strings.TrimSpace(d.Title) == "" {
			lastErr = fmt.Errorf("douban detail parse failed")
			continue
		}
		label := "电影"
		if kind == "tv" || d.Type == "tv" || d.EpisodesCount > 0 {
			label = "电视剧"
		}
		poster := normalizeDoubanImgURL(firstNonEmptyStr(d.Pic.Large, d.Pic.Normal, d.CoverURL))
		overview := strings.TrimSpace(d.Intro)
		if overview == "" {
			overview = strings.TrimSpace(d.CardSubtitle)
		}
		actors := make([]map[string]any, 0, len(d.Actors))
		for _, a := range d.Actors {
			if strings.TrimSpace(a.Name) != "" {
				actors = append(actors, map[string]any{"name": a.Name})
			}
		}
		directors := make([]map[string]any, 0, len(d.Directors))
		for i, dr := range d.Directors {
			if strings.TrimSpace(dr.Name) != "" {
				directors = append(directors, map[string]any{
					"id":    i + 1,
					"name":  dr.Name,
					"job":   "导演",
					"roles": []string{"导演"},
					"url":   "",
				})
			}
		}
		genres := make([]map[string]any, 0, len(d.Genres))
		for i, g := range d.Genres {
			genres = append(genres, map[string]any{"id": i + 1, "name": g})
		}
		countries := make([]map[string]any, 0, len(d.Countries))
		for _, c := range d.Countries {
			if trimmed := strings.TrimSpace(c); trimmed != "" {
				countries = append(countries, map[string]any{"name": trimmed})
			}
		}
		releaseDate := ""
		if len(d.Pubdate) > 0 {
			releaseDate = d.Pubdate[0]
		}
		out := map[string]any{
			"source":               "douban",
			"media_source":         "douban",
			"media_id":             d.ID,
			"douban_id":            d.ID,
			"title":                d.Title,
			"original_title":       firstNonEmptyStr(d.OriginalTitle, d.Title),
			"year":                 d.Year,
			"type":                 label,
			"overview":             overview,
			"poster_path":          poster,
			"backdrop_path":        poster,
			"vote_average":         d.Rating.Value,
			"genres":               genres,
			"actors":               actors,
			"directors":            directors,
			"production_countries": countries,
			"release_date":         releaseDate,
			"names":                d.AKA,
			"number_of_episodes":   d.EpisodesCount,
			"runtime":              0,
			"episode_run_time":     []int{},
			"spoken_languages":     []map[string]any{},
			"production_companies": []map[string]any{},
		}
		if label == "电视剧" {
			epCount := d.EpisodesCount
			if epCount <= 0 {
				epCount = 1
			}
			out["number_of_seasons"] = 1
			out["seasons"] = []map[string]any{
				{
					"season_number": 1,
					"name":          "第 1 季",
					"episode_count": epCount,
					"poster_path":   poster,
					"air_date":      releaseDate,
				},
			}
			out["season_info"] = out["seasons"]
		}
		return out, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("douban detail not found")
	}
	return nil, lastErr
}

func (s *Service) fetchBangumiDetail(ctx context.Context, id string) (map[string]any, error) {
	apiURL := "https://api.bgm.tv/v0/subjects/" + url.PathEscape(strings.TrimSpace(id))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "YoMuse/1.0 (https://github.com/yyhoworks/YoMuse)")
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bangumi detail HTTP %d", resp.StatusCode)
	}
	var b struct {
		ID      int    `json:"id"`
		Name    string `json:"name"`
		NameCN  string `json:"name_cn"`
		Summary string `json:"summary"`
		Date    string `json:"date"`
		Eps     int    `json:"eps"`
		Rating  struct {
			Score float64 `json:"score"`
		} `json:"rating"`
		Images struct {
			Large  string `json:"large"`
			Common string `json:"common"`
		} `json:"images"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&b); err != nil {
		return nil, err
	}
	title := firstNonEmptyStr(b.NameCN, b.Name)
	year := ""
	if len(b.Date) >= 4 {
		year = b.Date[:4]
	}
	poster := firstNonEmptyStr(b.Images.Large, b.Images.Common)
	return map[string]any{
		"source":             "bangumi",
		"media_source":       "bangumi",
		"media_id":           strconv.Itoa(b.ID),
		"bangumi_id":         b.ID,
		"title":              title,
		"original_title":     b.Name,
		"year":               year,
		"type":               "电视剧",
		"overview":           b.Summary,
		"poster_path":          poster,
		"backdrop_path":        poster,
		"vote_average":         b.Rating.Score,
		"release_date":         b.Date,
		"number_of_episodes":   b.Eps,
		"number_of_seasons":    1,
		"runtime":              0,
		"episode_run_time":     []int{},
		"genres":               []map[string]any{},
		"actors":               []map[string]any{},
		"directors":            []map[string]any{},
		"production_countries": []map[string]any{},
		"spoken_languages":     []map[string]any{},
		"production_companies": []map[string]any{},
		"seasons": []map[string]any{
			{"season_number": 1, "name": "第 1 季", "episode_count": max(b.Eps, 1), "poster_path": poster, "air_date": b.Date},
		},
	}, nil
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (s *Service) handleMediaStatus(w http.ResponseWriter, r *http.Request) {
	var queries []struct {
		MediaSource string `json:"media_source"`
		MediaID     string `json:"media_id"`
		Title       string `json:"title"`
		Year        string `json:"year"`
		MType       string `json:"mtype"`
		Season      *int   `json:"season"`
	}
	if err := json.NewDecoder(r.Body).Decode(&queries); err != nil {
		httpx.OK(w, []any{})
		return
	}

	type subRow struct {
		tmdbID      int
		mediaType   string
		title       string
		year        string
		season      int
		bestVersion int
		promoted    int
	}
	subs := []subRow{}
	if s.store != nil {
		if rows, err := s.store.DB().QueryContext(r.Context(), `SELECT tmdb_id, media_type, title, year, season, best_version, promoted FROM subscriptions`); err == nil {
			for rows.Next() {
				var sr subRow
				if rows.Scan(&sr.tmdbID, &sr.mediaType, &sr.title, &sr.year, &sr.season, &sr.bestVersion, &sr.promoted) == nil {
					subs = append(subs, sr)
				}
			}
			_ = rows.Close()
		}
	}

	results := make([]map[string]any, 0, len(queries))
	for _, q := range queries {
		src := strings.ToLower(strings.TrimSpace(q.MediaSource))
		idNum, _ := strconv.Atoi(strings.TrimSpace(q.MediaID))
		hasTMDBID := (src == "themoviedb" || src == "tmdb") && idNum > 0
		qType := normalizeMediaTypeLabel(q.MType)
		qYear := strings.TrimSpace(q.Year)
		qTitle := strings.TrimSpace(q.Title)

		matchedSubs := []subRow{}
		if hasTMDBID {
			for _, sub := range subs {
				if sub.tmdbID != idNum {
					continue
				}
				if qType != "" && normalizeMediaTypeLabel(sub.mediaType) != "" && normalizeMediaTypeLabel(sub.mediaType) != qType {
					continue
				}
				matchedSubs = append(matchedSubs, sub)
			}
		} else if qTitle != "" && qYear != "" {
			// Title fallback only when no TMDB ID is supplied, requiring year and media_type agreement and rejecting ambiguity across distinct TMDB IDs.
			distinctIDs := map[int]struct{}{}
			for _, sub := range subs {
				if !strings.EqualFold(strings.TrimSpace(sub.title), qTitle) {
					continue
				}
				if strings.TrimSpace(sub.year) != qYear {
					continue
				}
				if qType != "" && normalizeMediaTypeLabel(sub.mediaType) != "" && normalizeMediaTypeLabel(sub.mediaType) != qType {
					continue
				}
				distinctIDs[sub.tmdbID] = struct{}{}
				matchedSubs = append(matchedSubs, sub)
			}
			if len(distinctIDs) > 1 {
				matchedSubs = nil
			}
		}

		subscribed := false
		seasons := map[int]string{}
		for _, sub := range matchedSubs {
			mode := "normal"
			if sub.bestVersion == 1 {
				if sub.promoted == 1 {
					mode = "best_version_full"
				} else {
					mode = "best_version"
				}
			}
			if sub.season >= 0 && normalizeMediaTypeLabel(sub.mediaType) == "电视剧" {
				seasons[sub.season] = mode
			}
			if q.Season == nil || sub.season == *q.Season {
				subscribed = true
			}
		}
		results = append(results, map[string]any{
			"item_id":    nil,
			"server":     nil,
			"subscribed": subscribed,
			"seasons":    seasons,
		})
	}
	httpx.OK(w, results)
}

func normalizeMediaTypeLabel(mt string) string {
	switch strings.ToLower(strings.TrimSpace(mt)) {
	case "movie", "电影":
		return "电影"
	case "tv", "电视剧":
		return "电视剧"
	default:
		return ""
	}
}
