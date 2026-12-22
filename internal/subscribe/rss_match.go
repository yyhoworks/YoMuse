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
		var matched []indexer.SearchResult
		for i, item := range items {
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
				Category:   sub.Type,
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
	appendSetting := func(key string) {
		if s.store == nil {
			return
		}
		raw, ok, _ := s.store.GetSetting(ctx, key)
		raw = strings.TrimSpace(raw)
		if !ok || raw == "" {
			return
		}
		var list []string
		if json.Unmarshal([]byte(raw), &list) == nil {
			for _, r := range list {
				t := strings.TrimSpace(r)
				if t == "" {
					continue
				}
				if isPrioritySortKey(t) {
					sortKeys = append(sortKeys, strings.ToLower(t))
				} else {
					filterRules = append(filterRules, t)
				}
			}
			return
		}
		if isPrioritySortKey(raw) {
			sortKeys = append(sortKeys, strings.ToLower(raw))
		} else {
			filterRules = append(filterRules, raw)
		}
	}
	appendSetting("SubscribeFilterRules")
	appendSetting("TorrentsPriority")
	if f := strings.TrimSpace(sub.Filter); f != "" {
		filterRules = append([]string{f}, filterRules...)
	}
	return filterRules, sortKeys
}

func (s *Service) filterAndSortCandidates(ctx context.Context, sub Subscription, items []indexer.SearchResult) ([]indexer.SearchResult, error) {
	filterRules, sortKeys := s.composePriorityRules(ctx, sub)
	out := items
	if len(filterRules) > 0 {
		filtered, err := s.indexer.FilterWithWASM(ctx, items, filterRules)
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
	target := normalizeMatchKey(sub.Name)
	if target == "" {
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
			if norm == target {
				return true
			}
		}
		if parsedAny {
			// WASM parsed a clean media name and it did not match — reject instead of loose substring match.
			return false
		}
	}
	if containsBoundedTitle(item.Title, sub.Name) {
		return true
	}
	if len([]rune(target)) >= 4 {
		titleNorm := normalizeMatchKey(item.Title)
		return strings.Contains(titleNorm, target)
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
