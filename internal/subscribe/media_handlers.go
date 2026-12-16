package subscribe

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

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
	if hasSeason {
		if _, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM subscriptions WHERE tmdb_id = ? AND season = ?`, tmdbID, season); err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		if _, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM subscriptions WHERE tmdb_id = ?`, tmdbID); err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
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
	if _, err := s.store.DB().ExecContext(r.Context(), `UPDATE subscriptions SET state = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, state, id); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"id": id, "state": state})
}
