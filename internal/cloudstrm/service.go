package cloudstrm

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/pkg/cloud"
	"github.com/yyhoworks/YoMuse/pkg/playback"
	"github.com/yyhoworks/YoMuse/pkg/strm"
	"github.com/yyhoworks/YoMuse/internal/store"
)

// Service orchestrates YoMuse's cloud browsing, STRM generation, 302 playback, and linked-delete.
type Service struct {
	store     *store.Store
	clouds    cloud.Clouds
	providers *cloud.Providers
	playMu    sync.RWMutex
	playSvc   *playback.Service
	generator *strm.Generator
	playKey   []byte
	baseURL   string

	mu         sync.Mutex
	activeJob  *activeRun
	wg         sync.WaitGroup
	quotaMu    sync.Mutex
	quotaGen   uint64
	quotaCache map[string]cachedQuotaEntry
	logs       *logRing
}

type cachedQuotaEntry struct {
	fetchedAt time.Time
	usage     cloud.QuotaUsage
	ok        bool
}

type activeRun struct {
	id     string
	cancel context.CancelFunc
}

// New initializes the cloudstrm Service backed by YoLink's shared packages.
func New(st *store.Store, baseURL string) (*Service, error) {
	playKey, err := playback.LoadOrCreateKey(filepath.Join(st.DataDir(), "play.key"))
	if err != nil {
		return nil, fmt.Errorf("cloudstrm: load play.key: %w", err)
	}
	providers := cloud.New(st)
	return newWithClouds(st, providers, providers, playKey, baseURL), nil
}

func newWithClouds(st *store.Store, clouds cloud.Clouds, providers *cloud.Providers, playKey []byte, baseURL string) *Service {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "http://127.0.0.1:8798"
	}
	svc := &Service{
		store:      st,
		clouds:     clouds,
		providers:  providers,
		playSvc:    playback.NewService(playKey, st, clouds),
		generator:  strm.NewGenerator(clouds),
		playKey:    playKey,
		baseURL:    strings.TrimRight(baseURL, "/"),
		quotaCache: map[string]cachedQuotaEntry{},
		logs:       newLogRing(defaultStrmLogCapacity),
	}
	svc.playSvc.OnEvent = svc.recordPlayEvent
	return svc
}

// InvalidateAccountQuota drops cached quota for an account and advances the cache generation
// so in-flight refreshes using previous credentials cannot repopulate stale values.
func (s *Service) InvalidateAccountQuota(accountID string) {
	if s == nil {
		return
	}
	s.quotaMu.Lock()
	s.quotaGen++
	if s.quotaCache != nil {
		if accountID == "" {
			clear(s.quotaCache)
		} else {
			delete(s.quotaCache, accountID)
		}
	}
	s.quotaMu.Unlock()
}

