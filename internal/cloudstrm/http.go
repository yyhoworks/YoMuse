package cloudstrm

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/pkg/cloud"
	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/store"
)

// RegisterRoutes mounts /api/v1/strm/* and /play/{id} onto mux.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /play/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !s.isStrmEnabled(r.Context()) {
			http.NotFound(w, r)
			return
		}
		s.ServePlay(w, r, r.PathValue("id"))
	})
	mux.HandleFunc("HEAD /play/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !s.isStrmEnabled(r.Context()) {
			http.NotFound(w, r)
			return
		}
		s.ServePlay(w, r, r.PathValue("id"))
	})

	mux.HandleFunc("GET /api/v1/strm/overview", s.handleOverview)
	mux.HandleFunc("GET /api/v1/strm/logs", s.handleLogs)
	mux.HandleFunc("GET /api/v1/strm/activity", s.handleLogs)
	mux.HandleFunc("POST /api/v1/strm/logs/clear", s.handleClearLogs)
	mux.HandleFunc("POST /api/v1/strm/accounts", s.handleSaveAccount)
	mux.HandleFunc("DELETE /api/v1/strm/accounts/{id}", s.handleDeleteAccount)
	mux.HandleFunc("POST /api/v1/strm/accounts/{id}/test", s.handleTestAccount)
	mux.HandleFunc("GET /api/v1/strm/accounts/{id}/list", s.handleListDir)
	mux.HandleFunc("POST /api/v1/strm/rules", s.handleSaveRule)
	mux.HandleFunc("DELETE /api/v1/strm/rules/{id}", s.handleDeleteRule)
	mux.HandleFunc("POST /api/v1/strm/generate", s.handleGenerate)
	mux.HandleFunc("POST /api/v1/strm/generate-dir", s.handleGenerate)
	mux.HandleFunc("POST /api/v1/strm/cancel", s.handleCancel)
	mux.HandleFunc("POST /api/v1/strm/retry-failed", s.handleRetryFailed)
	mux.HandleFunc("POST /api/v1/strm/repair", s.handleRepair)
	mux.HandleFunc("POST /api/v1/strm/migrate-prefix", s.handleMigratePrefix)
	mux.HandleFunc("POST /api/v1/strm/diagnose", s.handleDiagnose)
	mux.HandleFunc("GET /api/v1/strm/linked-delete/workbench", s.handleLinkedDeleteWorkbench)
	mux.HandleFunc("POST /api/v1/strm/linked-delete/config", s.handleSaveLinkedDeleteConfig)
	mux.HandleFunc("DELETE /api/v1/strm/linked-delete/{id}", s.handleDeleteLinkedDeleteRecord)
	mux.HandleFunc("POST /api/v1/strm/linked-delete/{id}/undo", s.handleUndoLinkedDelete)
	mux.HandleFunc("POST /api/v1/strm/webhook/emby", s.handleEmbyWebhook)
	mux.HandleFunc("POST /api/v1/webhook/emby", s.handleEmbyWebhook)
}

func (s *Service) requireStrmEnabled(w http.ResponseWriter, r *http.Request) bool {
	if s.isStrmEnabled(r.Context()) {
		return true
	}
	httpx.Fail(w, http.StatusForbidden, "STRM 与网盘模块已关闭，可在「设定 → 系统」中重新开启")
	return false
}

