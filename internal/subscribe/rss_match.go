package subscribe

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/indexer"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
)

// RunRSSMatchCycle polls direct RSS feeds, parses metadata via WASM, matches against active
// subscriptions with global priority/filter rules, deduplicates, and pushes matched torrents to qBittorrent.
func (s *Service) RunRSSMatchCycle(ctx context.Context) (int, error) {
	pushed, _, err := s.RunRSSMatchCycleOnce(ctx)
	return pushed, err
}

// RunRSSMatchCycleOnce executes a single non-overlapping RSS match cycle.
// Concurrent callers return skipped=true immediately instead of duplicating fetches and torrent pushes.
func (s *Service) RunRSSMatchCycleOnce(ctx context.Context) (int, bool, error) {
	if !s.rssRunning.CompareAndSwap(false, true) {
		return 0, true, nil
	}
	defer s.rssRunning.Store(false)

	s.rssMu.Lock()
	defer s.rssMu.Unlock()

	pushed, err := s.runRSSMatchCycleLocked(ctx)
	return pushed, false, err
}

func (s *Service) runRSSMatchCycleLocked(ctx context.Context) (int, error) {
	if s.indexer == nil {
		return 0, nil
	}
	subs, err := s.List(ctx)
	if err != nil {
		return 0, err
	}
	activeSubs := make([]Subscription, 0, len(subs))
	for _, sub := range subs {
		if sub.State == "R" {
			activeSubs = append(activeSubs, sub)
		}
	}
	if len(activeSubs) == 0 {
		return 0, nil
	}

	items, err := s.indexer.FetchDirectRSS(ctx)
	if err != nil || len(items) == 0 {
		return 0, err
	}

	var metas []mpcore.MetaResult
	if pool := s.indexer.Pool(); pool != nil {
		batch := make([]mpcore.MetaItem, len(items))
		for i, it := range items {
			batch[i] = mpcore.MetaItem{Title: it.Title, Subtitle: it.Description}
		}
		metas, _ = pool.ParseMetaBatch(ctx, batch)
	}

	pushed := 0
	var firstErr error
	for _, sub := range activeSubs {
		allowedSites := buildAllowedSiteSet(sub.SiteIDStrings())
		var matched []indexer.SearchResult
		for i, item := range items {
			if len(allowedSites) > 0 && !siteMatchesAllowedSet(allowedSites, item.SiteID, item.SiteName) {
				continue
			}
			var meta mpcore.MetaResult
			hasMeta := i < len(metas)
			if hasMeta {
				meta = metas[i]
			}
			if !matchesSubscriptionRSS(sub, item, meta, hasMeta) {
				continue
			}
			if s.isRSSSeen(ctx, sub.ID, item) {
				continue
			}
			matched = append(matched, item)
		}
		if len(matched) == 0 {
			continue
		}

		filtered, ferr := s.filterAndSortCandidates(ctx, sub, matched)
		if ferr != nil {
			s.emitLog("WARN", "RSS 订阅「"+formatSubDisplayName(sub)+"」过滤失败（返回 0 条）: "+ferr.Error())
			if firstErr == nil {
				firstErr = ferr
			}
			continue
		}
		matched = filtered

		candidates := s.filterBySeasonAndDuplicates(ctx, sub, matched)
		if len(candidates) == 0 || s.dl == nil {
			continue
		}

		batch := s.selectNonOverlappingBatch(ctx, sub, candidates, maxTVPushPerCycle)
		pushCategory := firstNonEmpty(sub.MediaCategory, sub.Type)
		for _, cand := range batch {
			targetURL := firstNonEmpty(cand.Enclosure, cand.PageURL)
			if targetURL == "" {
				continue
			}
			if err := s.dl.AddTorrentWithMeta(ctx, downloader.TorrentAddInput{
				TorrentURL: targetURL,
				PageURL:    cand.PageURL,
				Title:      cand.Title,
				SavePath:   sub.SavePath,
				Category:   pushCategory,
				Downloader: sub.Downloader,
				SiteTag:    cand.SiteName,
				MediaTag:   sub.Type,
				IsHR:       cand.HitAndRun,
			}); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				break
			}
			s.markRSSSeen(ctx, sub.ID, cand)
			s.recordSubmittedTorrent(ctx, sub.ID, cand.Title, targetURL)
			pushed++
		}
	}
	return pushed, firstErr
}

