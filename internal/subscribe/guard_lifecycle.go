package subscribe

import (
	"context"
	"fmt"
	"time"

	"github.com/yyhoworks/YoMuse/internal/downloader"
)

func (s *Service) evalSubscriptionLifecycle(
	ctx context.Context,
	sub *Subscription,
	cfg *GuardConfig,
	state *GuardRuntimeState,
	torrents []downloader.Torrent,
	qbReachable bool,
	dryRun bool,
	now time.Time,
	summary *GuardRunSummary,
	reSearched map[string]bool,
) error {
	label := formatSubDisplayName(*sub)
	prevState := state.SubStates[sub.ID]

	// A. Wash deadline closure & full-season promotion.
	if sub.BestVersion == 1 && (sub.State == "R" || sub.State == "P") {
		washStart := prevState.WashStartedUnix
		if washStart <= 0 {
			if t, ok := parseSubTime(sub.UpdatedAt); ok {
				washStart = t.Unix()
			} else {
				washStart = now.Unix()
			}
		}
		kind := resolveWashKind(*sub)
		maxDays := washDeadlineDays(kind, cfg)
		elapsedDays := int(now.Sub(time.Unix(washStart, 0)).Hours() / 24)
		if maxDays > 0 && elapsedDays >= maxDays {
			summary.WashClosed++
			summary.Items = append(summary.Items, GuardActionItem{
				SubID: sub.ID, Label: label, Action: "wash_close", Status: "ok", Badge: "洗版到期收口",
				Detail: fmt.Sprintf("%s已持续 %d / %d 天，自动暂停收口", washKindLabel(kind), elapsedDays, maxDays), Planned: dryRun,
			})
			if !dryRun {
				_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'S', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sub.ID)
				sub.State = "S"
				delete(state.SubStates, sub.ID)
			}
			return nil
		}
		if !dryRun && prevState.Category != "pending_observe" && prevState.Category != "pending_download" {
			state.SubStates[sub.ID] = GuardSubState{
				Category: "wash_active", Reason: fmt.Sprintf("%s洗版中（第 %d / %d 天）", washKindLabel(kind), elapsedDays+1, maxDays),
				SinceUnix: washStart, WashStartedUnix: washStart, WashKind: kind,
			}
		}
		if cfg.PromoteFullSeason && sub.Type == "电视剧" && sub.TotalEpisode > 0 && sub.LackEpisode == 0 && !sub.Promoted && !hasActiveDownloadingTorrent(*sub, torrents) {
			summary.Promoted++
			summary.Items = append(summary.Items, GuardActionItem{
				SubID: sub.ID, Label: label, Action: "promote_full_season", Status: "ok", Badge: "升为全季洗版",
				Detail: "目标集数已齐且无在途下载，自动切换为全季洗版优先", Planned: dryRun,
			})
			if !dryRun {
				_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET promoted = 1, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sub.ID)
				sub.Promoted = true
				reSearched[sub.ID] = true
				if _, _, err := s.SearchOne(ctx, *sub); err != nil {
					return err
				}
			}
			return nil
		}
	}

	// B. TMDB schedule checks: pre-air pause/resume, air-gap pause/resume, and completion observation guard.
	if s.scheduleFn != nil && sub.TmdbID > 0 && (cfg.PauseBeforeAir || cfg.PauseAirGap || cfg.CompletionGuard) {
		sched, err := s.scheduleFn(ctx, sub.Type, sub.TmdbID, sub.Season)
		if err == nil {
			if handled := s.applySchedulePauseResume(ctx, sub, sched, cfg, state, prevState, dryRun, now, summary); handled {
				return nil
			}
			if cfg.CompletionGuard && sub.Type == "电视剧" && sub.BestVersion == 0 && sub.TotalEpisode > 0 && sub.LackEpisode == 0 && (sub.State == "R" || prevState.Category == "pending_observe") {
				s.applyCompletionGuard(ctx, sub, sched, cfg, state, prevState, dryRun, now, summary)
				return nil
			}
		}
	}

	// C. Download-pending (P) state for actively downloading torrents.
	if cfg.DownloadPending && qbReachable && (sub.State == "R" || prevState.Category == "pending_download") {
		downloading := hasActiveDownloadingTorrent(*sub, torrents)
		if downloading && sub.State == "R" {
			summary.Pending++
			summary.Items = append(summary.Items, GuardActionItem{
				SubID: sub.ID, Label: label, Action: "pending_download", Status: "ok", Badge: "下载待定 · P",
				Detail: "检测到 qB 正在下载匹配任务，挂起待定防止重复推种", Planned: dryRun,
			})
			if !dryRun {
				_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'P', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sub.ID)
				sub.State = "P"
				state.SubStates[sub.ID] = GuardSubState{
					Category: "pending_download", Reason: "已有在途下载任务，整理入库或完成后自动释放", SinceUnix: now.Unix(),
				}
			}
			return nil
		}
		if !downloading && sub.State == "P" && prevState.Category == "pending_download" {
			summary.Resumed++
			summary.Items = append(summary.Items, GuardActionItem{
				SubID: sub.ID, Label: label, Action: "resume_download", Status: "ok", Badge: "释放下载待定",
				Detail: "在途下载任务已结束或完成，自动恢复订阅监控", Planned: dryRun,
			})
			if !dryRun {
				_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'R', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sub.ID)
				sub.State = "R"
				delete(state.SubStates, sub.ID)
			}
		}
	}

	// D. Long-idle sleep for active subscriptions.
	if sub.State == "R" {
		if t, ok := parseSubTime(sub.UpdatedAt); ok && now.Sub(t) > time.Duration(cfg.IdleDays)*24*time.Hour {
			summary.Paused++
			reason := fmt.Sprintf("超过 %d 天无更新自动休眠", cfg.IdleDays)
			summary.Items = append(summary.Items, GuardActionItem{
				SubID: sub.ID, Label: label, Action: "sleep", Status: "ok", Badge: "长期停更休眠",
				Detail: reason, Planned: dryRun,
			})
			if !dryRun {
				_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'S', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sub.ID)
				sub.State = "S"
				state.SubStates[sub.ID] = GuardSubState{
					Category: "paused_idle", Reason: reason, SinceUnix: now.Unix(),
				}
			}
		}
	}
	return nil
}

