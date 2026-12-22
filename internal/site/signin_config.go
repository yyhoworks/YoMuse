package site

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

const (
	SettingAutoSignInConfig         = "ToolAutoSignIn"
	SettingAutoSignInHistory        = "ToolAutoSignInHistory"
	SettingAutoSignInRandomSchedule = "ToolAutoSignInRandomSchedule"

	autoSignInAllSitesToken = "all"
	autoSignInHistoryDays   = 14
)

// AutoSignInConfig mirrors AutoSignIn v2.9.20 configuration in pure-HTTP mode.
type AutoSignInConfig struct {
	Enabled      bool              `json:"enabled"`
	Notify       bool              `json:"notify"`
	DailyCache   bool              `json:"daily_cache"`
	UseProxy     bool              `json:"use_proxy"`
	ScheduleMode string            `json:"schedule_mode"` // "random" | "cron" | "interval"
	Cron         string            `json:"cron"`
	IntervalExpr string            `json:"interval_expr"` // e.g. "2.3/9-23" or "6"
	Concurrency  int               `json:"concurrency"`
	RetryKeyword string            `json:"retry_keyword"`
	SignSites    []string          `json:"sign_sites"`
	LoginSites   []string          `json:"login_sites"`
	SiteAdapters map[string]string `json:"site_adapters,omitempty"` // optional siteID -> protocol override
}

// SignInHistoryRecord persists one site's daily signin or login keep-alive execution result.
type SignInHistoryRecord struct {
	Date     string `json:"date"`      // YYYY-MM-DD
	Time     string `json:"time"`      // HH:MM:SS
	SiteID   string `json:"site_id"`
	SiteName string `json:"site_name"`
	Domain   string `json:"domain"`
	Mode     string `json:"mode"`      // "signin" | "login"
	Adapter  string `json:"adapter"`
	Status   string `json:"status"`    // "ok" | "login_ok" | "no_page" | "cookie_expired" | "failed" | "skipped" | "ignored"
	OK       bool   `json:"ok"`
	Message  string `json:"message"`
}

type randomSchedulePoint struct {
	Hour   int `json:"hour"`
	Minute int `json:"minute"`
}

type persistedRandomSchedule struct {
	Date  string                `json:"date"`
	Times []randomSchedulePoint `json:"times"`
}

func defaultAutoSignInConfig() AutoSignInConfig {
	return AutoSignInConfig{
		Enabled:      true,
		Notify:       true,
		DailyCache:   true,
		UseProxy:     true,
		ScheduleMode: "random",
		Cron:         "30 8,20 * * *",
		IntervalExpr: "2.3/9-23",
		Concurrency:  5,
		RetryKeyword: "错误|失败|超时",
		SignSites:    []string{autoSignInAllSitesToken},
		LoginSites:   []string{},
		SiteAdapters: map[string]string{},
	}
}

func normalizeAutoSignInConfig(cfg AutoSignInConfig) AutoSignInConfig {
	switch strings.ToLower(strings.TrimSpace(cfg.ScheduleMode)) {
	case "cron", "interval", "random":
		cfg.ScheduleMode = strings.ToLower(strings.TrimSpace(cfg.ScheduleMode))
	default:
		cfg.ScheduleMode = "random"
	}
	cfg.Cron = strings.TrimSpace(cfg.Cron)
	if cfg.Cron == "" {
		cfg.Cron = "30 8,20 * * *"
	}
	cfg.IntervalExpr = strings.TrimSpace(cfg.IntervalExpr)
	if cfg.IntervalExpr == "" {
		cfg.IntervalExpr = "2.3/9-23"
	}
	if cfg.Concurrency < 1 {
		cfg.Concurrency = 1
	}
	if cfg.Concurrency > 10 {
		cfg.Concurrency = 10
	}
	cfg.RetryKeyword = strings.TrimSpace(cfg.RetryKeyword)
	if cfg.RetryKeyword == "" {
		cfg.RetryKeyword = "错误|失败|超时"
	}
	cfg.SignSites = cleanSiteSelection(cfg.SignSites)
	cfg.LoginSites = cleanSiteSelection(cfg.LoginSites)
	if cfg.SiteAdapters == nil {
		cfg.SiteAdapters = map[string]string{}
	}
	return cfg
}

