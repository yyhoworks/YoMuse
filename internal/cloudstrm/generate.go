package cloudstrm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/pkg/cloud"
	"github.com/yyhoworks/YoMuse/pkg/strm"
)

// SubDirTarget identifies a single remote directory slice for scoped STRM generation.
type SubDirTarget struct {
	SubFolderID string `json:"sub_folder_id"`
	SubRelPath  string `json:"sub_rel_path,omitempty"`
}

// GenerateRequest triggers full, incremental, directory-scoped, or dry-run STRM generation.
type GenerateRequest struct {
	RuleID      string         `json:"rule_id"`
	Mode        string         `json:"mode"` // "full" | "incremental" | "dir" | "dry_run"
	DryRun      bool           `json:"dry_run"`
	SubFolderID string         `json:"sub_folder_id,omitempty"`
	SubRelPath  string         `json:"sub_rel_path,omitempty"`
	SubDirs     []SubDirTarget `json:"sub_dirs,omitempty"`
	SyncWait    bool           `json:"sync_wait,omitempty"`
}

// StartGenerate launches a single-flight STRM job with strict mode validation and owned context.
func (s *Service) StartGenerate(ctx context.Context, req GenerateRequest) (store.StrmJobRecord, *strm.RunResult, error) {
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "incremental"
	}
	if mode == "dry_run" {
		req.DryRun = true
		mode = "full"
	}
	switch mode {
	case "full", "incremental", "dir":
	default:
		return store.StrmJobRecord{}, nil, fmt.Errorf("不支持的生成模式: %s", mode)
	}
	if req.SubFolderID != "" || len(req.SubDirs) > 0 {
		mode = "dir"
	}

	var rule store.StrmRule
	var err error
	if strings.TrimSpace(req.RuleID) == "" {
		rules, lerr := s.store.ListStrmRules(ctx)
		if lerr != nil {
			return store.StrmJobRecord{}, nil, lerr
		}
		found := false
		for _, r := range rules {
			if r.Enabled {
				rule = r
				found = true
				break
			}
		}
		if !found {
			return store.StrmJobRecord{}, nil, errors.New("当前没有已启用的 STRM 规则，请先添加规则")
		}
	} else {
		rule, err = s.store.GetStrmRule(ctx, req.RuleID)
		if err != nil {
			return store.StrmJobRecord{}, nil, fmt.Errorf("未找到 STRM 规则 %s: %w", req.RuleID, err)
		}
	}

	acc, err := s.store.Account(rule.AccountID)
	if err != nil {
		return store.StrmJobRecord{}, nil, fmt.Errorf("未找到网盘账号 %s: %w", rule.AccountID, err)
	}

	jobID := newID()
	job := store.StrmJobRecord{
		ID:        jobID,
		RuleID:    rule.ID,
		AccountID: acc.ID,
		Mode:      mode,
		DryRun:    req.DryRun,
		Status:    "running",
		StartedAt: time.Now().Unix(),
	}

	targets := make([]SubDirTarget, 0, max(1, len(req.SubDirs)))
	for _, sd := range req.SubDirs {
		if strings.TrimSpace(sd.SubFolderID) != "" {
			targets = append(targets, SubDirTarget{
				SubFolderID: strings.TrimSpace(sd.SubFolderID),
				SubRelPath:  strings.TrimSpace(sd.SubRelPath),
			})
		}
	}
	if len(targets) == 0 {
		rootID := rule.RemoteDir
		relRoot := ""
		if req.SubFolderID != "" {
			rootID = req.SubFolderID
			relRoot = req.SubRelPath
		}
		targets = append(targets, SubDirTarget{SubFolderID: rootID, SubRelPath: relRoot})
	}

	var existing map[string]int64
	if mode == "incremental" {
		existing, _ = s.store.ExistingMediaSizes(ctx, rule.ID)
	}
	basePlayURL := s.BaseURL(ctx)

	runTargets := func(execCtx context.Context, dryRun bool, onProgress func(strm.RunResult), onMedia func(cloud.Media, string, string) error) (strm.RunResult, error) {
		var total strm.RunResult
		targetDesc := rule.RemotePath
		if len(req.SubDirs) > 0 {
			targetDesc = fmt.Sprintf("%d 个选定子目录", len(req.SubDirs))
		} else if req.SubRelPath != "" {
			targetDesc = req.SubRelPath
		}
		s.AppendLog("info", jobID, rule.ID, rule.Name, fmt.Sprintf("开始%s · 网盘「%s」· 目标 %s → %s", modeLabelZH(mode, dryRun), acc.Name, targetDesc, rule.OutputDir))

		for _, t := range targets {
			if execCtx.Err() != nil {
				return total, execCtx.Err()
			}
			base := total
			runReq := strm.RunRequest{
				Account:       acc,
				RootFolderID:  t.SubFolderID,
				RelativeRoot:  t.SubRelPath,
				OutputDir:     rule.OutputDir,
				BasePlayURL:   basePlayURL,
				PlayKey:       s.playKey,
				Mode:          mode,
				DryRun:        dryRun,
				CopySubtitles: rule.SyncSubtitles,
				CopyNFO:       rule.SyncNFO,
				Existing:      existing,
				OnMedia:       onMedia,
				OnLog: func(level, msg string) {
					s.AppendLog(level, jobID, rule.ID, rule.Name, msg)
				},
				OnFileEvent: func(outcome, name, remotePath, detail string) {
					s.RecordActivity(store.StrmActivityEvent{
						Kind:        "generation",
						Event:       mode,
						Outcome:     outcome,
						AccountID:   acc.ID,
						AccountName: acc.Name,
						RuleID:      rule.ID,
						RuleName:    rule.Name,
						JobID:       jobID,
						Name:        name,
						Path:        remotePath,
						Message:     detail,
					})
				},
			}
			if onProgress != nil {
				runReq.OnProgress = func(p strm.RunResult) {
					onProgress(strm.RunResult{
						ScannedDirs:  base.ScannedDirs + p.ScannedDirs,
						ScannedFiles: base.ScannedFiles + p.ScannedFiles,
						Created:      base.Created + p.Created,
						Updated:      base.Updated + p.Updated,
						Skipped:      base.Skipped + p.Skipped,
						Subtitles:    base.Subtitles + p.Subtitles,
						NFOs:         base.NFOs + p.NFOs,
						Errors:       base.Errors + p.Errors,
					})
				}
			}
			if !s.isStrmEnabled(execCtx) {
				return total, context.Canceled
			}
			res, rerr := s.generator.Run(execCtx, runReq)
			total.ScannedDirs += res.ScannedDirs
			total.ScannedFiles += res.ScannedFiles
			total.Created += res.Created
			total.Updated += res.Updated
			total.Skipped += res.Skipped
			total.Subtitles += res.Subtitles
			total.NFOs += res.NFOs
			total.Errors += res.Errors
			for _, fd := range res.FailureDetail {
				if len(total.FailureDetail) < 20 {
					total.FailureDetail = append(total.FailureDetail, fd)
				}
			}
			if rerr != nil {
				return total, rerr
			}
		}
		return total, nil
	}

	if req.DryRun {
		res, rerr := runTargets(ctx, true, nil, nil)
		s.finalizeJob(context.Background(), &job, rule.ID, rule.Name, res, rerr)
		return job, &res, rerr
	}

	// Single-flight admission applies to BOTH async and sync_wait writing runs.
	s.mu.Lock()
	if s.activeJob != nil {
		s.mu.Unlock()
		return store.StrmJobRecord{}, nil, errors.New("已有正在执行的 STRM 任务，请先等待完成或取消当前任务")
	}
	baseRunCtx := context.Background()
	if req.SyncWait {
		baseRunCtx = ctx
	}
	runCtx, cancel := context.WithTimeout(baseRunCtx, 30*time.Minute)
	s.activeJob = &activeRun{id: jobID, cancel: cancel}
	s.mu.Unlock()

	release := func() {
		cancel()
		s.mu.Lock()
		if s.activeJob != nil && s.activeJob.id == jobID {
			s.activeJob = nil
		}
		s.mu.Unlock()
	}

	_ = s.store.SaveStrmJob(context.Background(), job)

	// Always bind OnMedia to runCtx (never expired HTTP request ctx) and stop writes if STRM is disabled mid-run.
	onMedia := func(m cloud.Media, destPath, strmURL string) error {
		if !s.isStrmEnabled(runCtx) {
			cancel()
			return context.Canceled
		}
		return s.store.SaveCloudMedia(runCtx, rule.ID, m, destPath, strmURL)
	}

	if req.SyncWait {
		defer release()
		res, rerr := runTargets(runCtx, false, nil, onMedia)
		s.finalizeJob(context.Background(), &job, rule.ID, rule.Name, res, rerr)
		return job, &res, rerr
	}

	// Copy an immutable snapshot before launching the worker goroutine to avoid data races.
	submitted := job
	workerJob := job
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer release()
		res, rerr := runTargets(runCtx, false, func(p strm.RunResult) {
			workerJob.ScannedDir, workerJob.Scanned = p.ScannedDirs, p.ScannedFiles
			workerJob.Created, workerJob.Updated, workerJob.Skipped = p.Created, p.Updated, p.Skipped
			workerJob.Subtitles, workerJob.Errors = p.Subtitles, p.Errors
			_ = s.store.SaveStrmJob(context.Background(), workerJob)
		}, onMedia)
		s.finalizeJob(context.Background(), &workerJob, rule.ID, rule.Name, res, rerr)
	}()

	return submitted, nil, nil
}

