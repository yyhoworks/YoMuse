package subscribe

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/downloader"
)

// GuardDecision represents one action recommended by built-in Subscribe Guard evaluation.
type GuardDecision struct {
	SubID       string `json:"sub_id"`
	Action      string `json:"action"` // "sleep" | "promote_full_season" | "re_search"
	Reason      string `json:"reason"`
	TorrentName string `json:"torrent_name,omitempty"`
}

// TrackedTorrent records a torrent previously submitted on behalf of a subscription.
type TrackedTorrent struct {
	ID    int64
	SubID string
	Title string
	State string
}

// ScheduleEpisode describes one TMDB season episode air date & title.
type ScheduleEpisode struct {
	EpisodeNumber int
	Name          string
	AirDate       string
	Runtime       int
}

// MediaSchedule captures release/air dates & episode count from TMDB (decoupled from internal/discover).
type MediaSchedule struct {
	MediaType       string
	TmdbID          int
	Season          int
	ReleaseDate     string
	NextAirDate     string
	LastAirDate     string
	TotalEpisodes   int
	Status          string
	EpisodeAirDates []string
	Episodes        []ScheduleEpisode
}

// EvaluateAssistantGuards preserves the pure helper for idle sleep, wash full-season promotion, and stalled check.
func EvaluateAssistantGuards(subs []Subscription, activeTorrents []downloader.Torrent, now time.Time, idleDays int, stallHours int) []GuardDecision {
	if idleDays <= 0 {
		idleDays = 45
	}
	if stallHours <= 0 {
		stallHours = 12
	}
	decisions := []GuardDecision{}
	for _, sub := range subs {
		if sub.State != "R" {
			continue
		}
		if t, ok := parseSubTime(sub.UpdatedAt); ok {
			if now.Sub(t) > time.Duration(idleDays)*24*time.Hour {
				decisions = append(decisions, GuardDecision{
					SubID:  sub.ID,
					Action: "sleep",
					Reason: fmt.Sprintf("超过 %d 天无更新自动休眠", idleDays),
				})
				continue
			}
		}
		if sub.Type == "电视剧" && sub.BestVersion == 1 && sub.TotalEpisode > 0 && sub.LackEpisode == 0 && !sub.Promoted {
			decisions = append(decisions, GuardDecision{
				SubID:  sub.ID,
				Action: "promote_full_season",
				Reason: "全季集数已齐，进入全季洗版优先",
			})
		}
		subLower := strings.ToLower(sub.Name)
		for _, tr := range activeTorrents {
			if tr.Progress < 0.99 && tr.DlSpeed == 0 && strings.Contains(strings.ToLower(tr.Name), subLower) {
				if tr.AddedOn > 0 && now.Sub(time.Unix(tr.AddedOn, 0)) > time.Duration(stallHours)*time.Hour {
					decisions = append(decisions, GuardDecision{
						SubID:       sub.ID,
						Action:      "re_search",
						Reason:      fmt.Sprintf("下载超 %d 小时无速度，触发换源重搜", stallHours),
						TorrentName: tr.Name,
					})
					break
				}
			}
		}
	}
	return decisions
}

// EvaluateDeletedTorrentSubs detects active subscriptions whose submitted torrent disappeared from qBittorrent.
func EvaluateDeletedTorrentSubs(subs []Subscription, tracked []TrackedTorrent, activeTorrents []downloader.Torrent, transferredPaths []string) ([]GuardDecision, []int64) {
	activeSet := make(map[string]bool, len(activeTorrents))
	for _, tr := range activeTorrents {
		if norm := normalizeMatchKey(tr.Name); norm != "" {
			activeSet[norm] = true
		}
	}
	subMap := make(map[string]Subscription, len(subs))
	for _, s := range subs {
		subMap[s.ID] = s
	}

	var decisions []GuardDecision
	var missingIDs []int64
	seenSub := map[string]bool{}
	for _, tt := range tracked {
		if tt.State != "active" {
			continue
		}
		sub, ok := subMap[tt.SubID]
		if !ok || (sub.State != "R" && sub.State != "P") {
			continue
		}
		normTitle := normalizeMatchKey(tt.Title)
		if activeSet[normTitle] || isTorrentTransferred(normTitle, transferredPaths) {
			continue
		}
		missingIDs = append(missingIDs, tt.ID)
		if !seenSub[sub.ID] && (sub.LackEpisode > 0 || sub.TotalEpisode == 0 || sub.Type == "电影") {
			seenSub[sub.ID] = true
			decisions = append(decisions, GuardDecision{
				SubID:       sub.ID,
				Action:      "re_search",
				Reason:      "下载队列中的订阅种子已删除，自动触发补搜",
				TorrentName: tt.Title,
			})
		}
	}
	return decisions, missingIDs
}

