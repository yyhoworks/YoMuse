package downloader

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

// SiteHRRule captures per-site HR protection requirements.
type SiteHRRule struct {
	HRHours  int
	MinRatio float64
}

// AutoCleanPolicy configures built-in QBAutoClean safety guards.
type AutoCleanPolicy struct {
	MPOnly          bool     `json:"mponly"`
	SkipPaused      bool     `json:"skip_paused"`
	ExcludeTags     []string `json:"exclude_tags"`
	MaxDeletePerRun int      `json:"max_delete_per_run"`
	MinSeedingHours int      `json:"min_seeding_hours"`
	MinRatio        float64  `json:"min_ratio"`
	DeleteFiles     bool     `json:"delete_files"`
	DryRun          bool     `json:"dry_run"`
}

// AutoCleanReport summarizes one QBAutoClean pass.
type AutoCleanReport struct {
	Scanned    int      `json:"scanned"`
	SkippedHR  int      `json:"skipped_hr"`
	Candidates []string `json:"candidates"`
	Deleted    int      `json:"deleted"`
	DryRun     bool     `json:"dry_run"`
}

func isPausedOrStoppedState(state string) bool {
	st := strings.ToLower(state)
	return strings.Contains(st, "paused") || strings.Contains(st, "stopped")
}

// EvaluateAutoClean evaluates torrents against QBAutoClean safety guards (mponly, skip_paused/stopped, exclude_tags, HR hours + min_ratio lock, max_delete_per_run).
func EvaluateAutoClean(torrents []Torrent, siteRules map[string]SiteHRRule, pol AutoCleanPolicy) AutoCleanReport {
	rep := AutoCleanReport{DryRun: pol.DryRun}
	exclude := map[string]bool{}
	for _, t := range pol.ExcludeTags {
		if v := strings.ToLower(strings.TrimSpace(t)); v != "" {
			exclude[v] = true
		}
	}
	maxDel := pol.MaxDeletePerRun
	if maxDel <= 0 {
		maxDel = 10
	}
	for _, tr := range torrents {
		rep.Scanned++
		if tr.Progress < 0.999 {
			continue
		}
		if pol.SkipPaused && isPausedOrStoppedState(tr.State) {
			continue
		}
		tagSet := map[string]bool{}
		for _, raw := range strings.Split(tr.Tags, ",") {
			if t := strings.ToLower(strings.TrimSpace(raw)); t != "" {
				tagSet[t] = true
			}
		}
		// Retain legacy "yomovie"/"moviepilot" tags so existing qB seeding torrents from prior versions remain managed; safe to retire once legacy torrents clear.
		if pol.MPOnly && !tagSet["yomuse"] && !tagSet["yomovie"] && !tagSet["moviepilot"] {
			continue
		}
		excluded := false
		for t := range tagSet {
			if exclude[t] {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}
		// HR + site min_ratio safety lock.
		hrBlocked := false
		for siteName, rule := range siteRules {
			if rule.HRHours <= 0 && rule.MinRatio <= 0 {
				continue
			}
			sn := strings.ToLower(siteName)
			if tagSet[sn] || strings.Contains(strings.ToLower(tr.Tracker), sn) {
				if rule.HRHours > 0 && tr.SeedingTime < int64(rule.HRHours*3600) {
					hrBlocked = true
					break
				}
				if rule.MinRatio > 0 && tr.Ratio < rule.MinRatio {
					hrBlocked = true
					break
				}
			}
		}
		if hrBlocked {
			rep.SkippedHR++
			continue
		}
		if pol.MinSeedingHours > 0 && tr.SeedingTime < int64(pol.MinSeedingHours*3600) {
			continue
		}
		if pol.MinRatio > 0 && tr.Ratio < pol.MinRatio {
			continue
		}
		rep.Candidates = append(rep.Candidates, tr.Hash)
		if len(rep.Candidates) >= maxDel {
			break
		}
	}
	return rep
}

// RunAutoClean runs QBAutoClean against live qBittorrent honoring all safety guards.
func (s *Service) RunAutoClean(ctx context.Context, pol AutoCleanPolicy) (AutoCleanReport, error) {
	if !pol.DryRun && !pol.MPOnly && pol.MinSeedingHours <= 0 && pol.MinRatio <= 0 {
		return AutoCleanReport{}, errors.New("安全熔断：非试运行模式必须至少启用 mponly、min_seeding_hours 或 min_ratio 之一")
	}
	torrents, err := s.ListTorrents(ctx)
	if err != nil {
		return AutoCleanReport{}, err
	}
	siteRules := map[string]SiteHRRule{}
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
	rep := EvaluateAutoClean(torrents, siteRules, pol)
	if pol.DryRun || len(rep.Candidates) == 0 {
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
	return rep, nil
}
