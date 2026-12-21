package downloader

import (
	"context"
	"encoding/json"
	"strings"
)

const (
	settingKeyAutoCleanPolicy = "ToolQBAutoClean"
	settingKeyHRRecords       = "ToolQBButlerHRRecords"
	settingKeyWatchlist       = "ToolQBButlerWatchlist"
	settingKeyCleanHistory    = "ToolQBButlerHistory"
	settingKeyLastRun         = "ToolQBButlerLastRun"

	maxCleanHistoryItems = 50
	maxHRRecordAgeDays   = 30
	butlerCompatVersion  = "1.4.3"
)

// ButlerWatchItem represents one H&R protected/evaluated torrent row for the workbench UI.
type ButlerWatchItem struct {
	Hash             string   `json:"hash"`
	Name             string   `json:"name"`
	Site             string   `json:"site"`
	Source           string   `json:"source"`
	Rule             string   `json:"rule"`
	ProgressText     string   `json:"progress_text"`
	SeedingSeconds   *int64   `json:"seeding_seconds,omitempty"`
	RequiredSeconds  *float64 `json:"required_seconds,omitempty"`
	RemainingSeconds *float64 `json:"remaining_seconds,omitempty"`
	ProgressPct      int      `json:"progress_pct"`
	RatioText        string   `json:"ratio_text"`
	StatusKey        string   `json:"status_key"`   // "seeding"|"site_block"|"ready"|"error"|"downloading"|"exempt"|"disabled"
	StatusLabel      string   `json:"status_label"`
	StatusColor      string   `json:"status_color"` // "warning"|"error"|"success"|"info"|"secondary"
	Reason           string   `json:"reason"`
	sortPriority     int
	sortRemaining    float64
}

// ButlerWatchlist persists the live H&R queue snapshot.
type ButlerWatchlist struct {
	Total int               `json:"total"`
	Items []ButlerWatchItem `json:"items"`
}

// ButlerCleanHistoryEntry records one real removed torrent summary.
type ButlerCleanHistoryEntry struct {
	Time   string `json:"time"`
	Hash   string `json:"hash,omitempty"`
	Name   string `json:"name"`
	Site   string `json:"site"`
	IsHR   bool   `json:"is_hr"`
	Reason string `json:"reason"`
}

// ButlerLastRun stores summary metrics of the latest butler scan or cleanup.
type ButlerLastRun struct {
	Time              string `json:"time"`
	DryRun            bool   `json:"dry_run"`
	Scanned           int    `json:"scanned"`
	Deleted           int    `json:"deleted"`
	HRProtected       int    `json:"hr_protected"`
	HRReleased        int    `json:"hr_released"`
	SiteBlocked       int    `json:"site_blocked"`
	SiteTagsAdded     int    `json:"site_tags_added"`
	HRTagsAdded       int    `json:"hr_tags_added"`
	UnusedTagsRemoved int    `json:"unused_tags_removed"`
	Summary           string `json:"summary"`
}

// ButlerStats aggregates top KPI numbers for the overview tab.
type ButlerStats struct {
	ProtectedTotal        int `json:"protected_total"`
	SeedingCount          int `json:"seeding_count"`
	SiteBlockedCount      int `json:"site_blocked_count"`
	ReadyCount            int `json:"ready_count"`
	ErrorCount            int `json:"error_count"`
	RecentCleanedCount    int `json:"recent_cleaned_count"`
	VerifySiteCount       int `json:"verify_site_count"`
	LastUnusedTagsRemoved int `json:"last_unused_tags_removed"`
}

// ButlerStatusResponse is returned by GET /api/v1/download/butler/status.
type ButlerStatusResponse struct {
	Version      string                    `json:"version"`
	Policy       AutoCleanPolicy           `json:"policy"`
	Warnings     []string                  `json:"warnings"`
	LastRun      ButlerLastRun             `json:"last_run"`
	Watchlist    ButlerWatchlist           `json:"watchlist"`
	CleanHistory []ButlerCleanHistoryEntry `json:"clean_history"`
	Stats        ButlerStats               `json:"stats"`
	Sites        []SiteDirectoryEntry      `json:"sites"`
	QBConnected  bool                      `json:"qb_connected"`
}

