package downloader

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

func buildWatchlistItem(tr Torrent, permanentlyExcluded bool, dec HRDecision) ButlerWatchItem {
	var progText string
	if dec.SeedingSeconds != nil && dec.RequiredSeedingSeconds != nil {
		sf := float64(*dec.SeedingSeconds)
		progText = fmt.Sprintf("%s / %s", FormatDuration(&sf), FormatDuration(dec.RequiredSeedingSeconds))
	} else if dec.SeedingSeconds != nil {
		sf := float64(*dec.SeedingSeconds)
		progText = FormatDuration(&sf)
	} else {
		progText = "做种时长未知"
	}

	ratioText := "-"
	if dec.Ratio != nil && dec.TargetRatio != nil {
		ratioText = fmt.Sprintf("%.2f / %g", *dec.Ratio, *dec.TargetRatio)
	} else if dec.Ratio != nil {
		ratioText = fmt.Sprintf("%.2f", *dec.Ratio)
	}

	var statusKey, statusLabel, statusColor string
	var priority int
	switch {
	case permanentlyExcluded:
		statusKey, statusLabel, statusColor, priority = "exempt", "永久豁免", "secondary", 5
	case dec.Status == "blocked_invalid_rule" || dec.Status == "blocked_no_seeding_time" ||
		dec.Status == "blocked_unknown_tracker" || dec.Status == "blocked_unknown_tags" ||
		dec.Status == "blocked_site_lookup_failed" || dec.Status == "blocked_detail_verifying":
		statusKey, statusLabel, statusColor, priority = "error", "保守保护(异常)", "error", 0
	case dec.Status == "blocked_hr_cleanup_disabled":
		statusKey, statusLabel, statusColor, priority = "disabled", "保护中(满期清理已关)", "info", 1
	case dec.Status == "blocked_unknown_site":
		statusKey, statusLabel, statusColor, priority = "seeding", "未配规则保护", "warning", 1
	case tr.Progress < 0.999:
		statusKey, statusLabel, statusColor, priority = "downloading", fmt.Sprintf("下载中 %.0f%%", tr.Progress*100), "info", 3
	case !dec.AllowDelete && isPausedOrStoppedState(tr.State):
		statusKey, statusLabel, statusColor, priority = "error", "已暂停(未计时)", "error", 0
	case !dec.AllowDelete:
		statusKey, statusLabel, statusColor, priority = "seeding", fmt.Sprintf("保护中(剩%s)", FormatDuration(dec.RemainingSeconds)), "warning", 2
	default:
		statusKey, statusLabel, statusColor, priority = "ready", "已达标(待清理)", "success", 4
	}

	pct := 0
	if dec.SeedingSeconds != nil && dec.RequiredSeedingSeconds != nil && *dec.RequiredSeedingSeconds > 0 {
		pct = int(math.Round(float64(*dec.SeedingSeconds) / *dec.RequiredSeedingSeconds * 100))
		if pct > 100 {
			pct = 100
		} else if pct < 0 {
			pct = 0
		}
	} else if statusKey == "ready" {
		pct = 100
	}

	sortRem := math.Inf(1)
	if dec.RemainingSeconds != nil {
		sortRem = *dec.RemainingSeconds
	}
	src := strings.Join(dec.Sources, "/")
	if src == "" {
		src = "H&R"
	}
	name := strings.TrimSpace(tr.Name)
	if name == "" {
		name = strings.ToLower(strings.TrimSpace(tr.Hash))
	}
	return ButlerWatchItem{
		Hash:             strings.ToLower(strings.TrimSpace(tr.Hash)),
		Name:             name,
		Site:             dec.SiteDisplay,
		Source:           src,
		Rule:             dec.RuleLabel,
		ProgressText:     progText,
		SeedingSeconds:   dec.SeedingSeconds,
		RequiredSeconds:  dec.RequiredSeedingSeconds,
		RemainingSeconds: dec.RemainingSeconds,
		ProgressPct:      pct,
		RatioText:        ratioText,
		StatusKey:        statusKey,
		StatusLabel:      statusLabel,
		StatusColor:      statusColor,
		Reason:           dec.Reason,
		sortPriority:     priority,
		sortRemaining:    sortRem,
	}
}

func sortWatchlistItems(items []ButlerWatchItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].sortPriority != items[j].sortPriority {
			return items[i].sortPriority < items[j].sortPriority
		}
		if items[i].sortRemaining != items[j].sortRemaining {
			return items[i].sortRemaining < items[j].sortRemaining
		}
		return items[i].Name < items[j].Name
	})
}

func computeButlerStats(pol AutoCleanPolicy, wl ButlerWatchlist, history []ButlerCleanHistoryEntry, lastRun ButlerLastRun, sites []SiteDirectoryEntry) ButlerStats {
	st := ButlerStats{
		ProtectedTotal:        len(wl.Items),
		RecentCleanedCount:    len(history),
		LastUnusedTagsRemoved: lastRun.UnusedTagsRemoved,
	}
	for _, it := range wl.Items {
		switch it.StatusKey {
		case "site_block":
			st.SiteBlockedCount++
		case "ready":
			st.ReadyCount++
		case "error":
			st.ErrorCount++
		case "seeding", "downloading", "disabled":
			st.SeedingCount++
		}
	}
	if pol.HRDetailVerifyEnabled {
		allSites := len(pol.HRDetailVerifyDomains) == 0
		for _, d := range pol.HRDetailVerifyDomains {
			if strings.TrimSpace(d) == "*" {
				allSites = true
				break
			}
		}
		if allSites {
			st.VerifySiteCount = len(sites)
		} else {
			st.VerifySiteCount = len(pol.HRDetailVerifyDomains)
		}
	}
	return st
}