func cleanSiteSelection(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if strings.EqualFold(v, autoSignInAllSitesToken) {
			return []string{autoSignInAllSitesToken}
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// LoadAutoSignInConfig reads persisted ToolAutoSignIn config (with default fallback).
func (s *Service) LoadAutoSignInConfig(ctx context.Context) AutoSignInConfig {
	cfg := defaultAutoSignInConfig()
	if s.store == nil {
		return cfg
	}
	if raw, ok, err := s.store.GetSetting(ctx, SettingAutoSignInConfig); err == nil && ok && strings.TrimSpace(raw) != "" {
		var saved AutoSignInConfig
		if json.Unmarshal([]byte(raw), &saved) == nil {
			return normalizeAutoSignInConfig(saved)
		}
	}
	return normalizeAutoSignInConfig(cfg)
}

// SaveAutoSignInConfig validates and persists ToolAutoSignIn and triggers scheduler recalculation.
func (s *Service) SaveAutoSignInConfig(ctx context.Context, cfg AutoSignInConfig) (AutoSignInConfig, error) {
	cfg = normalizeAutoSignInConfig(cfg)
	switch cfg.ScheduleMode {
	case "cron":
		if _, err := cron.ParseStandard(cfg.Cron); err != nil {
			return cfg, fmt.Errorf("无效的 5 位 Cron 表达式: %w", err)
		}
	case "interval":
		if _, _, _, err := parseIntervalExpr(cfg.IntervalExpr); err != nil {
			return cfg, err
		}
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return cfg, err
	}
	if err := s.store.SetSetting(ctx, SettingAutoSignInConfig, string(b)); err != nil {
		return cfg, err
	}
	s.mu.Lock()
	cb := s.rescheduleFn
	s.mu.Unlock()
	if cb != nil {
		cb("site_signin")
	}
	return cfg, nil
}

func parseIntervalExpr(expr string) (hours float64, startHour int, endHour int, err error) {
	raw := strings.TrimSpace(expr)
	if raw == "" {
		return 0, 0, 24, fmt.Errorf("间隔表达式不能为空")
	}
	parts := strings.Split(raw, "/")
	hours, err = strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil || hours <= 0 || hours > 24 {
		return 0, 0, 24, fmt.Errorf("间隔小时数无效（需在 0.1 ~ 24 之间）")
	}
	startHour, endHour = 0, 24
	if len(parts) == 2 {
		window := strings.Split(strings.TrimSpace(parts[1]), "-")
		if len(window) != 2 {
			return 0, 0, 24, fmt.Errorf("时段格式应为 起始-结束，例如 2.3/9-23")
		}
		sh, e1 := strconv.Atoi(strings.TrimSpace(window[0]))
		eh, e2 := strconv.Atoi(strings.TrimSpace(window[1]))
		if e1 != nil || e2 != nil || sh < 0 || eh > 24 || sh >= eh {
			return 0, 0, 24, fmt.Errorf("时段范围无效（需满足 0 <= 起始 < 结束 <= 24）")
		}
		startHour, endHour = sh, eh
	} else if len(parts) > 2 {
		return 0, 0, 24, fmt.Errorf("间隔表达式格式错误，例如 2.3/9-23 或 6")
	}
	return hours, startHour, endHour, nil
}

func (s *Service) getOrCreateRandomSchedule(ctx context.Context, now time.Time) []time.Time {
	today := now.Format("2006-01-02")
	loc := now.Location()
	if s.store != nil {
		if raw, ok, err := s.store.GetSetting(ctx, SettingAutoSignInRandomSchedule); err == nil && ok && strings.TrimSpace(raw) != "" {
			var saved persistedRandomSchedule
			if json.Unmarshal([]byte(raw), &saved) == nil && saved.Date == today && len(saved.Times) > 0 {
				pts := make([]time.Time, 0, len(saved.Times))
				for _, pt := range saved.Times {
					if pt.Hour >= 0 && pt.Hour <= 23 && pt.Minute >= 0 && pt.Minute <= 59 {
						pts = append(pts, time.Date(now.Year(), now.Month(), now.Day(), pt.Hour, pt.Minute, 0, 0, loc))
					}
				}
				if len(pts) > 0 {
					sort.Slice(pts, func(i, j int) bool { return pts[i].Before(pts[j]) })
					return pts
				}
			}
		}
	}

	// Generate 2 persisted random points in 09:00-23:00 with >= 2h separation.
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	firstMin := 9*60 + rng.Intn(5*60) // 09:00 .. 13:59
	secondMin := firstMin + 120 + rng.Intn(300)
	if secondMin >= 23*60 {
		secondMin = 22*60 + rng.Intn(55)
	}
	pts := []randomSchedulePoint{
		{Hour: firstMin / 60, Minute: firstMin % 60},
		{Hour: secondMin / 60, Minute: secondMin % 60},
	}
	sort.Slice(pts, func(i, j int) bool {
		return pts[i].Hour*60+pts[i].Minute < pts[j].Hour*60+pts[j].Minute
	})
	if s.store != nil {
		if b, err := json.Marshal(persistedRandomSchedule{Date: today, Times: pts}); err == nil {
			_ = s.store.SetSetting(ctx, SettingAutoSignInRandomSchedule, string(b))
		}
	}
	out := make([]time.Time, 0, len(pts))
	for _, pt := range pts {
		out = append(out, time.Date(now.Year(), now.Month(), now.Day(), pt.Hour, pt.Minute, 0, 0, loc))
	}
	return out
}

// NextAutoSignInRun computes the next scheduled signin time for random, cron, or interval mode.
func (s *Service) NextAutoSignInRun(ctx context.Context, now time.Time) time.Time {
	cfg := s.LoadAutoSignInConfig(ctx)
	if !cfg.Enabled {
		return time.Time{}
	}
	switch cfg.ScheduleMode {
	case "cron":
		if sched, err := cron.ParseStandard(cfg.Cron); err == nil {
			return sched.Next(now)
		}
		return now.Add(12 * time.Hour)
	case "interval":
		hours, startH, endH, err := parseIntervalExpr(cfg.IntervalExpr)
		if err != nil {
			return now.Add(12 * time.Hour)
		}
		step := time.Duration(hours * float64(time.Hour))
		if step < 10*time.Minute {
			step = 10 * time.Minute
		}
		candidate := now.Add(step)
		if startH == 0 && endH == 24 {
			return candidate
		}
		loc := now.Location()
		winStart := time.Date(candidate.Year(), candidate.Month(), candidate.Day(), startH, 0, 0, 0, loc)
		winEnd := time.Date(candidate.Year(), candidate.Month(), candidate.Day(), endH, 0, 0, 0, loc)
		if candidate.Before(winStart) {
			return winStart
		}
		if !candidate.Before(winEnd) {
			tomorrow := candidate.AddDate(0, 0, 1)
			return time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), startH, 0, 0, 0, loc)
		}
		return candidate
	default: // random
		pts := s.getOrCreateRandomSchedule(ctx, now)
		for _, t := range pts {
			if t.After(now) {
				return t
			}
		}
		tomorrow := now.AddDate(0, 0, 1)
		return time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 9, 15, 0, 0, now.Location())
	}
}

