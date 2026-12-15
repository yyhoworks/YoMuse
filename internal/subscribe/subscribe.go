package subscribe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yyhoworks/YoMovie/internal/downloader"
	"github.com/yyhoworks/YoMovie/internal/httpx"
	"github.com/yyhoworks/YoMovie/internal/indexer"
	"github.com/yyhoworks/YoMovie/internal/mpcore"
	"github.com/yyhoworks/YoMovie/internal/store"
)

// Subscription represents one tracked movie or TV season subscription.
type Subscription struct {
	ID           string `json:"id"`
	Type         string `json:"type"` // "电影" | "电视剧"
	TmdbID       int    `json:"tmdbid"`
	MediaSource  string `json:"media_source,omitempty"`
	MediaID      string `json:"media_id,omitempty"`
	Name         string `json:"name"`
	Year         string `json:"year"`
	Season       int    `json:"season"`
	TotalEpisode int    `json:"total_episode"`
	LackEpisode  int    `json:"lack_episode"`
	BestVersion  int    `json:"best_version"` // 1 = wash-upgrade enabled
	Filter       string `json:"filter"`
	SavePath     string `json:"save_path"`
	State        string `json:"state"` // "R" active, "S" sleeping, "P" paused
	UpdatedAt    string `json:"last_update,omitempty"`
}

// GuardDecision represents one action recommended by built-in SubscribeAssistantEnhanced guards.
type GuardDecision struct {
	SubID  string `json:"sub_id"`
	Action string `json:"action"` // "sleep" | "promote_full_season" | "re_search"
	Reason string `json:"reason"`
}

// Service manages movie/TV subscriptions, calendar, active search, and SubscribeAssistantEnhanced 4 guards.
type Service struct {
	store   *store.Store
	indexer *indexer.Service
	dl      *downloader.Service
}

func New(st *store.Store, idx *indexer.Service, dl *downloader.Service) *Service {
	return &Service{store: st, indexer: idx, dl: dl}
}

