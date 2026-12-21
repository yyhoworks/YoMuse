package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"
)

// TransferRecord captures one successful transfer_history row for safe cleanup verification.
type TransferRecord struct {
	SrcPath  string
	DestPath string
	Mode     string
}

// SiteHRRule captures per-site HR protection requirements from sites table.
type SiteHRRule struct {
	HRHours  int
	MinRatio float64
}

// AutoCleanPolicy configures built-in QB 任务管家 (QBAutoClean v1.4.3 compatible + YoMuse transfer guard).
type AutoCleanPolicy struct {
	Enabled                 bool     `json:"enabled"`
	MPOnly                  bool     `json:"mponly"`
	SkipPaused              bool     `json:"skip_paused"`
	RequireTransferred      bool     `json:"require_transferred"`
	ExcludeTags             []string `json:"exclude_tags"`
	ExcludeDomains          []string `json:"exclude_domains,omitempty"`
	MaxDeletePerRun         int      `json:"max_delete_per_run"`
	AfterCompleteMinutes    int      `json:"after_complete_minutes"`
	MinSeedingHours         int      `json:"min_seeding_hours"`
	MinRatio                float64  `json:"min_ratio"`
	HREnabled               *bool    `json:"hr_enabled,omitempty"`
	HRAutoTag               *bool    `json:"hr_auto_tag,omitempty"`
	HRTag                   string   `json:"hr_tag"`
	HRTags                  []string `json:"hr_tags,omitempty"`
	DefaultHRHours          int      `json:"default_hr_hours"`
	HRBufferHours           float64  `json:"hr_buffer_hours"`
	DefaultHRRatio          float64  `json:"default_hr_ratio"`
	HRMode                  string   `json:"hr_mode"` // "any"|"or" (default) | "all"|"and"
	HRUnknownSitePolicy     string   `json:"hr_unknown_site_policy,omitempty"`
	HRSiteRules             string   `json:"hr_site_rules,omitempty"`
	SiteTagEnabled          bool     `json:"site_tag_enabled,omitempty"`
	SiteTagPrefix           string   `json:"site_tag_prefix,omitempty"`
	BaseTag                 string   `json:"base_tag,omitempty"`
	AddMediaTag             *bool    `json:"add_media_tag,omitempty"`
	SetCategory             *bool    `json:"set_category,omitempty"`
	CleanUnusedTags         bool     `json:"clean_unused_tags,omitempty"`
	HRDetailVerifyEnabled   bool     `json:"hr_detail_verify_enabled,omitempty"`
	HRDetailVerifyDomains   []string `json:"hr_detail_verify_domains,omitempty"`
	HRSiteVerifyBeforeClean bool     `json:"hr_site_verify_before_clean,omitempty"`
	DeleteFiles             bool     `json:"delete_files"`
	DryRun                  bool     `json:"dry_run"`
	ManagedTags             []string `json:"-"`
	ExtraHRTags             []string `json:"-"`
	VerifyDestExists        bool     `json:"-"`
}

// CleanItemSummary describes one torrent evaluated during QB 任务管家 cleanup.
type CleanItemSummary struct {
	Hash   string `json:"hash"`
	Name   string `json:"name"`
	Site   string `json:"site,omitempty"`
	IsHR   bool   `json:"is_hr,omitempty"`
	Reason string `json:"reason"`
}

