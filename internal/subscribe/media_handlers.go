package subscribe

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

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

func (s *Service) handleCalendar(w http.ResponseWriter, r *http.Request) {
	subs, err := s.List(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	subs = filterVisibleSubscriptions(r.Context(), subs)
	items := make([]map[string]any, 0, len(subs))
	for _, sub := range subs {
		if sub.State != "R" {
			continue
		}
		items = append(items, map[string]any{
			"id":     sub.ID,
			"title":  sub.Name,
			"type":   sub.Type,
			"season": sub.Season,
			"tmdbid": sub.TmdbID,
			"date":   sub.UpdatedAt,
		})
	}
	httpx.OK(w, map[string]any{"items": items, "total": len(items)})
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
	httpx.OK(w, map[string]any{"id": id, "state": state})
}