func (s *Service) handleOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.isStrmEnabled(ctx) {
		httpx.OK(w, map[string]any{
			"enabled":               false,
			"base_url":              s.BaseURL(ctx),
			"total_strm":            0,
			"strm_total":            0,
			"accounts":              []any{},
			"quotas":                map[string]any{},
			"rules":                 []any{},
			"rule_counts":           map[string]int{},
			"jobs":                  []any{},
			"linked_delete":         []any{},
			"linked_delete_pending": 0,
			"cache":                 map[string]any{"entries": 0, "hits": 0, "misses": 0},
			"activity_counts":       map[string]int{"total": 0, "generation": 0, "playback": 0, "maintenance": 0, "issues": 0},
			"job":                   map[string]any{"active": false, "mode": "已关闭", "progress": 0},
		})
		return
	}
	accounts, _ := s.store.ListAccounts(ctx)
	rules, _ := s.store.ListStrmRules(ctx)
	jobs, _ := s.store.ListStrmJobs(ctx, 30)
	deletes, _ := s.store.ListLinkedDeletes(ctx, 20)
	totalMedia, _ := s.store.CountCloudMedia(ctx)
	ruleCounts, _ := s.store.CountCloudMediaByRule(ctx)
	if ruleCounts == nil {
		ruleCounts = map[string]int{}
	}
	ruleNames := make(map[string]string, len(rules))
	for _, r := range rules {
		ruleNames[r.ID] = r.Name
	}

	s.mu.Lock()
	runningID := ""
	if s.activeJob != nil {
		runningID = s.activeJob.id
	}
	s.mu.Unlock()

	latestJob := map[string]any{
		"id":            "",
		"rule_id":       "",
		"active":        runningID != "",
		"mode":          "待机",
		"target":        "全部已启用规则",
		"progress":      0,
		"scanned_dirs":  0,
		"scanned_files": 0,
		"created":       0,
		"updated":       0,
		"skipped":       0,
		"failed":        0,
	}
	if len(jobs) > 0 {
		j := jobs[0]
		latestJob["id"] = j.ID
		latestJob["rule_id"] = j.RuleID
		latestJob["active"] = j.Status == "running"
		latestJob["mode"] = modeLabelZH(j.Mode, j.DryRun)
		if name := ruleNames[j.RuleID]; name != "" {
			latestJob["target"] = name
		}
		latestJob["scanned_dirs"] = j.ScannedDir
		latestJob["scanned_files"] = j.Scanned
		latestJob["created"] = j.Created
		latestJob["updated"] = j.Updated
		latestJob["skipped"] = j.Skipped
		latestJob["failed"] = j.Errors
		if j.Status == "completed" || j.Status == "partial_failed" {
			latestJob["progress"] = 100
		}
	}

	pendingDeletes := make([]store.LinkedDeleteItem, 0, len(deletes))
	for _, d := range deletes {
		if d.Status == "pending" {
			pendingDeletes = append(pendingDeletes, d)
		}
	}

	activityCounts, _ := s.store.CountStrmActivityEvents(ctx)
	httpx.OK(w, map[string]any{
		"enabled":               true,
		"base_url":              s.BaseURL(ctx),
		"total_strm":            totalMedia,
		"strm_total":            totalMedia,
		"running_job_id":        runningID,
		"cache":                 s.playSvc.Cache.Stats(),
		"accounts":              accounts,
		"quotas":                s.cachedAccountQuotas(ctx, accounts),
		"rules":                 rules,
		"rule_counts":           ruleCounts,
		"jobs":                  jobs,
		"job":                   latestJob,
		"activity_counts":       activityCounts,
		"linked_delete":         deletes,
		"linked_delete_pending": len(pendingDeletes),
	})
}

func (s *Service) handleSaveAccount(w http.ResponseWriter, r *http.Request) {
	if !s.requireStrmEnabled(w, r) {
		return
	}
	var acc cloud.Account
	if err := json.NewDecoder(r.Body).Decode(&acc); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的账号请求体")
		return
	}
	if acc.ID == "" {
		acc.ID = newID()
	}
	if acc.Provider == "" || acc.Name == "" {
		httpx.Fail(w, http.StatusBadRequest, "网盘类型与账号名称不能为空")
		return
	}
	if err := s.store.SaveAccount(acc); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.InvalidateAccountQuota(acc.ID)
	acc.Secrets = nil
	httpx.OKMessage(w, "网盘账号已保存", acc)
}

func (s *Service) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	if !s.requireStrmEnabled(w, r) {
		return
	}
	id := r.PathValue("id")
	if err := s.store.DeleteAccount(r.Context(), id); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.InvalidateAccountQuota(id)
	httpx.OK(w, map[string]any{"deleted": true})
}

func (s *Service) handleTestAccount(w http.ResponseWriter, r *http.Request) {
	if !s.requireStrmEnabled(w, r) {
		return
	}
	res, err := s.TestAccount(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OK(w, res)
}

func (s *Service) handleListDir(w http.ResponseWriter, r *http.Request) {
	if !s.requireStrmEnabled(w, r) {
		return
	}
	parent := r.URL.Query().Get("parent")
	entries, err := s.ListCloudDir(r.Context(), r.PathValue("id"), parent)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OK(w, entries)
}

func (s *Service) handleSaveRule(w http.ResponseWriter, r *http.Request) {
	if !s.requireStrmEnabled(w, r) {
		return
	}
	var rule store.StrmRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的规则参数")
		return
	}
	if rule.ID == "" {
		rule.ID = newID()
	}
	if rule.AccountID == "" || rule.OutputDir == "" {
		httpx.Fail(w, http.StatusBadRequest, "所属网盘账号与本地输出目录不能为空")
		return
	}
	if rule.RemoteDir == "" {
		rule.RemoteDir = "0"
	}
	if rule.RemotePath == "" {
		rule.RemotePath = "/"
	}
	if err := s.store.SaveStrmRule(r.Context(), rule); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OKMessage(w, "STRM 规则已保存", rule)
}

