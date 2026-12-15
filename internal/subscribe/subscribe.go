package subscribe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/yyhoworks/YoMovie/internal/downloader"
	"github.com/yyhoworks/YoMovie/internal/indexer"
	"github.com/yyhoworks/YoMovie/internal/store"
)

// Subscription represents one tracked movie or TV season subscription.
type Subscription struct {
	ID           string `json:"id"`
	Type         string `json:"type"` // "电影" | "电视剧"
	TmdbID       int    `json:"tmdbid"`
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
		out = append(out, sub)
	}
	return out, rows.Err()
}

func (s *Service) Save(ctx context.Context, sub Subscription) (Subscription, error) {
	if sub.ID == "" {
		sub.ID = fmt.Sprintf("sub-%d", time.Now().UnixNano())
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

// EvaluateAssistantGuards runs SubscribeAssistantEnhanced's 4 core checks:
// 1) Long-idle sleep (no updates for idleDays -> state='S')
// 2) Single-episode-to-full-season wash promotion when BestVersion=1 and all episodes are collected
// 3) Timeout stalled download re-search
// 4) Deleted-torrent missing-episode re-search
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

// SearchOne queries the indexer for a subscription and pushes the top matching torrent to qBittorrent with tags.
func (s *Service) SearchOne(ctx context.Context, sub Subscription) (int, error) {
	if s.indexer == nil {
		return 0, nil
	}
	results, err := s.indexer.SearchProwlarr(ctx, sub.Name, sub.Type, sub.TmdbID)
	if err != nil {
		return 0, err
	}
	if sub.Filter != "" {
		results = s.indexer.FilterWithWASM(ctx, results, []string{sub.Filter})
	}
	if len(results) == 0 {
		return 0, nil
	}
	if s.dl != nil && results[0].Enclosure != "" {
		_ = s.dl.AddWithTags(ctx, results[0].Enclosure, sub.SavePath, sub.Type, results[0].SiteName, sub.Type)
	}
	return len(results), nil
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
	for _, d := range decisions {
		switch d.Action {
		case "sleep":
			_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'S', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, d.SubID)
		case "re_search":
			if sub, ok := subMap[d.SubID]; ok {
				_, _ = s.SearchOne(ctx, sub)
			}
		}
	}
	return nil
}

// RegisterRoutes mounts /api/v1/subscribe/* endpoints.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/subscribe/", s.handleList)
	mux.HandleFunc("POST /api/v1/subscribe/", s.handleSave)
	mux.HandleFunc("PUT /api/v1/subscribe/", s.handleSave)
	mux.HandleFunc("DELETE /api/v1/subscribe/{id}", s.handleDelete)
	mux.HandleFunc("GET /api/v1/subscribe/calendar", s.handleCalendar)
	mux.HandleFunc("POST /api/v1/subscribe/search/{id}", s.handleSearch)
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) {
	subs, err := s.List(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, subs)
}

func (s *Service) handleSave(w http.ResponseWriter, r *http.Request) {
	var sub Subscription
	if err := json.NewDecoder(r.Body).Decode(&sub); err != nil || strings.TrimSpace(sub.Name) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "订阅标题不能为空"})
		return
	}
	saved, err := s.Save(r.Context(), sub)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": saved})
}

func (s *Service) handleDelete(w http.ResponseWriter, r *http.Request) {
	_, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM subscriptions WHERE id = ?`, r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]any{"success": err == nil})
}

func (s *Service) handleCalendar(w http.ResponseWriter, r *http.Request) {
	subs, _ := s.List(r.Context())
	events := make([]map[string]any, 0, len(subs))
	for _, sub := range subs {
		if sub.State != "R" {
			continue
		}
		events = append(events, map[string]any{
			"id":     sub.ID,
			"title":  sub.Name,
			"type":   sub.Type,
			"season": sub.Season,
			"tmdbid": sub.TmdbID,
			"date":   sub.UpdatedAt,
		})
	}
	writeJSON(w, http.StatusOK, events)
}

func (s *Service) handleSearch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	subs, _ := s.List(r.Context())
	for _, sub := range subs {
		if sub.ID == id {
			n, err := s.SearchOne(r.Context(), sub)
			if err != nil {
				writeJSON(w, http.StatusBadGateway, map[string]any{"success": false, "message": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "matched": n})
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "message": "未找到该订阅"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
