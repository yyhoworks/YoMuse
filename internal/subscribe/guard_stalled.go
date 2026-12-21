package subscribe

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/downloader"
)

func (s *Service) evalTorrentsAndMissing(
	ctx context.Context,
	subs []Subscription,
	tracked []TrackedTorrent,
	torrents []downloader.Torrent,
	transferred []string,
	protectedTags []string,
	cfg *GuardConfig,
	state *GuardRuntimeState,
	dryRun bool,
	now time.Time,
	summary *GuardRunSummary,
	reSearched map[string]bool,
) error {
	var firstErr error
	for _, sub := range subs {
		if sub.State != "R" && sub.State != "P" {
			continue
		}
		subLower := strings.ToLower(strings.TrimSpace(sub.Name))
		if subLower == "" {
			continue
		}
		for _, tr := range torrents {
			if tr.Progress >= 0.99 || !strings.Contains(strings.ToLower(tr.Name), subLower) {
				continue
			}
			sampleKey := strings.ToLower(strings.TrimSpace(tr.Hash))
			if sampleKey == "" {
				sampleKey = normalizeMatchKey(tr.Name)
			}
			prev, hasPrev := state.TorrentProgress[sampleKey]
			if !hasPrev {
				state.TorrentProgress[sampleKey] = TorrentProgressSample{Progress: tr.Progress, ObservedAt: now.Unix()}
			}
			stalledReason := ""
			if tr.DlSpeed == 0 && tr.AddedOn > 0 && now.Sub(time.Unix(tr.AddedOn, 0)) > time.Duration(cfg.StallHours)*time.Hour {
				stalledReason = fmt.Sprintf("下载超 %d 小时无速度", cfg.StallHours)
			} else if hasPrev && cfg.MinProgressDelta > 0 && now.Sub(time.Unix(prev.ObservedAt, 0)) > time.Duration(cfg.StallHours)*time.Hour {
				deltaPct := (tr.Progress - prev.Progress) * 100
				if deltaPct < cfg.MinProgressDelta {
					stalledReason = fmt.Sprintf("%d 小时内进度增量仅 %.1f%%（低于 %.1f%%）", cfg.StallHours, deltaPct, cfg.MinProgressDelta)
				} else {
					state.TorrentProgress[sampleKey] = TorrentProgressSample{Progress: tr.Progress, ObservedAt: now.Unix()}
				}
			}
			if stalledReason == "" && len(cfg.TrackerErrorKeywords) > 0 && tr.Hash != "" {
				if kw := s.matchDeadTrackerKeyword(ctx, tr.Hash, cfg.TrackerErrorKeywords); kw != "" {
					stalledReason = fmt.Sprintf("Tracker 返回异常关键字 %q", kw)
				}
			}
			if stalledReason == "" {
				continue
			}

			badge := "卡死换源重搜"
			if cfg.AutoDeleteStalled && tr.Hash != "" {
				protectedReason := ""
				if ptag, protected := isTorrentProtectedByTags(tr.Tags, protectedTags); protected {
					protectedReason = "保护标签 " + ptag
				} else if s.dl != nil {
					if hrReason, hrProt := s.dl.IsTorrentHRProtected(ctx, tr); hrProt {
						protectedReason = hrReason
					}
				}
				if protectedReason != "" {
					badge = "受 H&R/标签保护·仅换源"
					stalledReason += fmt.Sprintf("（命中%s，跳过删种）", protectedReason)
				} else {
					badge = "自动删种换源"
					summary.Deleted++
					if !dryRun {
						if err := s.dl.DeleteTorrents(ctx, []string{tr.Hash}, cfg.DeleteStalledFiles); err != nil && firstErr == nil {
							firstErr = err
						}
					}
				}
			}
			var addedBL bool
			if !dryRun {
				state.Blacklist, addedBL = addToBlacklist(state.Blacklist, tr.Hash, tr.Name, sub.ID, "", stalledReason, now, cfg.BlacklistDays)
				s.markStalledTrackedTorrents(ctx, sub.ID, tr.Name)
			} else {
				addedBL = true
			}
			if addedBL {
				summary.Blacklisted++
			}
			summary.ReSearched++
			summary.Items = append(summary.Items, GuardActionItem{
				SubID: sub.ID, Label: formatSubDisplayName(sub), Action: "stalled_replace", Status: "ok", Badge: badge,
				Detail: fmt.Sprintf("%s：%s（已拉黑 %d 天防重下）", stalledReason, tr.Name, cfg.BlacklistDays), Planned: dryRun,
			})
			if !dryRun && !reSearched[sub.ID] {
				reSearched[sub.ID] = true
				if _, _, err := s.SearchOne(ctx, sub); err != nil && firstErr == nil {
					firstErr = err
				}
			}
			break
		}
	}

	activeSet := make(map[string]bool, len(torrents))
	for _, tr := range torrents {
		if norm := normalizeMatchKey(tr.Name); norm != "" {
			activeSet[norm] = true
		}
	}
	subMap := make(map[string]Subscription, len(subs))
	for _, sub := range subs {
		subMap[sub.ID] = sub
	}
	for _, tt := range tracked {
		if tt.State != "active" {
			continue
		}
		sub, ok := subMap[tt.SubID]
		if !ok || (sub.State != "R" && sub.State != "P") {
			continue
		}
		normTitle := normalizeMatchKey(tt.Title)
		missKey := fmt.Sprintf("tracked:%d", tt.ID)
		if activeSet[normTitle] || isTorrentTransferred(normTitle, transferred) {
			delete(state.TorrentProgress, missKey)
			continue
		}
		sample := state.TorrentProgress[missKey]
		sample.MissingCycles++
		sample.ObservedAt = now.Unix()
		state.TorrentProgress[missKey] = sample
		if sample.MissingCycles < cfg.DebounceMissingCycles {
			summary.Items = append(summary.Items, GuardActionItem{
				SubID: sub.ID, Label: formatSubDisplayName(sub), Action: "missing_debounce", Status: "skip", Badge: "删种去抖观察",
				Detail: fmt.Sprintf("任务疑似缺失（第 %d / %d 轮确认）：%s", sample.MissingCycles, cfg.DebounceMissingCycles, tt.Title), Planned: dryRun,
			})
			continue
		}
		delete(state.TorrentProgress, missKey)
		if !dryRun {
			_, _ = s.store.DB().ExecContext(ctx, `UPDATE sub_torrents SET state = 'deleted' WHERE id = ?`, tt.ID)
			var addedBL bool
			state.Blacklist, addedBL = addToBlacklist(state.Blacklist, "", tt.Title, sub.ID, "", "种子从下载队列消失，防补搜重复拉回", now, cfg.BlacklistDays)
			if addedBL {
				summary.Blacklisted++
			}
		}
		if !reSearched[sub.ID] && (sub.LackEpisode > 0 || sub.TotalEpisode == 0 || sub.Type == "电影") {
			reSearched[sub.ID] = true
			summary.ReSearched++
			summary.Items = append(summary.Items, GuardActionItem{
				SubID: sub.ID, Label: formatSubDisplayName(sub), Action: "deleted_research", Status: "ok", Badge: "删种自动补搜",
				Detail: fmt.Sprintf("队列种子消失（%s），已拉黑原种并触发补搜", tt.Title), Planned: dryRun,
			})
			if !dryRun {
				if sub.State == "P" {
					_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'R', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sub.ID)
					sub.State = "R"
					delete(state.SubStates, sub.ID)
				}
				if _, _, err := s.SearchOne(ctx, sub); err != nil && firstErr == nil {
					firstErr = err
				}
			}
		}
	}
	return firstErr
}

