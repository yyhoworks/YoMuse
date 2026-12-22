package transfer

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
)

// CategoryMeta carries real TMDB metadata (never filename guesses) for MoviePilot category.yaml matching.
type CategoryMeta struct {
	GenreIDs         []int
	OriginCountries  []string
	OriginalLanguage string
	Year             string
	Haystack         string // lowercase title + filename + downloader category (ONLY used for keywords)
}

type yamlSubCategory struct {
	name  string
	rules map[string][]string
}

// resolveSecondaryCategory resolves the target subcategory folder from explicit rule, category.yaml,
// Classification keyword rules, or downloader category.
func (s *Service) resolveSecondaryCategory(ctx context.Context, rule DirectoryRule, mediaType, title, srcPath, qbCategory string, meta CategoryMeta) string {
	if !rule.CategoryDir {
		return ""
	}
	if c := sanitizeSegment(rule.Category); c != "" {
		return c
	}
	if meta.Haystack == "" {
		meta.Haystack = strings.ToLower(title + " " + filepath.Base(srcPath) + " " + qbCategory)
	}
	if rawYAML, ok, _ := s.store.GetSetting(ctx, "category.yaml"); ok && strings.TrimSpace(rawYAML) != "" {
		if matched := matchCategoryYAML(rawYAML, mediaType, meta); matched != "" {
			return matched
		}
	}
	if rawCls, ok, _ := s.store.GetSetting(ctx, "Classification"); ok && strings.TrimSpace(rawCls) != "" {
		var rules []struct {
			Name      string `json:"name"`
			Category  string `json:"category"`
			MediaType string `json:"media_type"`
			Keywords  string `json:"keywords"`
		}
		if json.Unmarshal([]byte(rawCls), &rules) == nil {
			for _, cr := range rules {
				if cr.MediaType != "" && mediaType != "" && cr.MediaType != mediaType {
					continue
				}
				for _, kw := range strings.Split(cr.Keywords, ",") {
					kw = strings.ToLower(strings.TrimSpace(kw))
					if kw != "" && strings.Contains(meta.Haystack, kw) {
						cat := cr.Category
						if cat == "" {
							cat = cr.Name
						}
						return sanitizeSegment(cat)
					}
				}
			}
		}
	}
	if cat := sanitizeSegment(qbCategory); cat != "" && cat != mediaType {
		return cat
	}
	return ""
}

// matchCategoryYAML implements MoviePilot category.yaml semantics strictly:
//   - All keys within a subcategory rule are ANDed; comma-separated values within a key are ORed.
//   - genre_ids matches ONLY TMDB integer genre IDs (never substring on filenames, preventing 2160p -> genre 16).
//   - origin_country and original_language match ONLY exact TMDB ISO codes.
//   - release_year matches exact year or YYYY-YYYY range.
//   - keywords matches case-insensitively against meta.Haystack.
//   - Empty catch-all subcategories (e.g. "其他:") are evaluated after specific rules.
func matchCategoryYAML(raw, mediaType string, meta CategoryMeta) string {
	isTV := mediaType == "电视剧" || strings.EqualFold(mediaType, "tv")
	isMovie := mediaType == "电影" || strings.EqualFold(mediaType, "movie")

	var subs []yamlSubCategory
	section := ""
	currentIdx := -1

	for _, rawLine := range strings.Split(raw, "\n") {
		if idx := strings.Index(rawLine, "#"); idx >= 0 {
			rawLine = rawLine[:idx]
		}
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		indent := len(rawLine) - len(strings.TrimLeft(rawLine, " \t"))
		if indent == 0 && strings.HasSuffix(trimmed, ":") {
			section = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(trimmed, ":")))
			currentIdx = -1
			continue
		}
		if (section == "movie" && isTV) || (section == "tv" && isMovie) {
			continue
		}
		if section != "movie" && section != "tv" {
			continue
		}
		if indent > 0 && strings.HasSuffix(trimmed, ":") {
			subName := strings.Trim(strings.TrimSpace(strings.TrimSuffix(trimmed, ":")), "'\"")
			if subName != "" {
				subs = append(subs, yamlSubCategory{
					name:  subName,
					rules: map[string][]string{},
				})
				currentIdx = len(subs) - 1
			}
			continue
		}
		if currentIdx >= 0 && strings.Contains(trimmed, ":") {
			parts := strings.SplitN(trimmed, ":", 2)
			key := strings.ToLower(strings.TrimSpace(parts[0]))
			rawVal := strings.Trim(strings.TrimSpace(parts[1]), "'\"[]")
			if rawVal == "" {
				continue
			}
			tokens := make([]string, 0, 4)
			for _, tok := range strings.Split(rawVal, ",") {
				t := strings.Trim(strings.TrimSpace(tok), "'\"")
				if t != "" {
					tokens = append(tokens, t)
				}
			}
			if len(tokens) > 0 {
				subs[currentIdx].rules[key] = append(subs[currentIdx].rules[key], tokens...)
			}
		}
	}

	var fallback string
	for _, sc := range subs {
		if len(sc.rules) == 0 {
			if fallback == "" {
				fallback = sanitizeSegment(sc.name)
			}
			continue
		}
		if evalYAMLSubCategory(sc.rules, meta) {
			return sanitizeSegment(sc.name)
		}
	}
	return fallback
}

