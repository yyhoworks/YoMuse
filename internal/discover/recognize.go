package discover

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// CreditPerson holds one director or actor entry translated 1:1 from MP3 TmdbScraper NFO schema.
type CreditPerson struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Role        string `json:"role,omitempty"`
	ProfilePath string `json:"profile_path,omitempty"`
}

// RecognizedMedia holds scored TMDB (with optional Douban/LLM fallback) metadata for transfer & scraping.
type RecognizedMedia struct {
	TmdbID           int            `json:"tmdb_id"`
	Title            string         `json:"title"`
	OriginalTitle    string         `json:"original_title,omitempty"`
	Year             string         `json:"year,omitempty"`
	ReleaseDate      string         `json:"release_date,omitempty"`
	MediaType        string         `json:"type"` // "电影" | "电视剧"
	Overview         string         `json:"overview,omitempty"`
	PosterPath       string         `json:"poster_path,omitempty"`
	BackdropPath     string         `json:"backdrop_path,omitempty"`
	VoteAverage      float64        `json:"vote_average,omitempty"`
	Runtime          int            `json:"runtime,omitempty"`
	GenreIDs         []int          `json:"genre_ids,omitempty"`
	Genres           []string       `json:"genres,omitempty"`
	Studios          []string       `json:"studios,omitempty"`
	OriginCountries  []string       `json:"origin_countries,omitempty"`
	OriginalLanguage string         `json:"original_language,omitempty"`
	IMDbID           string         `json:"imdb_id,omitempty"`
	Directors        []CreditPerson `json:"directors,omitempty"`
	Actors           []CreditPerson `json:"actors,omitempty"`
	MatchedBy        string         `json:"matched_by,omitempty"` // "tmdb_id" | "tmdb" | "douban+tmdb" | "llm+tmdb"
}

type cachedRecognized struct {
	val     RecognizedMedia
	found   bool
	expires time.Time
}

const recogCacheTTL = 30 * time.Minute

