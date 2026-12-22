package system

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/internal/auth"
	"github.com/yyhoworks/YoMuse/internal/httpx"
)

// SystemMessage represents one live server-sent notification pushed on GET /api/v1/system/message.
type SystemMessage struct {
	Type    string `json:"type"`
	Title   string `json:"title"`
	Text    string `json:"text"`
	Date    string `json:"date"`
	Channel string `json:"channel"`
}

type sseHub struct {
	mu      sync.Mutex
	clients map[chan SystemMessage]struct{}
}

func newSSEHub() *sseHub {
	return &sseHub{clients: map[chan SystemMessage]struct{}{}}
}

func (h *sseHub) subscribe() (chan SystemMessage, func()) {
	ch := make(chan SystemMessage, 32)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.clients, ch)
		h.mu.Unlock()
	}
}

func (h *sseHub) publish(msg SystemMessage) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.clients {
		select {
		case ch <- msg:
		default:
			// Drop oldest/overflow for slow browser tabs without ever blocking callers.
		}
	}
}

// PublishSystemMessage broadcasts a real-time notification payload to all connected SSE clients.
func (s *Service) PublishSystemMessage(msgType, title, text string) {
	if s == nil || s.sse == nil {
		return
	}
	t := strings.TrimSpace(title)
	txt := strings.TrimSpace(text)
	if t == "" && txt == "" {
		return
	}
	s.sse.publish(SystemMessage{
		Type:    strings.TrimSpace(msgType),
		Title:   t,
		Text:    txt,
		Date:    time.Now().Format("2006-01-02 15:04:05"),
		Channel: "yomuse",
	})
}

func (s *Service) handleMessageStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, _ := w.(http.Flusher)
	_, _ = fmt.Fprint(w, ": connected\n\n")
	if flusher != nil {
		flusher.Flush()
	}

	var ch chan SystemMessage
	var unsub func()
	// Only stream system-wide operational notifications to authenticated superusers (or direct middleware-free tests).
	caller := auth.UserFromContext(r.Context())
	if s.sse != nil && (caller == "" || auth.IsSuperuserFromContext(r.Context())) {
		ch, unsub = s.sse.subscribe()
		defer unsub()
	}

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			raw, err := json.Marshal(msg)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
			if flusher != nil {
				flusher.Flush()
			}
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

func (s *Service) handleDownloadHistory(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		httpx.OK(w, []any{})
		return
	}
	rows, err := s.store.DB().QueryContext(r.Context(), `
		SELECT st.id, st.sub_id, st.title, st.enclosure, st.state, st.created_at,
		       COALESCE(sub.media_type, ''), COALESCE(sub.tmdb_id, 0), COALESCE(sub.year, ''),
		       COALESCE(sub.season, 0), COALESCE(sub.poster, ''), COALESCE(sub.save_path, '')
		FROM sub_torrents st
		LEFT JOIN subscriptions sub ON sub.id = st.sub_id
		ORDER BY st.created_at DESC, st.id DESC
		LIMIT 100
	`)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	defer rows.Close()
	out := make([]map[string]any, 0, 32)
	for rows.Next() {
		var id, createdUnix int64
		var tmdbID, season int
		var subID, title, enclosure, state, mediaType, year, poster, savePath string
		if rows.Scan(&id, &subID, &title, &enclosure, &state, &createdUnix, &mediaType, &tmdbID, &year, &season, &poster, &savePath) != nil {
			continue
		}
		seasonStr := ""
		if season > 0 {
			seasonStr = fmt.Sprintf("S%02d", season)
		}
		dateStr := ""
		if createdUnix > 0 {
			dateStr = time.Unix(createdUnix, 0).Format("2006-01-02 15:04:05")
		}
		out = append(out, map[string]any{
			"id":        id,
			"sub_id":    subID,
			"title":     title,
			"enclosure": enclosure,
			"state":     state,
			"type":      mediaType,
			"tmdbid":    tmdbID,
			"year":      year,
			"seasons":   seasonStr,
			"image":     poster,
			"path":      savePath,
			"date":      dateStr,
		})
	}
	httpx.OK(w, out)
}

