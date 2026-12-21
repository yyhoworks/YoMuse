package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const recentTagProtectTTL = 5 * time.Minute

type qbTrackerItem struct {
	URL string `json:"url"`
}

// ListTorrentTrackers queries /api/v2/torrents/trackers for full multi-tracker URLs.
func (s *Service) ListTorrentTrackers(ctx context.Context, hash string) ([]string, error) {
	host, err := s.ensureAuth(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+"/api/v2/torrents/trackers?hash="+url.QueryEscape(strings.TrimSpace(hash)), nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		s.mu.Lock()
		s.authed = false
		s.mu.Unlock()
		return nil, errors.New("qBittorrent 认证过期")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qBittorrent trackers HTTP %d", resp.StatusCode)
	}
	var items []qbTrackerItem
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&items); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		u := strings.TrimSpace(it.URL)
		if u != "" && !strings.HasPrefix(u, "**") {
			out = append(out, u)
		}
	}
	return out, nil
}

// AddTorrentTags attaches tags to one or more qBittorrent torrents and records recent tag protection.
func (s *Service) AddTorrentTags(ctx context.Context, hashes, tags []string) error {
	cleanTags := dedupStringsCI(tags)
	if len(hashes) == 0 || len(cleanTags) == 0 {
		return nil
	}
	s.tagOpsMu.Lock()
	defer s.tagOpsMu.Unlock()
	_, _, err := s.postForm(ctx, "/api/v2/torrents/addTags", url.Values{
		"hashes": {strings.Join(hashes, "|")},
		"tags":   {strings.Join(cleanTags, ",")},
	})
	if err == nil {
		s.markRecentTagsUnlocked(cleanTags, time.Now())
	}
	return err
}