func (s *Service) cachedAccountQuotas(ctx context.Context, accounts []cloud.Account) map[string]cloud.QuotaUsage {
	out := map[string]cloud.QuotaUsage{}
	if s == nil || s.providers == nil || len(accounts) == 0 {
		return out
	}
	now := time.Now()
	var toFetch []cloud.Account

	s.quotaMu.Lock()
	if s.quotaCache == nil {
		s.quotaCache = map[string]cachedQuotaEntry{}
	}
	gen := s.quotaGen
	for _, acc := range accounts {
		if acc.Disabled || acc.ID == "" || !cloud.SupportsQuota(acc.Provider) {
			continue
		}
		if entry, hit := s.quotaCache[acc.ID]; hit {
			ttl := 2 * time.Minute
			if entry.ok {
				ttl = 10 * time.Minute
			}
			if now.Sub(entry.fetchedAt) < ttl {
				if entry.ok && entry.usage.Total > 0 {
					out[acc.ID] = entry.usage
				}
				continue
			}
		}
		toFetch = append(toFetch, acc)
	}
	s.quotaMu.Unlock()

	if len(toFetch) == 0 {
		return out
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, acc := range toFetch {
		acc := acc
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			qCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			usage, err := s.providers.Quota(qCtx, acc.ID)
			// Never poison the shared cache on caller cancellation or deadline exhaustion.
			if err != nil && (ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
				return
			}
			ok := err == nil && usage.Total > 0
			s.quotaMu.Lock()
			if s.quotaGen == gen {
				s.quotaCache[acc.ID] = cachedQuotaEntry{
					fetchedAt: time.Now(),
					usage:     usage,
					ok:        ok,
				}
			}
			if ok {
				out[acc.ID] = usage
			}
			s.quotaMu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

// Shutdown cancels any active STRM scan and waits for its goroutine to exit cleanly.
func (s *Service) Shutdown() {
	s.CancelActive()
	s.wg.Wait()
}

// BaseURL returns the configured external playback base URL, preferring SQLite setting if set.
func (s *Service) BaseURL(ctx context.Context) string {
	if v, ok, err := s.store.GetSetting(ctx, "STRM_BASE_URL"); err == nil && ok && strings.TrimSpace(v) != "" {
		return strings.TrimRight(strings.TrimSpace(v), "/")
	}
	return s.baseURL
}

// ServePlay delegates /play/{id}?k={sig} directly to YoLink's signed playback service.
func (s *Service) ServePlay(w http.ResponseWriter, r *http.Request, id string) {
	s.playMu.RLock()
	ps := s.playSvc
	s.playMu.RUnlock()
	ps.ServePlay(w, r, id)
}

// PlayKey returns a copy of the active 32-byte HMAC playback signing key.
func (s *Service) PlayKey() []byte {
	s.playMu.RLock()
	defer s.playMu.RUnlock()
	out := make([]byte, len(s.playKey))
	copy(out, s.playKey)
	return out
}

// ReloadPlayKey atomically swaps the in-memory playback HMAC signing key (e.g. after YoLink play.key inheritance).
func (s *Service) ReloadPlayKey(key []byte) error {
	if len(key) != 32 {
		return fmt.Errorf("invalid play.key length: %d (expected 32)", len(key))
	}
	copied := make([]byte, 32)
	copy(copied, key)
	s.playMu.Lock()
	s.playKey = copied
	s.playSvc = playback.NewService(copied, s.store, s.clouds)
	s.playSvc.OnEvent = s.recordPlayEvent
	s.playMu.Unlock()
	return nil
}

// ListCloudDir browses a cloud account directory for both strm.vue and filemgr.
func (s *Service) ListCloudDir(ctx context.Context, accountID, parentID string) ([]cloud.Entry, error) {
	return s.clouds.List(ctx, accountID, parentID)
}

// TestAccount proves reachability using ListFirstPage and optionally fetches quota.
func (s *Service) TestAccount(ctx context.Context, accountID string) (map[string]any, error) {
	if s.providers == nil {
		entries, err := s.clouds.List(ctx, accountID, "")
		if err != nil {
			return nil, err
		}
		return map[string]any{"reachable": true, "entries": len(entries)}, nil
	}
	entries, err := s.providers.ListFirstPage(ctx, accountID, "")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"reachable": true, "entries": len(entries)}
	if q, qerr := s.providers.Quota(ctx, accountID); qerr == nil {
		out["quota"] = q
	}
	return out, nil
}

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
						Errors:       base.Errors + p.Errors,
					})
				}
			}
			res, rerr := s.generator.Run(execCtx, runReq)
			total.ScannedDirs += res.ScannedDirs
			total.ScannedFiles += res.ScannedFiles
			total.Created += res.Created
			total.Updated += res.Updated
			total.Skipped += res.Skipped
			total.Subtitles += res.Subtitles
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

	// Always bind OnMedia to runCtx (never expired HTTP request ctx).
	onMedia := func(m cloud.Media, destPath, strmURL string) error {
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

// RepairMissing audits and restores missing or drifted STRM files on disk.
func (s *Service) RepairMissing(ctx context.Context, ruleID string, dryRun bool) (strm.RepairReport, error) {
	expected, err := s.store.ExpectedStrmFiles(ctx, ruleID)
	if err != nil {
		return strm.RepairReport{}, err
	}
	rep, err := strm.RepairMissing(expected, dryRun)
	if err == nil {
		action := "缺失修复"
		if dryRun {
			action = "缺失巡检(预览)"
		}
		s.AppendLog("info", "", ruleID, "", fmt.Sprintf("%s：校验 %d · 缺失 %d · 漂移 %d · 修复 %d", action, rep.Checked, rep.Missing, rep.Drifted, rep.Repaired))
		s.RecordActivity(store.StrmActivityEvent{
			Kind:    "maintenance",
			Event:   "repair",
			Outcome: "completed",
			RuleID:  ruleID,
			Name:    action,
			Message: fmt.Sprintf("校验 %d · 缺失 %d · 漂移 %d · 修复 %d", rep.Checked, rep.Missing, rep.Drifted, rep.Repaired),
		})
	}
	return rep, err
}

// MigratePrefix batch-rewrites old playback host prefixes on disk AND syncs DB strm_url + STRM_BASE_URL.
func (s *Service) MigratePrefix(ctx context.Context, outputDir, oldPrefix, newPrefix string, dryRun bool) (strm.MigrateReport, error) {
	if strings.TrimSpace(outputDir) == "" {
		rules, err := s.store.ListStrmRules(ctx)
		if err != nil || len(rules) == 0 {
			return strm.MigrateReport{}, errors.New("缺少输出目录且暂无已配置 STRM 规则")
		}
		outputDir = rules[0].OutputDir
	}
	rep, err := strm.MigratePrefix(outputDir, oldPrefix, newPrefix, dryRun)
	if err != nil {
		return rep, err
	}
	if !dryRun && rep.Updated > 0 {
		_ = s.store.UpdateStrmURLPrefix(ctx, strings.TrimRight(strings.TrimSpace(oldPrefix), "/"), strings.TrimRight(strings.TrimSpace(newPrefix), "/"))
		_ = s.store.SetSetting(ctx, "STRM_BASE_URL", strings.TrimRight(strings.TrimSpace(newPrefix), "/"))
	}
	action := "入口迁移"
	if dryRun {
		action = "入口迁移(预览)"
	}
	s.AppendLog("info", "", "", "", fmt.Sprintf("%s：扫描 %d · 命中 %d · 更新 %d", action, rep.Scanned, rep.Matched, rep.Updated))
	s.RecordActivity(store.StrmActivityEvent{
		Kind:    "maintenance",
		Event:   "migrate",
		Outcome: "completed",
		Name:    action,
		Path:    outputDir,
		Message: fmt.Sprintf("扫描 %d · 命中 %d · 更新 %d", rep.Scanned, rep.Matched, rep.Updated),
	})
	return rep, nil
}

// DiagnoseMedia resolves a cloud media target and performs a bounded 1-byte probe.
func (s *Service) DiagnoseMedia(ctx context.Context, mediaID string) (playback.ProbeResult, error) {
	m, err := s.store.Media(mediaID)
	if err != nil {
		return playback.ProbeResult{}, err
	}
	target, _, err := s.playSvc.Resolve(ctx, m, true)
	if err != nil {
		return playback.ProbeResult{OK: false, Error: err.Error()}, nil
	}
	return playback.ProbeTarget(ctx, target), nil
}

// ExecuteLinkedDelete atomically claims a pending queue entry, moves cloud media into recycle bin
// (never permanently deleting), removes local STRM/companion files inside rootBoundary, and marks history.
func (s *Service) ExecuteLinkedDelete(ctx context.Context, item store.LinkedDeleteItem) error {
	_, err := s.executeLinkedDeleteClaimed(ctx, item)
	return err
}

func (s *Service) executeLinkedDeleteClaimed(ctx context.Context, item store.LinkedDeleteItem) (bool, error) {
	if item.Status != "pending" {
		return false, nil
	}
	claimed, err := s.store.ClaimLinkedDelete(ctx, item.ID)
	if err != nil {
		return false, err
	}
	if !claimed {
		return false, nil
	}

	var rootBoundary string
	if item.AccountID == "local" && item.RemoteID == "" && item.MediaID == "" {
		if item.DestPath != "" {
			if err := os.Remove(item.DestPath); err != nil && !os.IsNotExist(err) {
				_ = s.store.FinishLinkedDelete(ctx, item.ID, "failed", err.Error())
				return true, err
			}
			// Mark transfer_history row as deleted instead of removing it so AutoTransferCompleted
			// will not re-import the still-seeding qBittorrent source file.
			_, _ = s.store.DB().ExecContext(ctx, `
				UPDATE transfer_history
				SET status = 0, mode = 'deleted', errmsg = 'Emby 联动删除'
				WHERE dest_path = ? AND status = 1
			`, item.DestPath)
			cleanupLinkedSidecars(item.DestPath, filepath.Dir(filepath.Dir(item.DestPath)))
		}
		return true, s.store.FinishLinkedDelete(ctx, item.ID, "trashed", "")
	}

	if err := s.clouds.Trash(ctx, cloud.Media{ID: item.MediaID, Account: item.AccountID, RemoteID: item.RemoteID, Name: item.Name}); err != nil {
		_ = s.store.FinishLinkedDelete(ctx, item.ID, "failed", err.Error())
		return true, err
	}
	if item.MediaID != "" {
		if rules, rerr := s.store.ListStrmRules(ctx); rerr == nil {
			for _, r := range rules {
				if isPathInsideRoot(r.OutputDir, item.DestPath) {
					rootBoundary = r.OutputDir
					break
				}
			}
		}
	}
	if item.DestPath != "" && rootBoundary != "" {
		_ = os.Remove(item.DestPath)
		cleanupLinkedSidecars(item.DestPath, rootBoundary)
	}
	if item.MediaID != "" {
		_ = s.store.DeleteCloudMedia(ctx, item.MediaID)
	}
	return true, s.store.FinishLinkedDelete(ctx, item.ID, "trashed", "")
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