func buildAllowedSiteSet(ids []string) map[string]bool {
	if len(ids) == 0 {
		return nil
	}
	set := make(map[string]bool, len(ids)*2)
	for _, raw := range ids {
		low := strings.ToLower(strings.TrimSpace(raw))
		if low == "" {
			continue
		}
		set[low] = true
		if strings.HasPrefix(low, "mp3-site-") {
			set[strings.TrimPrefix(low, "mp3-site-")] = true
		} else {
			set["mp3-site-"+low] = true
		}
	}
	return set
}

func siteMatchesAllowedSet(allowed map[string]bool, siteID, siteName string) bool {
	if len(allowed) == 0 {
		return true
	}
	if id := strings.ToLower(strings.TrimSpace(siteID)); id != "" && allowed[id] {
		return true
	}
	if name := strings.ToLower(strings.TrimSpace(siteName)); name != "" && allowed[name] {
		return true
	}
	return false
}

// isPrioritySortKey identifies UI TorrentsPriority ordering keys (which sort candidates
// rather than acting as WASM filter rule expressions).
func isPrioritySortKey(token string) bool {
	switch strings.ToLower(strings.TrimSpace(token)) {
	case "site", "torrent", "seeder", "upload", "size", "pubdate", "release_group":
		return true
	default:
		return false
	}
}

func (s *Service) composePriorityRules(ctx context.Context, sub Subscription) (filterRules []string, sortKeys []string) {
	readRuleList := func(key string) (rules []string, sorts []string, found bool) {
		if s.store == nil {
			return nil, nil, false
		}
		raw, ok, _ := s.store.GetSetting(ctx, key)
		raw = strings.TrimSpace(raw)
		if !ok || raw == "" || raw == "[]" || raw == "null" {
			return nil, nil, false
		}
		var list []string
		if json.Unmarshal([]byte(raw), &list) == nil {
			for _, r := range list {
				t := strings.TrimSpace(r)
				if t == "" {
					continue
				}
				if isPrioritySortKey(t) {
					sorts = append(sorts, strings.ToLower(t))
				} else {
					rules = append(rules, t)
				}
			}
			return rules, sorts, len(rules) > 0 || len(sorts) > 0
		}
		if isPrioritySortKey(raw) {
			return nil, []string{strings.ToLower(raw)}, true
		}
		return []string{raw}, nil, true
	}
	appendFirstNonEmpty := func(keys ...string) bool {
		for _, key := range keys {
			rules, sorts, found := readRuleList(key)
			if found {
				filterRules = append(filterRules, rules...)
				sortKeys = append(sortKeys, sorts...)
				return true
			}
		}
		return false
	}

	if len(sub.FilterGroups) > 0 {
		for _, g := range sub.FilterGroups {
			if t := strings.TrimSpace(g); t != "" {
				filterRules = append(filterRules, t)
			}
		}
	} else if sub.BestVersion == 1 {
		if !appendFirstNonEmpty("BestVersionFilterRuleGroups", "BestVersionFilterRules") {
			appendFirstNonEmpty("SubscribeFilterRuleGroups", "SubscribeFilterRules")
		}
	} else {
		appendFirstNonEmpty("SubscribeFilterRuleGroups", "SubscribeFilterRules")
	}

	appendFirstNonEmpty("TorrentsPriority")
	if f := strings.TrimSpace(sub.Filter); f != "" {
		filterRules = append([]string{f}, filterRules...)
	}
	return filterRules, sortKeys
}