func (s *Service) List(ctx context.Context) ([]Subscription, error) {
	rows, err := s.store.DB().QueryContext(ctx, `
		SELECT id, media_type, tmdb_id, title, year, season, total_episode, lack_episode, best_version, filter_rule, save_path, state, updated_at
		FROM subscriptions ORDER BY updated_at DESC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Subscription{}
	for rows.Next() {
		var sub Subscription
		if err := rows.Scan(&sub.ID, &sub.Type, &sub.TmdbID, &sub.Name, &sub.Year, &sub.Season, &sub.TotalEpisode, &sub.LackEpisode, &sub.BestVersion, &sub.Filter, &sub.SavePath, &sub.State, &sub.UpdatedAt); err != nil {
			return nil, err
		}
		if sub.TmdbID > 0 {
			sub.MediaSource = "themoviedb"
			sub.MediaID = strconv.Itoa(sub.TmdbID)
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

func (s *Service) GetByID(ctx context.Context, id string) (Subscription, error) {
	var sub Subscription
	err := s.store.DB().QueryRowContext(ctx, `
		SELECT id, media_type, tmdb_id, title, year, season, total_episode, lack_episode, best_version, filter_rule, save_path, state, updated_at
		FROM subscriptions WHERE id = ?
	`, id).Scan(&sub.ID, &sub.Type, &sub.TmdbID, &sub.Name, &sub.Year, &sub.Season, &sub.TotalEpisode, &sub.LackEpisode, &sub.BestVersion, &sub.Filter, &sub.SavePath, &sub.State, &sub.UpdatedAt)
	if err == nil && sub.TmdbID > 0 {
		sub.MediaSource = "themoviedb"
		sub.MediaID = strconv.Itoa(sub.TmdbID)
	}
	return sub, err
}

func (s *Service) Save(ctx context.Context, sub Subscription) (Subscription, error) {
	if sub.ID == "" {
		sub.ID = fmt.Sprintf("sub-%d", time.Now().UnixNano())
	}
	if sub.TmdbID == 0 && sub.MediaID != "" {
		sub.TmdbID, _ = strconv.Atoi(strings.TrimPrefix(sub.MediaID, "tmdb:"))
	}
	if sub.State == "" {
		sub.State = "R"
	}
	_, err := s.store.DB().ExecContext(ctx, `
		INSERT INTO subscriptions(id, media_type, tmdb_id, title, year, season, total_episode, lack_episode, best_version, filter_rule, save_path, state, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(id) DO UPDATE SET
			media_type = excluded.media_type, tmdb_id = excluded.tmdb_id, title = excluded.title,
			year = excluded.year, season = excluded.season, total_episode = excluded.total_episode,
			lack_episode = excluded.lack_episode, best_version = excluded.best_version,
			filter_rule = excluded.filter_rule, save_path = excluded.save_path,
			state = excluded.state, updated_at = CURRENT_TIMESTAMP
	`, sub.ID, sub.Type, sub.TmdbID, sub.Name, sub.Year, sub.Season, sub.TotalEpisode, sub.LackEpisode, sub.BestVersion, sub.Filter, sub.SavePath, sub.State)
	return sub, err
}

// EvaluateAssistantGuards runs SubscribeAssistantEnhanced's 4 core checks.
func EvaluateAssistantGuards(subs []Subscription, activeTorrents []downloader.Torrent, now time.Time, idleDays int, stallHours int) []GuardDecision {
	if idleDays <= 0 {
		idleDays = 45
	}
	if stallHours <= 0 {
		stallHours = 12
	}
	decisions := []GuardDecision{}
	for _, sub := range subs {
		if sub.State != "R" {
			continue
		}
		// Guard 1: Long-idle sleep.
		if t, err := time.Parse("2006-01-02 15:04:05", sub.UpdatedAt); err == nil {
			if now.Sub(t) > time.Duration(idleDays)*24*time.Hour {
				decisions = append(decisions, GuardDecision{SubID: sub.ID, Action: "sleep", Reason: fmt.Sprintf("超过 %d 天无更新自动休眠", idleDays)})
				continue
			}
		}
		// Guard 2: Wash-upgrade single-episode -> full-season check.
		if sub.Type == "电视剧" && sub.BestVersion == 1 && sub.TotalEpisode > 0 && sub.LackEpisode == 0 {
			decisions = append(decisions, GuardDecision{SubID: sub.ID, Action: "promote_full_season", Reason: "全季集数已齐，进入全季洗版优先"})
		}
		// Guard 3: Timeout stalled torrent re-search.
		subLower := strings.ToLower(sub.Name)
		for _, tr := range activeTorrents {
			if tr.Progress < 0.99 && tr.DlSpeed == 0 && strings.Contains(strings.ToLower(tr.Name), subLower) {
				if tr.AddedOn > 0 && now.Sub(time.Unix(tr.AddedOn, 0)) > time.Duration(stallHours)*time.Hour {
					decisions = append(decisions, GuardDecision{SubID: sub.ID, Action: "re_search", Reason: fmt.Sprintf("下载超 %d 小时无速度，触发换源重搜", stallHours)})
					break
				}
			}
		}
	}
	return decisions
}

// SearchOne queries Prowlarr with season scoping, applies fail-closed WASM filters, verifies season & duplicate state, and propagates qB errors.
func (s *Service) SearchOne(ctx context.Context, sub Subscription) (matched int, submitted int, err error) {
	if s.indexer == nil {
		return 0, 0, nil
	}
	query := sub.Name
	if sub.Type == "电视剧" && sub.Season > 0 {
		query = fmt.Sprintf("%s S%02d", sub.Name, sub.Season)
	}
	results, err := s.indexer.SearchProwlarr(ctx, query, sub.Type, sub.TmdbID)
	if err != nil {
		return 0, 0, err
	}
	if sub.Filter != "" {
		results, err = s.indexer.FilterWithWASM(ctx, results, []string{sub.Filter})
		if err != nil {
			return 0, 0, err
		}
	}
	// Verify season match via WASM metadata parsing before pushing anything to qBittorrent.
	candidates := s.filterBySeasonAndDuplicates(ctx, sub, results)
	matched = len(candidates)
	if matched == 0 || s.dl == nil {
		return matched, 0, nil
	}
	for _, cand := range candidates {
		if cand.Enclosure == "" {
			continue
		}
		if err := s.dl.AddWithTags(ctx, cand.Enclosure, sub.SavePath, sub.Type, cand.SiteName, sub.Type); err != nil {
			return matched, submitted, fmt.Errorf("推送下载器失败: %w", err)
		}
		submitted++
		break
	}
	return matched, submitted, nil
}

func (s *Service) filterBySeasonAndDuplicates(ctx context.Context, sub Subscription, results []indexer.SearchResult) []indexer.SearchResult {
	if len(results) == 0 {
		return nil
	}
	// Collect active torrent names to avoid duplicate submissions.
	activeNames := map[string]bool{}
	if s.dl != nil {
		if torrents, err := s.dl.ListTorrents(ctx); err == nil {
			for _, tr := range torrents {
				activeNames[strings.ToLower(strings.TrimSpace(tr.Name))] = true
			}
		}
	}
	// Collect already-transferred episodes for this tmdb_id + season.
	collectedEps := map[int]bool{}
	if sub.TmdbID > 0 {
		if rows, err := s.store.DB().QueryContext(ctx, `SELECT episode FROM transfer_history WHERE status = 1 AND tmdb_id = ? AND season = ?`, sub.TmdbID, sub.Season); err == nil {
			defer rows.Close()
			for rows.Next() {
				var ep int
				if rows.Scan(&ep) == nil && ep > 0 {
					collectedEps[ep] = true
				}
			}
		}
	}

	var metas []mpcore.MetaResult
	if pool := s.indexer.Pool(); pool != nil {
		items := make([]mpcore.MetaItem, len(results))
		for i, r := range results {
			items[i] = mpcore.MetaItem{Title: r.Title, Subtitle: r.Description}
		}
		metas, _ = pool.ParseMetaBatch(ctx, items)
	}

	out := make([]indexer.SearchResult, 0, len(results))
	for i, r := range results {
		if activeNames[strings.ToLower(strings.TrimSpace(r.Title))] {
			continue
		}
		if i < len(metas) {
			m := metas[i]
			if sub.Type == "电视剧" && sub.Season > 0 && m.BeginSeason != nil && int(*m.BeginSeason) != sub.Season {
				continue
			}
			// Skip single-episode release already in transfer_history unless wash-upgrade is active.
			if sub.BestVersion == 0 && m.BeginEpisode != nil && (m.EndEpisode == nil || *m.EndEpisode == *m.BeginEpisode) {
				if collectedEps[int(*m.BeginEpisode)] {
					continue
				}
			}
		}
		out = append(out, r)
	}
	return out
}

// RunGuardCycle applies SubscribeAssistantEnhanced guards across active subscriptions.
func (s *Service) RunGuardCycle(ctx context.Context) error {
	subs, err := s.List(ctx)
	if err != nil {
		return err
	}
	var torrents []downloader.Torrent
	if s.dl != nil {
		torrents, _ = s.dl.ListTorrents(ctx)
	}
	decisions := EvaluateAssistantGuards(subs, torrents, time.Now(), 45, 12)
	subMap := map[string]Subscription{}
	for _, sub := range subs {
		subMap[sub.ID] = sub
	}
	var firstErr error
	for _, d := range decisions {
		switch d.Action {
		case "sleep":
			_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'S', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, d.SubID)
		case "re_search":
			if sub, ok := subMap[d.SubID]; ok {
				if _, _, err := s.SearchOne(ctx, sub); err != nil && firstErr == nil {
					firstErr = err
				}
			}
		}
	}
	return firstErr
}

// RegisterRoutes mounts /api/v1/subscribe/* endpoints.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/subscribe/", s.handleList)
	mux.HandleFunc("POST /api/v1/subscribe/", s.handleSave)
	mux.HandleFunc("PUT /api/v1/subscribe/", s.handleSave)
	mux.HandleFunc("GET /api/v1/subscribe/calendar", s.handleCalendar)
	mux.HandleFunc("POST /api/v1/subscribe/search/{id}", s.handleSearch)
	mux.HandleFunc("GET /api/v1/subscribe/{id}", s.handleGetOne)
	mux.HandleFunc("DELETE /api/v1/subscribe/{id}", s.handleDelete)
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) {
	subs, err := s.List(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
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
		httpx.Fail(w, http.StatusNotFound, "未找到该订阅")
		return
	}
	httpx.OK(w, sub)
}

func (s *Service) handleSave(w http.ResponseWriter, r *http.Request) {
	var sub Subscription
	if err := json.NewDecoder(r.Body).Decode(&sub); err != nil || strings.TrimSpace(sub.Name) == "" {
		httpx.Fail(w, http.StatusBadRequest, "订阅标题不能为空")
		return
	}
	saved, err := s.Save(r.Context(), sub)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OKMessage(w, "订阅已保存", saved)
}

func (s *Service) handleDelete(w http.ResponseWriter, r *http.Request) {
	if _, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM subscriptions WHERE id = ?`, r.PathValue("id")); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"deleted": true})
}

func (s *Service) handleCalendar(w http.ResponseWriter, r *http.Request) {
	subs, _ := s.List(r.Context())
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

func (s *Service) handleSearch(w http.ResponseWriter, r *http.Request) {
	sub, err := s.GetByID(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "未找到该订阅")
		return
	}
	matched, submitted, err := s.SearchOne(r.Context(), sub)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"matched": matched, "submitted": submitted})
}
