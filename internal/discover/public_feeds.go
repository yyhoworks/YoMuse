package discover

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

type feedCacheEntry struct {
	cards   []MediaCard
	expires time.Time
}

var (
	publicFeedMu    sync.RWMutex
	publicFeedCache = map[string]feedCacheEntry{}
)

func getCachedFeed(key string) ([]MediaCard, bool) {
	publicFeedMu.RLock()
	ent, ok := publicFeedCache[key]
	publicFeedMu.RUnlock()
	if !ok || time.Now().After(ent.expires) {
		return nil, false
	}
	return ent.cards, true
}

func setCachedFeed(key string, cards []MediaCard, ttl time.Duration) {
	if len(cards) == 0 {
		return
	}
	publicFeedMu.Lock()
	publicFeedCache[key] = feedCacheEntry{cards: cards, expires: time.Now().Add(ttl)}
	publicFeedMu.Unlock()
}

// doubanCollectionSlug maps MP3 recommend/discover endpoints to Douban Rexxar collections.
func doubanCollectionSlug(source string) (slug, mediaType string) {
	s := strings.ToLower(strings.TrimSpace(source))
	switch {
	case strings.Contains(s, "showing"):
		return "movie_showing", "电影"
	case strings.Contains(s, "top250"):
		return "movie_top250", "电影"
	case strings.Contains(s, "movie_hot"), strings.Contains(s, "tmdb_movies"):
		return "movie_hot_gaia", "电影"
	case strings.Contains(s, "movies"):
		return "movie_soon", "电影"
	case strings.Contains(s, "animation"), strings.Contains(s, "bilibili"):
		return "tv_animation", "电视剧"
	case strings.Contains(s, "weekly_chinese"), strings.Contains(s, "domestic"), strings.Contains(s, "tencent"), strings.Contains(s, "mgtv"), strings.Contains(s, "migu"):
		return "tv_chinese_best_weekly", "电视剧"
	case strings.Contains(s, "weekly_global"), strings.Contains(s, "american"):
		return "tv_global_best_weekly", "电视剧"
	case strings.Contains(s, "variety"):
		return "show_hot", "电视剧"
	case strings.Contains(s, "tv"):
		return "tv_hot", "电视剧"
	default:
		return "movie_real_time_hotest", "电影"
	}
}

