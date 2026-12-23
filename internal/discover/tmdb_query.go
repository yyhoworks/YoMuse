package discover

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// ScheduleEpisode describes one TMDB season episode air date & title for calendar views.
type ScheduleEpisode struct {
	EpisodeNumber int    `json:"episode_number"`
	Name          string `json:"name,omitempty"`
	AirDate       string `json:"air_date,omitempty"`
	Runtime       int    `json:"runtime,omitempty"`
}

// MediaScheduleInfo holds TMDB release/air dates and episode counts used by Subscribe Guard v2 and calendar.
type MediaScheduleInfo struct {
	MediaType       string            `json:"media_type"`
	TmdbID          int               `json:"tmdb_id"`
	Season          int               `json:"season"`
	ReleaseDate     string            `json:"release_date"`
	NextAirDate     string            `json:"next_air_date"`
	LastAirDate     string            `json:"last_air_date"`
	TotalEpisodes   int               `json:"total_episodes"`
	Status          string            `json:"status"`
	EpisodeAirDates []string          `json:"episode_air_dates"`
	Episodes        []ScheduleEpisode `json:"episodes,omitempty"`
}

// QueryTMDB executes a validated relative TMDB v3 GET request for internal callers and sandboxed scripts.
func (s *Service) QueryTMDB(ctx context.Context, rawPath string, query map[string]string) (map[string]any, error) {
	p := strings.TrimSpace(rawPath)
	if !strings.HasPrefix(p, "/") || strings.Contains(p, "://") || strings.Contains(p, "..") {
		return nil, fmt.Errorf("无效的 TMDB 相对路径: %q", rawPath)
	}
	if idx := strings.IndexByte(p, '?'); idx >= 0 {
		p = p[:idx]
	}
	allowed := false
	for _, prefix := range []string{"/movie/", "/tv/", "/person/", "/search/", "/trending/", "/discover/", "/genre/"} {
		if strings.HasPrefix(p, prefix) {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, fmt.Errorf("仅允许查询标准 TMDB 只读路径（movie/tv/person/search/trending/discover/genre）")
	}
	q := url.Values{}
	for k, v := range query {
		kk := strings.TrimSpace(k)
		if kk == "" || strings.EqualFold(kk, "api_key") {
			continue
		}
		q.Set(kk, v)
	}
	return s.tmdbGet(ctx, p, q)
}

// FetchMediaSchedule fetches TMDB release date, season episode air dates, and episode count for guard evaluation.
func (s *Service) FetchMediaSchedule(ctx context.Context, mediaType string, tmdbID, season int) (MediaScheduleInfo, error) {
	info := MediaScheduleInfo{
		MediaType: mediaType,
		TmdbID:    tmdbID,
		Season:    season,
	}
	if tmdbID <= 0 {
		return info, fmt.Errorf("无效的 TMDB ID")
	}
	if mediaType == "电影" || strings.EqualFold(mediaType, "movie") {
		raw, err := s.tmdbGet(ctx, fmt.Sprintf("/movie/%d", tmdbID), nil)
		if err != nil {
			return info, err
		}
		info.ReleaseDate, _ = raw["release_date"].(string)
		info.Status, _ = raw["status"].(string)
		return info, nil
	}

	tvRaw, err := s.tmdbGet(ctx, fmt.Sprintf("/tv/%d", tmdbID), nil)
	if err != nil {
		return info, err
	}
	info.Status, _ = tvRaw["status"].(string)
	info.ReleaseDate, _ = tvRaw["first_air_date"].(string)
	if lastAir, _ := tvRaw["last_air_date"].(string); lastAir != "" {
		info.LastAirDate = lastAir
	}
	if nextEp, ok := tvRaw["next_episode_to_air"].(map[string]any); ok {
		if ad, _ := nextEp["air_date"].(string); ad != "" {
			info.NextAirDate = ad
		}
	}

	targetSeason := season
	if targetSeason <= 0 {
		targetSeason = 1
	}
	seasonRaw, err := s.tmdbGet(ctx, fmt.Sprintf("/tv/%d/season/%d", tmdbID, targetSeason), nil)
	if err != nil {
		return info, err
	}
	if seasonRaw != nil {
		if sad, _ := seasonRaw["air_date"].(string); strings.TrimSpace(sad) != "" {
			info.ReleaseDate = strings.TrimSpace(sad)
		}
		if eps, ok := seasonRaw["episodes"].([]any); ok {
			info.TotalEpisodes = len(eps)
			dates := make([]string, 0, len(eps))
			epList := make([]ScheduleEpisode, 0, len(eps))
			for idx, item := range eps {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				epNum := idx + 1
				if rawNum, ok := m["episode_number"].(float64); ok && int(rawNum) > 0 {
					epNum = int(rawNum)
				}
				epName, _ := m["name"].(string)
				runtime := 0
				if rawRT, ok := m["runtime"].(float64); ok && int(rawRT) > 0 {
					runtime = int(rawRT)
				}
				airDate := ""
				if ad, _ := m["air_date"].(string); len(strings.TrimSpace(ad)) >= 10 {
					airDate = strings.TrimSpace(ad)[:10]
					dates = append(dates, airDate)
				}
				epList = append(epList, ScheduleEpisode{
					EpisodeNumber: epNum,
					Name:          strings.TrimSpace(epName),
					AirDate:       airDate,
					Runtime:       runtime,
				})
			}
			sort.Strings(dates)
			info.EpisodeAirDates = dates
			info.Episodes = epList
		}
	}
	return info, nil
}
