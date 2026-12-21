package subscribe

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	settingKeyGuardConfig = "ToolSubscribeGuard"
	settingKeyGuardState  = "ToolSubscribeGuardState"
	guardEngineVersion    = "2.0"
)

// GuardConfig defines all Subscribe Guard v2 settings (backward-compatible with legacy {enabled, idle_days, stall_hours}).
type GuardConfig struct {
	Enabled    bool `json:"enabled"`
	IdleDays   int  `json:"idle_days"`
	StallHours int  `json:"stall_hours"`

	// Tab 2: Pause & Completion Guard
	PauseBeforeAir       bool `json:"pause_before_air"`
	ResumeBeforeAirDays  int  `json:"resume_before_air_days"`
	PauseAirGap          bool `json:"pause_air_gap"`
	AirGapDays           int  `json:"air_gap_days"`
	DownloadPending      bool `json:"download_pending"`
	CompletionGuard      bool `json:"completion_guard"`
	ObserveDays          int  `json:"observe_days"`
	AutoCorrectCompleted bool `json:"auto_correct_completed"`
	RecheckHours         int  `json:"recheck_hours"`

	// Tab 3: Stalled Torrent & Blacklist
	AutoDeleteStalled     bool     `json:"auto_delete_stalled"`
	DeleteStalledFiles    bool     `json:"delete_stalled_files"`
	MinProgressDelta      float64  `json:"min_progress_delta"`
	DebounceMissingCycles int      `json:"debounce_missing_cycles"`
	BlacklistDays         int      `json:"blacklist_days"`
	TrackerErrorKeywords  []string `json:"tracker_error_keywords"`
	ExcludeTags           []string `json:"exclude_tags"`

	// Tab 4: Auto Wash Lifecycle
	AutoCreateWash        bool   `json:"auto_create_wash"`
	AutoWashScope         string `json:"auto_wash_scope"` // "all" | "tv" | "movie"
	PromoteFullSeason     bool   `json:"promote_full_season"`
	MovieWashMaxDays   int `json:"movie_wash_max_days"`
	SeasonWashMaxDays  int `json:"season_wash_max_days"`
	EpisodeWashMaxDays int `json:"episode_wash_max_days"`
}

// DefaultGuardConfig returns safe defaults (destructive deletes and auto-wash creation default OFF).
func DefaultGuardConfig() GuardConfig {
	return GuardConfig{
		Enabled:               true,
		IdleDays:              45,
		StallHours:            12,
		PauseBeforeAir:        true,
		ResumeBeforeAirDays:   1,
		PauseAirGap:           true,
		AirGapDays:            14,
		DownloadPending:       true,
		CompletionGuard:       true,
		ObserveDays:           3,
		AutoCorrectCompleted:  true,
		RecheckHours:          24,
		AutoDeleteStalled:     false,
		DeleteStalledFiles:    false,
		MinProgressDelta:      2,
		DebounceMissingCycles: 1,
		BlacklistDays:         7,
		TrackerErrorKeywords:  []string{"unregistered", "not exist", "torrent deleted", "banned"},
		ExcludeTags:           []string{"H&R", "HR", "保种", "keep"},
		AutoCreateWash:        false,
		AutoWashScope:         "all",
		PromoteFullSeason:     true,
		MovieWashMaxDays:   14,
		SeasonWashMaxDays:  30,
		EpisodeWashMaxDays: 21,
	}
}

