package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TransferRecord captures one successful transfer_history row for safe cleanup verification.
type TransferRecord struct {
	SrcPath  string
	DestPath string
	Mode     string
}

// SiteHRRule captures per-site HR protection requirements.
type SiteHRRule struct {
	HRHours  int
	MinRatio float64
}

// AutoCleanPolicy configures built-in QBAutoClean safety guards & dual-track HR release.
type AutoCleanPolicy struct {
	Enabled              bool     `json:"enabled"`
	MPOnly               bool     `json:"mponly"`
	SkipPaused           bool     `json:"skip_paused"`
	RequireTransferred   bool     `json:"require_transferred"`
	ExcludeTags          []string `json:"exclude_tags"`
	MaxDeletePerRun      int      `json:"max_delete_per_run"`
	AfterCompleteMinutes int      `json:"after_complete_minutes"`
	MinSeedingHours      int      `json:"min_seeding_hours"`
	MinRatio             float64  `json:"min_ratio"`
	HRTag                string   `json:"hr_tag"`
	DefaultHRHours       int      `json:"default_hr_hours"`
	DefaultHRRatio       float64  `json:"default_hr_ratio"`
	HRMode               string   `json:"hr_mode"` // "any" (default: hours OR ratio) | "all" (both)
	DeleteFiles          bool     `json:"delete_files"`
	DryRun               bool     `json:"dry_run"`
	ManagedTags          []string `json:"-"` // Runtime-injected tags shared with DownloadSiteTag.BaseTag
	ExtraHRTags          []string `json:"-"` // Runtime-injected HR tags shared with DownloadSiteTag.HRTag
	VerifyDestExists     bool     `json:"-"` // Live mode: verify destination exists & is not a symlink when deleting files
}