// AutoCleanReport summarizes one QB 任务管家 evaluation or cleanup pass.
type AutoCleanReport struct {
	Scanned              int                `json:"scanned"`
	SkippedHR            int                `json:"skipped_hr"`
	SkippedUntransferred int                `json:"skipped_untransferred"`
	SiteBlocked          int                `json:"site_blocked,omitempty"`
	SiteTagsAdded        int                `json:"site_tags_added,omitempty"`
	HRTagsAdded          int                `json:"hr_tags_added,omitempty"`
	UnusedTagsRemoved    int                `json:"unused_tags_removed,omitempty"`
	UnusedTags           []string           `json:"unused_tags,omitempty"`
	Warnings             []string           `json:"warnings,omitempty"`
	Candidates           []string           `json:"candidates"`
	NormalCandidates     []CleanItemSummary `json:"normal_candidates,omitempty"`
	HRReleased           []CleanItemSummary `json:"hr_released,omitempty"`
	HRProtected          []CleanItemSummary `json:"hr_protected,omitempty"`
	Deleted              int                `json:"deleted"`
	DryRun               bool               `json:"dry_run"`
	Summary              string             `json:"summary,omitempty"`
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

func (s *Service) loadSiteTableHRRules(ctx context.Context) map[string]SiteHRRule {
	out := map[string]SiteHRRule{}
	if s.store == nil {
		return out
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT name, hr_hours, min_ratio FROM sites WHERE hr_hours > 0 OR min_ratio > 0`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var r SiteHRRule
		if rows.Scan(&name, &r.HRHours, &r.MinRatio) == nil {
			out[name] = r
		}
	}
	return out
}

func (s *Service) reconcilePendingHRRecords(ctx context.Context, torrents []Torrent, now time.Time) map[string]HRRecord {
	s.recordsMu.Lock()
	defer s.recordsMu.Unlock()
	records := s.loadHRRecordsUnlocked(ctx)
	if len(records) == 0 {
		return records
	}
	activeHashes := make(map[string]bool, len(torrents))
	for _, tr := range torrents {
		if h := strings.ToLower(strings.TrimSpace(tr.Hash)); h != "" {
			activeHashes[h] = true
		}
	}
	changed := false
	cutoff := now.Add(-maxHRRecordAgeDays * 24 * time.Hour).Unix()
	for k, rec := range records {
		if strings.HasPrefix(k, "pending:") {
			if matched := matchPendingRecordToTorrent(rec, torrents); matched != "" {
				delete(records, k)
				rec.Key = matched
				rec.Hash = matched
				rec.UpdatedAt = now.Unix()
				records[matched] = rec
				changed = true
				continue
			}
			if rec.AddedAt > 0 && rec.AddedAt < now.Add(-24*time.Hour).Unix() {
				delete(records, k)
				changed = true
			}
			continue
		}
		if !activeHashes[strings.ToLower(k)] && rec.UpdatedAt > 0 && rec.UpdatedAt < cutoff {
			delete(records, k)
			changed = true
		}
	}
	if changed {
		s.saveHRRecordsUnlocked(ctx, records)
	}
	// Return shallow copy for safe concurrent read outside lock.
	cp := make(map[string]HRRecord, len(records))
	for k, v := range records {
		cp[k] = v
	}
	return cp
}

// RunAutoClean executes one full QB 任务管家 pass under a single-flight execution lock.
func (s *Service) RunAutoClean(ctx context.Context, pol AutoCleanPolicy) (AutoCleanReport, error) {
	pol = NormalizeAutoCleanPolicy(pol)
	if !pol.DryRun && !pol.MPOnly && pol.AfterCompleteMinutes <= 0 && pol.MinSeedingHours <= 0 && pol.MinRatio <= 0 {
		return AutoCleanReport{}, errors.New("安全熔断：非试运行模式必须至少启用 mponly、after_complete_minutes、min_seeding_hours 或 min_ratio 之一")
	}

	s.runMu.Lock()
	defer s.runMu.Unlock()

	now := time.Now()
	torrents, err := s.ListTorrents(ctx)
	if err != nil {
		return AutoCleanReport{}, err
	}

	dbSiteRules := s.loadSiteTableHRRules(ctx)
	if strings.TrimSpace(pol.BaseTag) != "" {
		pol.ManagedTags = append(pol.ManagedTags, pol.BaseTag)
	}
	hrCfg, warnings := s.compileHRConfig(pol, dbSiteRules)

	sites, siteErr := s.loadSiteDirectory(ctx)
	siteIdx := buildSiteNameIndex(sites, siteErr)
	hrRecords := s.reconcilePendingHRRecords(ctx, torrents, now)

	// Fetch full tracker lists via qB RPC when site rules, exclude domains, or site tagging need full coverage.
	needFullTrackers := hrCfg.HasSiteConstraints() || len(pol.ExcludeDomains) > 0 || pol.SiteTagEnabled
	trackerByHash := make(map[string]trackerLookupResult, len(torrents))
	for _, tr := range torrents {
		hLower := strings.ToLower(strings.TrimSpace(tr.Hash))
		u, h, known, rpcFail := s.extractTorrentTrackers(ctx, tr, needFullTrackers)
		trackerByHash[hLower] = trackerLookupResult{urls: u, hosts: h, known: known, rpcFailed: rpcFail}
	}

	var transferred []TransferRecord
	if pol.RequireTransferred {
		transferred = s.loadTransferredRecords(ctx)
		pol.VerifyDestExists = pol.DeleteFiles
		managedSet := buildManagedTagSet(pol.ManagedTags)
		excludeSet := buildTagSet(pol.ExcludeTags)
		for i := range torrents {
			tr := torrents[i]
			if tr.Progress < 0.999 || isUnsafeTorrentState(tr.State) || (pol.SkipPaused && isPausedOrStoppedState(tr.State)) {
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

	rep, watchlist, tagOps := evaluateButlerBatch(butlerEvalParams{
		torrents:       torrents,
		pol:            pol,
		hrCfg:          hrCfg,
		warnings:       warnings,
		transferred:    transferred,
		hrRecords:      hrRecords,
		siteIdx:        siteIdx,
		trackerByHash:  trackerByHash,
		now:            now,
		collectWatch:   true,
		enforceRatioFl: true,
	})

	// Site-side myhr.php / hnr.php double verification for locally-matured H&R candidates.
	if pol.HRSiteVerifyBeforeClean && len(rep.HRReleased) > 0 {
		rep, watchlist = s.verifyHRCandidatesWithSitePages(ctx, rep, watchlist, torrents, hrRecords, trackerByHash, now)
	}

	// Non-dry-run backfill of H&R tags and site tags (never for torrents queued for deletion).
	if !pol.DryRun {
		if len(tagOps.hrTagHashes) > 0 {
			if err := s.AddTorrentTags(ctx, tagOps.hrTagHashes, []string{hrCfg.PrimaryTag()}); err == nil {
				rep.HRTagsAdded = len(tagOps.hrTagHashes)
			}
		}
		if len(tagOps.siteTagByHash) > 0 {
			byTag := map[string][]string{}
			for h, tag := range tagOps.siteTagByHash {
				byTag[tag] = append(byTag[tag], h)
			}
			for tag, hashes := range byTag {
				if err := s.AddTorrentTags(ctx, hashes, []string{tag}); err == nil {
					rep.SiteTagsAdded += len(hashes)
				}
			}
		}
	}

	// Delete approved candidates when not in dry-run mode.
	if !pol.DryRun && len(rep.Candidates) > 0 {
		delFiles := "false"
		if pol.DeleteFiles {
			delFiles = "true"
		}
		if _, _, err := s.postForm(ctx, "/api/v2/torrents/delete", url.Values{
			"hashes":      {strings.Join(rep.Candidates, "|")},
			"deleteFiles": {delFiles},
		}); err != nil {
			return rep, err
		}
		rep.Deleted = len(rep.Candidates)
		nowText := now.Format("2006-01-02 15:04:05")
		hist := make([]ButlerCleanHistoryEntry, 0, len(rep.NormalCandidates)+len(rep.HRReleased))
		for _, item := range rep.NormalCandidates {
			hist = append(hist, ButlerCleanHistoryEntry{Time: nowText, Hash: item.Hash, Name: item.Name, Site: item.Site, IsHR: false, Reason: item.Reason})
		}
		for _, item := range rep.HRReleased {
			hist = append(hist, ButlerCleanHistoryEntry{Time: nowText, Hash: item.Hash, Name: item.Name, Site: item.Site, IsHR: true, Reason: item.Reason})
		}
		s.appendCleanHistory(ctx, hist)
	}

	// Orphan unused global tags cleanup.
	if pol.CleanUnusedTags {
		if unused, uerr := s.cleanupUnusedTags(ctx, pol.DryRun, pol, hrCfg, hrRecords); uerr == nil && len(unused) > 0 {
			rep.UnusedTagsRemoved = len(unused)
			rep.UnusedTags = unused
		}
	}

	rep.Summary = formatButlerRunSummary(rep)
	s.saveWatchlist(ctx, ButlerWatchlist{Total: len(watchlist), Items: watchlist})
	s.saveLastRun(ctx, ButlerLastRun{
		Time:              now.Format("2006-01-02 15:04:05"),
		DryRun:            pol.DryRun,
		Scanned:           rep.Scanned,
		Deleted:           rep.Deleted,
		HRProtected:       len(watchlist),
		HRReleased:        len(rep.HRReleased),
		SiteBlocked:       rep.SiteBlocked,
		SiteTagsAdded:     rep.SiteTagsAdded,
		HRTagsAdded:       rep.HRTagsAdded,
		UnusedTagsRemoved: rep.UnusedTagsRemoved,
		Summary:           rep.Summary,
	})
	log.Printf("qb butler dry_run=%v: %s", pol.DryRun, rep.Summary)
	return rep, nil
}

func (s *Service) verifyHRCandidatesWithSitePages(
	ctx context.Context,
	rep AutoCleanReport,
	watchlist []ButlerWatchItem,
	torrents []Torrent,
	hrRecords map[string]HRRecord,
	trackerByHash map[string]trackerLookupResult,
	now time.Time,
) (AutoCleanReport, []ButlerWatchItem) {
	torrentByHash := make(map[string]Torrent, len(torrents))
	for _, tr := range torrents {
		torrentByHash[strings.ToLower(strings.TrimSpace(tr.Hash))] = tr
	}
	watchIdx := make(map[string]int, len(watchlist))
	for i, w := range watchlist {
		watchIdx[strings.ToLower(w.Hash)] = i
	}

	verifier := s.siteVerifier()
	approvedHR := make([]CleanItemSummary, 0, len(rep.HRReleased))
	blockedHashes := map[string]bool{}

	for _, item := range rep.HRReleased {
		hLower := strings.ToLower(strings.TrimSpace(item.Hash))
		rec := hrRecords[hLower]
		tid := strings.TrimSpace(rec.TorrentID)
		if tid == "" {
			tid = ExtractTorrentIDFromURL(rec.PageURL)
		}
		siteDomain := strings.TrimSpace(rec.SiteDomain)
		if siteDomain == "" {
			if tl, ok := trackerByHash[hLower]; ok && len(tl.hosts) > 0 {
				siteDomain = tl.hosts[0]
			}
		}
		siteName := strings.TrimSpace(rec.SiteName)
		if siteName == "" {
			siteName = item.Site
		}
		check := verifier.VerifyBeforeClean(ctx, tid, siteDomain, siteName, rec.HRPageMode, now)
		if check.AllowDelete {
			item.Reason = item.Reason + " · " + check.Reason
			approvedHR = append(approvedHR, item)
			continue
		}

		blockedHashes[hLower] = true
		rep.SiteBlocked++
		rep.SkippedHR++
		if len(rep.HRProtected) < 20 {
			rep.HRProtected = append(rep.HRProtected, CleanItemSummary{
				Hash: item.Hash, Name: item.Name, Site: item.Site, IsHR: true, Reason: check.Reason,
			})
		}

		tr := torrentByHash[hLower]
		statusLabel, statusColor := "站方核验拦截", "warning"
		if check.Status == "inspecting" {
			statusLabel, statusColor = "站方考核中", "error"
		} else if check.Status == "error" {
			statusColor = "error"
		}
		var seedPtr *int64
		progText := "未知"
		if !tr.SeedingTimeMissing {
			v := tr.SeedingTime
			seedPtr = &v
			vf := float64(v)
			progText = FormatDuration(&vf)
		}
		ratioText := "-"
		if !tr.RatioMissing {
			ratioText = fmt.Sprintf("%.2f", tr.Ratio)
		}
		blockItem := ButlerWatchItem{
			Hash: hLower, Name: item.Name, Site: siteName,
			Source: "站方核验", Rule: statusLabel,
			ProgressText: progText, SeedingSeconds: seedPtr, ProgressPct: 100,
			RatioText: ratioText, StatusKey: "site_block",
			StatusLabel: statusLabel, StatusColor: statusColor,
			Reason: check.Reason, sortPriority: 0, sortRemaining: 0,
		}
		if idx, exists := watchIdx[hLower]; exists {
			watchlist[idx] = blockItem
		} else {
			watchlist = append(watchlist, blockItem)
		}
	}

	if len(blockedHashes) > 0 {
		rep.HRReleased = approvedHR
		kept := make([]string, 0, len(rep.Candidates))
		for _, h := range rep.Candidates {
			if !blockedHashes[strings.ToLower(strings.TrimSpace(h))] {
				kept = append(kept, h)
			}
		}
		rep.Candidates = kept
		sortWatchlistItems(watchlist)
	}
	return rep, watchlist
}

func formatButlerRunSummary(rep AutoCleanReport) string {
	mode := "实跑"
	if rep.DryRun {
		mode = "演练"
	}
	parts := []string{
		fmt.Sprintf("%s扫描 %d", mode, rep.Scanned),
		fmt.Sprintf("待清 %d(普通%d/H&R%d)", len(rep.Candidates), len(rep.NormalCandidates), len(rep.HRReleased)),
		fmt.Sprintf("H&R保护 %d", rep.SkippedHR),
	}
	if !rep.DryRun {
		parts = append(parts, fmt.Sprintf("已删 %d", rep.Deleted))
	}
	if rep.SiteBlocked > 0 {
		parts = append(parts, fmt.Sprintf("站方拦截 %d", rep.SiteBlocked))
	}
	if rep.UnusedTagsRemoved > 0 {
		parts = append(parts, fmt.Sprintf("孤儿标签 %d", rep.UnusedTagsRemoved))
	}
	return strings.Join(parts, " · ")
}

// RunScheduledAutoClean loads persisted ToolQBAutoClean policy and runs it only when Enabled=true.
func (s *Service) RunScheduledAutoClean(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	raw, ok, err := s.store.GetSetting(ctx, settingKeyAutoCleanPolicy)
	if err != nil {
		return err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var probe AutoCleanPolicy
	if err := json.Unmarshal([]byte(raw), &probe); err != nil {
		log.Printf("qb autoclean scheduled config invalid: %v", err)
		return fmt.Errorf("ToolQBAutoClean 配置解析失败: %w", err)
	}
	pol := s.LoadAutoCleanPolicy(ctx)
	if !pol.Enabled {
		return nil
	}
	pol.DryRun = false
	_, err = s.RunAutoClean(ctx, pol)
	return err
}
