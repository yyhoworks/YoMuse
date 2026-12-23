package subscribe

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/yyhoworks/YoMuse/internal/indexer"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
)

const maxTVPushPerCycle = 20

var fallbackEpRangeRe = regexp.MustCompile(`(?i)\bS(\d{1,2})E(\d{1,3})(?:-E?(\d{1,3}))?\b`)

// SyncLackEpisodesOnTransfer decrements / recalculates lack_episode for matching active/pending
// subscriptions whenever a media file is organized into the library, closing the Subscribe Guard v2 loop.
func (s *Service) SyncLackEpisodesOnTransfer(ctx context.Context, tmdbID int, mediaType string, season, episode int, title string) int {
	if s.store == nil {
		return 0
	}
	subs, err := s.List(ctx)
	if err != nil || len(subs) == 0 {
		return 0
	}
	normTitle := normalizeMatchKey(title)
	updated := 0
	for _, sub := range subs {
		if sub.State != "R" && sub.State != "P" {
			continue
		}
		if !subscriptionMatchesTransfer(sub, tmdbID, mediaType, season, normTitle) {
			continue
		}
		if s.reconcileOneSubscription(ctx, sub, episode) {
			updated++
		}
	}
	return updated
}

// ReconcileAllLackEpisodes refreshes lack_episode across all active/pending subscriptions from
// transfer_history so Subscribe Guard v2 always sees accurate completion counts.
func (s *Service) ReconcileAllLackEpisodes(ctx context.Context) int {
	if s.store == nil {
		return 0
	}
	subs, err := s.List(ctx)
	if err != nil || len(subs) == 0 {
		return 0
	}
	updated := 0
	for _, sub := range subs {
		if sub.State != "R" && sub.State != "P" {
			continue
		}
		if s.reconcileOneSubscription(ctx, sub, 0) {
			updated++
		}
	}
	return updated
}

func subscriptionMatchesTransfer(sub Subscription, tmdbID int, mediaType string, season int, normTitle string) bool {
	if mediaType != "" && sub.Type != "" && sub.Type != mediaType {
		return false
	}
	if tmdbID > 0 && sub.TmdbID > 0 {
		if sub.TmdbID != tmdbID {
			return false
		}
		if sub.Type == "电视剧" && sub.Season > 0 && season > 0 && sub.Season != season {
			return false
		}
		return true
	}
	if normTitle == "" {
		return false
	}
	if normalizeMatchKey(sub.Name) != normTitle {
		return false
	}
	if sub.Type == "电视剧" && sub.Season > 0 && season > 0 && sub.Season != season {
		return false
	}
	return true
}

