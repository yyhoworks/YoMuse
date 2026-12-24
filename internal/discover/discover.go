package discover

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/store"
)

// MediaCard matches MoviePilot-Frontend's MediaInfo card + useMediaSubscribe identity contract.
type MediaCard struct {
	Source        string  `json:"source"`
	MediaSource   string  `json:"media_source"`
	MediaID       string  `json:"media_id"`
	Type          string  `json:"type"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"original_title,omitempty"`
	Year          string  `json:"year,omitempty"`
	TmdbID        int     `json:"tmdb_id,omitempty"`
	Overview      string  `json:"overview,omitempty"`
	PosterPath    string  `json:"poster_path,omitempty"`
	BackdropPath  string  `json:"backdrop_path,omitempty"`
	VoteAverage   float64 `json:"vote_average,omitempty"`
	MediaIDKey    string  `json:"mediaid_prefix,omitempty"`
}

// Service powers Discover, Recommend, TMDB lookup, 4 CN video feeds, and WASM+TMDB+LLM recognition.
type Service struct {
	store      *store.Store
	pool       *mpcore.Pool
	cacheKeyFn func() string
	llmFallFn  func(context.Context, string) (string, string, int, error)
	client     *http.Client

	recogMu    sync.RWMutex
	recogCache map[string]cachedRecognized
	mappingMu  sync.Mutex
}

func New(st *store.Store, pool *mpcore.Pool, cacheKeyFn func() string, llmFn func(context.Context, string) (string, string, int, error)) *Service {
	return &Service{
		store:      st,
		pool:       pool,
		cacheKeyFn: cacheKeyFn,
		llmFallFn:  llmFn,
		client:     &http.Client{Timeout: 15 * time.Second},
		recogCache: map[string]cachedRecognized{},
	}
}

func (s *Service) tmdbBaseAndKey(ctx context.Context) (string, string) {
	domain, ok, _ := s.store.GetSetting(ctx, "TMDB_API_DOMAIN")
	if !ok || strings.TrimSpace(domain) == "" {
		domain = "api.themoviedb.org"
	}
	key, _, _ := s.store.GetSetting(ctx, "TMDB_API_KEY")
	if strings.TrimSpace(key) == "" {
		key = os.Getenv("TMDB_API_KEY")
	}
	return "https://" + strings.TrimRight(strings.TrimPrefix(strings.TrimPrefix(domain, "https://"), "http://"), "/"), strings.TrimSpace(key)
}