func (s *Service) applySchedulePauseResume(
	ctx context.Context,
	sub *Subscription,
	sched MediaSchedule,
	cfg *GuardConfig,
	state *GuardRuntimeState,
	prevState GuardSubState,
	dryRun bool,
	now time.Time,
	summary *GuardRunSummary,
) bool {
	label := formatSubDisplayName(*sub)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	if cfg.PauseBeforeAir && sched.ReleaseDate != "" {
		if rel, ok := parseDateOnly(sched.ReleaseDate, now.Location()); ok {
			daysUntil := int(rel.Sub(today).Hours() / 24)
			if daysUntil > cfg.ResumeBeforeAirDays {
				if sub.State == "R" || (sub.State == "P" && prevState.Category != "pending_download") {
					reason := fmt.Sprintf("距上映/开播还有 %d 天（%s），开播前 %d 天自动恢复", daysUntil, sched.ReleaseDate, cfg.ResumeBeforeAirDays)
					summary.Paused++
					summary.Items = append(summary.Items, GuardActionItem{
						SubID: sub.ID, Label: label, Action: "pause_pre_air", Status: "ok", Badge: "上映前暂停 · S",
						Detail: reason, Planned: dryRun,
					})
					if !dryRun {
						_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'S', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sub.ID)
						sub.State = "S"
						state.SubStates[sub.ID] = GuardSubState{
							Category: "paused_pre_air", Reason: reason, SinceUnix: now.Unix(), TargetDate: sched.ReleaseDate,
						}
					}
					return true
				}
				return false
			}
			if sub.State == "S" && prevState.Category == "paused_pre_air" {
				summary.Resumed++
				summary.Items = append(summary.Items, GuardActionItem{
					SubID: sub.ID, Label: label, Action: "resume_pre_air", Status: "ok", Badge: "开播窗口唤醒",
					Detail: fmt.Sprintf("已进入开播窗口（%s），自动恢复订阅", sched.ReleaseDate), Planned: dryRun,
				})
				if !dryRun {
					_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'R', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sub.ID)
					sub.State = "R"
					delete(state.SubStates, sub.ID)
				}
				return true
			}
		}
	}

	if cfg.PauseAirGap && sub.Type == "电视剧" && !(sub.BestVersion == 1 && sub.Promoted) {
		nextAir := findNextEpisodeDate(sched, today)
		if nextAir != "" {
			if nextDT, ok := parseDateOnly(nextAir, now.Location()); ok {
				daysUntilNext := int(nextDT.Sub(today).Hours() / 24)
				if daysUntilNext > cfg.AirGapDays && sub.State == "R" && sub.LackEpisode == 0 {
					reason := fmt.Sprintf("距下集播出还有 %d 天（%s），停播间隔期自动暂停", daysUntilNext, nextAir)
					summary.Paused++
					summary.Items = append(summary.Items, GuardActionItem{
						SubID: sub.ID, Label: label, Action: "pause_air_gap", Status: "ok", Badge: "播出间隔暂停 · S",
						Detail: reason, Planned: dryRun,
					})
					if !dryRun {
						_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'S', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sub.ID)
						sub.State = "S"
						state.SubStates[sub.ID] = GuardSubState{
							Category: "paused_air_gap", Reason: reason, SinceUnix: now.Unix(), TargetDate: nextAir,
						}
					}
					return true
				}
				if sub.State == "S" && prevState.Category == "paused_air_gap" && daysUntilNext <= cfg.ResumeBeforeAirDays {
					summary.Resumed++
					summary.Items = append(summary.Items, GuardActionItem{
						SubID: sub.ID, Label: label, Action: "resume_air_gap", Status: "ok", Badge: "下集临近唤醒",
						Detail: fmt.Sprintf("下集即将播出（%s），自动恢复追更", nextAir), Planned: dryRun,
					})
					if !dryRun {
						_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'R', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sub.ID)
						sub.State = "R"
						delete(state.SubStates, sub.ID)
					}
					return true
				}
			}
		}
	}
	return false
}

