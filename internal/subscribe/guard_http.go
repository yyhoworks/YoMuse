package subscribe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

func (s *Service) registerGuardRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/toolbox/subscribe-guard/status", s.handleGuardStatus)
	mux.HandleFunc("POST /api/v1/toolbox/subscribe-guard/config", s.handleGuardSaveConfig)
	mux.HandleFunc("POST /api/v1/toolbox/subscribe-guard/dry-run", s.handleGuardDryRun)
	mux.HandleFunc("POST /api/v1/toolbox/subscribe-guard/run", s.handleGuardRunNow)
	mux.HandleFunc("POST /api/v1/toolbox/subscribe-guard/item-action", s.handleGuardItemAction)
}

// GuardStatus builds the real-time status snapshot for the Subscribe Guard v2 workbench.
func (s *Service) GuardStatus(ctx context.Context) (GuardStatusResponse, error) {
	cfg := s.LoadGuardConfig(ctx)
	subs, err := s.List(ctx)
	if err != nil {
		return GuardStatusResponse{}, err
	}
	now := time.Now()
	st := s.loadGuardState(ctx)
	activeBL := pruneExpiredBlacklist(st.Blacklist, now)

	stats := GuardStatusStats{
		BlacklistTotal: len(activeBL),
		SnapshotsTotal: len(st.CompletedSnapshots),
	}
	watchlist := make([]GuardWatchItem, 0, len(subs)+len(activeBL))

	for _, sub := range subs {
		gs, hasGS := st.SubStates[sub.ID]
		switch sub.State {
		case "R":
			stats.ActiveTotal++
			if sub.Type == "电影" {
				stats.ActiveMovie++
			} else {
				stats.ActiveTV++
			}
		case "S":
			stats.PausedTotal++
			switch gs.Category {
			case "paused_pre_air":
				stats.PausedPreAir++
			case "paused_air_gap":
				stats.PausedAirGap++
			default:
				stats.PausedIdle++
			}
		case "P":
			stats.PendingTotal++
			if gs.Category == "pending_observe" {
				stats.PendingObserve++
			} else {
				stats.PendingDownload++
			}
		}

		label := formatSubDisplayName(sub)
		meta := fmt.Sprintf("%s · TMDB #%d", sub.Type, sub.TmdbID)
		if sub.TotalEpisode > 0 {
			meta = fmt.Sprintf("已齐 %d / %d 集 · TMDB #%d", sub.TotalEpisode-sub.LackEpisode, sub.TotalEpisode, sub.TmdbID)
		}

		switch {
		case sub.State == "S":
			badge := "自动暂停 · S"
			if gs.Category == "paused_pre_air" {
				badge = "上映前暂停 · S"
			} else if gs.Category == "paused_air_gap" {
				badge = "播出间隔暂停 · S"
			} else if gs.Category == "paused_idle" {
				badge = "长期休眠 · S"
			}
			reason := gs.Reason
			if reason == "" {
				reason = "订阅当前处于暂停状态"
			}
			watchlist = append(watchlist, GuardWatchItem{
				ID: "sub:" + sub.ID, SubID: sub.ID, Kind: "paused", Category: gs.Category,
				Title: label, Subtitle: meta, Badge: badge, BadgeTone: "warning",
				Reason: reason, ActionKey: "resume", ActionText: "立即恢复",
			})
		case sub.State == "P":
			badge := "下载待定 · P"
			actionKey, actionText := "release_pending", "释放待定"
			reason := gs.Reason
			if gs.Category == "pending_observe" {
				badge = "完结前观察 · P"
				actionKey, actionText = "complete_now", "直接完结"
				if gs.ObserveUntilUnix > now.Unix() {
					remHours := int(time.Until(time.Unix(gs.ObserveUntilUnix, 0)).Hours())
					remDays := (remHours + 23) / 24
					if remDays < 1 {
						remDays = 1
					}
					reason = fmt.Sprintf("观察期剩约 %d 天，防止 TMDB 漏填加更集误完结", remDays)
				}
			}
			if reason == "" {
				reason = "订阅处于待定观察状态"
			}
			watchlist = append(watchlist, GuardWatchItem{
				ID: "sub:" + sub.ID, SubID: sub.ID, Kind: "pending", Category: gs.Category,
				Title: label, Subtitle: meta, Badge: badge, BadgeTone: "primary",
				Reason: reason, ActionKey: actionKey, ActionText: actionText,
			})
		case sub.BestVersion == 1 && sub.State == "R":
			stats.WashActive++
			kind := resolveWashKind(sub)
			maxDays := washDeadlineDays(kind, &cfg)
			startUnix := gs.WashStartedUnix
			if startUnix <= 0 {
				if t, ok := parseSubTime(sub.UpdatedAt); ok {
					startUnix = t.Unix()
				} else {
					startUnix = now.Unix()
				}
			}
			elapsed := int(now.Sub(time.Unix(startUnix, 0)).Hours() / 24)
			if elapsed < 0 {
				elapsed = 0
			}
			reason := gs.Reason
			if !hasGS || reason == "" {
				reason = fmt.Sprintf("已洗版 %d / %d 天，到期自动收口", elapsed, maxDays)
			}
			watchlist = append(watchlist, GuardWatchItem{
				ID: "sub:" + sub.ID, SubID: sub.ID, Kind: "wash", Category: "wash_active",
				Title: label + " · 洗版", Subtitle: meta, Badge: washKindLabel(kind) + "洗版中", BadgeTone: "success",
				Reason: reason, ActionKey: "end_wash", ActionText: "结束洗版",
			})
		}
	}

	for _, bl := range activeBL {
		remDays := int(time.Until(time.Unix(bl.ExpiresAt, 0)).Hours()/24) + 1
		if remDays < 1 {
			remDays = 1
		}
		subInfo := "按标题指纹拦截"
		if bl.Hash != "" {
			short := bl.Hash
			if len(short) > 8 {
				short = short[:8]
			}
			subInfo = fmt.Sprintf("哈希 %s · 防补搜重下", short)
		}
		if bl.Site != "" {
			subInfo = bl.Site + " · " + subInfo
		}
		watchlist = append(watchlist, GuardWatchItem{
			ID: "bl:" + bl.Key, SubID: bl.SubID, Kind: "blacklist", Category: "blacklist",
			Title: bl.Title, Subtitle: subInfo, Badge: fmt.Sprintf("已拉黑 · 剩 %d 天", remDays), BadgeTone: "danger",
			Reason: bl.Reason, ActionKey: "remove_blacklist", ActionText: "移出黑名单",
		})
	}

	return GuardStatusResponse{
		Version:   guardEngineVersion,
		Config:    cfg,
		Stats:     stats,
		Watchlist: watchlist,
		Blacklist: activeBL,
		LastRun:   st.LastRun,
	}, nil
}