func (s *Service) tmdbGet(ctx context.Context, path string, q url.Values) (map[string]any, error) {
	base, key := s.tmdbBaseAndKey(ctx)
	if key == "" {
		return nil, fmt.Errorf("未配置 TMDB_API_KEY")
	}
	if q == nil {
		q = url.Values{}
	}
	q.Set("api_key", key)
	if q.Get("language") == "" {
		q.Set("language", "zh-CN")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/3"+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("TMDB HTTP %d", resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func parseTMDBResults(raw map[string]any, mediaType string) []MediaCard {
	rows, _ := raw["results"].([]any)
	out := make([]MediaCard, 0, len(rows))
	for _, item := range rows {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		mt := mediaType
		if mt == "" {
			if s, _ := m["media_type"].(string); s == "tv" {
				mt = "电视剧"
			} else {
				mt = "电影"
			}
		}
		title, _ := m["title"].(string)
		orig, _ := m["original_title"].(string)
		date, _ := m["release_date"].(string)
		if title == "" {
			title, _ = m["name"].(string)
			orig, _ = m["original_name"].(string)
			date, _ = m["first_air_date"].(string)
		}
		year := ""
		if len(date) >= 4 {
			year = date[:4]
		}
		idF, _ := m["id"].(float64)
		tmdbID := int(idF)
		vote, _ := m["vote_average"].(float64)
		poster, _ := m["poster_path"].(string)
		backdrop, _ := m["backdrop_path"].(string)
		overview, _ := m["overview"].(string)
		if poster != "" && !strings.HasPrefix(poster, "http") {
			poster = "https://image.tmdb.org/t/p/w500" + poster
		}
		if backdrop != "" && !strings.HasPrefix(backdrop, "http") {
			backdrop = "https://image.tmdb.org/t/p/w1280" + backdrop
		}
		out = append(out, MediaCard{
			Source:        "themoviedb",
			MediaSource:   "themoviedb",
			MediaID:       strconv.Itoa(tmdbID),
			Type:          mt,
			Title:         title,
			OriginalTitle: orig,
			Year:          year,
			TmdbID:        tmdbID,
			Overview:      overview,
			PosterPath:    poster,
			BackdropPath:  backdrop,
			VoteAverage:   vote,
			MediaIDKey:    "tmdb",
		})
	}
	return out
}

// SearchTMDB queries TMDB multi/movie/tv endpoints for matching titles.
func (s *Service) SearchTMDB(ctx context.Context, title, year, mediaType string) ([]MediaCard, error) {
	q := url.Values{"query": {title}}
	ep := "/search/multi"
	switch mediaType {
	case "电影", "movie":
		ep = "/search/movie"
		if year != "" {
			q.Set("year", year)
		}
	case "电视剧", "tv":
		ep = "/search/tv"
		if year != "" {
			q.Set("first_air_date_year", year)
		}
	}
	raw, err := s.tmdbGet(ctx, ep, q)
	if err != nil {
		return nil, err
	}
	return parseTMDBResults(raw, mediaType), nil
}

// ExtraCNDiscoverSources exposes the 4 lightweight built-in Chinese platform tabs.
func ExtraCNDiscoverSources() []map[string]any {
	return []map[string]any{
		{"name": "腾讯视频", "mediaid_prefix": "tencent", "api_path": "discover/tencent", "filter_params": map[string]any{"channel": "tv"}, "filter_ui": []any{}},
		{"name": "芒果TV", "mediaid_prefix": "mgtv", "api_path": "discover/mgtv", "filter_params": map[string]any{"channel": "tv"}, "filter_ui": []any{}},
		{"name": "哔哩哔哩", "mediaid_prefix": "bilibili", "api_path": "discover/bilibili", "filter_params": map[string]any{"channel": "anime"}, "filter_ui": []any{}},
		{"name": "咪咕视频", "mediaid_prefix": "migu", "api_path": "discover/migu", "filter_params": map[string]any{"channel": "tv"}, "filter_ui": []any{}},
	}
}

func (s *Service) fetchCNDiscover(ctx context.Context, source string, page int) []MediaCard {
	if source == "bilibili" {
		if cards := s.fetchBilibiliPGC(ctx, page); len(cards) > 0 {
			return cards
		}
	}
	q := url.Values{"page": {strconv.Itoa(max(1, page))}, "sort_by": {"popularity.desc"}, "with_original_language": {"zh"}}
	ep := "/discover/tv"
	switch source {
	case "tencent":
		q.Set("with_networks", "2007")
	case "mgtv":
		q.Set("with_networks", "1631")
	case "bilibili":
		q.Set("with_genres", "16")
	case "migu":
		q.Set("with_origin_country", "CN")
	}
	raw, err := s.tmdbGet(ctx, ep, q)
	if err != nil {
		slug, mt := doubanCollectionSlug(source)
		return s.fetchDoubanCollection(ctx, slug, mt, page)
	}
	cards := parseTMDBResults(raw, "电视剧")
	for i := range cards {
		cards[i].Source = source
	}
	return cards
}

// RegisterRoutes mounts discover, recommend, and media recognition routes.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/discover/source", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, ExtraCNDiscoverSources())
	})
	mux.HandleFunc("GET /api/v1/recommend/source", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/media/source", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []map[string]any{
			{
				"name":                "豆瓣",
				"source":              "douban",
				"media_source":        "douban",
				"media_types":         []string{"电影", "电视剧"},
				"discover_supported":  true,
				"recommend_supported": true,
				"enabled":             true,
			},
			{
				"name":                "Bangumi",
				"source":              "bangumi",
				"media_source":        "bangumi",
				"media_types":         []string{"电视剧"},
				"discover_supported":  true,
				"recommend_supported": true,
				"enabled":             true,
			},
			{
				"name":                "TheMovieDb",
				"source":              "themoviedb",
				"media_source":        "themoviedb",
				"media_types":         []string{"电影", "电视剧"},
				"discover_supported":  true,
				"recommend_supported": true,
				"enabled":             true,
			},
		})
	})
	mux.HandleFunc("GET /api/v1/discover/{source}", s.handleDiscover)
	mux.HandleFunc("GET /api/v1/recommend/{source}", s.handleRecommend)
	mux.HandleFunc("GET /api/v1/media/search", s.handleMediaSearch)
	mux.HandleFunc("POST /api/v1/media/status", s.handleMediaStatus)
	mux.HandleFunc("GET /api/v1/media/recognize", s.handleRecognize)
	mux.HandleFunc("GET /api/v1/media/groups/{id}", s.handleMediaGroups)
	mux.HandleFunc("GET /api/v1/media/group/seasons/{id}", s.handleMediaGroupSeasons)
	mux.HandleFunc("GET /api/v1/media/seasons", s.handleMediaSeasons)
	mux.HandleFunc("GET /api/v1/media/mapping", s.handleMediaMapping)
	mux.HandleFunc("POST /api/v1/media/mapping/match", s.handleMatchMediaMapping)
	mux.HandleFunc("GET /api/v1/tmdb/credits/{id}/{type}", s.handleTMDBCredits)
	mux.HandleFunc("GET /api/v1/tmdb/similar/{id}/{type}", s.handleTMDBSimilar)
	s.registerPersonRoutes(mux)
	mux.HandleFunc("GET /api/v1/tmdb/{id}/{season}", s.handleTMDBSeasonEpisodes)
	mux.HandleFunc("GET /api/v1/tmdb/recommend/{id}/{type}", s.handleTMDBRecommend)
	mux.HandleFunc("GET /api/v1/douban/credits/{id}/{type}", s.handleDoubanCredits)
	mux.HandleFunc("GET /api/v1/douban/recommend/{id}/{type}", func(w http.ResponseWriter, r *http.Request) {
		slug, label := doubanCollectionSlug("douban_movie_hot")
		if r.PathValue("type") == "电视剧" || strings.EqualFold(r.PathValue("type"), "tv") {
			slug, label = doubanCollectionSlug("douban_tv_hot")
		}
		httpx.OK(w, s.fetchDoubanCollection(r.Context(), slug, label, 1))
	})
	mux.HandleFunc("GET /api/v1/bangumi/credits/{id}", s.handleBangumiCredits)
	mux.HandleFunc("GET /api/v1/bangumi/recommend/{id}", func(w http.ResponseWriter, r *http.Request) {
		httpx.OK(w, s.fetchBangumiCalendar(r.Context(), 1))
	})
	mux.HandleFunc("GET /api/v1/media/{id}", s.handleMediaDetail)
}

