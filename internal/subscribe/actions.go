package subscribe

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/auth"
	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
)

func (s *Service) registerActionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/subscribe/search", s.handleSearchAll)
	mux.HandleFunc("POST /api/v1/subscribe/refresh", s.handleRefreshAll)
	mux.HandleFunc("POST /api/v1/subscribe/check", s.handleCheckMetadata)
	mux.HandleFunc("POST /api/v1/subscribe/reset/{id}", s.handleResetSubscription)
	mux.HandleFunc("GET /api/v1/subscribe/history/{type}", s.handleListHistory)
	mux.HandleFunc("DELETE /api/v1/subscribe/history/{id}", s.handleDeleteHistory)
	mux.HandleFunc("GET /api/v1/subscribe/files/{id}", s.handleSubscribeFiles)
	// Use {id}/{action} so literal-prefixed 2-segment routes (media/{id}, files/{id}, history/{type}, ...)
	// remain strictly more specific in Go 1.22 ServeMux without pattern ambiguity.
	mux.HandleFunc("GET /api/v1/subscribe/{id}/{action}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("action") == "activity" {
			s.handleSubscribeActivity(w, r)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("GET /api/v1/subscribe/{id}/activity/{event_id}", s.handleSubscribeActivityDetail)
}

func normalizeMediaTypeFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "all", "全部":
		return ""
	case "movie", "电影":
		return "电影"
	case "tv", "电视剧":
		return "电视剧"
	default:
		return strings.TrimSpace(raw)
	}
}

func (s *Service) handleSearchAll(w http.ResponseWriter, r *http.Request) {
	subs, err := s.List(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	subs = filterVisibleSubscriptions(r.Context(), subs)
	typeFilter := normalizeMediaTypeFilter(r.URL.Query().Get("type"))
	targets := make([]Subscription, 0, len(subs))
	for _, sub := range subs {
		if sub.State != "R" {
			continue
		}
		if typeFilter != "" && sub.Type != typeFilter {
			continue
		}
		targets = append(targets, sub)
	}
	batchID := fmt.Sprintf("batch-%d", time.Now().UnixNano())
	queued := 0
	ongoing := 0
	for _, sub := range targets {
		if s.pendingSearches.Add(1) > maxPendingInitialSearches {
			s.pendingSearches.Add(-1)
			ongoing++
			continue
		}
		queued++
		subID := sub.ID
		ctx, cancel := context.WithTimeout(s.ctx, 90*time.Second)
		unregister := s.registerSubCancel(subID, cancel)
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer s.pendingSearches.Add(-1)
			defer unregister()
			defer cancel()
			select {
			case s.searchSem <- struct{}{}:
				defer func() { <-s.searchSem }()
			case <-ctx.Done():
				return
			}
			if s.indexer == nil {
				return
			}
			fresh, gerr := s.GetByID(ctx, subID)
			if gerr != nil || fresh.State != "R" {
				return
			}
			_, _, _ = s.searchOne(ctx, fresh, true)
		}()
	}
	batchIDs := []string{}
	if queued > 0 {
		batchIDs = append(batchIDs, batchID)
	}
	httpx.OK(w, map[string]any{
		"batch_id":      batchID,
		"batch_ids":     batchIDs,
		"target_count":  len(targets),
		"queued_count":  queued,
		"ongoing_count": ongoing,
		"single":        false,
	})
}

func (s *Service) handleRefreshAll(w http.ResponseWriter, r *http.Request) {
	if !auth.IsSuperuserFromContext(r.Context()) {
		httpx.Fail(w, http.StatusForbidden, "仅管理员可执行全局订阅刷新")
		return
	}
	syncMode := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("sync")), "true") ||
		strings.TrimSpace(r.URL.Query().Get("sync")) == "1"
	if syncMode {
		pushed, skipped, err := s.RunRSSMatchCycleOnce(r.Context())
		if skipped {
			httpx.OKMessage(w, "订阅刷新正在进行中，已跳过重复执行", map[string]any{"pushed": 0, "skipped": true, "in_progress": true})
			return
		}
		if err != nil {
			httpx.Fail(w, http.StatusBadGateway, err.Error())
			return
		}
		httpx.OKMessage(w, fmt.Sprintf("订阅刷新完成，新增推送 %d 项", pushed), map[string]any{"pushed": pushed, "skipped": false, "in_progress": false})
		return
	}
	if !s.rssRunning.CompareAndSwap(false, true) {
		httpx.OKMessage(w, "订阅刷新正在进行中，已跳过重复请求", map[string]any{"started": false, "skipped": true, "in_progress": true})
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.rssRunning.Store(false)
		s.rssMu.Lock()
		defer s.rssMu.Unlock()
		ctx, cancel := context.WithTimeout(s.ctx, 3*time.Minute)
		defer cancel()
		_, _ = s.runRSSMatchCycleLocked(ctx)
	}()
	httpx.OKMessage(w, "已启动后台订阅刷新", map[string]any{"started": true, "skipped": false, "in_progress": true})
}