// ListAllTags returns all global tags currently registered in qBittorrent.
func (s *Service) ListAllTags(ctx context.Context) ([]string, error) {
	host, err := s.ensureAuth(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+"/api/v2/torrents/tags", nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		s.mu.Lock()
		s.authed = false
		s.mu.Unlock()
		return nil, errors.New("qBittorrent 认证过期")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qBittorrent tags HTTP %d", resp.StatusCode)
	}
	var out []string
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteGlobalTags removes orphaned global tags from qBittorrent.
func (s *Service) DeleteGlobalTags(ctx context.Context, tags []string) error {
	clean := dedupStringsCI(tags)
	if len(clean) == 0 {
		return nil
	}
	_, _, err := s.postForm(ctx, "/api/v2/torrents/deleteTags", url.Values{
		"tags": {strings.Join(clean, ",")},
	})
	return err
}

func (s *Service) markRecentTagsUnlocked(tags []string, now time.Time) {
	if s.recentTags == nil {
		s.recentTags = map[string]time.Time{}
	}
	cutoff := now.Add(-recentTagProtectTTL)
	for k, ts := range s.recentTags {
		if ts.Before(cutoff) {
			delete(s.recentTags, k)
		}
	}
	for _, t := range tags {
		if v := strings.TrimSpace(t); v != "" {
			s.recentTags[v] = now
		}
	}
}

func (s *Service) activeRecentTagsUnlocked(now time.Time) []string {
	if len(s.recentTags) == 0 {
		return nil
	}
	cutoff := now.Add(-recentTagProtectTTL)
	var out []string
	for k, ts := range s.recentTags {
		if ts.Before(cutoff) {
			delete(s.recentTags, k)
			continue
		}
		out = append(out, k)
	}
	return out
}

// extractTorrentTrackers collects tracker URLs & hostnames from torrent.tracker, magnet_uri, and optional RPC.
func (s *Service) extractTorrentTrackers(ctx context.Context, tr Torrent, fetchAll bool) (urls, hosts []string, hasValidHost, rpcFailed bool) {
	seenURLs := map[string]bool{}
	seenHosts := map[string]bool{}
	add := func(raw string) {
		text := strings.TrimSpace(raw)
		if text == "" || strings.HasPrefix(text, "**") {
			return
		}
		kl := strings.ToLower(text)
		if !seenURLs[kl] {
			seenURLs[kl] = true
			urls = append(urls, text)
		}
		if h := ExtractHostname(text); h != "" && !seenHosts[h] {
			seenHosts[h] = true
			hosts = append(hosts, h)
		}
	}

	add(tr.Tracker)
	if strings.TrimSpace(tr.MagnetURI) != "" {
		if u, err := url.Parse(tr.MagnetURI); err == nil {
			for _, trVal := range u.Query()["tr"] {
				add(trVal)
			}
		}
	}
	if fetchAll && strings.TrimSpace(tr.Hash) != "" {
		extra, err := s.ListTorrentTrackers(ctx, tr.Hash)
		if err != nil {
			rpcFailed = true
		} else {
			for _, u := range extra {
				add(u)
			}
		}
	}
	return urls, hosts, len(hosts) > 0, rpcFailed
}

type siteNameIndex struct {
	byDomain map[string]string
	failed   bool
}

func buildSiteNameIndex(entries []SiteDirectoryEntry, loadErr error) siteNameIndex {
	if loadErr != nil {
		return siteNameIndex{failed: true}
	}
	idx := siteNameIndex{byDomain: make(map[string]string, len(entries)*2)}
	for _, e := range entries {
		name := strings.TrimSpace(e.Name)
		if name == "" {
			continue
		}
		if d := ExtractHostname(e.Domain); d != "" {
			idx.byDomain[d] = name
		}
		if u := ExtractHostname(e.URL); u != "" {
			idx.byDomain[u] = name
		}
	}
	return idx
}

func (idx siteNameIndex) resolveAll(hosts []string, siteDomain string) ([]string, bool) {
	if idx.failed {
		return nil, true
	}
	var out []string
	seen := map[string]bool{}
	tryHost := func(h string) {
		for _, cand := range DomainLookupCandidates(h) {
			if name, ok := idx.byDomain[cand]; ok && !seen[strings.ToLower(name)] {
				seen[strings.ToLower(name)] = true
				out = append(out, name)
				return
			}
		}
	}
	if strings.TrimSpace(siteDomain) != "" {
		tryHost(siteDomain)
	}
	for _, h := range hosts {
		tryHost(h)
	}
	return out, false
}

// cleanupUnusedTags safely prunes orphaned qBittorrent global tags using double-read under tagOpsMu.
func (s *Service) cleanupUnusedTags(
	ctx context.Context,
	dryRun bool,
	pol AutoCleanPolicy,
	hrCfg HRConfig,
	hrRecords map[string]HRRecord,
) ([]string, error) {
	protectedBase := append([]string{}, pol.ExcludeTags...)
	protectedBase = append(protectedBase, hrCfg.Tags...)
	protectedBase = append(protectedBase, pol.ManagedTags...)
	protectedBase = append(protectedBase, pol.ExtraHRTags...)
	for _, rec := range hrRecords {
		if sn := strings.TrimSpace(rec.SiteName); sn != "" {
			protectedBase = append(protectedBase, FormatSiteTag(sn, pol.SiteTagPrefix), sn)
		}
	}

	s.tagOpsMu.Lock()
	defer s.tagOpsMu.Unlock()

	allTags, err := s.ListAllTags(ctx)
	if err != nil || len(allTags) == 0 {
		return nil, err
	}
	freshTorrents, err := s.ListTorrents(ctx)
	if err != nil || len(freshTorrents) == 0 {
		// Fail-closed: never delete global tags if torrent re-read failed or returned empty unexpectedly.
		return nil, err
	}

	var usedTags []string
	for _, tr := range freshTorrents {
		if tr.TagsMissing {
			log.Printf("qb butler: torrent %s missing tags field on re-read, skipping unused tag cleanup", tr.Hash)
			return nil, nil
		}
		for _, tok := range splitCSVTokens(tr.Tags) {
			usedTags = append(usedTags, tok)
		}
	}

	protected := append(protectedBase, s.activeRecentTagsUnlocked(time.Now())...)
	unused := ComputeUnusedTags(allTags, usedTags, protected)
	if len(unused) == 0 || dryRun {
		return unused, nil
	}
	if err := s.DeleteGlobalTags(ctx, unused); err != nil {
		return nil, err
	}
	log.Printf("qb butler: removed %d unused global tags: %s", len(unused), strings.Join(unused, ", "))
	return unused, nil
}

// buildPushTorrentTags resolves qBittorrent tags and category directly from the unified QB 任务管家 policy.
func buildPushTorrentTags(pol AutoCleanPolicy, category, siteTag, mediaTag string, isHR bool) ([]string, string) {
	pol = NormalizeAutoCleanPolicy(pol)
	var tags []string
	seen := map[string]bool{}
	addTag := func(raw string) {
		for _, part := range strings.Split(raw, ",") {
			t := strings.TrimSpace(part)
			if t == "" {
				continue
			}
			key := strings.ToLower(t)
			if !seen[key] {
				seen[key] = true
				tags = append(tags, t)
			}
		}
	}
	addTag(pol.BaseTag)
	if pol.SiteTagEnabled && strings.TrimSpace(siteTag) != "" {
		addTag(FormatSiteTag(siteTag, pol.SiteTagPrefix))
	}
	if boolPtrVal(pol.AddMediaTag, true) {
		addTag(mediaTag)
	}
	if isHR && boolPtrVal(pol.HRAutoTag, true) {
		primaryHR := strings.TrimSpace(pol.HRTag)
		if len(pol.HRTags) > 0 && strings.TrimSpace(pol.HRTags[0]) != "" {
			primaryHR = strings.TrimSpace(pol.HRTags[0])
		}
		if primaryHR == "" {
			primaryHR = "H&R"
		}
		addTag(primaryHR)
	}
	outCategory := ""
	if boolPtrVal(pol.SetCategory, true) {
		outCategory = strings.TrimSpace(category)
	}
	return tags, outCategory
}

func (s *Service) siteHasGlobalHR(ctx context.Context, siteName string) bool {
	if s.store == nil || strings.TrimSpace(siteName) == "" {
		return false
	}
	var hrHours int
	var minRatio float64
	err := s.store.DB().QueryRowContext(
		ctx,
		`SELECT hr_hours, min_ratio FROM sites WHERE LOWER(name) = LOWER(?) LIMIT 1`,
		strings.TrimSpace(siteName),
	).Scan(&hrHours, &minRatio)
	return err == nil && (hrHours > 0 || minRatio > 0)
}