func (s *Service) finalizeJob(ctx context.Context, job *store.StrmJobRecord, ruleID, ruleName string, res strm.RunResult, err error) {
	job.ScannedDir, job.Scanned = res.ScannedDirs, res.ScannedFiles
	job.Created, job.Updated, job.Skipped = res.Created, res.Updated, res.Skipped
	job.Subtitles, job.Errors = res.Subtitles, res.Errors
	job.FinishedAt = time.Now().Unix()
	elapsedSec := max(int64(0), job.FinishedAt-job.StartedAt)
	switch {
	case errors.Is(err, context.Canceled):
		job.Status = "cancelled"
		job.Message = "任务已手动取消"
		s.AppendLog("warn", job.ID, ruleID, ruleName, fmt.Sprintf("任务已手动取消（已扫描 %d 目录 / %d 文件，新增 %d · 跳过 %d，耗时 %ds）", res.ScannedDirs, res.ScannedFiles, res.Created, res.Skipped, elapsedSec))
	case err != nil:
		job.Status = "failed"
		job.Message = err.Error()
		s.AppendLog("error", job.ID, ruleID, ruleName, fmt.Sprintf("任务执行失败：%v（耗时 %ds）", err, elapsedSec))
	case res.Errors > 0:
		job.Status = "partial_failed"
		summary := fmt.Sprintf("新增 %d · 更新 %d · 跳过 %d · 失败 %d", res.Created, res.Updated, res.Skipped, res.Errors)
		if len(res.FailureDetail) > 0 {
			summary += "（" + res.FailureDetail[0] + "）"
		}
		job.Message = summary
		s.AppendLog("warn", job.ID, ruleID, ruleName, fmt.Sprintf("任务部分失败：扫描 %d 目录 / %d 文件，%s（耗时 %ds）", res.ScannedDirs, res.ScannedFiles, summary, elapsedSec))
		if !job.DryRun {
			_ = s.store.UpdateStrmRuleLastRun(ctx, ruleID, job.FinishedAt)
		}
	default:
		job.Status = "completed"
		job.Message = fmt.Sprintf("新增 %d · 更新 %d · 跳过 %d · 字幕 %d", res.Created, res.Updated, res.Skipped, res.Subtitles)
		s.AppendLog("success", job.ID, ruleID, ruleName, fmt.Sprintf("任务完成：扫描 %d 目录 / %d 文件，%s（耗时 %ds）", res.ScannedDirs, res.ScannedFiles, job.Message, elapsedSec))
		if !job.DryRun {
			_ = s.store.UpdateStrmRuleLastRun(ctx, ruleID, job.FinishedAt)
		}
	}
	_ = s.store.SaveStrmJob(ctx, *job)
	s.RecordActivity(store.StrmActivityEvent{
		Kind:      "generation",
		Event:     job.Mode,
		Outcome:   job.Status,
		TimeMs:    job.FinishedAt * 1000,
		AccountID: job.AccountID,
		RuleID:    ruleID,
		RuleName:  ruleName,
		JobID:     job.ID,
		Name:      fmt.Sprintf("%s · %s", modeLabelZH(job.Mode, job.DryRun), ruleName),
		Millis:    elapsedSec * 1000,
		Message:   job.Message,
	})
}

// CancelActive cancels any running STRM generation job.
func (s *Service) CancelActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeJob == nil {
		return false
	}
	id := s.activeJob.id
	s.activeJob.cancel()
	s.AppendLog("warn", id, "", "", "收到取消请求，正在中止当前 STRM 生成任务")
	return true
}