// CleanItemSummary describes one torrent evaluated during QBAutoClean.
type CleanItemSummary struct {
	Hash   string `json:"hash"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// AutoCleanReport summarizes one QBAutoClean pass.
type AutoCleanReport struct {
	Scanned              int                `json:"scanned"`
	SkippedHR            int                `json:"skipped_hr"`
	SkippedUntransferred int                `json:"skipped_untransferred"`
	Candidates           []string           `json:"candidates"`
	NormalCandidates     []CleanItemSummary `json:"normal_candidates,omitempty"`
	HRReleased           []CleanItemSummary `json:"hr_released,omitempty"`
	HRProtected          []CleanItemSummary `json:"hr_protected,omitempty"`
	Deleted              int                `json:"deleted"`
	DryRun               bool               `json:"dry_run"`
}

func isPausedOrStoppedState(state string) bool {
	st := strings.ToLower(state)
	return strings.Contains(st, "paused") || strings.Contains(st, "stopped")
}

func buildTagSet(rawList []string) map[string]bool {
	out := map[string]bool{}
	for _, raw := range rawList {
		for _, part := range strings.Split(raw, ",") {
			if v := strings.ToLower(strings.TrimSpace(part)); v != "" {
				out[v] = true
			}
		}
	}
	return out
}

func buildManagedTagSet(extra []string) map[string]bool {
	out := buildTagSet(extra)
	// Retain legacy "yomovie"/"moviepilot" tags so existing qB seeding torrents remain managed.
	out["yomuse"] = true
	out["yomovie"] = true
	out["moviepilot"] = true
	return out
}

func parseTorrentTagSet(tags string) map[string]bool {
	return buildTagSet([]string{tags})
}

func hasAnyTag(a, b map[string]bool) bool {
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

// EvaluateAutoClean evaluates torrents at current wall time without transferred-history filtering (compat entrypoint).
func EvaluateAutoClean(torrents []Torrent, siteRules map[string]SiteHRRule, pol AutoCleanPolicy) AutoCleanReport {
	return EvaluateAutoCleanAt(torrents, siteRules, nil, pol, time.Now())
}

// EvaluateAutoCleanAt evaluates torrents against dual-track non-HR fast-clean + HR protection & release rules.
func EvaluateAutoCleanAt(
	torrents []Torrent,
	siteRules map[string]SiteHRRule,
	transferred []TransferRecord,
	pol AutoCleanPolicy,
	now time.Time,
) AutoCleanReport {
	rep := AutoCleanReport{DryRun: pol.DryRun}
	exclude := buildTagSet(pol.ExcludeTags)
	managedSet := buildManagedTagSet(pol.ManagedTags)
	hrTagSet := buildTagSet(append([]string{pol.HRTag}, pol.ExtraHRTags...))
	if len(hrTagSet) == 0 {
		hrTagSet["hr"] = true
	}
	hrMode := strings.ToLower(strings.TrimSpace(pol.HRMode))
	if hrMode != "all" {
		hrMode = "any"
	}
	maxDel := pol.MaxDeletePerRun
	if maxDel <= 0 {
		maxDel = 10
	}
	validTransfers := buildValidTransferIndex(transferred, pol.DeleteFiles, pol.VerifyDestExists)

	for _, tr := range torrents {
		rep.Scanned++
		if tr.Progress < 0.999 {
			continue
		}
		if pol.SkipPaused && isPausedOrStoppedState(tr.State) {
			continue
		}
		tagSet := parseTorrentTagSet(tr.Tags)
		if pol.MPOnly && !hasAnyTag(tagSet, managedSet) {
			continue
		}
		if hasAnyTag(tagSet, exclude) {
			continue
		}

		// Determine HR status: explicit HR tag OR matched site HR rule.
		hasHRTag := hasAnyTag(tagSet, hrTagSet)
		var matchedRule SiteHRRule
		hasSiteRule := false
		lowerTracker := strings.ToLower(tr.Tracker)
		for siteName, rule := range siteRules {
			if rule.HRHours <= 0 && rule.MinRatio <= 0 {
				continue
			}
			sn := strings.ToLower(siteName)
			if tagSet[sn] || (sn != "" && strings.Contains(lowerTracker, sn)) {
				matchedRule = rule
				hasSiteRule = true
				break
			}
		}

		if hasHRTag || hasSiteRule {
			reqHours := matchedRule.HRHours
			reqRatio := matchedRule.MinRatio
			if !hasSiteRule {
				// Use default HR thresholds ONLY when no authoritative site rule exists.
				reqHours = pol.DefaultHRHours
				if reqHours <= 0 {
					reqHours = 72
				}
				reqRatio = pol.DefaultHRRatio
			}
			hoursMet := reqHours > 0 && tr.SeedingTime >= int64(reqHours*3600)
			ratioMet := reqRatio > 0 && tr.Ratio >= reqRatio
			var hrDone bool
			if hasSiteRule {
				// Authoritative site rule: never weakened by default HR alternatives.
				if reqHours > 0 && reqRatio > 0 {
					if hrMode == "all" {
						hrDone = hoursMet && ratioMet
					} else {
						hrDone = hoursMet || ratioMet
					}
				} else {
					hrDone = (reqHours > 0 && hoursMet) || (reqRatio > 0 && ratioMet)
				}
			} else if hrMode == "all" {
				hrDone = (reqHours <= 0 || hoursMet) && (reqRatio <= 0 || ratioMet) && (reqHours > 0 || reqRatio > 0)
			} else {
				hrDone = hoursMet || ratioMet
			}
			if !hrDone {
				rep.SkippedHR++
				if len(rep.HRProtected) < 20 {
					rep.HRProtected = append(rep.HRProtected, CleanItemSummary{
						Hash:   tr.Hash,
						Name:   tr.Name,
						Reason: formatHRProtectedReason(tr.SeedingTime, reqHours, tr.Ratio, reqRatio),
					})
				}
				continue
			}
			if pol.RequireTransferred && !isTorrentTransferred(tr, validTransfers) {
				rep.SkippedUntransferred++
				continue
			}
			rep.Candidates = append(rep.Candidates, tr.Hash)
			rep.HRReleased = append(rep.HRReleased, CleanItemSummary{
				Hash:   tr.Hash,
				Name:   tr.Name,
				Reason: fmt.Sprintf("HR 已达标（做种 %.1fh / 分享率 %.2f）", float64(tr.SeedingTime)/3600.0, tr.Ratio),
			})
			if len(rep.Candidates) >= maxDel {
				break
			}
			continue
		}

		// Non-HR torrent evaluation.
		if pol.RequireTransferred && !isTorrentTransferred(tr, validTransfers) {
			rep.SkippedUntransferred++
			continue
		}
		if pol.AfterCompleteMinutes > 0 {
			elapsedSec := tr.SeedingTime
			if tr.CompletionOn > 0 {
				if diff := now.Unix() - tr.CompletionOn; diff >= 0 {
					elapsedSec = diff
				}
			}
			if elapsedSec < int64(pol.AfterCompleteMinutes*60) {
				continue
			}
			if pol.MinRatio > 0 && tr.Ratio < pol.MinRatio {
				continue
			}
			rep.Candidates = append(rep.Candidates, tr.Hash)
			rep.NormalCandidates = append(rep.NormalCandidates, CleanItemSummary{
				Hash:   tr.Hash,
				Name:   tr.Name,
				Reason: fmt.Sprintf("非 HR 已完成 %d 分钟（阈值 %d 分钟）", elapsedSec/60, pol.AfterCompleteMinutes),
			})
		} else {
			if pol.MinSeedingHours > 0 && tr.SeedingTime < int64(pol.MinSeedingHours*3600) {
				continue
			}
			if pol.MinRatio > 0 && tr.Ratio < pol.MinRatio {
				continue
			}
			rep.Candidates = append(rep.Candidates, tr.Hash)
			rep.NormalCandidates = append(rep.NormalCandidates, CleanItemSummary{
				Hash:   tr.Hash,
				Name:   tr.Name,
				Reason: fmt.Sprintf("满足保种条件（做种 %.1fh / 分享率 %.2f）", float64(tr.SeedingTime)/3600.0, tr.Ratio),
			})
		}
		if len(rep.Candidates) >= maxDel {
			break
		}
	}
	return rep
}

func formatHRProtectedReason(seedSec int64, reqHours int, ratio, reqRatio float64) string {
	parts := []string{}
	if reqHours > 0 {
		remH := float64(int64(reqHours*3600)-seedSec) / 3600.0
		if remH < 0 {
			remH = 0
		}
		parts = append(parts, fmt.Sprintf("已保种 %.1fh / 需 %dh（剩 %.1fh）", float64(seedSec)/3600.0, reqHours, remH))
	}
	if reqRatio > 0 {
		parts = append(parts, fmt.Sprintf("分享率 %.2f / %.2f", ratio, reqRatio))
	}
	return "HR 保护中：" + strings.Join(parts, "，")
}

func normalizeTransferMatch(raw string) string {
	s := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/")))
	return strings.TrimRight(s, "/")
}

func isSymlinkMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "softlink", "symlink", "sym":
		return true
	default:
		return false
	}
}

func isTorrentMediaFile(name string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(name))) {
	case ".mkv", ".mp4", ".avi", ".ts", ".m2ts", ".mov", ".wmv", ".flv", ".iso", ".rmvb", ".webm", ".mpg", ".mpeg", ".m4v", ".strm":
		return true
	default:
		return false
	}
}

func buildValidTransferIndex(records []TransferRecord, deleteFiles, verifyDestExists bool) map[string]TransferRecord {
	idx := make(map[string]TransferRecord, len(records))
	for _, rec := range records {
		src := normalizeTransferMatch(rec.SrcPath)
		if src == "" {
			continue
		}
		if deleteFiles {
			if isSymlinkMode(rec.Mode) {
				continue
			}
			destNorm := normalizeTransferMatch(rec.DestPath)
			if destNorm == "" || destNorm == src {
				continue
			}
			if verifyDestExists {
				info, err := os.Lstat(strings.TrimSpace(rec.DestPath))
				if err != nil || info.Mode()&os.ModeSymlink != 0 {
					continue
				}
			}
		}
		idx[src] = rec
	}
	return idx
}

func isTorrentTransferred(tr Torrent, validTransfers map[string]TransferRecord) bool {
	if len(validTransfers) == 0 {
		return false
	}
	if len(tr.Files) > 0 {
		selectedMedia := make([]TorrentFile, 0, len(tr.Files))
		selectedAny := make([]TorrentFile, 0, len(tr.Files))
		for _, f := range tr.Files {
			if f.Priority <= 0 {
				continue
			}
			selectedAny = append(selectedAny, f)
			if isTorrentMediaFile(f.Name) {
				selectedMedia = append(selectedMedia, f)
			}
		}
		required := selectedMedia
		if len(required) == 0 {
			required = selectedAny
		}
		if len(required) == 0 {
			return false
		}
		contentNorm := normalizeTransferMatch(tr.ContentPath)
		for _, f := range required {
			exact := normalizeTransferMatch(filepath.Join(tr.SavePath, f.Name))
			if exact != "" {
				if _, ok := validTransfers[exact]; ok {
					continue
				}
			}
			if len(required) == 1 && contentNorm != "" {
				if _, ok := validTransfers[contentNorm]; ok {
					continue
				}
			}
			return false
		}
		return true
	}
	// Single-file fallback when file manifest is unavailable: require exact content_path match only (never directory/substring).
	contentPath := normalizeTransferMatch(tr.ContentPath)
	if contentPath == "" {
		return false
	}
	_, ok := validTransfers[contentPath]
	return ok
}

func (s *Service) loadTransferredRecords(ctx context.Context) []TransferRecord {
	if s.store == nil {
		return nil
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT src_path, dest_path, mode FROM transfer_history WHERE status = 1`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []TransferRecord
	for rows.Next() {
		var rec TransferRecord
		if rows.Scan(&rec.SrcPath, &rec.DestPath, &rec.Mode) == nil {
			if normalizeTransferMatch(rec.SrcPath) != "" {
				out = append(out, rec)
			}
		}
	}
	return out
}