func (s *Service) fetchDoubanCollection(ctx context.Context, slug, mediaType string, page int) []MediaCard {
	if page <= 0 {
		page = 1
	}
	const pageSize = 20
	cacheKey := fmt.Sprintf("douban:%s:%d", slug, page)
	if cached, ok := getCachedFeed(cacheKey); ok {
		return cached
	}
	start := (page - 1) * pageSize
	apiURL := fmt.Sprintf("https://m.douban.com/rexxar/api/v2/subject_collection/%s/items?start=%d&count=%d", slug, start, pageSize)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return []MediaCard{}
	}
	req.Header.Set("Referer", "https://m.douban.com/movie/")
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
		Items []struct {
			ID          string `json:"id"`
			Title       string `json:"title"`
			Year        string `json:"year"`
			Type        string `json:"type"`
			CardSub     string `json:"card_subtitle"`
			Description string `json:"info"`
			Rating      struct {
				Value float64 `json:"value"`
			} `json:"rating"`
			Cover struct {
				URL string `json:"url"`
			} `json:"cover"`
			Pic struct {
				Normal string `json:"normal"`
				Large  string `json:"large"`
			} `json:"pic"`
		} `json:"subject_collection_items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return []MediaCard{}
	}

	cards := make([]MediaCard, 0, len(payload.Items))
	for _, it := range payload.Items {
		if strings.TrimSpace(it.Title) == "" {
			continue
		}
		mt := mediaType
		if mt == "" {
			if it.Type == "tv" {
				mt = "电视剧"
			} else {
				mt = "电影"
			}
		}
		poster := it.Pic.Large
		if poster == "" {
			poster = it.Cover.URL
		}
		if poster == "" {
			poster = it.Pic.Normal
		}
		poster = normalizeDoubanImgURL(poster)
		year := strings.TrimSpace(it.Year)
		if year == "" && len(it.CardSub) >= 4 && it.CardSub[0] >= '1' && it.CardSub[0] <= '2' {
			year = it.CardSub[:4]
		}
		cards = append(cards, MediaCard{
			Source:       "douban",
			MediaSource:  "douban",
			MediaID:      it.ID,
			Type:         mt,
			Title:        it.Title,
			Year:         year,
			Overview:     strings.TrimSpace(it.CardSub),
			PosterPath:   poster,
			BackdropPath: poster,
			VoteAverage:  it.Rating.Value,
			MediaIDKey:   "douban",
		})
	}
	setCachedFeed(cacheKey, cards, 5*time.Minute)
	return cards
}

func paginateCards(cards []MediaCard, page, pageSize int) []MediaCard {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	start := (page - 1) * pageSize
	if start >= len(cards) {
		return []MediaCard{}
	}
	end := start + pageSize
	if end > len(cards) {
		end = len(cards)
	}
	return cards[start:end]
}

func (s *Service) fetchBangumiCalendar(ctx context.Context, page int) []MediaCard {
	const cacheKey = "bangumi:calendar"
	if cached, ok := getCachedFeed(cacheKey); ok {
		return paginateCards(cached, page, 20)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.bgm.tv/calendar", nil)
	if err != nil {
		return []MediaCard{}
	}
	req.Header.Set("User-Agent", "YoMuse/0.2 (https://github.com/yyhoworks/YoMuse)")
	resp, err := s.client.Do(req)
	if err != nil {
		return []MediaCard{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return []MediaCard{}
	}
	var days []struct {
		Items []struct {
			ID      int    `json:"id"`
			Name    string `json:"name"`
			NameCN  string `json:"name_cn"`
			AirDate string `json:"air_date"`
			Summary string `json:"summary"`
			Rating  struct {
				Score float64 `json:"score"`
			} `json:"rating"`
			Images struct {
				Large  string `json:"large"`
				Common string `json:"common"`
			} `json:"images"`
		} `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&days); err != nil {
		return []MediaCard{}
	}
	cards := make([]MediaCard, 0, 32)
	for _, day := range days {
		for _, it := range day.Items {
			title := strings.TrimSpace(it.NameCN)
			if title == "" {
				title = strings.TrimSpace(it.Name)
			}
			if title == "" {
				continue
			}
			year := ""
			if len(it.AirDate) >= 4 {
				year = it.AirDate[:4]
			}
			poster := it.Images.Large
			if poster == "" {
				poster = it.Images.Common
			}
			cards = append(cards, MediaCard{
				Source:        "bangumi",
				MediaSource:   "bangumi",
				MediaID:       fmt.Sprintf("%d", it.ID),
				Type:          "电视剧",
				Title:         title,
				OriginalTitle: it.Name,
				Year:          year,
				Overview:      strings.TrimSpace(it.Summary),
				PosterPath:    poster,
				BackdropPath:  poster,
				VoteAverage:   it.Rating.Score,
				MediaIDKey:    "bangumi",
			})
		}
	}
	setCachedFeed(cacheKey, cards, 15*time.Minute)
	return paginateCards(cards, page, 20)
}

// fetchBilibiliPGC queries Bilibili's real public PGC anime index API (no login required), cached 15m.
func (s *Service) fetchBilibiliPGC(ctx context.Context, page int) []MediaCard {
	if page <= 0 {
		page = 1
	}
	cacheKey := fmt.Sprintf("bilibili:pgc:%d", page)
	if cached, ok := getCachedFeed(cacheKey); ok {
		return cached
	}
	apiURL := fmt.Sprintf("https://api.bilibili.com/pgc/season/index/result?season_type=1&type=1&st=1&order=2&sort=0&page=%d&pagesize=20", page)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://www.bilibili.com/anime/index/")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var payload struct {
		Code int `json:"code"`
		Data struct {
			List []struct {
				SeasonID  int    `json:"season_id"`
				Title     string `json:"title"`
				Cover     string `json:"cover"`
				Score     string `json:"score"`
				IndexShow string `json:"index_show"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil || payload.Code != 0 {
		return nil
	}
	cards := make([]MediaCard, 0, len(payload.Data.List))
	for _, it := range payload.Data.List {
		if strings.TrimSpace(it.Title) == "" {
			continue
		}
		var score float64
		_, _ = fmt.Sscanf(strings.TrimSpace(it.Score), "%f", &score)
		cover := strings.Replace(strings.TrimSpace(it.Cover), "http://", "https://", 1)
		cards = append(cards, MediaCard{
			Source:       "bilibili",
			MediaSource:  "bilibili",
			MediaID:      fmt.Sprintf("%d", it.SeasonID),
			Type:         "电视剧",
			Title:        strings.TrimSpace(it.Title),
			Overview:     strings.TrimSpace(it.IndexShow),
			PosterPath:   cover,
			BackdropPath: cover,
			VoteAverage:  score,
			MediaIDKey:   "bilibili",
		})
	}
	setCachedFeed(cacheKey, cards, 15*time.Minute)
	return cards
}