// LoadSignInHistory returns up to 14 days of persisted signin/login history sorted newest first.
func (s *Service) LoadSignInHistory(ctx context.Context) []SignInHistoryRecord {
	if s.store == nil {
		return []SignInHistoryRecord{}
	}
	raw, ok, err := s.store.GetSetting(ctx, SettingAutoSignInHistory)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return []SignInHistoryRecord{}
	}
	var list []SignInHistoryRecord
	if json.Unmarshal([]byte(raw), &list) != nil {
		return []SignInHistoryRecord{}
	}
	cutoff := time.Now().AddDate(0, 0, -(autoSignInHistoryDays - 1)).Format("2006-01-02")
	out := make([]SignInHistoryRecord, 0, len(list))
	for _, r := range list {
		if r.Date >= cutoff {
			out = append(out, r)
		}
	}
	return out
}

func (s *Service) upsertSignInHistory(ctx context.Context, records []SignInHistoryRecord) {
	if s.store == nil || len(records) == 0 {
		return
	}
	s.signinMu.Lock()
	defer s.signinMu.Unlock()

	existing := s.LoadSignInHistory(ctx)
	byKey := make(map[string]SignInHistoryRecord, len(existing)+len(records))
	keyOf := func(r SignInHistoryRecord) string {
		return r.Date + "|" + r.SiteID + "|" + r.Mode
	}
	for _, r := range existing {
		byKey[keyOf(r)] = r
	}
	for _, r := range records {
		byKey[keyOf(r)] = r
	}
	merged := make([]SignInHistoryRecord, 0, len(byKey))
	for _, r := range byKey {
		merged = append(merged, r)
	}
	sort.Slice(merged, func(i, j int) bool {
		if merged[i].Date != merged[j].Date {
			return merged[i].Date > merged[j].Date
		}
		if merged[i].Time != merged[j].Time {
			return merged[i].Time > merged[j].Time
		}
		return merged[i].SiteName < merged[j].SiteName
	})
	if len(merged) > 1000 {
		merged = merged[:1000]
	}
	if b, err := json.Marshal(merged); err == nil {
		_ = s.store.SetSetting(ctx, SettingAutoSignInHistory, string(b))
	}
}

// ClearTodaySignInCache removes today's history records so the next run executes all selected sites freshly.
func (s *Service) ClearTodaySignInCache(ctx context.Context) int {
	if s.store == nil {
		return 0
	}
	s.signinMu.Lock()
	defer s.signinMu.Unlock()

	today := time.Now().Format("2006-01-02")
	existing := s.LoadSignInHistory(ctx)
	kept := make([]SignInHistoryRecord, 0, len(existing))
	removed := 0
	for _, r := range existing {
		if r.Date == today {
			removed++
			continue
		}
		kept = append(kept, r)
	}
	if b, err := json.Marshal(kept); err == nil {
		_ = s.store.SetSetting(ctx, SettingAutoSignInHistory, string(b))
	}
	return removed
}