func (s *Service) handleDiscover(w http.ResponseWriter, r *http.Request) {
	source := strings.ToLower(r.PathValue("source"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 {
		page = 1
	}
	mt := r.URL.Query().Get("mtype")
	switch {
	case source == "tencent" || source == "mgtv" || source == "bilibili" || source == "migu":
		httpx.OK(w, s.fetchCNDiscover(r.Context(), source, page))
		return
	case strings.Contains(source, "bangumi"):
		httpx.OK(w, s.fetchBangumiCalendar(r.Context(), page))
		return
	case strings.Contains(source, "douban"):
		hint := source
		if mt == "电视剧" || mt == "tv" {
			hint = "douban_tv_hot"
		} else if mt == "电影" || mt == "movie" {
			hint = "douban_movie_hot"
		}
		slug, label := doubanCollectionSlug(hint)
		httpx.OK(w, s.fetchDoubanCollection(r.Context(), slug, label, page))
		return
	default:
		ep := "/discover/movie"
		label := "电影"
		if mt == "电视剧" || mt == "tv" || strings.Contains(source, "tv") {
			ep = "/discover/tv"
			label = "电视剧"
		}
		q := url.Values{"page": {strconv.Itoa(page)}, "sort_by": {"popularity.desc"}}
		for _, k := range []string{"sort_by", "with_genres", "with_original_language", "vote_average.gte", "with_watch_providers"} {
			if v := strings.TrimSpace(r.URL.Query().Get(k)); v != "" {
				q.Set(k, v)
			}
		}
		raw, err := s.tmdbGet(r.Context(), ep, q)
		if err != nil {
			hint := "douban_movie_hot"
			if label == "电视剧" {
				hint = "douban_tv_hot"
			}
			slug, dl := doubanCollectionSlug(hint)
			httpx.OK(w, s.fetchDoubanCollection(r.Context(), slug, dl, page))
			return
		}
		httpx.OK(w, parseTMDBResults(raw, label))
	}
}

func (s *Service) handleRecommend(w http.ResponseWriter, r *http.Request) {
	source := strings.ToLower(r.PathValue("source"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 {
		page = 1
	}
	switch {
	case strings.Contains(source, "music"):
		// Music module is intentionally retired (MUSIC_ENABLE=false); return empty instead of misrouting to Douban movies.
		httpx.OK(w, []MediaCard{})
		return
	case strings.Contains(source, "bangumi"):
		httpx.OK(w, s.fetchBangumiCalendar(r.Context(), page))
		return
	case strings.Contains(source, "douban"):
		slug, label := doubanCollectionSlug(source)
		httpx.OK(w, s.fetchDoubanCollection(r.Context(), slug, label, page))
		return
	}
	ep := "/trending/all/week"
	label := ""
	switch {
	case strings.Contains(source, "movie"):
		ep, label = "/movie/popular", "电影"
	case strings.Contains(source, "tv"):
		ep, label = "/tv/popular", "电视剧"
	}
	raw, err := s.tmdbGet(r.Context(), ep, url.Values{"page": {strconv.Itoa(page)}})
	if err != nil {
		slug, dl := doubanCollectionSlug(source)
		httpx.OK(w, s.fetchDoubanCollection(r.Context(), slug, dl, page))
		return
	}
	httpx.OK(w, parseTMDBResults(raw, label))
}

func (s *Service) handleMediaSearch(w http.ResponseWriter, r *http.Request) {
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	if title == "" {
		httpx.OK(w, []MediaCard{})
		return
	}
	cards, err := s.SearchTMDB(r.Context(), title, r.URL.Query().Get("year"), r.URL.Query().Get("type"))
	if err != nil || len(cards) == 0 {
		httpx.OK(w, s.searchDouban(r.Context(), title))
		return
	}
	httpx.OK(w, cards)
}

func (s *Service) handleRecognize(w http.ResponseWriter, r *http.Request) {
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	subtitle := strings.TrimSpace(r.URL.Query().Get("subtitle"))
	if title == "" {
		httpx.Fail(w, http.StatusBadRequest, "缺少标题")
		return
	}
	var meta any
	var searchTitle, searchEN, searchYear, searchType string
	var hintTmdbID int
	if s.pool != nil {
		if batch, err := s.pool.ParseMetaBatch(r.Context(), []mpcore.MetaItem{{Title: title, Subtitle: subtitle}}); err == nil && len(batch) > 0 {
			res := batch[0]
			meta = res
			if res.CNName != "" {
				searchTitle = res.CNName
			} else if res.ENName != "" {
				searchTitle = res.ENName
			}
			searchEN = res.ENName
			searchYear = res.Year
			searchType = res.MediaType
			if res.TMDBID != nil && *res.TMDBID > 0 {
				hintTmdbID = int(*res.TMDBID)
			}
		}
	}
	if searchTitle == "" {
		searchTitle = title
	}
	var matched *MediaCard
	if rec, err := s.RecognizeMedia(r.Context(), title, searchTitle, searchEN, searchYear, searchType, hintTmdbID); err == nil && rec.TmdbID > 0 {
		matched = &MediaCard{
			Source:        "themoviedb",
			MediaSource:   "themoviedb",
			MediaID:       strconv.Itoa(rec.TmdbID),
			Type:          rec.MediaType,
			Title:         rec.Title,
			OriginalTitle: rec.OriginalTitle,
			Year:          rec.Year,
			TmdbID:        rec.TmdbID,
			Overview:      rec.Overview,
			PosterPath:    rec.PosterPath,
			BackdropPath:  rec.BackdropPath,
			VoteAverage:   rec.VoteAverage,
			MediaIDKey:    "tmdb",
		}
	}
	httpx.OK(w, map[string]any{
		"meta_info":  meta,
		"media_info": matched,
	})
}
