package subscribe

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/mpcore"
)

var (
	// Matches explicit multi-season ranges such as S01-S05, S1~S5, and abbreviated S01-05 (when no episode is parsed).
	reMultiSeasonS      = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])S0?(\d{1,2})[\s._]*[-~][\s._]*S0?(\d{1,2})(?:[^a-z0-9]|$)`)
	reMultiSeasonShort  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])S0?(\d{1,2})[\s._]*[-~][\s._]*0?(\d{1,2})(?:[^a-z0-9]|$)`)
	reMultiSeasonWord   = regexp.MustCompile(`(?i)\bSeasons?[\s._]*(\d{1,2})[\s._]*[-~][\s._]*(\d{1,2})\b`)
	reMultiSeasonCN     = regexp.MustCompile(`第[\s._]*(\d{1,2})[\s._]*[-~到至][\s._]*(\d{1,2})[\s._]*季`)
	reCompleteSeriesEN  = regexp.MustCompile(`(?i)\bComplete[\s._-]+Series\b`)
	reCompleteSeasonsCN = regexp.MustCompile(`全\s*(?:[2-9]|[1-9]\d|[二三四五六七八九十]+)\s*季`)
	reSpecialSeasonZero = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])S00(?:E\d{1,3})?(?:[^a-z0-9]|$)`)
)

func (s *Service) registerSubCancel(subID string, cancel context.CancelFunc) func() {
	id := strings.TrimSpace(subID)
	if id == "" || cancel == nil {
		return func() {}
	}
	seq := s.nextCancelSeq.Add(1)
	s.activeMu.Lock()
	if s.activeCancels == nil {
		s.activeCancels = map[string]map[uint64]context.CancelFunc{}
	}
	if s.activeCancels[id] == nil {
		s.activeCancels[id] = map[uint64]context.CancelFunc{}
	}
	s.activeCancels[id][seq] = cancel
	s.activeMu.Unlock()

	return func() {
		s.activeMu.Lock()
		if m := s.activeCancels[id]; m != nil {
			delete(m, seq)
			if len(m) == 0 {
				delete(s.activeCancels, id)
			}
		}
		s.activeMu.Unlock()
	}
}

func (s *Service) cancelActiveSearches(subID string) {
	id := strings.TrimSpace(subID)
	if id == "" {
		return
	}
	s.activeMu.Lock()
	var cancels []context.CancelFunc
	if m := s.activeCancels[id]; m != nil {
		cancels = make([]context.CancelFunc, 0, len(m))
		for _, fn := range m {
			cancels = append(cancels, fn)
		}
		delete(s.activeCancels, id)
	}
	s.activeMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

// isSubAllowedToPush verifies context liveness and current DB state right before pushing
// a torrent to any downloader. Deleted or sleeping/paused ("S") subscriptions never push.
// When requireActive is true (all background/auto triggers), only active ("R") subs push.
func (s *Service) isSubAllowedToPush(ctx context.Context, subID string, requireActive bool) bool {
	if ctx.Err() != nil {
		return false
	}
	id := strings.TrimSpace(subID)
	if s.store == nil || id == "" {
		return true
	}
	fresh, err := s.GetByID(ctx, id)
	if err != nil {
		return false
	}
	if fresh.State == "S" {
		return false
	}
	if requireActive && fresh.State != "R" {
		return false
	}
	return true
}

func (s *Service) isAutoSearchModeDisabled(ctx context.Context) bool {
	mode := strings.ToLower(s.readSettingString(ctx, "SUBSCRIBE_MODE", "spider"))
	return mode == "off" || mode == "disabled" || mode == "manual"
}

// matchesSubscribedSeason enforces strict single-season matching for TV subscriptions.
// It rejects wrong seasons (including S00 specials) AND cross-season complete boxsets
// (e.g. S01-S05 / S01-05 for an S01 sub) using both WASM metadata and title-pattern checks.
func matchesSubscribedSeason(sub Subscription, meta mpcore.MetaResult, hasMeta bool, title string) bool {
	if sub.Type != "电视剧" || sub.Season <= 0 {
		return true
	}
	hasParsedEpisode := false
	if hasMeta {
		if meta.BeginEpisode != nil && *meta.BeginEpisode > 0 {
			hasParsedEpisode = true
		}
		if meta.BeginSeason != nil && *meta.BeginSeason >= 0 && int(*meta.BeginSeason) != sub.Season {
			return false
		}
		if meta.EndSeason != nil && *meta.EndSeason >= 0 && int(*meta.EndSeason) != sub.Season {
			return false
		}
	}
	if reSpecialSeasonZero.MatchString(title) {
		return false
	}
	if hasMultiSeasonPackTitle(title, hasParsedEpisode) {
		return false
	}
	return true
}

func hasMultiSeasonPackTitle(title string, hasParsedEpisode bool) bool {
	t := strings.TrimSpace(title)
	if t == "" {
		return false
	}
	patterns := []*regexp.Regexp{reMultiSeasonS, reMultiSeasonWord, reMultiSeasonCN}
	if !hasParsedEpisode {
		patterns = append(patterns, reMultiSeasonShort)
	}
	for _, re := range patterns {
		for _, m := range re.FindAllStringSubmatch(t, -1) {
			if len(m) >= 3 {
				start, err1 := strconv.Atoi(m[1])
				end, err2 := strconv.Atoi(m[2])
				if err1 == nil && err2 == nil && end > start && end <= 50 {
					return true
				}
			}
		}
	}
	return reCompleteSeriesEN.MatchString(t) || reCompleteSeasonsCN.MatchString(t)
}