func (s *Service) filterAndSortCandidates(ctx context.Context, sub Subscription, items []indexer.SearchResult) ([]indexer.SearchResult, error) {
	out := make([]indexer.SearchResult, 0, len(items))
	for _, it := range items {
		if matchesSubscriptionConstraints(sub, it.Title, it.Description) {
			out = append(out, it)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	filterRules, sortKeys := s.composePriorityRules(ctx, sub)
	if len(filterRules) > 0 {
		filtered, err := s.indexer.FilterWithWASM(ctx, out, filterRules)
		if err != nil {
			return nil, err
		}
		out = filtered
	}
	if len(sortKeys) > 0 && len(out) > 1 {
		sorted := append([]indexer.SearchResult(nil), out...)
		sort.SliceStable(sorted, func(i, j int) bool {
			return compareByPriorityKeys(sorted[i], sorted[j], sortKeys)
		})
		out = sorted
	}
	return out, nil
}

func compareByPriorityKeys(a, b indexer.SearchResult, keys []string) bool {
	for _, k := range keys {
		switch k {
		case "seeder":
			if a.Seeders != b.Seeders {
				return a.Seeders > b.Seeders
			}
		case "upload":
			if a.DownloadVolume != b.DownloadVolume {
				return a.DownloadVolume < b.DownloadVolume
			}
		case "size", "torrent":
			if a.Size != b.Size {
				return a.Size > b.Size
			}
		case "site":
			if a.SiteName != b.SiteName {
				return a.SiteName < b.SiteName
			}
		}
	}
	return false
}

func matchesSubscriptionRSS(sub Subscription, item indexer.SearchResult, meta mpcore.MetaResult, hasMeta bool) bool {
	targets := make([]string, 0, 2)
	if t := normalizeMatchKey(sub.Name); t != "" {
		targets = append(targets, t)
	}
	if kw := normalizeMatchKey(sub.Keyword); kw != "" && (len(targets) == 0 || kw != targets[0]) {
		targets = append(targets, kw)
	}
	if len(targets) == 0 {
		return false
	}
	matchesTarget := func(norm string) bool {
		for _, t := range targets {
			if norm == t {
				return true
			}
		}
		return false
	}
	if hasMeta {
		if sub.TmdbID > 0 && meta.TMDBID != nil && int(*meta.TMDBID) == sub.TmdbID {
			if sub.Type == "电视剧" && sub.Season > 0 && meta.BeginSeason != nil && int(*meta.BeginSeason) != sub.Season {
				return false
			}
			return true
		}
		if sub.Year != "" && meta.Year != "" && sub.Year != meta.Year {
			return false
		}
		if sub.Type == "电视剧" && sub.Season > 0 && meta.BeginSeason != nil && int(*meta.BeginSeason) != sub.Season {
			return false
		}
		parsedAny := false
		for _, candidateName := range []string{meta.CNName, meta.ENName, meta.OriginalName} {
			norm := normalizeMatchKey(candidateName)
			if norm == "" {
				continue
			}
			parsedAny = true
			if matchesTarget(norm) {
				return true
			}
		}
		if parsedAny {
			// WASM parsed a clean media name and it did not match — reject instead of loose substring match.
			return false
		}
	}
	cleanedTitle := applySubscriptionCustomWords(item.Title, sub.CustomWords)
	if containsBoundedTitle(cleanedTitle, sub.Name) || (strings.TrimSpace(sub.Keyword) != "" && containsBoundedTitle(cleanedTitle, sub.Keyword)) {
		return true
	}
	titleNorm := normalizeMatchKey(cleanedTitle)
	for _, t := range targets {
		if len([]rune(t)) >= 4 && strings.Contains(titleNorm, t) {
			return true
		}
	}
	return false
}

func rssSeenKey(subID string, item indexer.SearchResult) string {
	idPart := firstNonEmpty(item.Enclosure, item.PageURL, item.Title)
	return subID + "::" + strings.TrimSpace(idPart)
}

func (s *Service) isRSSSeen(ctx context.Context, subID string, item indexer.SearchResult) bool {
	if s.store == nil {
		return false
	}
	var exists int
	err := s.store.DB().QueryRowContext(ctx, `SELECT 1 FROM rss_seen WHERE item_key = ? LIMIT 1`, rssSeenKey(subID, item)).Scan(&exists)
	return err == nil && exists == 1
}

func (s *Service) markRSSSeen(ctx context.Context, subID string, item indexer.SearchResult) {
	if s.store == nil {
		return
	}
	_, _ = s.store.DB().ExecContext(ctx, `
		INSERT INTO rss_seen(item_key, sub_id, seen_at) VALUES (?, ?, ?)
		ON CONFLICT(item_key) DO NOTHING
	`, rssSeenKey(subID, item), subID, time.Now().Unix())
}

func normalizeMatchKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