func (s *Service) handleManualReviews(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 50
	}
	emptyPage := map[string]any{
		"items":     []any{},
		"total":     0,
		"page":      page,
		"page_size": pageSize,
	}
	if s.store == nil {
		httpx.OK(w, emptyPage)
		return
	}
	stateFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("state")))
	// TransferQueueDialog queries state=manual_review and state=retry_wait; failed legacy transfer_history
	// records are surfaced strictly under manual_review (or empty/legacy aliases).
	if stateFilter != "" && stateFilter != "manual_review" && stateFilter != "pending_review" && stateFilter != "failed" && stateFilter != "pending" {
		httpx.OK(w, emptyPage)
		return
	}

	var total int
	_ = s.store.DB().QueryRowContext(r.Context(), `SELECT COUNT(*) FROM transfer_history WHERE status = 0`).Scan(&total)

	rows, err := s.store.DB().QueryContext(r.Context(), `
		SELECT id, src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, errmsg, created_at
		FROM transfer_history
		WHERE status = 0
		ORDER BY created_at DESC, id DESC
		LIMIT ? OFFSET ?
	`, pageSize, (page-1)*pageSize)
	if err != nil {
		httpx.OK(w, emptyPage)
		return
	}
	defer rows.Close()
	out := make([]map[string]any, 0, 16)
	for rows.Next() {
		var id, tmdbID, season, episode int
		var src, dest, mode, mediaType, title, year, errmsg, created string
		if rows.Scan(&id, &src, &dest, &mode, &mediaType, &title, &year, &tmdbID, &season, &episode, &errmsg, &created) != nil {
			continue
		}
		var errVal any
		if strings.TrimSpace(errmsg) != "" {
			errVal = errmsg
		}
		out = append(out, map[string]any{
			"task_id": fmt.Sprintf("history-%d", id),
			"source": map[string]any{
				"storage": "local",
				"path":    src,
			},
			"state": "manual_review",
			"step": map[string]any{
				"operation_id": fmt.Sprintf("transfer-history-%d", id),
				"kind":         "legacy_execution_review",
				"intent": map[string]any{
					"target_path": dest,
					"mode":        mode,
					"media_type":  mediaType,
					"title":       title,
					"year":        year,
					"tmdb_id":     tmdbID,
					"season":      season,
					"episode":     episode,
					"created_at":  strings.Replace(strings.TrimSuffix(created, "Z"), "T", " ", 1),
				},
				"evidence": nil,
				"error":    errVal,
			},
			"review_revision": 1,
		})
	}
	httpx.OK(w, map[string]any{
		"items":     out,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

func (s *Service) handleDeleteDownloadHistory(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		httpx.Fail(w, http.StatusServiceUnavailable, "数据库未初始化")
		return
	}
	var body struct {
		ID int64 `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.ID <= 0 {
		body.ID, _ = strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("id")), 10, 64)
	}
	if body.ID <= 0 {
		httpx.Fail(w, http.StatusBadRequest, "缺少下载历史记录 ID")
		return
	}
	if _, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM sub_torrents WHERE id = ?`, body.ID); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"deleted": true, "id": body.ID})
}

func (s *Service) handleUsageStatistic(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		httpx.OK(w, map[string]any{})
		return
	}
	count := func(query string) int {
		var n int
		_ = s.store.DB().QueryRowContext(r.Context(), query).Scan(&n)
		return n
	}
	httpx.OK(w, map[string]any{
		"subscriptions":        count(`SELECT COUNT(*) FROM subscriptions`),
		"subscriptions_active": count(`SELECT COUNT(*) FROM subscriptions WHERE state = 'R'`),
		"transfers_total":      count(`SELECT COUNT(*) FROM transfer_history`),
		"transfers_success":    count(`SELECT COUNT(*) FROM transfer_history WHERE status = 1`),
		"transfers_failed":     count(`SELECT COUNT(*) FROM transfer_history WHERE status = 0`),
		"downloads_recorded":   count(`SELECT COUNT(*) FROM sub_torrents`),
		"cloud_media":          count(`SELECT COUNT(*) FROM cloud_media`),
		"strm_rules":           count(`SELECT COUNT(*) FROM strm_rules WHERE enabled = 1`),
		"sites_enabled":        count(`SELECT COUNT(*) FROM sites WHERE enabled = 1`),
	})
}