// DefaultAutoCleanPolicy returns safe baseline settings aligned with QB 任务管家 v1.4.3 + YoMuse guards.
func DefaultAutoCleanPolicy() AutoCleanPolicy {
	hrEnabled := true
	hrAutoTag := true
	addMediaTag := true
	setCategory := true
	return AutoCleanPolicy{
		Enabled:                 false,
		MPOnly:                  true,
		SkipPaused:              true,
		RequireTransferred:      true,
		ExcludeTags:             []string{"keep", "保种", "保留"},
		ExcludeDomains:          []string{},
		MaxDeletePerRun:         50,
		AfterCompleteMinutes:    30,
		MinSeedingHours:         0,
		MinRatio:                0,
		HREnabled:               &hrEnabled,
		HRAutoTag:               &hrAutoTag,
		HRTag:                   "HR",
		HRTags:                  []string{"H&R", "HR"},
		DefaultHRHours:          168,
		HRBufferHours:           6,
		DefaultHRRatio:          0,
		HRMode:                  "any",
		HRUnknownSitePolicy:     "default_rule",
		HRSiteRules:             "",
		SiteTagEnabled:          false,
		SiteTagPrefix:           "",
		BaseTag:                 "YOMUSE",
		AddMediaTag:             &addMediaTag,
		SetCategory:             &setCategory,
		CleanUnusedTags:         false,
		HRDetailVerifyEnabled:   false,
		HRDetailVerifyDomains:   []string{},
		HRSiteVerifyBeforeClean: false,
		DeleteFiles:             false,
		DryRun:                  true,
	}
}

func boolPtrVal(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

// NormalizeAutoCleanPolicy fills backward-compatible defaults for legacy saved JSON configs.
func NormalizeAutoCleanPolicy(pol AutoCleanPolicy) AutoCleanPolicy {
	if pol.MaxDeletePerRun <= 0 {
		pol.MaxDeletePerRun = 50
	}
	if pol.DefaultHRHours <= 0 {
		pol.DefaultHRHours = 168
	}
	if pol.HRBufferHours < 0 {
		pol.HRBufferHours = 0
	}
	if pol.HREnabled == nil {
		v := true
		pol.HREnabled = &v
	}
	if pol.HRAutoTag == nil {
		v := true
		pol.HRAutoTag = &v
	}
	if pol.AddMediaTag == nil {
		v := true
		pol.AddMediaTag = &v
	}
	if pol.SetCategory == nil {
		v := true
		pol.SetCategory = &v
	}
	if strings.TrimSpace(pol.BaseTag) == "" {
		pol.BaseTag = "YOMUSE"
	} else {
		pol.BaseTag = strings.TrimSpace(pol.BaseTag)
	}
	switch strings.ToLower(strings.TrimSpace(pol.HRMode)) {
	case "all", "and":
		pol.HRMode = "all"
	default:
		pol.HRMode = "any"
	}
	if strings.EqualFold(strings.TrimSpace(pol.HRUnknownSitePolicy), "never_delete") {
		pol.HRUnknownSitePolicy = "never_delete"
	} else {
		pol.HRUnknownSitePolicy = "default_rule"
	}
	pol.ExcludeTags = dedupStringsCI(pol.ExcludeTags)
	pol.ExcludeDomains = dedupStringsCI(pol.ExcludeDomains)
	pol.HRDetailVerifyDomains = dedupStringsCI(pol.HRDetailVerifyDomains)
	if len(pol.HRTags) == 0 {
		if strings.TrimSpace(pol.HRTag) != "" {
			pol.HRTags = dedupStringsCI([]string{pol.HRTag})
		} else {
			pol.HRTags = []string{"H&R", "HR"}
		}
	} else {
		pol.HRTags = dedupStringsCI(pol.HRTags)
	}
	if strings.TrimSpace(pol.HRTag) == "" && len(pol.HRTags) > 0 {
		pol.HRTag = pol.HRTags[0]
	}
	pol.SiteTagPrefix = strings.TrimSpace(pol.SiteTagPrefix)
	return pol
}

// LoadAutoCleanPolicy reads persisted ToolQBAutoClean or falls back to safe defaults.
func (s *Service) LoadAutoCleanPolicy(ctx context.Context) AutoCleanPolicy {
	pol := DefaultAutoCleanPolicy()
	if s.store == nil {
		return pol
	}
	if rawTag, ok, err := s.store.GetSetting(ctx, "TORRENT_TAG"); err == nil && ok {
		if trimmed := strings.TrimSpace(strings.Trim(rawTag, `"`)); trimmed != "" {
			pol.BaseTag = trimmed
		}
	}
	// Legacy read-only bridge for pre-v0.2.8 ToolDownloadSiteTag settings; remove in v0.4.0.
	if legacyRaw, ok, err := s.store.GetSetting(ctx, "ToolDownloadSiteTag"); err == nil && ok && strings.TrimSpace(legacyRaw) != "" {
		var legacy struct {
			BaseTag     string `json:"base_tag"`
			AddSiteTag  *bool  `json:"add_site_tag"`
			AddMediaTag *bool  `json:"add_media_tag"`
			AddHRTag    *bool  `json:"add_hr_tag"`
			HRTag       string `json:"hr_tag"`
			SetCategory *bool  `json:"set_category"`
		}
		if json.Unmarshal([]byte(legacyRaw), &legacy) == nil {
			if strings.TrimSpace(legacy.BaseTag) != "" {
				pol.BaseTag = strings.TrimSpace(legacy.BaseTag)
			}
			if legacy.AddSiteTag != nil {
				pol.SiteTagEnabled = *legacy.AddSiteTag
			}
			if legacy.AddMediaTag != nil {
				pol.AddMediaTag = legacy.AddMediaTag
			}
			if legacy.SetCategory != nil {
				pol.SetCategory = legacy.SetCategory
			}
			if legacy.AddHRTag != nil {
				pol.HRAutoTag = legacy.AddHRTag
			}
			if strings.TrimSpace(legacy.HRTag) != "" {
				pol.HRTags = dedupStringsCI([]string{legacy.HRTag, "H&R", "HR"})
				pol.HRTag = strings.TrimSpace(legacy.HRTag)
			}
		}
	}

	raw, ok, err := s.store.GetSetting(ctx, settingKeyAutoCleanPolicy)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return NormalizeAutoCleanPolicy(pol)
	}
	var rawMap map[string]json.RawMessage
	_ = json.Unmarshal([]byte(raw), &rawMap)
	saved := pol
	if json.Unmarshal([]byte(raw), &saved) != nil {
		return NormalizeAutoCleanPolicy(pol)
	}
	if _, hasBuf := rawMap["hr_buffer_hours"]; !hasBuf {
		saved.HRBufferHours = 6
	}
	if _, hasTags := rawMap["hr_tags"]; !hasTags {
		if strings.TrimSpace(saved.HRTag) != "" {
			saved.HRTags = dedupStringsCI([]string{"H&R", saved.HRTag})
		} else {
			saved.HRTags = []string{"H&R", "HR"}
		}
	}
	if _, hasExc := rawMap["exclude_tags"]; !hasExc {
		saved.ExcludeTags = pol.ExcludeTags
	}
	return NormalizeAutoCleanPolicy(saved)
}