func (s *Service) applyCompletionGuard(
	ctx context.Context,
	sub *Subscription,
	sched MediaSchedule,
	cfg *GuardConfig,
	state *GuardRuntimeState,
	prevState GuardSubState,
	dryRun bool,
	now time.Time,
	summary *GuardRunSummary,
) {
	label := formatSubDisplayName(*sub)
	if sched.TotalEpisodes <= 0 {
		return
	}
	if sched.TotalEpisodes > sub.TotalEpisode {
		diff := sched.TotalEpisodes - sub.TotalEpisode
		summary.Resumed++
		summary.Items = append(summary.Items, GuardActionItem{
			SubID: sub.ID, Label: label, Action: "observe_reset", Status: "ok", Badge: "发现加更集",
			Detail: fmt.Sprintf("观察期检测到 TMDB 新增 %d 集（总集数 %d → %d），恢复追更", diff, sub.TotalEpisode, sched.TotalEpisodes), Planned: dryRun,
		})
		if !dryRun {
			_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET total_episode = ?, lack_episode = lack_episode + ?, state = 'R', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sched.TotalEpisodes, diff, sub.ID)
			sub.TotalEpisode = sched.TotalEpisodes
			sub.LackEpisode += diff
			sub.State = "R"
			delete(state.SubStates, sub.ID)
		}
		return
	}

	if prevState.Category != "pending_observe" {
		until := now.Add(time.Duration(cfg.ObserveDays) * 24 * time.Hour).Unix()
		reason := fmt.Sprintf("全季已齐，进入完结前观察（共 %d 天，防 TMDB 漏填加更集）", cfg.ObserveDays)
		summary.Pending++
		summary.Items = append(summary.Items, GuardActionItem{
			SubID: sub.ID, Label: label, Action: "pending_observe", Status: "ok", Badge: "完结前观察 · P",
			Detail: reason, Planned: dryRun,
		})
		if !dryRun {
			_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'P', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sub.ID)
			sub.State = "P"
			state.SubStates[sub.ID] = GuardSubState{
				Category: "pending_observe", Reason: reason, SinceUnix: now.Unix(),
				ObserveUntilUnix: until, ObserveEpisodeCount: sub.TotalEpisode,
			}
		}
		return
	}

	if prevState.ObserveUntilUnix > 0 && now.Unix() >= prevState.ObserveUntilUnix {
		summary.Items = append(summary.Items, GuardActionItem{
			SubID: sub.ID, Label: label, Action: "complete_confirmed", Status: "ok", Badge: "完结观察通过",
			Detail: "观察期无新增集数，确认完结并保存自动纠错快照", Planned: dryRun,
		})
		if !dryRun {
			s.completeSubscriptionByGuard(ctx, *sub, cfg, state, now, summary)
		}
	}
}