// RunGuardCycle executes the scheduled live Subscribe Guard v2 cycle.
func (s *Service) RunGuardCycle(ctx context.Context) error {
	_, err := s.RunGuardAnalysis(ctx, false, nil)
	return err
}

// DryRunGuard simulates a Subscribe Guard v2 cycle without mutating DB or qBittorrent.
func (s *Service) DryRunGuard(ctx context.Context, override *GuardConfig) (GuardRunSummary, error) {
	return s.RunGuardAnalysis(ctx, true, override)
}

// RunGuardAnalysis evaluates and optionally applies all Subscribe Guard v2 lifecycle rules.
func (s *Service) RunGuardAnalysis(ctx context.Context, dryRun bool, override *GuardConfig) (GuardRunSummary, error) {
	s.guardMu.Lock()
	defer s.guardMu.Unlock()

	now := time.Now()
	cfg := s.LoadGuardConfig(ctx)
	if override != nil {
		cfg = normalizeGuardConfig(*override)
	}
	summary := GuardRunSummary{
		Time:   now.Format("15:04:05"),
		DryRun: dryRun,
		Items:  []GuardActionItem{},
	}
	if !dryRun && !cfg.Enabled {
		summary.Summary = "追剧保护巡检已停用"
		return summary, nil
	}

	if !dryRun {
		s.ReconcileAllLackEpisodes(ctx)
	}
	subs, err := s.List(ctx)
	if err != nil {
		return summary, err
	}
	summary.Checked = len(subs)

	state := s.loadGuardState(ctx)
	state.Blacklist = pruneExpiredBlacklist(state.Blacklist, now)

	var torrents []downloader.Torrent
	qbReachable := false
	if s.dl != nil {
		if list, qerr := s.dl.ListAllTorrents(ctx); qerr == nil {
			torrents = list
			qbReachable = true
		}
	}
	protectedTags := s.mergedProtectedTags(ctx, cfg)
	tracked := s.loadActiveTrackedTorrents(ctx)
	transferred := s.loadTransferredTitles(ctx)

	var firstErr error
	reSearched := map[string]bool{}
	liveSubIDs := make(map[string]bool, len(subs))
	for _, sub := range subs {
		liveSubIDs[sub.ID] = true
	}
	for id := range state.SubStates {
		if !liveSubIDs[id] {
			delete(state.SubStates, id)
		}
	}

	for i := range subs {
		sub := subs[i]
		if err := s.evalSubscriptionLifecycle(ctx, &sub, &cfg, &state, torrents, qbReachable, dryRun, now, &summary, reSearched); err != nil && firstErr == nil {
			firstErr = err
		}
		subs[i] = sub
	}

	if qbReachable {
		if err := s.evalTorrentsAndMissing(ctx, subs, tracked, torrents, transferred, protectedTags, &cfg, &state, dryRun, now, &summary, reSearched); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	if cfg.AutoCorrectCompleted && s.scheduleFn != nil {
		s.evalCompletedSnapshots(ctx, &cfg, &state, liveSubIDs, dryRun, now, &summary)
	}

	summary.Summary = buildGuardSummaryLine(summary)
	if !dryRun {
		state.LastRun = summary
		s.saveGuardState(ctx, state)
	}
	return summary, firstErr
}

func parseSubTime(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func parseDateOnly(raw string, loc *time.Location) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if len(s) < 10 {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("2006-01-02", s[:10], loc)
	return t, err == nil
}

func buildGuardSummaryLine(s GuardRunSummary) string {
	prefix := "巡检"
	if s.DryRun {
		prefix = "模拟演练"
	}
	parts := []string{fmt.Sprintf("%s %d 部订阅", prefix, s.Checked)}
	if s.Paused > 0 {
		parts = append(parts, fmt.Sprintf("暂停 %d", s.Paused))
	}
	if s.Resumed > 0 {
		parts = append(parts, fmt.Sprintf("唤醒 %d", s.Resumed))
	}
	if s.Pending > 0 {
		parts = append(parts, fmt.Sprintf("待定 %d", s.Pending))
	}
	if s.Deleted > 0 {
		parts = append(parts, fmt.Sprintf("删死种 %d", s.Deleted))
	}
	if s.ReSearched > 0 {
		parts = append(parts, fmt.Sprintf("换源补搜 %d", s.ReSearched))
	}
	if s.Promoted > 0 {
		parts = append(parts, fmt.Sprintf("升全季 %d", s.Promoted))
	}
	if s.WashClosed > 0 {
		parts = append(parts, fmt.Sprintf("洗版收口 %d", s.WashClosed))
	}
	if s.Resurrected > 0 {
		parts = append(parts, fmt.Sprintf("加更复活 %d", s.Resurrected))
	}
	if len(parts) == 1 {
		parts = append(parts, "无须干预")
	}
	return strings.Join(parts, " · ")
}