func normalizeGuardConfig(cfg GuardConfig) GuardConfig {
	def := DefaultGuardConfig()
	if cfg.IdleDays <= 0 {
		cfg.IdleDays = def.IdleDays
	}
	if cfg.StallHours <= 0 {
		cfg.StallHours = def.StallHours
	}
	if cfg.ResumeBeforeAirDays < 0 {
		cfg.ResumeBeforeAirDays = 0
	}
	if cfg.AirGapDays <= 0 {
		cfg.AirGapDays = def.AirGapDays
	}
	if cfg.ObserveDays <= 0 {
		cfg.ObserveDays = def.ObserveDays
	}
	if cfg.RecheckHours <= 0 {
		cfg.RecheckHours = def.RecheckHours
	}
	if cfg.MinProgressDelta < 0 {
		cfg.MinProgressDelta = 0
	}
	if cfg.DebounceMissingCycles <= 0 {
		cfg.DebounceMissingCycles = 1
	}
	if cfg.BlacklistDays <= 0 {
		cfg.BlacklistDays = def.BlacklistDays
	}
	if !cfg.AutoDeleteStalled {
		cfg.DeleteStalledFiles = false
	}
	switch strings.ToLower(strings.TrimSpace(cfg.AutoWashScope)) {
	case "tv", "movie", "all":
		cfg.AutoWashScope = strings.ToLower(strings.TrimSpace(cfg.AutoWashScope))
	default:
		cfg.AutoWashScope = "all"
	}
	if cfg.MovieWashMaxDays <= 0 {
		cfg.MovieWashMaxDays = def.MovieWashMaxDays
	}
	if cfg.SeasonWashMaxDays <= 0 {
		cfg.SeasonWashMaxDays = def.SeasonWashMaxDays
	}
	if cfg.EpisodeWashMaxDays <= 0 {
		cfg.EpisodeWashMaxDays = def.EpisodeWashMaxDays
	}
	cfg.TrackerErrorKeywords = cleanStringList(cfg.TrackerErrorKeywords)
	cfg.ExcludeTags = cleanStringList(cfg.ExcludeTags)
	return cfg
}

// LoadGuardConfig reads ToolSubscribeGuard from settings, preserving defaults for unpopulated v2 fields.
func (s *Service) LoadGuardConfig(ctx context.Context) GuardConfig {
	cfg := DefaultGuardConfig()
	if s.store == nil {
		return cfg
	}
	raw, ok, err := s.store.GetSetting(ctx, settingKeyGuardConfig)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return cfg
	}
	// Unmarshal directly onto defaults so legacy {enabled, idle_days, stall_hours} keeps v2 safe defaults.
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return DefaultGuardConfig()
	}
	return normalizeGuardConfig(cfg)
}