func (s *Service) completeSubscriptionByGuard(ctx context.Context, sub Subscription, cfg *GuardConfig, state *GuardRuntimeState, now time.Time, summary *GuardRunSummary) {
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'S', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sub.ID)
	delete(state.SubStates, sub.ID)
	if sub.Type == "电视剧" && sub.TmdbID > 0 {
		state.CompletedSnapshots = upsertCompletedSnapshot(state.CompletedSnapshots, CompletedSnapshot{
			SubID: sub.ID, TmdbID: sub.TmdbID, MediaType: sub.Type, Name: sub.Name, Year: sub.Year,
			Season: sub.Season, TotalEpisode: sub.TotalEpisode, CompletedAt: now.Unix(), LastCheckedAt: now.Unix(),
			Filter: sub.Filter, SavePath: sub.SavePath, Poster: sub.Poster, Backdrop: sub.Backdrop, Username: sub.Username,
		})
	}
	s.emitGuardEvent(ctx, "subscribe.completed", map[string]any{
		"sub_id": sub.ID, "name": sub.Name, "type": sub.Type, "tmdb_id": sub.TmdbID, "season": sub.Season, "total_episode": sub.TotalEpisode,
	})
	if cfg.AutoCreateWash && shouldAutoWash(sub, cfg.AutoWashScope) {
		washSub := sub
		washSub.ID = ""
		washSub.BestVersion = 1
		washSub.Promoted = sub.Type == "电视剧"
		washSub.State = "R"
		if created, err := s.Save(ctx, washSub); err == nil {
			summary.WashCreated++
			state.SubStates[created.ID] = GuardSubState{
				Category: "wash_active", Reason: "由普通订阅完结自动创建洗版订阅",
				SinceUnix: now.Unix(), WashStartedUnix: now.Unix(), WashKind: resolveWashKind(created),
			}
		}
	}
}

