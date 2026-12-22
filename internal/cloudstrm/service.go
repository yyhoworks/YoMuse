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

	mu                       sync.Mutex
	activeJob                *activeRun
	wg                       sync.WaitGroup
	quotaMu                  sync.Mutex
	quotaGen                 uint64
	quotaCache               map[string]cachedQuotaEntry
	logs                     *logRing
	strmEnabledCheck         func(context.Context) bool
	linkedDeleteEnabledCheck func(context.Context) bool
	onEmbyWebhook            func(ctx context.Context, eventName, itemPath, itemName string)
	torrentCleaner           LinkedTorrentCleaner
	notifyFn                 func(ctx context.Context, title, text string)
}

// SetTorrentCleaner wires the QB+TR downloader service for local LinkedMediaDel source/torrent cleanup and H&R checks.
func (s *Service) SetTorrentCleaner(c LinkedTorrentCleaner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.torrentCleaner = c
}

// SetNotifier wires optional system notification dispatch after linked-delete execution.
func (s *Service) SetNotifier(fn func(ctx context.Context, title, text string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notifyFn = fn
}

// SetOnEmbyWebhook wires optional Emby webhook forwarding for JS script event hooks.
func (s *Service) SetOnEmbyWebhook(fn func(ctx context.Context, eventName, itemPath, itemName string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onEmbyWebhook = fn
}

// SetStrmEnabledCheck configures the predicate deciding whether the cloud/STRM subsystem is enabled.
func (s *Service) SetStrmEnabledCheck(fn func(context.Context) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.strmEnabledCheck = fn
}

// SetLinkedDeleteEnabledCheck configures the predicate deciding whether Emby linked-delete is enabled.
func (s *Service) SetLinkedDeleteEnabledCheck(fn func(context.Context) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.linkedDeleteEnabledCheck = fn
}

func (s *Service) isStrmEnabled(ctx context.Context) bool {
	s.mu.Lock()
	fn := s.strmEnabledCheck
	s.mu.Unlock()
	if fn == nil {
		return true
	}
	return fn(ctx)
}

func (s *Service) isLinkedDeleteEnabled(ctx context.Context) bool {
	s.mu.Lock()
	fn := s.linkedDeleteEnabledCheck
	s.mu.Unlock()
	if fn == nil {
		return true
	}
	return fn(ctx)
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
		return true, s.executeLocalLinkedDelete(ctx, item)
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
	cfg := s.LoadLinkedDeleteConfig(ctx)
	if cfg.Cloud.Notify {
		s.dispatchLinkedNotify(ctx, "YOMUSE 网盘 STRM 联动删除完成", fmt.Sprintf("已将「%s」移入云端回收站并清理本地 STRM 副件。", item.Name))
	}
	return true, s.store.FinishLinkedDelete(ctx, item.ID, "trashed", "")
}

func (s *Service) dispatchLinkedNotify(ctx context.Context, title, text string) {
	s.mu.Lock()
	fn := s.notifyFn
	s.mu.Unlock()
	if fn != nil {
		fn(ctx, title, text)
	}
}

func (s *Service) executeLocalLinkedDelete(ctx context.Context, item store.LinkedDeleteItem) error {
	cfg := s.LoadLinkedDeleteConfig(ctx)
	if item.DestPath == "" {
		return s.store.FinishLinkedDelete(ctx, item.ID, "trashed", "")
	}

	// Look up corresponding transfer_history source paths before marking deleted.
	var srcPaths []string
	var latestTransferUnix int64
	if rows, err := s.store.DB().QueryContext(ctx, `
		SELECT src_path, COALESCE(strftime('%s', created_at), 0)
		FROM transfer_history
		WHERE dest_path = ? AND status = 1
	`, item.DestPath); err == nil {
		for rows.Next() {
			var sp string
			var ts int64
			if rows.Scan(&sp, &ts) == nil {
				if strings.TrimSpace(sp) != "" {
					srcPaths = append(srcPaths, strings.TrimSpace(sp))
				}
				if ts > latestTransferUnix {
					latestTransferUnix = ts
				}
			}
		}
		_ = rows.Close()
	}

	// Anti-reorg timestamp check: if a newer transfer wrote this path after the delete event, skip!
	if cfg.Local.AntiReorg && latestTransferUnix > 0 && item.CreatedAt > 0 && latestTransferUnix > item.CreatedAt+2 {
		note := "检测到更新的整理记录，防重整理误删已跳过"
		return s.store.FinishLinkedDelete(ctx, item.ID, "protected", note)
	}

	// Anti-reorg existence guard (applies regardless of DelaySeconds):
	// When DelSource is enabled (Emby already deleted the media file before emitting library.deleted),
	// if destPath still exists on disk it means the file was not actually removed or was freshly re-organized.
	// Abort BEFORE removing dest or marking transfer_history deleted!
	if cfg.Local.DelSource && cfg.Local.AntiReorg {
		if _, statErr := os.Stat(item.DestPath); statErr == nil {
			note := "防重整理误删：目标媒体文件仍存在于磁盘，已跳过清理与删源"
			return s.store.FinishLinkedDelete(ctx, item.ID, "protected", note)
		}
	}

	if err := os.Remove(item.DestPath); err != nil && !os.IsNotExist(err) {
		_ = s.store.FinishLinkedDelete(ctx, item.ID, "failed", err.Error())
		return err
	}
	cleanupLinkedSidecars(item.DestPath, filepath.Dir(filepath.Dir(item.DestPath)))

	s.mu.Lock()
	cleaner := s.torrentCleaner
	s.mu.Unlock()

	var notes []string
	finalStatus := "trashed"
	historyReason := "Emby 联动删除"

	if cfg.Local.DelSource && len(srcPaths) > 0 {
		for _, sp := range srcPaths {
			if cleaner != nil && cfg.Local.LinkDownloader && cfg.Local.RespectHR {
				if protected, reason := cleaner.InspectLinkedFileHRProtection(ctx, sp); protected {
					notes = append(notes, "H&R 保护跳过删源与删种："+reason)
					finalStatus = "protected"
					historyReason = "Emby 联动删除（H&R 保留源文件）"
					continue
				}
			}
			if info, serr := os.Lstat(sp); serr == nil && !info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
				if rerr := os.Remove(sp); rerr != nil && !os.IsNotExist(rerr) {
					notes = append(notes, "源文件删除失败："+rerr.Error())
					continue
				}
				notes = append(notes, "已删源文件")
				s.pruneEmptySourceParentSafe(ctx, filepath.Dir(sp))
			}
			if cleaner != nil && cfg.Local.LinkDownloader {
				act := cleaner.HandleLinkedFileDeleted(ctx, sp, cfg.Local.RespectHR)
				if act.ProtectedHR {
					notes = append(notes, "H&R 保护跳过删种："+act.HRReason)
					finalStatus = "protected"
					historyReason = "Emby 联动删除（H&R 保留做种）"
				}
				if len(act.StoppedHashes) > 0 {
					notes = append(notes, fmt.Sprintf("%s 局部暂停 %d 个种子", act.Downloader, len(act.StoppedHashes)))
				}
				if len(act.DeletedHashes) > 0 {
					notes = append(notes, fmt.Sprintf("%s 清理 %d 个种子", act.Downloader, len(act.DeletedHashes)))
				}
				if len(act.Errors) > 0 {
					notes = append(notes, strings.Join(act.Errors, "; "))
				}
			}
		}
	}

	// Mark transfer_history deleted after destructive decisions so AutoTransferCompleted won't re-import
	// the still-seeding source file while preserving clear audit text when H&R kept the source.
	_, _ = s.store.DB().ExecContext(ctx, `
		UPDATE transfer_history
		SET status = 0, mode = 'deleted', errmsg = ?
		WHERE dest_path = ? AND status = 1
	`, historyReason, item.DestPath)

	summaryNote := strings.Join(notes, " · ")
	if cfg.Local.Notify {
		msg := fmt.Sprintf("本地媒体「%s」已联动清理。", item.Name)
		if summaryNote != "" {
			msg += "\n" + summaryNote
		}
		s.dispatchLinkedNotify(ctx, "YOMUSE 本地媒体联动删除完成", msg)
	}
	return s.store.FinishLinkedDelete(ctx, item.ID, finalStatus, summaryNote)
}

func (s *Service) pruneEmptySourceParentSafe(ctx context.Context, dir string) {
	// Resolve configured directory src_path roots as strict boundaries when available.
	var roots []string
	if rows, err := s.store.DB().QueryContext(ctx, `SELECT src_path FROM directories WHERE src_path != ''`); err == nil {
		for rows.Next() {
			var r string
			if rows.Scan(&r) == nil && strings.TrimSpace(r) != "" {
				if absR, aerr := filepath.Abs(strings.TrimSpace(r)); aerr == nil {
					if realR, eerr := filepath.EvalSymlinks(absR); eerr == nil {
						roots = append(roots, realR)
					}
				}
			}
		}
		_ = rows.Close()
	}
	cur := filepath.Clean(dir)
	maxDepth := 1
	if len(roots) > 0 {
		maxDepth = 2
	}
	for i := 0; i < maxDepth; i++ {
		if cur == "" || cur == "." || cur == string(filepath.Separator) || cur == filepath.Dir(cur) {
			break
		}
		info, lerr := os.Lstat(cur)
		if lerr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			break
		}
		resolved, rerr := filepath.EvalSymlinks(cur)
		if rerr != nil {
			break
		}
		if len(roots) > 0 {
			insideAny := false
			for _, root := range roots {
				if isPathInsideRoot(root, resolved) && !sameCleanPath(root, resolved) {
					insideAny = true
					break
				}
			}
			if !insideAny {
				break
			}
		}
		entries, err := os.ReadDir(resolved)
		if err != nil || len(entries) > 0 {
			break
		}
		if os.Remove(resolved) != nil {
			break
		}
		cur = filepath.Dir(resolved)
	}
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