// SaveGuardConfig persists validated GuardConfig under ToolSubscribeGuard.
func (s *Service) SaveGuardConfig(ctx context.Context, cfg GuardConfig) (GuardConfig, error) {
	cfg = normalizeGuardConfig(cfg)
	if s.store == nil {
		return cfg, nil
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return cfg, err
	}
	if err := s.store.SetSetting(ctx, settingKeyGuardConfig, string(b)); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// GuardSubState records why Subscribe Guard v2 holds a subscription in P/S/wash state.
type GuardSubState struct {
	Category            string `json:"category"` // paused_pre_air | paused_air_gap | paused_idle | pending_download | pending_observe | wash_active
	Reason              string `json:"reason"`
	SinceUnix           int64  `json:"since_unix"`
	TargetDate          string `json:"target_date,omitempty"`
	ObserveUntilUnix    int64  `json:"observe_until_unix,omitempty"`
	ObserveEpisodeCount int    `json:"observe_episode_count,omitempty"`
	WashStartedUnix     int64  `json:"wash_started_unix,omitempty"`
	WashKind            string `json:"wash_kind,omitempty"` // movie | season | episode
}

// TorrentProgressSample tracks progress and missing counts across guard cycles.
type TorrentProgressSample struct {
	Progress      float64 `json:"progress"`
	ObservedAt    int64   `json:"observed_at"`
	MissingCycles int     `json:"missing_cycles"`
}

// BlacklistedTorrent blocks recently deleted/stalled torrents from being re-downloaded.
type BlacklistedTorrent struct {
	Key       string `json:"key"`
	Hash      string `json:"hash,omitempty"`
	Title     string `json:"title"`
	SubID     string `json:"sub_id,omitempty"`
	Site      string `json:"site,omitempty"`
	Reason    string `json:"reason"`
	CreatedAt int64  `json:"created_at"`
	ExpiresAt int64  `json:"expires_at"`
}

// CompletedSnapshot records a completed TV subscription for TMDB post-completion resurrection checks.
type CompletedSnapshot struct {
	SubID         string `json:"sub_id"`
	TmdbID        int    `json:"tmdb_id"`
	MediaType     string `json:"media_type"`
	Name          string `json:"name"`
	Year          string `json:"year,omitempty"`
	Season        int    `json:"season"`
	TotalEpisode  int    `json:"total_episode"`
	CompletedAt   int64  `json:"completed_at"`
	LastCheckedAt int64  `json:"last_checked_at"`
	Filter        string `json:"filter,omitempty"`
	SavePath      string `json:"save_path,omitempty"`
	Poster        string `json:"poster,omitempty"`
	Backdrop      string `json:"backdrop,omitempty"`
	Username      string `json:"username,omitempty"`
}

// GuardActionItem describes one planned (dry-run) or executed guard action.
type GuardActionItem struct {
	SubID   string `json:"sub_id,omitempty"`
	Label   string `json:"label"`
	Action  string `json:"action"`
	Status  string `json:"status"` // "ok" | "skip" | "error"
	Badge   string `json:"badge"`
	Detail  string `json:"detail"`
	Planned bool   `json:"planned,omitempty"`
}

// GuardRunSummary captures structured telemetry from a live or dry-run guard cycle.
type GuardRunSummary struct {
	Time        string            `json:"time"`
	DryRun      bool              `json:"dry_run"`
	Summary     string            `json:"summary"`
	Checked     int               `json:"checked"`
	Paused      int               `json:"paused"`
	Resumed     int               `json:"resumed"`
	Pending     int               `json:"pending"`
	ReSearched  int               `json:"re_searched"`
	Deleted     int               `json:"deleted"`
	Blacklisted int               `json:"blacklisted"`
	Promoted    int               `json:"promoted"`
	WashCreated int               `json:"wash_created"`
	WashClosed  int               `json:"wash_closed"`
	Resurrected int               `json:"resurrected"`
	Items       []GuardActionItem `json:"items"`
}

// GuardRuntimeState is persisted as JSON under ToolSubscribeGuardState.
type GuardRuntimeState struct {
	SubStates          map[string]GuardSubState         `json:"sub_states"`
	TorrentProgress    map[string]TorrentProgressSample `json:"torrent_progress"`
	Blacklist          []BlacklistedTorrent             `json:"blacklist"`
	CompletedSnapshots []CompletedSnapshot              `json:"completed_snapshots"`
	LastRun            GuardRunSummary                  `json:"last_run"`
}

// GuardWatchItem powers the Workbench Overview tab controlled items list.
type GuardWatchItem struct {
	ID         string `json:"id"`
	SubID      string `json:"sub_id,omitempty"`
	Kind       string `json:"kind"` // paused | pending | wash | blacklist
	Category   string `json:"category"`
	Title      string `json:"title"`
	Subtitle   string `json:"subtitle"`
	Badge      string `json:"badge"`
	BadgeTone  string `json:"badge_tone"` // warning | primary | success | danger
	Reason     string `json:"reason"`
	ActionKey  string `json:"action_key"` // resume | release_pending | complete_now | end_wash | remove_blacklist
	ActionText string `json:"action_text"`
}

// GuardStatusStats powers the 4 Swiss Columns KPI cards in the workbench.
type GuardStatusStats struct {
	ActiveTotal     int `json:"active_total"`
	ActiveTV        int `json:"active_tv"`
	ActiveMovie     int `json:"active_movie"`
	PausedTotal     int `json:"paused_total"`
	PausedPreAir    int `json:"paused_pre_air"`
	PausedAirGap    int `json:"paused_air_gap"`
	PausedIdle      int `json:"paused_idle"`
	PendingTotal    int `json:"pending_total"`
	PendingObserve  int `json:"pending_observe"`
	PendingDownload int `json:"pending_download"`
	WashActive      int `json:"wash_active"`
	BlacklistTotal  int `json:"blacklist_total"`
	SnapshotsTotal  int `json:"snapshots_total"`
}

// GuardStatusResponse is returned by GET /api/v1/toolbox/subscribe-guard/status.
type GuardStatusResponse struct {
	Version   string               `json:"version"`
	Config    GuardConfig          `json:"config"`
	Stats     GuardStatusStats     `json:"stats"`
	Watchlist []GuardWatchItem     `json:"watchlist"`
	Blacklist []BlacklistedTorrent `json:"blacklist"`
	LastRun   GuardRunSummary      `json:"last_run"`
}

func emptyGuardState() GuardRuntimeState {
	return GuardRuntimeState{
		SubStates:          map[string]GuardSubState{},
		TorrentProgress:    map[string]TorrentProgressSample{},
		Blacklist:          []BlacklistedTorrent{},
		CompletedSnapshots: []CompletedSnapshot{},
	}
}

func (s *Service) loadGuardState(ctx context.Context) GuardRuntimeState {
	st := emptyGuardState()
	if s.store == nil {
		return st
	}
	raw, ok, err := s.store.GetSetting(ctx, settingKeyGuardState)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return st
	}
	if json.Unmarshal([]byte(raw), &st) != nil {
		return emptyGuardState()
	}
	if st.SubStates == nil {
		st.SubStates = map[string]GuardSubState{}
	}
	if st.TorrentProgress == nil {
		st.TorrentProgress = map[string]TorrentProgressSample{}
	}
	return st
}