func (s *Service) evalCompletedSnapshots(ctx context.Context, cfg *GuardConfig, state *GuardRuntimeState, liveSubIDs map[string]bool, dryRun bool, now time.Time, summary *GuardRunSummary) {
	recheckWindow := time.Duration(cfg.RecheckHours) * time.Hour
	kept := make([]CompletedSnapshot, 0, len(state.CompletedSnapshots))
	for _, snap := range state.CompletedSnapshots {
		if now.Sub(time.Unix(snap.CompletedAt, 0)) > 180*24*time.Hour {
			continue
		}
		if snap.LastCheckedAt > 0 && now.Sub(time.Unix(snap.LastCheckedAt, 0)) < recheckWindow {
			kept = append(kept, snap)
			continue
		}
		sched, err := s.scheduleFn(ctx, snap.MediaType, snap.TmdbID, snap.Season)
		if err != nil {
			kept = append(kept, snap)
			continue
		}
		snap.LastCheckedAt = now.Unix()
		if sched.TotalEpisodes > snap.TotalEpisode {
			diff := sched.TotalEpisodes - snap.TotalEpisode
			summary.Resurrected++
			summary.Items = append(summary.Items, GuardActionItem{
				SubID: snap.SubID, Label: fmt.Sprintf("%s S%02d", snap.Name, snap.Season), Action: "resurrect", Status: "ok", Badge: "加更自动复活",
				Detail: fmt.Sprintf("TMDB 总集数 %d → %d（+%d 集），自动重建追更订阅", snap.TotalEpisode, sched.TotalEpisodes, diff), Planned: dryRun,
			})
			if !dryRun {
				if liveSubIDs[snap.SubID] {
					_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET total_episode = ?, lack_episode = ?, state = 'R', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, sched.TotalEpisodes, diff, snap.SubID)
				} else {
					_, _ = s.Save(ctx, Subscription{
						Type: snap.MediaType, TmdbID: snap.TmdbID, Name: snap.Name, Year: snap.Year, Season: snap.Season,
						TotalEpisode: sched.TotalEpisodes, LackEpisode: diff, Filter: snap.Filter, SavePath: snap.SavePath,
						State: "R", Poster: snap.Poster, Backdrop: snap.Backdrop, Username: snap.Username,
					})
				}
				if s.notifyFn != nil {
					s.notifyFn(ctx, "追剧保护：检测到加更集自动复活", fmt.Sprintf("%s S%02d 新增 %d 集，已自动恢复追更", snap.Name, snap.Season, diff))
				}
				continue
			}
		}
		kept = append(kept, snap)
	}
	if !dryRun {
		state.CompletedSnapshots = kept
	}
}

func findNextEpisodeDate(sched MediaSchedule, today time.Time) string {
	if sched.NextAirDate != "" {
		return sched.NextAirDate
	}
	todayStr := today.Format("2006-01-02")
	for _, d := range sched.EpisodeAirDates {
		if d > todayStr {
			return d
		}
	}
	return ""
}

func resolveWashKind(sub Subscription) string {
	if sub.Type == "电影" {
		return "movie"
	}
	if sub.Promoted {
		return "season"
	}
	return "episode"
}

func washKindLabel(kind string) string {
	switch kind {
	case "movie":
		return "电影"
	case "season":
		return "全季"
	default:
		return "分集"
	}
}

func washDeadlineDays(kind string, cfg *GuardConfig) int {
	switch kind {
	case "movie":
		return cfg.MovieWashMaxDays
	case "season":
		return cfg.SeasonWashMaxDays
	default:
		return cfg.EpisodeWashMaxDays
	}
}

func shouldAutoWash(sub Subscription, scope string) bool {
	if sub.BestVersion == 1 {
		return false
	}
	switch scope {
	case "tv":
		return sub.Type == "电视剧"
	case "movie":
		return sub.Type == "电影"
	default:
		return true
	}
}

func upsertCompletedSnapshot(list []CompletedSnapshot, snap CompletedSnapshot) []CompletedSnapshot {
	for i := range list {
		if list[i].SubID == snap.SubID || (list[i].TmdbID == snap.TmdbID && list[i].Season == snap.Season && list[i].MediaType == snap.MediaType) {
			list[i] = snap
			return list
		}
	}
	list = append(list, snap)
	if len(list) > 200 {
		list = list[len(list)-200:]
	}
	return list
}
