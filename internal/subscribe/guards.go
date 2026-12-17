package subscribe

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/downloader"
)

// GuardDecision represents one action recommended by built-in SubscribeAssistantEnhanced guards.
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

// EvaluateAssistantGuards runs SubscribeAssistantEnhanced's core checks:
// 1. Long-idle sleep (45d)
// 2. Wash-upgrade single-episode -> full-season promotion
// 3. Stalled incomplete torrent timeout re-search (12h)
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

// EvaluateDeletedTorrentSubs detects active subscriptions whose submitted torrent disappeared
// from qBittorrent before completion/transfer.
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
		if !ok || sub.State != "R" {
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
				SubID:  sub.ID,
				Action: "re_search",
				Reason: "下载队列中的订阅种子已删除，自动触发补搜",
			})
		}
	}
	return decisions, missingIDs
}

// RunGuardCycle applies all 4 SubscribeAssistantEnhanced strategies across active subscriptions.
func (s *Service) RunGuardCycle(ctx context.Context) error {
	idleDays, stallHours := 45, 12
	if raw, ok, err := s.store.GetSetting(ctx, "ToolSubscribeGuard"); err == nil && ok && strings.TrimSpace(raw) != "" {
		var cfg struct {
			Enabled    *bool `json:"enabled"`
			IdleDays   int   `json:"idle_days"`
			StallHours int   `json:"stall_hours"`
		}
		if json.Unmarshal([]byte(raw), &cfg) == nil {
			if cfg.Enabled != nil && !*cfg.Enabled {
				return nil
			}
			if cfg.IdleDays > 0 {
				idleDays = cfg.IdleDays
			}
			if cfg.StallHours > 0 {
				stallHours = cfg.StallHours
			}
		}
	}
	subs, err := s.List(ctx)
	if err != nil {
		return err
	}
	var torrents []downloader.Torrent
	qbReachable := false
	if s.dl != nil {
		if list, qerr := s.dl.ListTorrents(ctx); qerr == nil {
			torrents = list
			qbReachable = true
		}
	}
	decisions := EvaluateAssistantGuards(subs, torrents, time.Now(), idleDays, stallHours)
	if qbReachable {
		tracked := s.loadActiveTrackedTorrents(ctx)
		transferred := s.loadTransferredTitles(ctx)
		deletedDecisions, missingIDs := EvaluateDeletedTorrentSubs(subs, tracked, torrents, transferred)
		for _, mid := range missingIDs {
			_, _ = s.store.DB().ExecContext(ctx, `UPDATE sub_torrents SET state = 'deleted' WHERE id = ?`, mid)
		}
		decisions = append(decisions, deletedDecisions...)
	}

	subMap := make(map[string]Subscription, len(subs))
	for _, sub := range subs {
		subMap[sub.ID] = sub
	}

	var firstErr error
	reSearched := map[string]bool{}
	for _, d := range decisions {
		switch d.Action {
		case "sleep":
			_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'S', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, d.SubID)
		case "promote_full_season":
			if sub, ok := subMap[d.SubID]; ok {
				_, _ = s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET promoted = 1, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, d.SubID)
				sub.Promoted = true
				subMap[d.SubID] = sub
				if _, _, err := s.SearchOne(ctx, sub); err != nil && firstErr == nil {
					firstErr = err
				}
			}
		case "re_search":
			if reSearched[d.SubID] {
				continue
			}
			if d.TorrentName != "" {
				s.markStalledTrackedTorrents(ctx, d.SubID, d.TorrentName)
			}
			if sub, ok := subMap[d.SubID]; ok {
				reSearched[d.SubID] = true
				if _, _, err := s.SearchOne(ctx, sub); err != nil && firstErr == nil {
					firstErr = err
				}
			}
		}
	}
	return firstErr
}

func (s *Service) markStalledTrackedTorrents(ctx context.Context, subID, torrentName string) {
	wantNorm := normalizeMatchKey(torrentName)
	if wantNorm == "" {
		return
	}
	tracked := s.loadActiveTrackedTorrents(ctx)
	for _, tt := range tracked {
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