// ApplyGuardItemAction handles one-click single-item overrides from the workbench overview tab.
func (s *Service) ApplyGuardItemAction(ctx context.Context, action, subID, blacklistKey string) error {
	s.guardMu.Lock()
	defer s.guardMu.Unlock()

	st := s.loadGuardState(ctx)
	switch strings.TrimSpace(action) {
	case "resume", "release_pending":
		if strings.TrimSpace(subID) == "" {
			return fmt.Errorf("缺少订阅 ID")
		}
		if _, err := s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'R', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, subID); err != nil {
			return err
		}
		delete(st.SubStates, subID)
		s.saveGuardState(ctx, st)
		return nil
	case "complete_now":
		sub, err := s.GetByID(ctx, subID)
		if err != nil {
			return err
		}
		cfg := s.LoadGuardConfig(ctx)
		dummy := &GuardRunSummary{}
		s.completeSubscriptionByGuard(ctx, sub, &cfg, &st, time.Now(), dummy)
		s.saveGuardState(ctx, st)
		return nil
	case "end_wash":
		if strings.TrimSpace(subID) == "" {
			return fmt.Errorf("缺少订阅 ID")
		}
		if _, err := s.store.DB().ExecContext(ctx, `UPDATE subscriptions SET state = 'S', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, subID); err != nil {
			return err
		}
		delete(st.SubStates, subID)
		s.saveGuardState(ctx, st)
		return nil
	case "remove_blacklist":
		key := strings.TrimPrefix(strings.TrimSpace(blacklistKey), "bl:")
		next := make([]BlacklistedTorrent, 0, len(st.Blacklist))
		for _, it := range st.Blacklist {
			if it.Key != key {
				next = append(next, it)
			}
		}
		st.Blacklist = next
		s.saveGuardState(ctx, st)
		return nil
	default:
		return fmt.Errorf("不支持的操作类型: %q", action)
	}
}

func (s *Service) handleGuardStatus(w http.ResponseWriter, r *http.Request) {
	status, err := s.GuardStatus(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, status)
}

func (s *Service) handleGuardSaveConfig(w http.ResponseWriter, r *http.Request) {
	var body GuardConfig
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的追剧保护配置载荷")
		return
	}
	saved, err := s.SaveGuardConfig(r.Context(), body)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	status, err := s.GuardStatus(r.Context())
	if err != nil {
		httpx.OKMessage(w, "追剧保护策略已保存", map[string]any{"config": saved})
		return
	}
	httpx.OKMessage(w, "追剧保护策略已保存", status)
}

func (s *Service) handleGuardDryRun(w http.ResponseWriter, r *http.Request) {
	var override *GuardConfig
	if r.Body != nil && r.ContentLength != 0 {
		var body GuardConfig
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
			override = &body
		}
	}
	rep, err := s.DryRunGuard(r.Context(), override)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OKMessage(w, rep.Summary, rep)
}

func (s *Service) handleGuardRunNow(w http.ResponseWriter, r *http.Request) {
	rep, err := s.RunGuardAnalysis(r.Context(), false, nil)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	status, _ := s.GuardStatus(r.Context())
	httpx.OKMessage(w, rep.Summary, map[string]any{
		"report": rep,
		"status": status,
	})
}

func (s *Service) handleGuardItemAction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action       string `json:"action"`
		SubID        string `json:"sub_id"`
		BlacklistKey string `json:"blacklist_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的干预操作载荷")
		return
	}
	if err := s.ApplyGuardItemAction(r.Context(), body.Action, body.SubID, body.BlacklistKey); err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	status, err := s.GuardStatus(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OKMessage(w, "操作已生效", status)
}