func evalYAMLSubCategory(rules map[string][]string, meta CategoryMeta) bool {
	for key, tokens := range rules {
		switch key {
		case "genre_ids":
			if !matchGenreIDs(tokens, meta.GenreIDs) {
				return false
			}
		case "origin_country":
			if !matchExactCI(tokens, meta.OriginCountries) {
				return false
			}
		case "original_language":
			if meta.OriginalLanguage == "" || !matchExactCI(tokens, []string{meta.OriginalLanguage}) {
				return false
			}
		case "release_year":
			if !matchYearRange(tokens, meta.Year) {
				return false
			}
		case "keywords":
			if !matchKeywords(tokens, meta.Haystack) {
				return false
			}
		default:
			// Fail closed on unknown/typo keys rather than matching every item unconditionally.
			return false
		}
	}
	return true
}

func matchGenreIDs(tokens []string, genreIDs []int) bool {
	if len(genreIDs) == 0 {
		return false
	}
	have := make(map[int]bool, len(genreIDs))
	for _, id := range genreIDs {
		have[id] = true
	}
	for _, tok := range tokens {
		id, err := strconv.Atoi(strings.TrimSpace(tok))
		if err == nil && have[id] {
			return true
		}
	}
	return false
}

func matchExactCI(tokens, values []string) bool {
	if len(values) == 0 {
		return false
	}
	for _, tok := range tokens {
		for _, v := range values {
			if strings.EqualFold(strings.TrimSpace(tok), strings.TrimSpace(v)) {
				return true
			}
		}
	}
	return false
}

func matchYearRange(tokens []string, yearStr string) bool {
	y, err := strconv.Atoi(strings.TrimSpace(yearStr))
	if err != nil || y < 1900 {
		return false
	}
	for _, tok := range tokens {
		t := strings.TrimSpace(tok)
		if strings.Contains(t, "-") {
			parts := strings.SplitN(t, "-", 2)
			lo, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
			hi, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
			if err1 == nil && err2 == nil && y >= lo && y <= hi {
				return true
			}
		} else if exact, err := strconv.Atoi(t); err == nil && y == exact {
			return true
		}
	}
	return false
}

func matchKeywords(tokens []string, haystack string) bool {
	low := strings.ToLower(haystack)
	for _, tok := range tokens {
		t := strings.ToLower(strings.TrimSpace(tok))
		if t != "" && strings.Contains(low, t) {
			return true
		}
	}
	return false
}