func (s *Service) handleDeleteRule(w http.ResponseWriter, r *http.Request) {
	if !s.requireStrmEnabled(w, r) {
		return
	}
	id := r.PathValue("id")
	if id == "" {
		httpx.Fail(w, http.StatusBadRequest, "缺少规则 ID")
		return
	}
	if err := s.store.DeleteStrmRule(r.Context(), id); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OKMessage(w, "STRM 规则已删除", map[string]any{"deleted": true, "id": id})
}

func (s *Service) handleGenerate(w http.ResponseWriter, r *http.Request) {
	if !s.requireStrmEnabled(w, r) {
		return
	}
	var req GenerateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的 STRM 生成请求")
		return
	}
	job, result, err := s.StartGenerate(r.Context(), req)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OKMessage(w, "任务已提交", map[string]any{
		"active":   job.Status == "running",
		"mode":     job.Mode,
		"target":   job.RuleID,
		"progress": 0,
		"created":  job.Created,
		"skipped":  job.Skipped,
		"failed":   job.Errors,
		"job":      job,
		"result":   result,
	})
}

func (s *Service) handleCancel(w http.ResponseWriter, r *http.Request) {
	if !s.requireStrmEnabled(w, r) {
		return
	}
	ok := s.CancelActive()
	httpx.OK(w, map[string]any{"cancelled": ok})
}

func (s *Service) handleRetryFailed(w http.ResponseWriter, r *http.Request) {
	if !s.requireStrmEnabled(w, r) {
		return
	}
	jobs, _ := s.store.ListStrmJobs(r.Context(), 10)
	for _, j := range jobs {
		if j.Status == "failed" || j.Status == "partial_failed" {
			job, res, err := s.StartGenerate(r.Context(), GenerateRequest{RuleID: j.RuleID, Mode: "incremental"})
			if err != nil {
				httpx.Fail(w, http.StatusBadRequest, err.Error())
				return
			}
			httpx.OKMessage(w, "已重新提交增量补全任务", map[string]any{"job": job, "result": res})
			return
		}
	}
	httpx.OKMessage(w, "暂无需要重试的失败任务", map[string]any{"retried": false})
}

func (s *Service) handleRepair(w http.ResponseWriter, r *http.Request) {
	if !s.requireStrmEnabled(w, r) {
		return
	}
	var body struct {
		RuleID string `json:"rule_id"`
		DryRun bool   `json:"dry_run"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	rep, err := s.RepairMissing(r.Context(), body.RuleID, body.DryRun)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, rep)
}

func (s *Service) handleMigratePrefix(w http.ResponseWriter, r *http.Request) {
	if !s.requireStrmEnabled(w, r) {
		return
	}
	var body struct {
		OutputDir string `json:"output_dir"`
		OldPrefix string `json:"old_prefix"`
		NewPrefix string `json:"new_prefix"`
		DryRun    bool   `json:"dry_run"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的迁移参数")
		return
	}
	rep, err := s.MigratePrefix(r.Context(), body.OutputDir, body.OldPrefix, body.NewPrefix, body.DryRun)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OK(w, rep)
}

func (s *Service) handleDiagnose(w http.ResponseWriter, r *http.Request) {
	if !s.requireStrmEnabled(w, r) {
		return
	}
	var body struct {
		MediaID   string `json:"media_id"`
		AccountID string `json:"account_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的诊断请求")
		return
	}
	if strings.TrimSpace(body.MediaID) != "" {
		res, err := s.DiagnoseMedia(r.Context(), body.MediaID)
		if err != nil {
			httpx.Fail(w, http.StatusNotFound, err.Error())
			return
		}
		httpx.OK(w, map[string]any{"probe": res, "checked_at": time.Now().Unix()})
		return
	}
	if strings.TrimSpace(body.AccountID) != "" {
		res, err := s.TestAccount(r.Context(), body.AccountID)
		if err != nil {
			httpx.Fail(w, http.StatusBadGateway, err.Error())
			return
		}
		httpx.OK(w, map[string]any{"account": res, "checked_at": time.Now().Unix()})
		return
	}
	httpx.Fail(w, http.StatusBadRequest, "缺少 media_id 或 account_id")
}

// handleUndoLinkedDelete intentionally remains available even when STRM is disabled
// so pending local/cloud recycle-bin deletions can always be safely cancelled.
func (s *Service) handleUndoLinkedDelete(w http.ResponseWriter, r *http.Request) {
	undone, err := s.store.UndoLinkedDelete(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"undone": undone})
}
