package transfer

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

func (s *Service) registerQueueReviewRoutes(mux *http.ServeMux) {
	mux.HandleFunc("DELETE /api/v1/transfer/queue", s.handleCancelQueueTask)
	mux.HandleFunc("DELETE /api/v1/transfer/queue/all", s.handleCancelAllQueueTasks)
	mux.HandleFunc("DELETE /api/v1/history/transfer/all", s.handleClearTransferHistory)
	mux.HandleFunc("POST /api/v1/history/transfer/{id}/{action}", s.handleHistoryRecovery)
	mux.HandleFunc("POST /api/v1/transfer/tasks/{task_id}/manual-review", s.handleSubmitManualReview)
	mux.HandleFunc("POST /api/v1/transfer/tasks/{task_id}/manual-review/discard", s.handleDiscardManualReview)
}

func (s *Service) handleCancelQueueTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path   string `json:"path"`
		TaskID string `json:"task_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	targetPath := strings.TrimSpace(body.Path)
	targetID := strings.TrimSpace(body.TaskID)

	cancelled := 0
	s.activeMu.Lock()
	for k, t := range s.activeTasks {
		if (targetID != "" && t.TaskID == targetID) || (targetPath != "" && t.SrcPath == targetPath) {
			if t.cancel != nil {
				t.cancel()
			}
			delete(s.activeTasks, k)
			cancelled++
		}
	}
	s.activeMu.Unlock()
	httpx.OK(w, map[string]any{"cancelled": cancelled})
}

func (s *Service) handleCancelAllQueueTasks(w http.ResponseWriter, _ *http.Request) {
	stopping := 0
	s.activeMu.Lock()
	for k, t := range s.activeTasks {
		if t.cancel != nil {
			t.cancel()
		}
		delete(s.activeTasks, k)
		stopping++
	}
	s.activeMu.Unlock()
	httpx.OK(w, map[string]any{
		"cancelled": 0,
		"stopping":  stopping,
	})
}

func (s *Service) handleClearTransferHistory(w http.ResponseWriter, r *http.Request) {
	// Preserves status=0 failed rows per web/src/api/history.ts contract.
	res, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM transfer_history WHERE status = 1`)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	affected, _ := res.RowsAffected()
	httpx.OK(w, map[string]any{"deleted": affected})
}

func (s *Service) handleHistoryRecovery(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id <= 0 {
		httpx.Fail(w, http.StatusBadRequest, "无效的历史记录 ID")
		return
	}
	action := strings.ToLower(strings.TrimSpace(r.PathValue("action")))
	switch action {
	case "cleanup-resolved":
		if _, err := s.store.DB().ExecContext(r.Context(), `UPDATE transfer_history SET status = 1, errmsg = '' WHERE id = ?`, id); err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		httpx.OK(w, map[string]any{"resolved": true, "id": id})
	case "discard-corrupt":
		if _, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM transfer_history WHERE id = ?`, id); err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		httpx.OK(w, map[string]any{"discarded": true, "id": id})
	default:
		httpx.Fail(w, http.StatusBadRequest, "不支持的恢复操作: "+action)
	}
}

func parseManualReviewID(taskID string) (int, error) {
	trimmed := strings.TrimSpace(taskID)
	trimmed = strings.TrimPrefix(trimmed, "history-")
	id, err := strconv.Atoi(trimmed)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("无效的人工复核任务 ID: %s", taskID)
	}
	return id, nil
}

func (s *Service) handleSubmitManualReview(w http.ResponseWriter, r *http.Request) {
	id, err := parseManualReviewID(r.PathValue("task_id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		OperationID string `json:"operation_id"`
		Decision    string `json:"decision"`
		Reason      string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的人工复核判定参数")
		return
	}
	decision := strings.ToLower(strings.TrimSpace(body.Decision))
	if decision == "applied" || decision == "confirmed" || decision == "complete" {
		res, err := s.store.DB().ExecContext(r.Context(), `UPDATE transfer_history SET status = 1, errmsg = '' WHERE id = ?`, id)
		if err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			httpx.Fail(w, http.StatusNotFound, "未找到对应的人工复核记录")
			return
		}
		httpx.OK(w, map[string]any{"resolved": true, "decision": decision})
		return
	}

	// Retry / reorganize using saved row metadata.
	var req ManualRequest
	var destPath string
	err = s.store.DB().QueryRowContext(r.Context(), `
		SELECT src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, category
		FROM transfer_history WHERE id = ?
	`, id).Scan(&req.SrcPath, &destPath, &req.Mode, &req.MediaType, &req.Title, &req.Year, &req.TmdbID, &req.Season, &req.Episode, &req.Category)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.Fail(w, http.StatusNotFound, "未找到对应的人工复核记录")
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.DestRoot == "" {
		if destPath != "" {
			req.DestRoot = filepath.Dir(filepath.Dir(destPath))
		}
		if dirs, derr := s.store.ListEnabledDirectories(r.Context()); derr == nil && len(dirs) > 0 && req.DestRoot == "" {
			req.DestRoot = dirs[0].DestPath
		}
	}
	out, oerr := s.Organize(r.Context(), req)
	if oerr != nil {
		httpx.Fail(w, http.StatusBadRequest, oerr.Error())
		return
	}
	_, _ = s.store.DB().ExecContext(r.Context(), `DELETE FROM transfer_history WHERE id = ? AND status = 0`, id)
	httpx.OK(w, map[string]any{"resolved": true, "decision": decision, "result": out})
}

func (s *Service) handleDiscardManualReview(w http.ResponseWriter, r *http.Request) {
	id, err := parseManualReviewID(r.PathValue("task_id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM transfer_history WHERE id = ? AND status = 0`, id)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		httpx.OK(w, map[string]any{"discarded": false, "message": "该人工复核记录已不存在或已处理"})
		return
	}
	httpx.OK(w, map[string]any{"discarded": true, "task_id": r.PathValue("task_id")})
}
