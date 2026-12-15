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

	"github.com/yyhoworks/YoLink/pkg/cloud"
	"github.com/yyhoworks/YoLink/pkg/playback"
	"github.com/yyhoworks/YoLink/pkg/strm"
	"github.com/yyhoworks/YoMovie/internal/store"
)

// Service orchestrates YoMovie's cloud browsing, STRM generation, 302 playback, and linked-delete.
type Service struct {
	store     *store.Store
	clouds    cloud.Clouds
	providers *cloud.Providers
	playSvc   *playback.Service
	generator *strm.Generator
	playKey   []byte
	baseURL   string

	mu        sync.Mutex
	activeJob *activeRun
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
	return &Service{
		store:     st,
		clouds:    clouds,
		providers: providers,
		playSvc:   playback.NewService(playKey, st, clouds),
		generator: strm.NewGenerator(clouds),
		playKey:   playKey,
		baseURL:   strings.TrimRight(baseURL, "/"),
	}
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
	s.playSvc.ServePlay(w, r, id)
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

// GenerateRequest triggers full, incremental, directory-scoped, or dry-run STRM generation.
type GenerateRequest struct {
	RuleID       string `json:"rule_id"`
	Mode         string `json:"mode"` // "full" | "incremental" | "dir"
	DryRun       bool   `json:"dry_run"`
	SubFolderID  string `json:"sub_folder_id,omitempty"`
	SubRelPath   string `json:"sub_rel_path,omitempty"`
	SyncWait     bool   `json:"sync_wait,omitempty"`
}

// StartGenerate launches a bounded single-flight STRM job (synchronous for dry-run or SyncWait).
func (s *Service) StartGenerate(ctx context.Context, req GenerateRequest) (store.StrmJobRecord, *strm.RunResult, error) {
	rule, err := s.store.GetStrmRule(ctx, req.RuleID)
	if err != nil {
		return store.StrmJobRecord{}, nil, fmt.Errorf("未找到 STRM 规则 %s: %w", req.RuleID, err)
	}
	acc, err := s.store.Account(rule.AccountID)
	if err != nil {
		return store.StrmJobRecord{}, nil, fmt.Errorf("未找到网盘账号 %s: %w", rule.AccountID, err)
	}
	mode := req.Mode
	if mode == "" {
		mode = "incremental"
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

	rootID := rule.RemoteDir
	relRoot := ""
	if req.SubFolderID != "" {
		mode = "dir"
		job.Mode = "dir"
		rootID = req.SubFolderID
		relRoot = req.SubRelPath
	}

	var existing map[string]int64
	if mode == "incremental" {
		existing, _ = s.store.ExistingMediaSizes(ctx, rule.ID)
	}

	runReq := strm.RunRequest{
		Account:       acc,
		RootFolderID:  rootID,
		RelativeRoot:  relRoot,
		OutputDir:     rule.OutputDir,
		BasePlayURL:   s.BaseURL(ctx),
		PlayKey:       s.playKey,
		Mode:          mode,
		DryRun:        req.DryRun,
		CopySubtitles: rule.SyncSubtitles,
		Existing:      existing,
		OnMedia: func(m cloud.Media, destPath, strmURL string) error {
			return s.store.SaveCloudMedia(ctx, rule.ID, m, destPath, strmURL)
		},
	}

	if req.DryRun || req.SyncWait {
		res, rerr := s.generator.Run(ctx, runReq)
		s.finalizeJob(ctx, &job, &rule, res, rerr)
		return job, &res, rerr
	}

	s.mu.Lock()
	if s.activeJob != nil {
		s.mu.Unlock()
		return store.StrmJobRecord{}, nil, errors.New("已有正在执行的 STRM 任务，请先等待完成或取消当前任务")
	}
	runCtx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	s.activeJob = &activeRun{id: jobID, cancel: cancel}
	s.mu.Unlock()

	_ = s.store.SaveStrmJob(ctx, job)

	go func() {
		defer func() {
			cancel()
			s.mu.Lock()
			if s.activeJob != nil && s.activeJob.id == jobID {
				s.activeJob = nil
			}
			s.mu.Unlock()
		}()
		runReq.OnProgress = func(p strm.RunResult) {
			job.ScannedDir, job.Scanned = p.ScannedDirs, p.ScannedFiles
			job.Created, job.Updated, job.Skipped = p.Created, p.Updated, p.Skipped
			job.Subtitles, job.Errors = p.Subtitles, p.Errors
			_ = s.store.SaveStrmJob(context.Background(), job)
		}
		res, rerr := s.generator.Run(runCtx, runReq)
		s.finalizeJob(context.Background(), &job, &rule, res, rerr)
	}()

	return job, nil, nil
}

func (s *Service) finalizeJob(ctx context.Context, job *store.StrmJobRecord, rule *store.StrmRule, res strm.RunResult, err error) {
	job.ScannedDir, job.Scanned = res.ScannedDirs, res.ScannedFiles
	job.Created, job.Updated, job.Skipped = res.Created, res.Updated, res.Skipped
	job.Subtitles, job.Errors = res.Subtitles, res.Errors
	job.FinishedAt = time.Now().Unix()
	switch {
	case errors.Is(err, context.Canceled):
		job.Status = "cancelled"
		job.Message = "任务已手动取消"
	case err != nil:
		job.Status = "failed"
		job.Message = err.Error()
	default:
		job.Status = "completed"
		job.Message = fmt.Sprintf("新增 %d · 更新 %d · 跳过 %d · 字幕 %d", res.Created, res.Updated, res.Skipped, res.Subtitles)
		if !job.DryRun {
			rule.LastRunAt = job.FinishedAt
			_ = s.store.SaveStrmRule(ctx, *rule)
		}
	}
	_ = s.store.SaveStrmJob(ctx, *job)
}

// CancelActive cancels any running asynchronous STRM generation job.
func (s *Service) CancelActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeJob == nil {
		return false
	}
	s.activeJob.cancel()
	return true
}

// RepairMissing audits and restores missing or drifted STRM files on disk.
func (s *Service) RepairMissing(ctx context.Context, ruleID string, dryRun bool) (strm.RepairReport, error) {
	expected, err := s.store.ExpectedStrmFiles(ctx, ruleID)
	if err != nil {
		return strm.RepairReport{}, err
	}
	return strm.RepairMissing(expected, dryRun)
}

// MigratePrefix batch-rewrites old playback host prefixes in STRM files under outputDir.
func (s *Service) MigratePrefix(outputDir, oldPrefix, newPrefix string, dryRun bool) (strm.MigrateReport, error) {
	return strm.MigratePrefix(outputDir, oldPrefix, newPrefix, dryRun)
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

// ExecuteLinkedDelete moves a queued cloud file into the provider's recycle bin (never permanent delete) and removes local STRM.
func (s *Service) ExecuteLinkedDelete(ctx context.Context, item store.LinkedDeleteItem) error {
	if item.Status != "pending" {
		return nil
	}
	err := s.clouds.Trash(ctx, cloud.Media{ID: item.MediaID, Account: item.AccountID, RemoteID: item.RemoteID, Name: item.Name})
	if err != nil {
		item.Status = "failed"
		item.ErrorMsg = err.Error()
		_ = s.store.EnqueueLinkedDelete(ctx, item)
		return err
	}
	if item.DestPath != "" {
		_ = os.Remove(item.DestPath)
	}
	item.Status = "trashed"
	return s.store.EnqueueLinkedDelete(ctx, item)
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
