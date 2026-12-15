package cloudstrm

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/yyhoworks/YoLink/pkg/cloud"
	"github.com/yyhoworks/YoMovie/internal/store"
)

// RegisterRoutes mounts /api/v1/strm/* and /play/{id} onto mux.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /play/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.ServePlay(w, r, r.PathValue("id"))
	})
	mux.HandleFunc("HEAD /play/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.ServePlay(w, r, r.PathValue("id"))
	})

	mux.HandleFunc("GET /api/v1/strm/overview", s.handleOverview)
	mux.HandleFunc("POST /api/v1/strm/accounts", s.handleSaveAccount)
	mux.HandleFunc("DELETE /api/v1/strm/accounts/{id}", s.handleDeleteAccount)
	mux.HandleFunc("POST /api/v1/strm/accounts/{id}/test", s.handleTestAccount)
	mux.HandleFunc("GET /api/v1/strm/accounts/{id}/list", s.handleListDir)
	mux.HandleFunc("POST /api/v1/strm/rules", s.handleSaveRule)
	mux.HandleFunc("POST /api/v1/strm/generate", s.handleGenerate)
	mux.HandleFunc("POST /api/v1/strm/generate-dir", s.handleGenerate)
	mux.HandleFunc("POST /api/v1/strm/cancel", s.handleCancel)
	mux.HandleFunc("POST /api/v1/strm/repair", s.handleRepair)
	mux.HandleFunc("POST /api/v1/strm/migrate-prefix", s.handleMigratePrefix)
	mux.HandleFunc("POST /api/v1/strm/diagnose", s.handleDiagnose)
	mux.HandleFunc("POST /api/v1/strm/linked-delete/{id}/undo", s.handleUndoLinkedDelete)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Service) handleOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	accounts, _ := s.store.ListAccounts(ctx)
	rules, _ := s.store.ListStrmRules(ctx)
	jobs, _ := s.store.ListStrmJobs(ctx, 15)
	deletes, _ := s.store.ListLinkedDeletes(ctx, 20)
	totalMedia, _ := s.store.CountCloudMedia(ctx)

	s.mu.Lock()
	runningID := ""
	if s.activeJob != nil {
		runningID = s.activeJob.id
	}
	s.mu.Unlock()

	latestJob := map[string]any{
		"active":   runningID != "",
		"mode":     "待机",
		"target":   "全部已启用规则",
		"progress": 0,
		"created":  0,
		"skipped":  0,
		"failed":   0,
	}
	if len(jobs) > 0 {
		j := jobs[0]
		latestJob["active"] = j.Status == "running"
		latestJob["mode"] = j.Mode
		latestJob["created"] = j.Created
		latestJob["skipped"] = j.Skipped
		latestJob["failed"] = j.Errors
		if j.Status == "completed" {
			latestJob["progress"] = 100
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"base_url":       s.BaseURL(ctx),
			"total_strm":     totalMedia,
			"running_job_id": runningID,
			"cache":          s.playSvc.Cache.Stats(),
			"accounts":       accounts,
			"rules":          rules,
			"jobs":           jobs,
			"job":            latestJob,
			"linked_delete":  deletes,
		},
	})
}

func (s *Service) handleSaveAccount(w http.ResponseWriter, r *http.Request) {
	var acc cloud.Account
	if err := json.NewDecoder(r.Body).Decode(&acc); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "无效的账号请求体"})
		return
	}
	if acc.ID == "" {
		acc.ID = newID()
	}
	if acc.Provider == "" || acc.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "网盘类型与账号名称不能为空"})
		return
	}
	if err := s.store.SaveAccount(acc); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	acc.Secrets = nil
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": acc})
}

func (s *Service) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteAccount(r.Context(), r.PathValue("id")); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Service) handleTestAccount(w http.ResponseWriter, r *http.Request) {
	res, err := s.TestAccount(r.Context(), r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": res})
}

func (s *Service) handleListDir(w http.ResponseWriter, r *http.Request) {
	parent := r.URL.Query().Get("parent")
	entries, err := s.ListCloudDir(r.Context(), r.PathValue("id"), parent)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": entries})
}

func (s *Service) handleSaveRule(w http.ResponseWriter, r *http.Request) {
	var rule store.StrmRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "无效的规则参数"})
		return
	}
	if rule.ID == "" {
		rule.ID = newID()
	}
	if rule.AccountID == "" || rule.OutputDir == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "所属网盘账号与本地输出目录不能为空"})
		return
	}
	if err := s.store.SaveStrmRule(r.Context(), rule); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": rule})
}

func (s *Service) handleGenerate(w http.ResponseWriter, r *http.Request) {
	var req GenerateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "无效的 STRM 生成请求"})
		return
	}
	job, result, err := s.StartGenerate(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "job": job, "result": result})
}

func (s *Service) handleCancel(w http.ResponseWriter, _ *http.Request) {
	ok := s.CancelActive()
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "cancelled": ok})
}

func (s *Service) handleRepair(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RuleID string `json:"rule_id"`
		DryRun bool   `json:"dry_run"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	rep, err := s.RepairMissing(r.Context(), body.RuleID, body.DryRun)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": rep})
}

func (s *Service) handleMigratePrefix(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OutputDir string `json:"output_dir"`
		OldPrefix string `json:"old_prefix"`
		NewPrefix string `json:"new_prefix"`
		DryRun    bool   `json:"dry_run"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "无效的迁移参数"})
		return
	}
	rep, err := s.MigratePrefix(body.OutputDir, body.OldPrefix, body.NewPrefix, body.DryRun)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": rep})
}

func (s *Service) handleDiagnose(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MediaID string `json:"media_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.MediaID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "缺少 media_id"})
		return
	}
	res, err := s.DiagnoseMedia(r.Context(), body.MediaID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": res, "checked_at": time.Now().Unix()})
}

func (s *Service) handleUndoLinkedDelete(w http.ResponseWriter, r *http.Request) {
	undone, err := s.store.UndoLinkedDelete(r.Context(), r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "undone": undone})
}
