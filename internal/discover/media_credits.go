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

func normalizeDoubanImgURL(raw string) string {
	return strings.ReplaceAll(strings.TrimSpace(raw), "://img9.doubanio.com/", "://img1.doubanio.com/")
}

func (s *Service) handleDoubanCredits(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	mt := strings.TrimSpace(r.PathValue("type"))
	if id == "" {
		httpx.OK(w, []any{})
		return
	}
	kind := "movie"
	if mt == "电视剧" || strings.EqualFold(mt, "tv") {
		kind = "tv"
	}
	apiURL := fmt.Sprintf("https://m.douban.com/rexxar/api/v2/%s/%s/credits", kind, url.PathEscape(id))
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, apiURL, nil)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	req.Header.Set("Referer", "https://m.douban.com/movie/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148")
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
	var payload struct {
		Items []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Latin    string `json:"latin_name"`
			Category string `json:"category"`
			Role     string `json:"character"`
			Avatar   struct {
				Normal string `json:"normal"`
				Large  string `json:"large"`
			} `json:"avatar"`
		} `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		httpx.OK(w, []any{})
		return
	}
	out := make([]map[string]any, 0, len(payload.Items))
	for _, it := range payload.Items {
		if strings.TrimSpace(it.Name) == "" {
			continue
		}
		avatar := normalizeDoubanImgURL(firstNonEmptyStr(it.Avatar.Large, it.Avatar.Normal))
		out = append(out, map[string]any{
			"source":       "douban",
			"id":           it.ID,
			"name":         it.Name,
			"character":    firstNonEmptyStr(it.Role, it.Category),
			"profile_path": avatar,
			"avatar":       avatar,
		})
	}
	httpx.OK(w, out)
}

func (s *Service) handleTMDBCredits(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	mt := strings.TrimSpace(r.PathValue("type"))
	kind := "movie"
	if mt == "电视剧" || strings.EqualFold(mt, "tv") {
		kind = "tv"
	}
	raw, err := s.tmdbGet(r.Context(), fmt.Sprintf("/%s/%s/credits", kind, url.PathEscape(id)), nil)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	cast, _ := raw["cast"].([]any)
	if cast == nil {
		httpx.OK(w, []any{})
		return
	}
	out := make([]map[string]any, 0, len(cast))
	for _, entry := range cast {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		cloned := make(map[string]any, len(m)+2)
		for k, v := range m {
			cloned[k] = v
		}
		cloned["source"] = "themoviedb"
		cloned["media_source"] = "themoviedb"
		out = append(out, cloned)
	}
	httpx.OK(w, out)
}

func (s *Service) handleTMDBSimilar(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	mt := strings.TrimSpace(r.PathValue("type"))
	kind, label := "movie", "电影"
	if mt == "电视剧" || strings.EqualFold(mt, "tv") {
		kind, label = "tv", "电视剧"
	}
	raw, err := s.tmdbGet(r.Context(), fmt.Sprintf("/%s/%s/similar", kind, url.PathEscape(id)), nil)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	httpx.OK(w, parseTMDBResults(raw, label))
}

func (s *Service) handleTMDBRecommend(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	mt := strings.TrimSpace(r.PathValue("type"))
	kind, label := "movie", "电影"
	if mt == "电视剧" || strings.EqualFold(mt, "tv") {
		kind, label = "tv", "电视剧"
	}
	raw, err := s.tmdbGet(r.Context(), fmt.Sprintf("/%s/%s/recommendations", kind, url.PathEscape(id)), nil)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	httpx.OK(w, parseTMDBResults(raw, label))
}

func (s *Service) handleTMDBSeasonEpisodes(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	season := strings.TrimSpace(r.PathValue("season"))
	if _, err := strconv.Atoi(id); err != nil {
		http.NotFound(w, r)
		return
	}
	if _, err := strconv.Atoi(season); err != nil {
		http.NotFound(w, r)
		return
	}
	raw, err := s.tmdbGet(r.Context(), fmt.Sprintf("/tv/%s/season/%s", url.PathEscape(id), url.PathEscape(season)), nil)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	eps, _ := raw["episodes"].([]any)
	if eps == nil {
		httpx.OK(w, []any{})
		return
	}
	httpx.OK(w, eps)
}

func (s *Service) searchDouban(ctx context.Context, query string) []MediaCard {
	q := strings.TrimSpace(query)
	if q == "" {
		return []MediaCard{}
	}
	apiURL := "https://m.douban.com/rexxar/api/v2/search?q=" + url.QueryEscape(q) + "&type=movie&count=20"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return []MediaCard{}
	}
	req.Header.Set("Referer", "https://m.douban.com/search")
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148")
	resp, err := s.client.Do(req)
	if err != nil {
		return []MediaCard{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return []MediaCard{}
	}
	var payload struct {
		Subjects struct {
			Items []struct {
				Target struct {
					ID           string `json:"id"`
					Title        string `json:"title"`
					Year         string `json:"year"`
					CardSubtitle string `json:"card_subtitle"`
					CoverURL     string `json:"cover_url"`
					Rating       struct {
						Value float64 `json:"value"`
					} `json:"rating"`
				} `json:"target"`
				TargetType string `json:"target_type"`
			} `json:"items"`
		} `json:"subjects"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return []MediaCard{}
	}
	cards := make([]MediaCard, 0, len(payload.Subjects.Items))
	for _, it := range payload.Subjects.Items {
		t := it.Target
		if strings.TrimSpace(t.Title) == "" || strings.TrimSpace(t.ID) == "" {
			continue
		}
		mt := "电影"
		if it.TargetType == "tv" {
			mt = "电视剧"
		}
		poster := normalizeDoubanImgURL(t.CoverURL)
		cards = append(cards, MediaCard{
			Source:       "douban",
			MediaSource:  "douban",
			MediaID:      t.ID,
			Type:         mt,
			Title:        t.Title,
			Year:         t.Year,
			Overview:     t.CardSubtitle,
			PosterPath:   poster,
			BackdropPath: poster,
			VoteAverage:  t.Rating.Value,
			MediaIDKey:   "douban",
		})
	}
	return cards
}
