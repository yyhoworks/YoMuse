package downloader

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

func (s *Service) loadSiteDirectory(ctx context.Context) ([]SiteDirectoryEntry, error) {
	if s.siteProvider == nil {
		return []SiteDirectoryEntry{}, nil
	}
	entries, err := s.siteProvider.ListDirectoryEntries(ctx)
	if err != nil {
		return []SiteDirectoryEntry{}, err
	}
	if entries == nil {
		return []SiteDirectoryEntry{}, nil
	}
	return entries, nil
}

func (s *Service) handleButlerStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pol := s.LoadAutoCleanPolicy(ctx)
	sites, _ := s.loadSiteDirectory(ctx)
	dbSiteRules := s.loadSiteTableHRRules(ctx)
	_, warnings := s.compileHRConfig(pol, dbSiteRules)
	if warnings == nil {
		warnings = []string{}
	}
	wl := s.loadWatchlist(ctx)
	history := s.loadCleanHistory(ctx)
	lastRun := s.loadLastRun(ctx)
	_, _, _, cfgErr := s.config(ctx)

	resp := ButlerStatusResponse{
		Version:      butlerCompatVersion,
		Policy:       pol,
		Warnings:     warnings,
		LastRun:      lastRun,
		Watchlist:    wl,
		CleanHistory: history,
		Stats:        computeButlerStats(pol, wl, history, lastRun, sites),
		Sites:        sites,
		QBConnected:  cfgErr == nil,
	}
	httpx.OK(w, resp)
}

func (s *Service) decodeOptionalPolicy(r *http.Request, fallback AutoCleanPolicy) (AutoCleanPolicy, error) {
	if r.Body == nil {
		return fallback, nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	if err != nil {
		return fallback, err
	}
	if strings.TrimSpace(string(raw)) == "" || strings.TrimSpace(string(raw)) == "{}" {
		return fallback, nil
	}
	pol := fallback
	if err := json.Unmarshal(raw, &pol); err != nil {
		return fallback, err
	}
	return NormalizeAutoCleanPolicy(pol), nil
}

func (s *Service) handleButlerDryRun(w http.ResponseWriter, r *http.Request) {
	pol, err := s.decodeOptionalPolicy(r, s.LoadAutoCleanPolicy(r.Context()))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的演练策略参数")
		return
	}
	pol.DryRun = true
	rep, err := s.RunAutoClean(r.Context(), pol)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OK(w, rep)
}

func (s *Service) handleButlerRun(w http.ResponseWriter, r *http.Request) {
	pol, err := s.decodeOptionalPolicy(r, s.LoadAutoCleanPolicy(r.Context()))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的清理策略参数")
		return
	}
	pol.DryRun = false
	rep, err := s.RunAutoClean(r.Context(), pol)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OK(w, rep)
}

func (s *Service) handleButlerRefreshSiteCache(w http.ResponseWriter, r *http.Request) {
	s.ClearSiteVerifyCache()
	pol := s.LoadAutoCleanPolicy(r.Context())
	pol.DryRun = true
	rep, err := s.RunAutoClean(r.Context(), pol)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.OK(w, rep)
}