func (s *Service) compileHRConfig(pol AutoCleanPolicy, dbSiteRules map[string]SiteHRRule) (HRConfig, []string) {
	ratioMode := "or"
	if pol.HRMode == "all" || pol.HRMode == "and" {
		ratioMode = "and"
	}
	rules, invalidPats, ruleWarnings, hasUnscoped := ParseHRRules(pol.HRSiteRules, ratioMode)

	// Merge site-table hr_hours / min_ratio as baseline rules when not overridden by explicit hr_site_rules.
	explicitPatterns := map[string]bool{}
	for _, r := range rules {
		explicitPatterns[strings.ToLower(r.Pattern)] = true
	}
	for _, p := range invalidPats {
		explicitPatterns[strings.ToLower(p)] = true
	}
	for siteKey, sr := range dbSiteRules {
		if sr.HRHours <= 0 && sr.MinRatio <= 0 {
			continue
		}
		pat := NormalizeRulePattern(siteKey)
		if pat == "" || explicitPatterns[pat] {
			continue
		}
		var tr *float64
		mode := "time"
		if sr.MinRatio > 0 {
			v := sr.MinRatio
			tr = &v
			if sr.HRHours > 0 {
				mode = ratioMode
			} else {
				// Pure ratio requirement (HRHours == 0): must require ratio instead of allowing 0h time pass.
				mode = "and"
			}
		}
		rules = append(rules, HRRule{
			Pattern:      pat,
			MinSeedHours: float64(sr.HRHours),
			TargetRatio:  tr,
			Mode:         mode,
		})
	}

	hrTags := dedupStringsCI(append(append([]string{}, pol.HRTags...), append([]string{pol.HRTag}, pol.ExtraHRTags...)...))
	if len(hrTags) == 0 {
		hrTags = []string{"H&R", "HR"}
	}
	cfg := HRConfig{
		Enabled:                 boolPtrVal(pol.HREnabled, true),
		AutoTag:                 boolPtrVal(pol.HRAutoTag, true),
		Tags:                    hrTags,
		DefaultSeedHours:        float64(pol.DefaultHRHours),
		BufferHours:             pol.HRBufferHours,
		DefaultRatio:            pol.DefaultHRRatio,
		RatioMode:               ratioMode,
		UnknownSitePolicy:       pol.HRUnknownSitePolicy,
		SiteRules:               rules,
		InvalidPatterns:         invalidPats,
		HasUnscopedInvalidRules: hasUnscoped,
		RatioMinSeedingSeconds:  DefaultRatioMinSeedingSeconds,
	}
	warnings := append(ruleWarnings, FindConfigOverlaps(pol.ExcludeTags, pol.ExcludeDomains, cfg)...)
	return cfg, warnings
}