func normalizeCompareTitle(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ScoreMediaCard ranks a TMDB search hit against parsed title, English title, year, and media type.
func ScoreMediaCard(card MediaCard, queryTitle, enTitle, queryYear, queryType string) float64 {
	if card.TmdbID <= 0 {
		return -1000
	}
	score := 0.0
	normCardTitle := normalizeCompareTitle(card.Title)
	normCardOrig := normalizeCompareTitle(card.OriginalTitle)

	bestTitleScore := 0.0
	for _, rawQ := range []string{queryTitle, enTitle} {
		nq := normalizeCompareTitle(rawQ)
		if nq == "" {
			continue
		}
		switch {
		case nq == normCardTitle || (normCardOrig != "" && nq == normCardOrig):
			if bestTitleScore < 100 {
				bestTitleScore = 100
			}
		case (normCardTitle != "" && (strings.HasPrefix(normCardTitle, nq) || strings.HasPrefix(nq, normCardTitle))) ||
			(normCardOrig != "" && (strings.HasPrefix(normCardOrig, nq) || strings.HasPrefix(nq, normCardOrig))):
			if bestTitleScore < 55 {
				bestTitleScore = 55
			}
		case (normCardTitle != "" && (strings.Contains(normCardTitle, nq) || strings.Contains(nq, normCardTitle))) ||
			(normCardOrig != "" && (strings.Contains(normCardOrig, nq) || strings.Contains(nq, normCardOrig))):
			if bestTitleScore < 28 {
				bestTitleScore = 28
			}
		}
	}
	score += bestTitleScore

	qYear := strings.TrimSpace(queryYear)
	cYear := strings.TrimSpace(card.Year)
	if len(qYear) == 4 && len(cYear) == 4 {
		qy, err1 := strconv.Atoi(qYear)
		cy, err2 := strconv.Atoi(cYear)
		if err1 == nil && err2 == nil {
			diff := qy - cy
			if diff < 0 {
				diff = -diff
			}
			switch {
			case diff == 0:
				score += 40
			case diff == 1:
				score += 15
			case diff <= 2:
				score += 5
			default:
				score -= 25
			}
		}
	}

	qt := canonicalMediaType(queryType)
	ct := canonicalMediaType(card.Type)
	if qt != "" && ct != "" {
		if qt == ct {
			score += 25
		} else {
			score -= 20
		}
	}

	if card.VoteAverage > 0 {
		v := card.VoteAverage
		if v > 10 {
			v = 10
		}
		score += v * 0.5
	}
	return score
}

func canonicalMediaType(mt string) string {
	switch strings.ToLower(strings.TrimSpace(mt)) {
	case "电影", "movie":
		return "电影"
	case "电视剧", "tv", "series":
		return "电视剧"
	default:
		return ""
	}
}

func pickBestMediaCard(cards []MediaCard, queryTitle, enTitle, queryYear, queryType string) (MediaCard, float64, bool) {
	if len(cards) == 0 {
		return MediaCard{}, 0, false
	}
	bestIdx := -1
	bestScore := -1e9
	for i, c := range cards {
		sc := ScoreMediaCard(c, queryTitle, enTitle, queryYear, queryType)
		if sc > bestScore {
			bestScore = sc
			bestIdx = i
		}
	}
	if bestIdx < 0 || bestScore < 10 {
		return MediaCard{}, bestScore, false
	}
	return cards[bestIdx], bestScore, true
}

func (s *Service) fetchTMDBDetailRecognized(ctx context.Context, mediaType string, tmdbID int, matchedBy string) (RecognizedMedia, error) {
	if tmdbID <= 0 {
		return RecognizedMedia{}, fmt.Errorf("invalid tmdb id")
	}
	mt := canonicalMediaType(mediaType)
	ep := fmt.Sprintf("/movie/%d", tmdbID)
	if mt == "电视剧" {
		ep = fmt.Sprintf("/tv/%d", tmdbID)
	}
	raw, err := s.tmdbGet(ctx, ep, map[string][]string{"append_to_response": {"external_ids,credits"}})
	if err != nil && mt == "" {
		// Try TV if movie failed when mediaType was ambiguous.
		ep = fmt.Sprintf("/tv/%d", tmdbID)
		raw, err = s.tmdbGet(ctx, ep, map[string][]string{"append_to_response": {"external_ids,credits"}})
		if err == nil {
			mt = "电视剧"
		}
	}
	if err != nil {
		return RecognizedMedia{}, err
	}
	if mt == "" {
		if _, hasName := raw["name"]; hasName {
			mt = "电视剧"
		} else {
			mt = "电影"
		}
	}

	rec := RecognizedMedia{
		TmdbID:    tmdbID,
		MediaType: mt,
		MatchedBy: matchedBy,
	}
	rec.Title, _ = raw["title"].(string)
	rec.OriginalTitle, _ = raw["original_title"].(string)
	date, _ := raw["release_date"].(string)
	if rec.Title == "" {
		rec.Title, _ = raw["name"].(string)
		rec.OriginalTitle, _ = raw["original_name"].(string)
		date, _ = raw["first_air_date"].(string)
	}
	if len(date) >= 4 {
		rec.Year = date[:4]
		rec.ReleaseDate = date
	}
	if rt, ok := raw["runtime"].(float64); ok && int(rt) > 0 {
		rec.Runtime = int(rt)
	} else if epRts, ok := raw["episode_run_time"].([]any); ok && len(epRts) > 0 {
		if rt, ok := epRts[0].(float64); ok && int(rt) > 0 {
			rec.Runtime = int(rt)
		}
	}
	rec.Overview, _ = raw["overview"].(string)
	rec.VoteAverage, _ = raw["vote_average"].(float64)
	rec.OriginalLanguage, _ = raw["original_language"].(string)
	if p, _ := raw["poster_path"].(string); p != "" {
		if !strings.HasPrefix(p, "http") {
			p = "https://image.tmdb.org/t/p/w500" + p
		}
		rec.PosterPath = p
	}
	if bp, _ := raw["backdrop_path"].(string); bp != "" {
		if !strings.HasPrefix(bp, "http") {
			bp = "https://image.tmdb.org/t/p/w1280" + bp
		}
		rec.BackdropPath = bp
	}

	if genres, ok := raw["genres"].([]any); ok {
		for _, g := range genres {
			if gm, ok := g.(map[string]any); ok {
				if idF, ok := gm["id"].(float64); ok && int(idF) > 0 {
					rec.GenreIDs = append(rec.GenreIDs, int(idF))
				}
				if name, _ := gm["name"].(string); strings.TrimSpace(name) != "" {
					rec.Genres = append(rec.Genres, strings.TrimSpace(name))
				}
			}
		}
	}
	if comps, ok := raw["production_companies"].([]any); ok {
		for _, c := range comps {
			if cm, ok := c.(map[string]any); ok {
				if name, _ := cm["name"].(string); strings.TrimSpace(name) != "" {
					rec.Studios = append(rec.Studios, strings.TrimSpace(name))
				}
			}
		}
	}
	if credits, ok := raw["credits"].(map[string]any); ok {
		if crew, ok := credits["crew"].([]any); ok {
			for _, item := range crew {
				cm, ok := item.(map[string]any)
				if !ok {
					continue
				}
				job, _ := cm["job"].(string)
				dept, _ := cm["known_for_department"].(string)
				if job == "Director" || dept == "Directing" {
					idF, _ := cm["id"].(float64)
					name, _ := cm["name"].(string)
					if name != "" && len(rec.Directors) < 5 {
						rec.Directors = append(rec.Directors, CreditPerson{ID: int(idF), Name: name})
					}
				}
			}
		}
		if cast, ok := credits["cast"].([]any); ok {
			for _, item := range cast {
				cm, ok := item.(map[string]any)
				if !ok {
					continue
				}
				idF, _ := cm["id"].(float64)
				name, _ := cm["name"].(string)
				role, _ := cm["character"].(string)
				prof, _ := cm["profile_path"].(string)
				if prof != "" && !strings.HasPrefix(prof, "http") {
					prof = "https://image.tmdb.org/t/p/w500" + prof
				}
				if name != "" && len(rec.Actors) < 12 {
					rec.Actors = append(rec.Actors, CreditPerson{ID: int(idF), Name: name, Role: role, ProfilePath: prof})
				}
			}
		}
	}
	countrySeen := map[string]bool{}
	addCountry := func(code string) {
		c := strings.ToUpper(strings.TrimSpace(code))
		if c != "" && !countrySeen[c] {
			countrySeen[c] = true
			rec.OriginCountries = append(rec.OriginCountries, c)
		}
	}
	if oc, ok := raw["origin_country"].([]any); ok {
		for _, item := range oc {
			if s, ok := item.(string); ok {
				addCountry(s)
			}
		}
	}
	if pc, ok := raw["production_countries"].([]any); ok {
		for _, item := range pc {
			if m, ok := item.(map[string]any); ok {
				if code, _ := m["iso_3166_1"].(string); code != "" {
					addCountry(code)
				}
			}
		}
	}

	if imdb, _ := raw["imdb_id"].(string); strings.TrimSpace(imdb) != "" {
		rec.IMDbID = strings.TrimSpace(imdb)
	} else if ext, ok := raw["external_ids"].(map[string]any); ok {
		if imdb, _ := ext["imdb_id"].(string); strings.TrimSpace(imdb) != "" {
			rec.IMDbID = strings.TrimSpace(imdb)
		}
	}
	return rec, nil
}

// RecognizeMedia resolves a raw filename/title using scored TMDB search + optional LLM fallback,
// enriched with full TMDB detail metadata (genres, countries, language, overview, poster, IMDb).
func (s *Service) RecognizeMedia(ctx context.Context, rawTitle, hintTitle, hintEN, hintYear, hintType string, hintTmdbID int) (RecognizedMedia, error) {
	qTitle := strings.TrimSpace(hintTitle)
	if qTitle == "" {
		qTitle = strings.TrimSpace(hintEN)
	}
	if qTitle == "" {
		qTitle = strings.TrimSpace(rawTitle)
	}
	cacheKey := fmt.Sprintf("%d|%s|%s|%s|%s",
		hintTmdbID,
		normalizeCompareTitle(qTitle),
		normalizeCompareTitle(hintEN),
		strings.TrimSpace(hintYear),
		canonicalMediaType(hintType),
	)
	if hit, found, ok := s.getRecogCache(cacheKey); ok {
		if !found {
			return RecognizedMedia{}, fmt.Errorf("未识别到匹配的 TMDB 条目")
		}
		return hit, nil
	}

	// 1. Direct TMDB ID from filename tag ({[tmdbid=12345]}).
	if hintTmdbID > 0 {
		if rec, err := s.fetchTMDBDetailRecognized(ctx, hintType, hintTmdbID, "tmdb_id"); err == nil && rec.TmdbID > 0 {
			s.setRecogCache(cacheKey, rec, true)
			return rec, nil
		}
	}

	searchAndPick := func(title, en, year, mt string) (MediaCard, bool) {
		if strings.TrimSpace(title) == "" {
			return MediaCard{}, false
		}
		cards, err := s.SearchTMDB(ctx, title, year, mt)
		if err == nil && len(cards) > 0 {
			if best, _, ok := pickBestMediaCard(cards, title, en, year, mt); ok {
				return best, true
			}
		}
		if year != "" {
			if cardsNoYear, err := s.SearchTMDB(ctx, title, "", mt); err == nil && len(cardsNoYear) > 0 {
				if best, _, ok := pickBestMediaCard(cardsNoYear, title, en, year, mt); ok {
					return best, true
				}
			}
		}
		if en != "" && !strings.EqualFold(en, title) {
			if enCards, err := s.SearchTMDB(ctx, en, year, mt); err == nil && len(enCards) > 0 {
				if best, _, ok := pickBestMediaCard(enCards, title, en, year, mt); ok {
					return best, true
				}
			}
		}
		return MediaCard{}, false
	}

	// 2. Scored TMDB lookup using WASM-parsed hints.
	if best, ok := searchAndPick(qTitle, strings.TrimSpace(hintEN), strings.TrimSpace(hintYear), hintType); ok {
		rec, err := s.fetchTMDBDetailRecognized(ctx, best.Type, best.TmdbID, "tmdb")
		if err != nil {
			rec = cardToRecognized(best, "tmdb")
		}
		s.setRecogCache(cacheKey, rec, true)
		return rec, nil
	}

	// 3. LLM fallback when rule + TMDB failed, followed by TMDB detail / re-search.
	if s.llmFallFn != nil && strings.TrimSpace(rawTitle) != "" {
		if llmTitle, llmYear, llmTmdbID, err := s.llmFallFn(ctx, rawTitle); err == nil {
			if llmTmdbID > 0 {
				if rec, derr := s.fetchTMDBDetailRecognized(ctx, hintType, llmTmdbID, "llm+tmdb"); derr == nil && rec.TmdbID > 0 {
					s.setRecogCache(cacheKey, rec, true)
					return rec, nil
				}
			}
			if strings.TrimSpace(llmTitle) != "" {
				if best, ok := searchAndPick(llmTitle, "", llmYear, hintType); ok {
					rec, derr := s.fetchTMDBDetailRecognized(ctx, best.Type, best.TmdbID, "llm+tmdb")
					if derr != nil {
						rec = cardToRecognized(best, "llm+tmdb")
					}
					s.setRecogCache(cacheKey, rec, true)
					return rec, nil
				}
			}
		}
	}

	s.setRecogCache(cacheKey, RecognizedMedia{}, false)
	return RecognizedMedia{}, fmt.Errorf("未识别到匹配的 TMDB 条目")
}

// LookupAltTitles fetches the original title and IMDb ID for a TMDB item (used to enrich subscription searches).
func (s *Service) LookupAltTitles(ctx context.Context, mediaType string, tmdbID int) (string, string) {
	if tmdbID <= 0 {
		return "", ""
	}
	rec, err := s.RecognizeMedia(ctx, "", "", "", "", mediaType, tmdbID)
	if err != nil {
		return "", ""
	}
	return rec.OriginalTitle, rec.IMDbID
}

func cardToRecognized(c MediaCard, matchedBy string) RecognizedMedia {
	return RecognizedMedia{
		TmdbID:        c.TmdbID,
		Title:         c.Title,
		OriginalTitle: c.OriginalTitle,
		Year:          c.Year,
		MediaType:     c.Type,
		Overview:      c.Overview,
		PosterPath:    c.PosterPath,
		BackdropPath:  c.BackdropPath,
		VoteAverage:   c.VoteAverage,
		MatchedBy:     matchedBy,
	}
}

func (s *Service) getRecogCache(key string) (RecognizedMedia, bool, bool) {
	s.recogMu.RLock()
	ent, ok := s.recogCache[key]
	s.recogMu.RUnlock()
	if !ok || time.Now().After(ent.expires) {
		return RecognizedMedia{}, false, false
	}
	return ent.val, ent.found, true
}

func (s *Service) setRecogCache(key string, val RecognizedMedia, found bool) {
	ttl := recogCacheTTL
	if !found {
		ttl = 2 * time.Minute
	}
	s.recogMu.Lock()
	if s.recogCache == nil {
		s.recogCache = map[string]cachedRecognized{}
	}
	if len(s.recogCache) > 1000 {
		now := time.Now()
		for k, v := range s.recogCache {
			if now.After(v.expires) {
				delete(s.recogCache, k)
			}
		}
	}
	s.recogCache[key] = cachedRecognized{val: val, found: found, expires: time.Now().Add(ttl)}
	s.recogMu.Unlock()
}