func (s *Service) reconcileOneSubscription(ctx context.Context, sub Subscription, justTransferredEp int) bool {
	if sub.Type == "电影" {
		var cnt int
		if sub.TmdbID > 0 {
			_ = s.store.DB().QueryRowContext(ctx,
				`SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND tmdb_id = ?`,
				sub.TmdbID,
			).Scan(&cnt)
		} else if strings.TrimSpace(sub.Name) != "" {
			_ = s.store.DB().QueryRowContext(ctx,
				`SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND lower(title) = lower(?)`,
				strings.TrimSpace(sub.Name),
			).Scan(&cnt)
		}
		if cnt <= 0 {
			return false
		}
		newState := sub.State
		if sub.BestVersion == 0 {
			newState = "S"
		}
		if sub.LackEpisode == 0 && newState == sub.State {
			return false
		}
		_, err := s.store.DB().ExecContext(ctx,
			`UPDATE subscriptions SET lack_episode = 0, state = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
			newState, sub.ID,
		)
		if err == nil && newState == "S" && sub.State != "S" {
			s.emitGuardEvent(ctx, "subscribe.completed", map[string]any{
				"sub_id":  sub.ID,
				"name":    sub.Name,
				"type":    sub.Type,
				"tmdb_id": sub.TmdbID,
				"reason":  "电影已整理入库自动完成",
			})
		}
		return err == nil
	}

	// TV subscription: recount distinct transferred episodes in transfer_history.
	minEp := 1
	if sub.StartEpisode > 1 {
		minEp = sub.StartEpisode
	}
	var distinctEps int
	if sub.TmdbID > 0 {
		_ = s.store.DB().QueryRowContext(ctx,
			`SELECT COUNT(DISTINCT episode) FROM transfer_history WHERE status = 1 AND episode >= ? AND tmdb_id = ? AND (? = 0 OR season = ?)`,
			minEp, sub.TmdbID, sub.Season, sub.Season,
		).Scan(&distinctEps)
	} else if strings.TrimSpace(sub.Name) != "" {
		_ = s.store.DB().QueryRowContext(ctx,
			`SELECT COUNT(DISTINCT episode) FROM transfer_history WHERE status = 1 AND episode >= ? AND lower(title) = lower(?) AND (? = 0 OR season = ?)`,
			minEp, strings.TrimSpace(sub.Name), sub.Season, sub.Season,
		).Scan(&distinctEps)
	}

	// Only monotonically decrease lack_episode when transfer_history proves newly collected episodes.
	// Episodes may already exist in Emby/Plex without transfer_history rows, so never increase lack_episode.
	if distinctEps <= 0 && justTransferredEp <= 0 {
		return false
	}
	targetCount := sub.TargetEpisodeCount()
	var newLack int
	switch {
	case targetCount > 0 && distinctEps > 0:
		newLack = targetCount - distinctEps
		if newLack < 0 {
			newLack = 0
		}
	case justTransferredEp > 0 && sub.LackEpisode > 0:
		newLack = sub.LackEpisode - 1
	default:
		return false
	}
	if newLack >= sub.LackEpisode {
		return false
	}
	_, err := s.store.DB().ExecContext(ctx,
		`UPDATE subscriptions SET lack_episode = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		newLack, sub.ID,
	)
	return err == nil
}

// selectNonOverlappingBatch chooses up to maxPush non-overlapping candidates for a single search/RSS cycle.
// Movies pick at most 1 best candidate; TV subscriptions can push multiple distinct missing episodes in one cycle,
// while preventing overlapping single-episode / full-season duplicate pushes.
func (s *Service) selectNonOverlappingBatch(ctx context.Context, sub Subscription, candidates []indexer.SearchResult, maxPush int) []indexer.SearchResult {
	if len(candidates) == 0 {
		return nil
	}
	if sub.Type != "电视剧" {
		return candidates[:1]
	}
	if maxPush <= 0 {
		maxPush = maxTVPushPerCycle
	}

	var metas []mpcore.MetaResult
	if s.indexer != nil {
		if pool := s.indexer.Pool(); pool != nil {
			items := make([]mpcore.MetaItem, len(candidates))
			for i, c := range candidates {
				items[i] = mpcore.MetaItem{Title: c.Title, Subtitle: c.Description}
			}
			metas, _ = pool.ParseMetaBatch(ctx, items)
		}
	}

	picked := make([]indexer.SearchResult, 0, min(len(candidates), maxPush))
	pickedEps := map[int]bool{}

	for i, cand := range candidates {
		var eps []int
		if i < len(metas) {
			eps = metaEpisodes(metas[i])
		}
		if len(eps) == 0 {
			eps = fallbackExtractEpisodes(cand.Title)
		}
		isFullPack := len(eps) == 0 || (sub.TotalEpisode > 0 && len(eps) >= sub.TotalEpisode)
		if isFullPack {
			if len(picked) == 0 {
				return []indexer.SearchResult{cand}
			}
			continue
		}
		if anyEpisodeCollected(eps, pickedEps) {
			continue
		}
		picked = append(picked, cand)
		for _, ep := range eps {
			pickedEps[ep] = true
		}
		if len(picked) >= maxPush {
			break
		}
		if sub.LackEpisode > 0 && len(pickedEps) >= sub.LackEpisode {
			break
		}
	}
	return picked
}

func anyEpisodeCollected(eps []int, collected map[int]bool) bool {
	for _, ep := range eps {
		if collected[ep] {
			return true
		}
	}
	return false
}

func fallbackExtractEpisodes(title string) []int {
	m := fallbackEpRangeRe.FindStringSubmatch(title)
	if len(m) < 3 {
		return nil
	}
	start, err := strconv.Atoi(m[2])
	if err != nil || start <= 0 {
		return nil
	}
	end := start
	if len(m) >= 4 && m[3] != "" {
		if e, eerr := strconv.Atoi(m[3]); eerr == nil && e >= start && e-start <= 200 {
			end = e
		}
	}
	out := make([]int, 0, end-start+1)
	for ep := start; ep <= end; ep++ {
		out = append(out, ep)
	}
	return out
}

// containsBoundedTitle checks whether rawTitle contains needle on word/separator boundaries
// so short titles (like "Up" or "风") do not false-match inside longer unrelated words.
func containsBoundedTitle(rawTitle, needle string) bool {
	hay := strings.ToLower(strings.TrimSpace(rawTitle))
	sub := strings.ToLower(strings.TrimSpace(needle))
	if hay == "" || sub == "" {
		return false
	}
	hr := []rune(hay)
	sr := []rune(sub)
	if len(sr) > len(hr) {
		return false
	}
	isWordChar := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	}
	for i := 0; i <= len(hr)-len(sr); i++ {
		matched := true
		for j := 0; j < len(sr); j++ {
			if hr[i+j] != sr[j] {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		leftOK := i == 0 || !isWordChar(hr[i-1])
		rightOK := i+len(sr) == len(hr) || !isWordChar(hr[i+len(sr)])
		if leftOK && rightOK {
			return true
		}
	}
	return false
}