func (s *Service) handleCheckMetadata(w http.ResponseWriter, r *http.Request) {
	if !auth.IsSuperuserFromContext(r.Context()) {
		httpx.Fail(w, http.StatusForbidden, "仅管理员可刷新订阅元数据")
		return
	}
	subs, err := s.List(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	typeFilter := normalizeMediaTypeFilter(r.URL.Query().Get("type"))
	refreshed := 0
	for _, sub := range subs {
		if sub.State != "R" && sub.State != "P" {
			continue
		}
		if typeFilter != "" && sub.Type != typeFilter {
			continue
		}
		if s.scheduleFn != nil && sub.TmdbID > 0 && sub.ManualTotalEpisode == 0 {
			if sched, serr := s.scheduleFn(r.Context(), sub.Type, sub.TmdbID, sub.Season); serr == nil {
				if sched.TotalEpisodes > 0 && sched.TotalEpisodes != sub.TotalEpisode {
					_, _ = s.store.DB().ExecContext(
						r.Context(),
						`UPDATE subscriptions SET total_episode = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
						sched.TotalEpisodes, sub.ID,
					)
					sub.TotalEpisode = sched.TotalEpisodes
					refreshed++
				}
			}
		}
		if s.reconcileOneSubscription(r.Context(), sub, 0) {
			refreshed++
		}
	}
	httpx.OKMessage(w, fmt.Sprintf("订阅元数据检查完成，更新 %d 项", refreshed), map[string]any{"updated": refreshed})
}

func (s *Service) handleResetSubscription(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	sub, err := s.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.Fail(w, http.StatusNotFound, "未找到该订阅")
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !canAccessSubscription(r.Context(), sub.Username) {
		httpx.Fail(w, http.StatusForbidden, "仅订阅创建者或管理员可重置该订阅")
		return
	}
	lack := sub.TargetEpisodeCount()
	if sub.Type == "电影" && lack <= 0 {
		lack = 1
	}
	if _, err := s.store.DB().ExecContext(
		r.Context(),
		`UPDATE subscriptions SET state = 'R', lack_episode = ?, promoted = 0, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		lack, id,
	); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = s.store.DB().ExecContext(r.Context(), `UPDATE sub_torrents SET state = 'reset' WHERE sub_id = ? AND state = 'active'`, id)
	sub.State = "R"
	sub.LackEpisode = lack
	sub.Promoted = false
	httpx.OKMessage(w, "订阅已重置", sub)
}

func (s *Service) handleListHistory(w http.ResponseWriter, r *http.Request) {
	subs, err := s.List(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	subs = filterVisibleSubscriptions(r.Context(), subs)
	typeFilter := normalizeMediaTypeFilter(r.PathValue("type"))
	history := make([]Subscription, 0, len(subs))
	for _, sub := range subs {
		if sub.State != "S" {
			continue
		}
		if typeFilter != "" && sub.Type != typeFilter {
			continue
		}
		history = append(history, sub)
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 {
		page = 1
	}
	count, _ := strconv.Atoi(r.URL.Query().Get("count"))
	if count <= 0 || count > 200 {
		count = 30
	}
	start := (page - 1) * count
	if start >= len(history) {
		httpx.OK(w, []Subscription{})
		return
	}
	end := min(start+count, len(history))
	httpx.OK(w, history[start:end])
}

func (s *Service) handleDeleteHistory(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	existing, err := s.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.OK(w, map[string]any{"deleted": true})
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !canAccessSubscription(r.Context(), existing.Username) {
		httpx.Fail(w, http.StatusForbidden, "仅订阅创建者或管理员可删除该订阅历史")
		return
	}
	if _, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM subscriptions WHERE id = ?`, id); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = s.store.DB().ExecContext(r.Context(), `DELETE FROM sub_torrents WHERE sub_id = ?`, id)
	s.cancelActiveSearches(id)
	httpx.OK(w, map[string]any{"deleted": true})
}

func (s *Service) handleSubscribeFiles(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	sub, err := s.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.Fail(w, http.StatusNotFound, "未找到该订阅")
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !canAccessSubscription(r.Context(), sub.Username) {
		httpx.Fail(w, http.StatusForbidden, "无权查看该订阅文件")
		return
	}

	type epInfo struct {
		Title    string           `json:"title,omitempty"`
		Download []map[string]any `json:"download,omitempty"`
		Library  []map[string]any `json:"library,omitempty"`
	}
	episodes := map[int]*epInfo{}
	ensureEp := func(ep int) *epInfo {
		if ep <= 0 {
			ep = 1
		}
		info, ok := episodes[ep]
		if !ok {
			title := sub.Name
			if sub.Type == "电视剧" {
				title = fmt.Sprintf("第 %d 集", ep)
			}
			info = &epInfo{Title: title}
			episodes[ep] = info
		}
		return info
	}
	if sub.Type == "电视剧" && sub.TotalEpisode > 0 && sub.TotalEpisode <= 200 {
		for ep := 1; ep <= sub.TotalEpisode; ep++ {
			ensureEp(ep)
		}
	} else if sub.Type == "电影" {
		ensureEp(1)
	}

	// Populate downloads from sub_torrents.
	if rows, qerr := s.store.DB().QueryContext(r.Context(), `SELECT title, enclosure, state FROM sub_torrents WHERE sub_id = ? ORDER BY created_at DESC LIMIT 200`, sub.ID); qerr == nil {
		type dlRec struct {
			title, enclosure, state string
		}
		var dlRecs []dlRec
		for rows.Next() {
			var rec dlRec
			if rows.Scan(&rec.title, &rec.enclosure, &rec.state) == nil {
				dlRecs = append(dlRecs, rec)
			}
		}
		_ = rows.Close()
		var metas []mpcore.MetaResult
		if len(dlRecs) > 0 && s.indexer != nil && s.indexer.Pool() != nil {
			items := make([]mpcore.MetaItem, len(dlRecs))
			for i, rec := range dlRecs {
				items[i] = mpcore.MetaItem{Title: rec.title}
			}
			metas, _ = s.indexer.Pool().ParseMetaBatch(r.Context(), items)
		}
		for i, rec := range dlRecs {
			entry := map[string]any{
				"torrent_title": rec.title,
				"file_path":     sub.SavePath,
			}
			if sub.Type == "电视剧" && i < len(metas) {
				if eps := metaEpisodes(metas[i]); len(eps) > 0 {
					for _, ep := range eps {
						info := ensureEp(ep)
						info.Download = append(info.Download, entry)
					}
					continue
				}
			}
			info := ensureEp(1)
			info.Download = append(info.Download, entry)
		}
	}

	// Populate library files from transfer_history.
	var rows *sql.Rows
	var qerr error
	if sub.TmdbID > 0 {
		if sub.Type == "电视剧" && sub.Season > 0 {
			rows, qerr = s.store.DB().QueryContext(r.Context(),
				`SELECT episode, dest_path, dest_storage FROM transfer_history WHERE status = 1 AND tmdb_id = ? AND season = ? ORDER BY episode ASC, id DESC LIMIT 300`,
				sub.TmdbID, sub.Season)
		} else {
			rows, qerr = s.store.DB().QueryContext(r.Context(),
				`SELECT episode, dest_path, dest_storage FROM transfer_history WHERE status = 1 AND tmdb_id = ? ORDER BY episode ASC, id DESC LIMIT 300`,
				sub.TmdbID)
		}
	} else if strings.TrimSpace(sub.Name) != "" {
		rows, qerr = s.store.DB().QueryContext(r.Context(),
			`SELECT episode, dest_path, dest_storage FROM transfer_history WHERE status = 1 AND lower(title) = lower(?) ORDER BY episode ASC, id DESC LIMIT 300`,
			strings.TrimSpace(sub.Name))
	}
	if qerr == nil && rows != nil {
		for rows.Next() {
			var ep int
			var destPath, destStorage string
			if rows.Scan(&ep, &destPath, &destStorage) == nil {
				if destStorage == "" {
					destStorage = "local"
				}
				info := ensureEp(ep)
				info.Library = append(info.Library, map[string]any{
					"storage":   destStorage,
					"file_path": destPath,
				})
			}
		}
		_ = rows.Close()
	}

	httpx.OK(w, map[string]any{
		"subscribe": sub,
		"episodes":  episodes,
	})
}

func (s *Service) buildSubscribeActivityEvents(ctx context.Context, sub Subscription) []map[string]any {
	events := make([]map[string]any, 0, 32)
	if rows, err := s.store.DB().QueryContext(ctx, `SELECT id, title, state, created_at FROM sub_torrents WHERE sub_id = ? ORDER BY created_at DESC, id DESC LIMIT 100`, sub.ID); err == nil {
		for rows.Next() {
			var id, createdUnix int64
			var title, state string
			if rows.Scan(&id, &title, &state, &createdUnix) != nil {
				continue
			}
			ts := time.Unix(createdUnix, 0).Format(time.RFC3339)
			events = append(events, map[string]any{
				"event_id":       fmt.Sprintf("dl-%d", id),
				"kind":           "download",
				"source":         "subscribe",
				"status":         state,
				"started_at":     ts,
				"finished_at":    ts,
				"counts":         map[string]int{"downloaded": 1},
				"details_loaded": true,
				"details": map[string]any{
					"resources": []map[string]any{
						{"title": title, "site": "", "decision": "downloaded"},
					},
				},
			})
		}
		_ = rows.Close()
	}
	if sub.TmdbID > 0 {
		if rows, err := s.store.DB().QueryContext(ctx, `SELECT id, dest_path, status, errmsg, created_at FROM transfer_history WHERE tmdb_id = ? AND (? = 0 OR season = ?) ORDER BY created_at DESC, id DESC LIMIT 50`, sub.TmdbID, sub.Season, sub.Season); err == nil {
			for rows.Next() {
				var id int64
				var destPath, errmsg, createdAt string
				var status int
				if rows.Scan(&id, &destPath, &status, &errmsg, &createdAt) != nil {
					continue
				}
				st := "success"
				if status == 0 {
					st = "failed"
				}
				events = append(events, map[string]any{
					"event_id":       fmt.Sprintf("tr-%d", id),
					"kind":           "transfer",
					"source":         "transfer",
					"status":         st,
					"started_at":     createdAt,
					"finished_at":    createdAt,
					"counts":         map[string]int{"transferred": status},
					"details_loaded": true,
					"details": map[string]any{
						"reason": errmsg,
						"resources": []map[string]any{
							{"title": destPath, "site": "", "decision": st},
						},
					},
				})
			}
			_ = rows.Close()
		}
	}
	return events
}

func (s *Service) handleSubscribeActivity(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	sub, err := s.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.Fail(w, http.StatusNotFound, "未找到该订阅")
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !canAccessSubscription(r.Context(), sub.Username) {
		httpx.Fail(w, http.StatusForbidden, "无权查看该订阅活动")
		return
	}
	events := s.buildSubscribeActivityEvents(r.Context(), sub)
	kindFilter := strings.TrimSpace(r.URL.Query().Get("kind"))
	if kindFilter != "" {
		filtered := make([]map[string]any, 0, len(events))
		for _, ev := range events {
			if ev["kind"] == kindFilter {
				filtered = append(filtered, ev)
			}
		}
		events = filtered
	}
	httpx.OK(w, map[string]any{
		"supports_date_filter": false,
		"items":                events,
		"next_cursor":          nil,
	})
}

func (s *Service) handleSubscribeActivityDetail(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	eventID := strings.TrimSpace(r.PathValue("event_id"))
	sub, err := s.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.Fail(w, http.StatusNotFound, "未找到该订阅")
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !canAccessSubscription(r.Context(), sub.Username) {
		httpx.Fail(w, http.StatusForbidden, "无权查看该订阅活动")
		return
	}
	for _, ev := range s.buildSubscribeActivityEvents(r.Context(), sub) {
		if ev["event_id"] == eventID {
			httpx.OK(w, ev)
			return
		}
	}
	httpx.Fail(w, http.StatusNotFound, "未找到该活动记录")
}
