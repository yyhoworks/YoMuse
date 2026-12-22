package discover

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

func (s *Service) registerPersonRoutes(mux *http.ServeMux) {
	// Explicit literal prefix "person" takes precedence over GET /api/v1/tmdb/{id}/{season} in Go 1.22 ServeMux.
	mux.HandleFunc("GET /api/v1/tmdb/person/{id}", s.handleTMDBPersonDetail)
	mux.HandleFunc("GET /api/v1/tmdb/person/credits/{id}", s.handleTMDBPersonCredits)
}

func (s *Service) handleTMDBPersonDetail(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimSpace(r.PathValue("id"))
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		httpx.Fail(w, http.StatusBadRequest, "无效的人物 ID")
		return
	}
	raw, err := s.tmdbGet(r.Context(), fmt.Sprintf("/person/%d", id), nil)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	bio, _ := raw["biography"].(string)
	if strings.TrimSpace(bio) == "" {
		q := url.Values{"language": {"en-US"}}
		if enRaw, enErr := s.tmdbGet(r.Context(), fmt.Sprintf("/person/%d", id), q); enErr == nil {
			if enBio, ok := enRaw["biography"].(string); ok && strings.TrimSpace(enBio) != "" {
				raw["biography"] = enBio
			}
		}
	}
	raw["source"] = "themoviedb"
	httpx.OK(w, raw)
}

func (s *Service) handleTMDBPersonCredits(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimSpace(r.PathValue("id"))
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		httpx.OK(w, []any{})
		return
	}
	raw, err := s.tmdbGet(r.Context(), fmt.Sprintf("/person/%d/combined_credits", id), nil)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	seen := map[string]bool{}
	type scoredCard struct {
		card MediaCard
		pop  float64
	}
	var all []scoredCard
	collect := func(list []any) {
		for _, item := range list {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			mid := int(toFloat(m["id"]))
			if mid <= 0 {
				continue
			}
			mt, _ := m["media_type"].(string)
			kind := "电影"
			title, _ := m["title"].(string)
			date, _ := m["release_date"].(string)
			if mt == "tv" || title == "" {
				if n, ok := m["name"].(string); ok && n != "" {
					title = n
					kind = "电视剧"
					date, _ = m["first_air_date"].(string)
				}
			}
			if title == "" {
				continue
			}
			key := fmt.Sprintf("%s:%d", kind, mid)
			if seen[key] {
				continue
			}
			seen[key] = true
			year := ""
			if len(date) >= 4 {
				year = date[:4]
			}
			poster, _ := m["poster_path"].(string)
			backdrop, _ := m["backdrop_path"].(string)
			overview, _ := m["overview"].(string)
			all = append(all, scoredCard{
				card: MediaCard{
					Source:       "themoviedb",
					Type:         kind,
					Title:        title,
					Year:         year,
					TmdbID:       mid,
					MediaID:      strconv.Itoa(mid),
					PosterPath:   poster,
					BackdropPath: backdrop,
					VoteAverage:  toFloat(m["vote_average"]),
					Overview:     overview,
				},
				pop: toFloat(m["popularity"]),
			})
		}
	}
	if cast, ok := raw["cast"].([]any); ok {
		collect(cast)
	}
	if crew, ok := raw["crew"].([]any); ok {
		collect(crew)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].pop > all[j].pop })

	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 {
		page = 1
	}
	const pageSize = 20
	start := (page - 1) * pageSize
	if start >= len(all) {
		httpx.OK(w, []MediaCard{})
		return
	}
	end := min(start+pageSize, len(all))
	out := make([]MediaCard, 0, end-start)
	for _, sc := range all[start:end] {
		out = append(out, sc.card)
	}
	httpx.OK(w, out)
}

func toFloat(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}