func (s *Service) mergedProtectedTags(ctx context.Context, cfg GuardConfig) []string {
	tags := append([]string(nil), cfg.ExcludeTags...)
	if s.dl != nil {
		pol := s.dl.LoadAutoCleanPolicy(ctx)
		tags = append(tags, pol.HRTags...)
		tags = append(tags, pol.ExcludeTags...)
	}
	return cleanStringList(tags)
}

func (s *Service) matchDeadTrackerKeyword(ctx context.Context, hash string, keywords []string) string {
	if s.dl == nil || len(keywords) == 0 {
		return ""
	}
	details, err := s.dl.ListTorrentTrackerDetails(ctx, hash)
	if err != nil {
		return ""
	}
	for _, tr := range details {
		msgLower := strings.ToLower(tr.Msg)
		if msgLower == "" {
			continue
		}
		for _, kw := range keywords {
			k := strings.ToLower(strings.TrimSpace(kw))
			if k != "" && strings.Contains(msgLower, k) {
				return kw
			}
		}
	}
	return ""
}

func (s *Service) markStalledTrackedTorrents(ctx context.Context, subID, torrentName string) {
	wantNorm := normalizeMatchKey(torrentName)
	if wantNorm == "" {
		return
	}
	for _, tt := range s.loadActiveTrackedTorrents(ctx) {
		if tt.SubID != subID {
			continue
		}
		tn := normalizeMatchKey(tt.Title)
		if tn == wantNorm || strings.Contains(tn, wantNorm) || strings.Contains(wantNorm, tn) {
			_, _ = s.store.DB().ExecContext(ctx, `UPDATE sub_torrents SET state = 'stalled' WHERE id = ?`, tt.ID)
		}
	}
}

func (s *Service) loadActiveTrackedTorrents(ctx context.Context) []TrackedTorrent {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, sub_id, title, state FROM sub_torrents WHERE state = 'active' ORDER BY id ASC`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []TrackedTorrent
	for rows.Next() {
		var tt TrackedTorrent
		if rows.Scan(&tt.ID, &tt.SubID, &tt.Title, &tt.State) == nil {
			out = append(out, tt)
		}
	}
	return out
}

func (s *Service) loadTransferredTitles(ctx context.Context) []string {
	var out []string
	rows, err := s.store.DB().QueryContext(ctx, `SELECT src_path, title FROM transfer_history WHERE status = 1`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var src, title string
		if rows.Scan(&src, &title) == nil {
			if k := normalizeMatchKey(src); k != "" {
				out = append(out, k)
			}
			if k := normalizeMatchKey(title); k != "" {
				out = append(out, k)
			}
		}
	}
	return out
}

func hasActiveDownloadingTorrent(sub Subscription, torrents []downloader.Torrent) bool {
	subLower := strings.ToLower(strings.TrimSpace(sub.Name))
	if subLower == "" {
		return false
	}
	for _, tr := range torrents {
		if tr.Progress < 0.99 && strings.Contains(strings.ToLower(tr.Name), subLower) {
			return true
		}
	}
	return false
}

func isTorrentTransferred(normTitle string, transferred []string) bool {
	if normTitle == "" {
		return false
	}
	for _, tp := range transferred {
		if tp == normTitle || strings.Contains(tp, normTitle) {
			return true
		}
	}
	return false
}