// RunAutoClean runs QBAutoClean against live qBittorrent honoring all safety guards.
func (s *Service) RunAutoClean(ctx context.Context, pol AutoCleanPolicy) (AutoCleanReport, error) {
	if !pol.DryRun && !pol.MPOnly && pol.AfterCompleteMinutes <= 0 && pol.MinSeedingHours <= 0 && pol.MinRatio <= 0 {
		return AutoCleanReport{}, errors.New("安全熔断：非试运行模式必须至少启用 mponly、after_complete_minutes、min_seeding_hours 或 min_ratio 之一")
	}
	torrents, err := s.ListTorrents(ctx)
	if err != nil {
		return AutoCleanReport{}, err
	}
	siteRules := map[string]SiteHRRule{}
	if s.store != nil {
		if rows, qerr := s.store.DB().QueryContext(ctx, `SELECT name, hr_hours, min_ratio FROM sites WHERE hr_hours > 0 OR min_ratio > 0`); qerr == nil {
			defer rows.Close()
			for rows.Next() {
				var name string
				var r SiteHRRule
				if rows.Scan(&name, &r.HRHours, &r.MinRatio) == nil {
					siteRules[name] = r
				}
			}
		}
		// Share producer DownloadSiteTag base & HR tags with cleaner so custom tags never diverge.
		tagCfg := s.loadDownloadSiteTagConfig(ctx)
		if strings.TrimSpace(tagCfg.BaseTag) != "" {
			pol.ManagedTags = append(pol.ManagedTags, tagCfg.BaseTag)
		}
		if strings.TrimSpace(tagCfg.HRTag) != "" {
			pol.ExtraHRTags = append(pol.ExtraHRTags, tagCfg.HRTag)
		}
	}
	var transferred []TransferRecord
	if pol.RequireTransferred {
		transferred = s.loadTransferredRecords(ctx)
		pol.VerifyDestExists = pol.DeleteFiles
		// Populate file manifests only for completed, non-paused, managed torrents so partial multi-file packs cannot slip through.
		managedSet := buildManagedTagSet(pol.ManagedTags)
		excludeSet := buildTagSet(pol.ExcludeTags)
		for i := range torrents {
			tr := torrents[i]
			if tr.Progress < 0.999 || (pol.SkipPaused && isPausedOrStoppedState(tr.State)) {
				continue
			}
			tset := parseTorrentTagSet(tr.Tags)
			if pol.MPOnly && !hasAnyTag(tset, managedSet) {
				continue
			}
			if hasAnyTag(tset, excludeSet) {
				continue
			}
			if files, ferr := s.ListTorrentFiles(ctx, tr.Hash); ferr == nil && len(files) > 0 {
				torrents[i].Files = files
			}
		}
	}
	rep := EvaluateAutoCleanAt(torrents, siteRules, transferred, pol, time.Now())
	if pol.DryRun || len(rep.Candidates) == 0 {
		log.Printf("qb autoclean dry_run=%v: scanned=%d candidates=%d (normal=%d hr_released=%d) hr_protected=%d untransferred=%d",
			pol.DryRun, rep.Scanned, len(rep.Candidates), len(rep.NormalCandidates), len(rep.HRReleased), rep.SkippedHR, rep.SkippedUntransferred)
		return rep, nil
	}
	delFiles := "false"
	if pol.DeleteFiles {
		delFiles = "true"
	}
	_, _, err = s.postForm(ctx, "/api/v2/torrents/delete", url.Values{
		"hashes":      {strings.Join(rep.Candidates, "|")},
		"deleteFiles": {delFiles},
	})
	if err != nil {
		return rep, err
	}
	rep.Deleted = len(rep.Candidates)
	log.Printf("qb autoclean executed: deleted=%d (normal=%d hr_released=%d) hr_protected=%d untransferred=%d delete_files=%v",
		rep.Deleted, len(rep.NormalCandidates), len(rep.HRReleased), rep.SkippedHR, rep.SkippedUntransferred, pol.DeleteFiles)
	return rep, nil
}

// RunScheduledAutoClean loads persisted ToolQBAutoClean policy and runs it only when Enabled=true.
func (s *Service) RunScheduledAutoClean(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	raw, ok, err := s.store.GetSetting(ctx, "ToolQBAutoClean")
	if err != nil {
		return err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var pol AutoCleanPolicy
	if err := json.Unmarshal([]byte(raw), &pol); err != nil {
		log.Printf("qb autoclean scheduled config invalid: %v", err)
		return fmt.Errorf("ToolQBAutoClean 配置解析失败: %w", err)
	}
	if !pol.Enabled {
		return nil
	}
	pol.DryRun = false
	_, err = s.RunAutoClean(ctx, pol)
	return err
}