func (s *Service) loadHRRecordsUnlocked(ctx context.Context) map[string]HRRecord {
	out := map[string]HRRecord{}
	if s.store == nil {
		return out
	}
	raw, ok, err := s.store.GetSetting(ctx, settingKeyHRRecords)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func (s *Service) saveHRRecordsUnlocked(ctx context.Context, records map[string]HRRecord) {
	if s.store == nil {
		return
	}
	b, err := json.Marshal(records)
	if err == nil {
		_ = s.store.SetSetting(ctx, settingKeyHRRecords, string(b))
	}
}

func (s *Service) loadWatchlist(ctx context.Context) ButlerWatchlist {
	wl := ButlerWatchlist{Items: []ButlerWatchItem{}}
	if s.store == nil {
		return wl
	}
	raw, ok, err := s.store.GetSetting(ctx, settingKeyWatchlist)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return wl
	}
	_ = json.Unmarshal([]byte(raw), &wl)
	if wl.Items == nil {
		wl.Items = []ButlerWatchItem{}
	}
	return wl
}

func (s *Service) saveWatchlist(ctx context.Context, wl ButlerWatchlist) {
	if s.store == nil {
		return
	}
	if wl.Items == nil {
		wl.Items = []ButlerWatchItem{}
	}
	wl.Total = len(wl.Items)
	b, err := json.Marshal(wl)
	if err == nil {
		_ = s.store.SetSetting(ctx, settingKeyWatchlist, string(b))
	}
}

func (s *Service) loadCleanHistory(ctx context.Context) []ButlerCleanHistoryEntry {
	var out []ButlerCleanHistoryEntry
	if s.store == nil {
		return []ButlerCleanHistoryEntry{}
	}
	raw, ok, err := s.store.GetSetting(ctx, settingKeyCleanHistory)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return []ButlerCleanHistoryEntry{}
	}
	_ = json.Unmarshal([]byte(raw), &out)
	if out == nil {
		return []ButlerCleanHistoryEntry{}
	}
	return out
}

func (s *Service) appendCleanHistory(ctx context.Context, entries []ButlerCleanHistoryEntry) {
	if s.store == nil || len(entries) == 0 {
		return
	}
	s.recordsMu.Lock()
	defer s.recordsMu.Unlock()
	cur := s.loadCleanHistory(ctx)
	merged := append(entries, cur...)
	if len(merged) > maxCleanHistoryItems {
		merged = merged[:maxCleanHistoryItems]
	}
	if b, err := json.Marshal(merged); err == nil {
		_ = s.store.SetSetting(ctx, settingKeyCleanHistory, string(b))
	}
}

func (s *Service) loadLastRun(ctx context.Context) ButlerLastRun {
	var lr ButlerLastRun
	if s.store == nil {
		return lr
	}
	raw, ok, err := s.store.GetSetting(ctx, settingKeyLastRun)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return lr
	}
	_ = json.Unmarshal([]byte(raw), &lr)
	return lr
}

func (s *Service) saveLastRun(ctx context.Context, lr ButlerLastRun) {
	if s.store == nil {
		return
	}
	if b, err := json.Marshal(lr); err == nil {
		_ = s.store.SetSetting(ctx, settingKeyLastRun, string(b))
	}
}

