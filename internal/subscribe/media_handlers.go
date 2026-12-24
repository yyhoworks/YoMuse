package subscribe

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/internal/auth"
	"github.com/yyhoworks/YoMuse/internal/httpx"
)

// canAccessSubscription enforces owner-or-admin authorization when a request carries auth context.
// Direct internal or unit-test calls without auth context remain unrestricted.
func canAccessSubscription(ctx context.Context, owner string) bool {
	actor := strings.TrimSpace(auth.UserFromContext(ctx))
	if actor == "" && auth.UserIDFromContext(ctx) == 0 {
		return true
	}
	if auth.IsSuperuserFromContext(ctx) {
		return true
	}
	return owner != "" && strings.EqualFold(strings.TrimSpace(owner), actor)
}

func filterVisibleSubscriptions(ctx context.Context, subs []Subscription) []Subscription {
	out := make([]Subscription, 0, len(subs))
	for _, sub := range subs {
		if canAccessSubscription(ctx, sub.Username) {
			out = append(out, sub)
		}
	}
	return out
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) {
	subs, err := s.List(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	subs = filterVisibleSubscriptions(r.Context(), subs)
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	count, _ := strconv.Atoi(r.URL.Query().Get("count"))
	if page > 0 && count > 0 {
		start := (page - 1) * count
		if start >= len(subs) {
			httpx.OK(w, []Subscription{})
			return
		}
		end := min(start+count, len(subs))
		httpx.OK(w, subs[start:end])
		return
	}
	httpx.OK(w, subs)
}

func (s *Service) handleGetOne(w http.ResponseWriter, r *http.Request) {
	sub, err := s.GetByID(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.Fail(w, http.StatusNotFound, "未找到该订阅")
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !canAccessSubscription(r.Context(), sub.Username) {
		httpx.Fail(w, http.StatusForbidden, "仅订阅创建者或管理员可查看该订阅")
		return
	}
	httpx.OK(w, sub)
}

type calendarEpisodeItem struct {
	EpisodeNumber int    `json:"episode_number"`
	Name          string `json:"name,omitempty"`
}

type calendarEventItem struct {
	Subscribe Subscription          `json:"subscribe"`
	Date      string                `json:"date"`
	Episodes  []calendarEpisodeItem `json:"episodes"`
	Runtime   *int                  `json:"runtime,omitempty"`
}

func normalizeDateDay(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 10 {
		day := s[:10]
		if _, err := time.Parse("2006-01-02", day); err == nil {
			return day
		}
	}
	return ""
}

func dateInCalendarRange(day, startDay, endDay string) bool {
	if day == "" {
		return false
	}
	if startDay != "" && day < startDay {
		return false
	}
	if endDay != "" && day > endDay {
		return false
	}
	return true
}

func (s *Service) handleCalendar(w http.ResponseWriter, r *http.Request) {
	subs, err := s.List(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	subs = filterVisibleSubscriptions(r.Context(), subs)

	startDay := normalizeDateDay(r.URL.Query().Get("start"))
	endDay := normalizeDateDay(r.URL.Query().Get("end"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 {
		page = 1
	}
	count, _ := strconv.Atoi(r.URL.Query().Get("count"))
	if count <= 0 || count > 200 {
		count = 50
	}

	activeSubs := make([]Subscription, 0, len(subs))
	for _, sub := range subs {
		if sub.State == "R" {
			activeSubs = append(activeSubs, sub)
		}
	}

	// Fetch TMDB schedules with bounded concurrency (6 workers) and a shared 12s budget so
	// large subscription lists never exceed the frontend calendar timeout.
	type schedResult struct {
		sched MediaSchedule
		ok    bool
	}
	schedules := make([]schedResult, len(activeSubs))
	if s.scheduleFn != nil && len(activeSubs) > 0 {
		budgetCtx, budgetCancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer budgetCancel()
		sem := make(chan struct{}, 6)
		var wg sync.WaitGroup
		for idx, sub := range activeSubs {
			if sub.TmdbID <= 0 {
				continue
			}
			wg.Add(1)
			go func(i int, item Subscription) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-budgetCtx.Done():
					return
				}
				callCtx, cancel := context.WithTimeout(budgetCtx, 4*time.Second)
				sc, serr := s.scheduleFn(callCtx, item.Type, item.TmdbID, item.Season)
				cancel()
				if serr == nil {
					schedules[i] = schedResult{sched: sc, ok: true}
				}
			}(idx, sub)
		}
		wg.Wait()
	}

	allEvents := make([]calendarEventItem, 0, len(activeSubs))
	for idx, sub := range activeSubs {
		sched := schedules[idx].sched
		schedOK := schedules[idx].ok

		if schedOK && sub.Type == "电视剧" && len(sched.Episodes) > 0 {
			byDay := make(map[string][]calendarEpisodeItem)
			runtimeByDay := make(map[string]int)
			for _, ep := range sched.Episodes {
				if sub.StartEpisode > 1 && ep.EpisodeNumber > 0 && ep.EpisodeNumber < sub.StartEpisode {
					continue
				}
				day := normalizeDateDay(ep.AirDate)
				if !dateInCalendarRange(day, startDay, endDay) {
					continue
				}
				byDay[day] = append(byDay[day], calendarEpisodeItem{
					EpisodeNumber: ep.EpisodeNumber,
					Name:          ep.Name,
				})
				if ep.Runtime > 0 && runtimeByDay[day] == 0 {
					runtimeByDay[day] = ep.Runtime
				}
			}
			for day, eps := range byDay {
				sort.Slice(eps, func(i, j int) bool { return eps[i].EpisodeNumber < eps[j].EpisodeNumber })
				var rt *int
				if v := runtimeByDay[day]; v > 0 {
					rt = &v
				}
				allEvents = append(allEvents, calendarEventItem{
					Subscribe: sub,
					Date:      day,
					Episodes:  eps,
					Runtime:   rt,
				})
			}
			continue
		}

		// Movie release date, TV season air date, or offline fallback using subscription update date.
		day := ""
		if schedOK {
			day = normalizeDateDay(sched.ReleaseDate)
			if day == "" {
				day = normalizeDateDay(sched.NextAirDate)
			}
		}
		if day == "" {
			day = normalizeDateDay(sub.UpdatedAt)
		}
		if day == "" {
			day = time.Now().Format("2006-01-02")
		}
		if !dateInCalendarRange(day, startDay, endDay) {
			continue
		}
		allEvents = append(allEvents, calendarEventItem{
			Subscribe: sub,
			Date:      day,
			Episodes:  []calendarEpisodeItem{},
		})
	}

	sort.Slice(allEvents, func(i, j int) bool {
		if allEvents[i].Date != allEvents[j].Date {
			return allEvents[i].Date < allEvents[j].Date
		}
		return allEvents[i].Subscribe.Name < allEvents[j].Subscribe.Name
	})

	total := len(allEvents)
	startIdx := (page - 1) * count
	if startIdx >= total {
		httpx.OK(w, map[string]any{"items": []calendarEventItem{}, "total": total})
		return
	}
	endIdx := min(startIdx+count, total)
	httpx.OK(w, map[string]any{"items": allEvents[startIdx:endIdx], "total": total})
}

func resolveSubscribeMediaTarget(rawID, querySource string) (source string, tmdbID int, cleanID string) {
	id := strings.TrimSpace(rawID)
	src := strings.ToLower(strings.TrimSpace(querySource))
	switch {
	case strings.HasPrefix(id, "tmdb:"):
		src = "themoviedb"
		id = strings.TrimPrefix(id, "tmdb:")
	case strings.HasPrefix(id, "themoviedb:"):
		src = "themoviedb"
		id = strings.TrimPrefix(id, "themoviedb:")
	case strings.HasPrefix(id, "douban:"):
		src = "douban"
		id = strings.TrimPrefix(id, "douban:")
	case strings.HasPrefix(id, "bangumi:"):
		src = "bangumi"
		id = strings.TrimPrefix(id, "bangumi:")
	}
	if src == "" {
		src = "themoviedb"
	}
	if src == "themoviedb" || src == "tmdb" {
		n, err := strconv.Atoi(strings.TrimSpace(id))
		if err == nil && n > 0 {
			return "themoviedb", n, id
		}
	}
	return src, 0, id
}

func parseOptionalSeason(raw string) (season int, hasSeason bool, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false, nil
	}
	n, perr := strconv.Atoi(trimmed)
	if perr != nil || n < 0 {
		return 0, true, strconv.ErrSyntax
	}
	return n, true, nil
}

func (s *Service) handleGetByMedia(w http.ResponseWriter, r *http.Request) {
	source, tmdbID, cleanID := resolveSubscribeMediaTarget(r.PathValue("id"), r.URL.Query().Get("media_source"))
	season, hasSeason, err := parseOptionalSeason(r.URL.Query().Get("season"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的季号")
		return
	}
	if source != "themoviedb" || tmdbID <= 0 {
		// Non-TMDB IDs must never be matched against tmdb_id to prevent cross-source collisions.
		subs, lerr := s.List(r.Context())
		if lerr == nil {
			for _, sub := range subs {
				if sub.ID == cleanID {
					if hasSeason && sub.Season != season {
						continue
					}
					if !canAccessSubscription(r.Context(), sub.Username) {
						continue
					}
					httpx.OK(w, sub)
					return
				}
			}
		}
		httpx.OK(w, nil)
		return
	}
	subs, err := s.List(r.Context())
	if err != nil {
		httpx.OK(w, nil)
		return
	}
	for _, sub := range subs {
		if sub.TmdbID != tmdbID {
			continue
		}
		if hasSeason && sub.Season != season {
			continue
		}
		if !canAccessSubscription(r.Context(), sub.Username) {
			continue
		}
		httpx.OK(w, sub)
		return
	}
	httpx.OK(w, nil)
}

func (s *Service) handleDeleteByMedia(w http.ResponseWriter, r *http.Request) {
	source, tmdbID, _ := resolveSubscribeMediaTarget(r.PathValue("id"), r.URL.Query().Get("media_source"))
	season, hasSeason, err := parseOptionalSeason(r.URL.Query().Get("season"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的季号")
		return
	}
	if source != "themoviedb" || tmdbID <= 0 {
		httpx.Fail(w, http.StatusBadRequest, "仅支持按已映射的 TMDB 媒体身份删除订阅")
		return
	}
	subs, lerr := s.List(r.Context())
	if lerr != nil {
		httpx.Fail(w, http.StatusInternalServerError, lerr.Error())
		return
	}
	var targetIDs []string
	for _, sub := range subs {
		if sub.TmdbID != tmdbID {
			continue
		}
		if hasSeason && sub.Season != season {
			continue
		}
		if !canAccessSubscription(r.Context(), sub.Username) {
			httpx.Fail(w, http.StatusForbidden, "仅订阅创建者或管理员可删除该订阅")
			return
		}
		targetIDs = append(targetIDs, sub.ID)
	}
	for _, id := range targetIDs {
		if _, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM subscriptions WHERE id = ?`, id); err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, _ = s.store.DB().ExecContext(r.Context(), `DELETE FROM sub_torrents WHERE sub_id = ?`, id)
		s.cancelActiveSearches(id)
	}
	httpx.OK(w, map[string]any{"deleted": true})
}

func (s *Service) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	state := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("state")))
	if state != "R" && state != "P" && state != "S" {
		httpx.Fail(w, http.StatusBadRequest, "无效的订阅状态")
		return
	}
	existing, err := s.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.Fail(w, http.StatusNotFound, "未找到该订阅")
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !canAccessSubscription(r.Context(), existing.Username) {
		httpx.Fail(w, http.StatusForbidden, "仅订阅创建者或管理员可修改该订阅状态")
		return
	}
	if _, err := s.store.DB().ExecContext(r.Context(), `UPDATE subscriptions SET state = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, state, id); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if state != "R" {
		s.cancelActiveSearches(id)
	}
	httpx.OK(w, map[string]any{"id": id, "state": state})
}