func (s *Service) saveGuardState(ctx context.Context, st GuardRuntimeState) {
	if s.store == nil {
		return
	}
	b, err := json.Marshal(st)
	if err != nil {
		return
	}
	_ = s.store.SetSetting(ctx, settingKeyGuardState, string(b))
}

func pruneExpiredBlacklist(items []BlacklistedTorrent, now time.Time) []BlacklistedTorrent {
	nowUnix := now.Unix()
	out := make([]BlacklistedTorrent, 0, len(items))
	seen := map[string]bool{}
	for _, it := range items {
		if it.ExpiresAt > 0 && it.ExpiresAt <= nowUnix {
			continue
		}
		if it.Key == "" || seen[it.Key] {
			continue
		}
		seen[it.Key] = true
		out = append(out, it)
	}
	if len(out) > 200 {
		out = out[len(out)-200:]
	}
	return out
}

func addToBlacklist(items []BlacklistedTorrent, hash, title, subID, site, reason string, now time.Time, ttlDays int) ([]BlacklistedTorrent, bool) {
	normTitle := normalizeMatchKey(title)
	h := strings.ToLower(strings.TrimSpace(hash))
	key := normTitle
	if key == "" {
		key = h
	}
	if key == "" {
		return items, false
	}
	if ttlDays <= 0 {
		ttlDays = 7
	}
	exp := now.Add(time.Duration(ttlDays) * 24 * time.Hour).Unix()
	for i := range items {
		if items[i].Key == key || (h != "" && strings.EqualFold(items[i].Hash, h)) {
			items[i].ExpiresAt = exp
			if h != "" && items[i].Hash == "" {
				items[i].Hash = h
			}
			items[i].Reason = reason
			return items, false
		}
	}
	items = append(items, BlacklistedTorrent{
		Key:       key,
		Hash:      h,
		Title:     strings.TrimSpace(title),
		SubID:     subID,
		Site:      strings.TrimSpace(site),
		Reason:    reason,
		CreatedAt: now.Unix(),
		ExpiresAt: exp,
	})
	return pruneExpiredBlacklist(items, now), true
}

func (s *Service) activeBlacklistSet(ctx context.Context, now time.Time) map[string]bool {
	st := s.loadGuardState(ctx)
	active := pruneExpiredBlacklist(st.Blacklist, now)
	set := make(map[string]bool, len(active)*2)
	for _, it := range active {
		if it.Key != "" {
			set[it.Key] = true
		}
		if it.Hash != "" {
			set[strings.ToLower(it.Hash)] = true
		}
	}
	return set
}

func cleanStringList(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		for _, part := range strings.Split(raw, ",") {
			t := strings.TrimSpace(part)
			if t == "" {
				continue
			}
			lo := strings.ToLower(t)
			if seen[lo] {
				continue
			}
			seen[lo] = true
			out = append(out, t)
		}
	}
	return out
}

func isTorrentProtectedByTags(torrentTags string, protectedTags []string) (string, bool) {
	if strings.TrimSpace(torrentTags) == "" || len(protectedTags) == 0 {
		return "", false
	}
	pset := make(map[string]string, len(protectedTags))
	for _, pt := range protectedTags {
		lo := strings.ToLower(strings.TrimSpace(pt))
		if lo != "" {
			pset[lo] = strings.TrimSpace(pt)
		}
	}
	for _, part := range strings.Split(torrentTags, ",") {
		lo := strings.ToLower(strings.TrimSpace(part))
		if orig, ok := pset[lo]; ok {
			return orig, true
		}
	}
	return "", false
}

func formatSubDisplayName(sub Subscription) string {
	if sub.Type == "电视剧" && sub.Season > 0 {
		return fmt.Sprintf("%s S%02d", sub.Name, sub.Season)
	}
	return sub.Name
}
