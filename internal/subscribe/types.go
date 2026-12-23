package subscribe

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type subscriptionExtra struct {
	Keyword            string   `json:"keyword,omitempty"`
	Include            string   `json:"include,omitempty"`
	Exclude            string   `json:"exclude,omitempty"`
	Quality            string   `json:"quality,omitempty"`
	Resolution         string   `json:"resolution,omitempty"`
	Effect             string   `json:"effect,omitempty"`
	Sites              []any    `json:"sites,omitempty"`
	Downloader         string   `json:"downloader,omitempty"`
	SearchIMDbID       int      `json:"search_imdbid,omitempty"`
	CustomWords        string   `json:"custom_words,omitempty"`
	MediaCategory      string   `json:"media_category,omitempty"`
	FilterGroups       []string `json:"filter_groups,omitempty"`
	EpisodeGroup       string   `json:"episode_group,omitempty"`
	StartEpisode       int      `json:"start_episode,omitempty"`
	ManualTotalEpisode int      `json:"manual_total_episode,omitempty"`
	BestVersionFull    int      `json:"best_version_full,omitempty"`
	SearchInterval     *int     `json:"search_interval,omitempty"`
	EpisodeFormat      string   `json:"episode_format,omitempty"`
}

func (s Subscription) encodeExtra() string {
	ex := subscriptionExtra{
		Keyword:            strings.TrimSpace(s.Keyword),
		Include:            strings.TrimSpace(s.Include),
		Exclude:            strings.TrimSpace(s.Exclude),
		Quality:            strings.TrimSpace(s.Quality),
		Resolution:         strings.TrimSpace(s.Resolution),
		Effect:             strings.TrimSpace(s.Effect),
		Sites:              normalizeSiteList(s.Sites),
		Downloader:         strings.TrimSpace(s.Downloader),
		SearchIMDbID:       s.SearchIMDbID,
		CustomWords:        strings.TrimSpace(s.CustomWords),
		MediaCategory:      strings.TrimSpace(s.MediaCategory),
		FilterGroups:       normalizeStringSlice(s.FilterGroups),
		EpisodeGroup:       strings.TrimSpace(s.EpisodeGroup),
		StartEpisode:       s.StartEpisode,
		ManualTotalEpisode: s.ManualTotalEpisode,
		BestVersionFull:    s.BestVersionFull,
		SearchInterval:     s.SearchInterval,
		EpisodeFormat:      strings.TrimSpace(s.EpisodeFormat),
	}
	b, err := json.Marshal(ex)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func (s *Subscription) applyExtraJSON(raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" {
		return
	}
	var ex subscriptionExtra
	if json.Unmarshal([]byte(raw), &ex) != nil {
		return
	}
	s.Keyword = ex.Keyword
	s.Include = ex.Include
	s.Exclude = ex.Exclude
	s.Quality = ex.Quality
	s.Resolution = ex.Resolution
	s.Effect = ex.Effect
	s.Sites = normalizeSiteList(ex.Sites)
	s.Downloader = ex.Downloader
	s.SearchIMDbID = ex.SearchIMDbID
	s.CustomWords = ex.CustomWords
	s.MediaCategory = ex.MediaCategory
	s.FilterGroups = normalizeStringSlice(ex.FilterGroups)
	s.EpisodeGroup = ex.EpisodeGroup
	s.StartEpisode = ex.StartEpisode
	s.ManualTotalEpisode = ex.ManualTotalEpisode
	s.BestVersionFull = ex.BestVersionFull
	s.SearchInterval = ex.SearchInterval
	s.EpisodeFormat = ex.EpisodeFormat
}

// EffectiveTotalEpisode returns the target episode count respecting manual overrides.
func (s Subscription) EffectiveTotalEpisode() int {
	if s.ManualTotalEpisode > 1 {
		return s.ManualTotalEpisode
	}
	if s.TotalEpisode > 0 {
		return s.TotalEpisode
	}
	if s.ManualTotalEpisode > 0 {
		return s.ManualTotalEpisode
	}
	return 0
}

// TargetEpisodeCount returns the number of episodes within [start_episode, effectiveTotal].
func (s Subscription) TargetEpisodeCount() int {
	total := s.EffectiveTotalEpisode()
	if total <= 0 {
		return 0
	}
	if s.StartEpisode > 1 {
		return max(0, total-s.StartEpisode+1)
	}
	return total
}

// SiteIDStrings converts mixed string/number site references into canonical trimmed strings.
func (s Subscription) SiteIDStrings() []string {
	if len(s.Sites) == 0 {
		return nil
	}
	out := make([]string, 0, len(s.Sites))
	seen := make(map[string]bool, len(s.Sites))
	for _, item := range s.Sites {
		var str string
		switch tv := item.(type) {
		case string:
			str = strings.TrimSpace(tv)
		case int:
			if tv > 0 {
				str = strconv.Itoa(tv)
			}
		case int64:
			if tv > 0 {
				str = strconv.FormatInt(tv, 10)
			}
		case float64:
			if int(tv) > 0 {
				str = strconv.Itoa(int(tv))
			}
		}
		if str == "" {
			continue
		}
		key := strings.ToLower(str)
		if !seen[key] {
			seen[key] = true
			out = append(out, str)
		}
	}
	return out
}

func normalizeSiteList(in []any) []any {
	if len(in) == 0 {
		return nil
	}
	out := make([]any, 0, len(in))
	for _, item := range in {
		switch tv := item.(type) {
		case float64:
			if tv > 0 && tv == float64(int64(tv)) {
				out = append(out, int(tv))
			}
		case int:
			if tv > 0 {
				out = append(out, tv)
			}
		case int64:
			if tv > 0 {
				out = append(out, int(tv))
			}
		case string:
			if t := strings.TrimSpace(tv); t != "" {
				out = append(out, t)
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		t := strings.TrimSpace(s)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// flexBoolInt decodes JSON booleans (MP3 Vue dialog switches), integers, and numeric/bool strings into 0 or 1.
type flexBoolInt int

func (f *flexBoolInt) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	switch strings.ToLower(s) {
	case "", "null", "false", "0", `"0"`, `"false"`, `""`:
		*f = 0
		return nil
	case "true", "1", `"1"`, `"true"`:
		*f = 1
		return nil
	}
	var n int
	if err := json.Unmarshal(data, &n); err == nil {
		if n != 0 {
			*f = 1
		} else {
			*f = 0
		}
		return nil
	}
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(str)); err == nil {
			if n != 0 {
				*f = 1
			} else {
				*f = 0
			}
			return nil
		}
	}
	return fmt.Errorf("invalid boolean/int flag: %s", s)
}

// flexInt decodes integers, booleans (true->1, false->0), numeric strings, and null/empty string into int.
type flexInt int

func (f *flexInt) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	switch strings.ToLower(s) {
	case "", "null", `""`, "false":
		*f = 0
		return nil
	case "true":
		*f = 1
		return nil
	}
	var n int
	if err := json.Unmarshal(data, &n); err == nil {
		*f = flexInt(n)
		return nil
	}
	var fl float64
	if err := json.Unmarshal(data, &fl); err == nil {
		*f = flexInt(int(fl))
		return nil
	}
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		t := strings.TrimSpace(str)
		if t == "" {
			*f = 0
			return nil
		}
		if n, err := strconv.Atoi(t); err == nil {
			*f = flexInt(n)
			return nil
		}
	}
	return fmt.Errorf("invalid integer value: %s", s)
}

// flexOptInt decodes optional nullable integers (e.g. search_interval).
type flexOptInt struct {
	val *int
}

func (f *flexOptInt) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" || s == `""` {
		f.val = nil
		return nil
	}
	var n flexInt
	if err := n.UnmarshalJSON(data); err != nil {
		return err
	}
	v := int(n)
	f.val = &v
	return nil
}

// flexString decodes JSON strings, numbers, and null into a trimmed string.
type flexString string

func (f *flexString) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*f = ""
		return nil
	}
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		*f = flexString(str)
		return nil
	}
	var n int64
	if err := json.Unmarshal(data, &n); err == nil {
		if n == 0 {
			*f = ""
		} else {
			*f = flexString(strconv.FormatInt(n, 10))
		}
		return nil
	}
	return fmt.Errorf("invalid string value: %s", s)
}

// flexFilterGroups decodes []string, comma/newline string, or null into []string.
type flexFilterGroups []string

func (f *flexFilterGroups) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*f = nil
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err == nil {
		*f = normalizeStringSlice(list)
		return nil
	}
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		if t := strings.TrimSpace(single); t != "" {
			*f = []string{t}
		} else {
			*f = nil
		}
		return nil
	}
	return fmt.Errorf("invalid filter_groups value: %s", s)
}

// MarshalJSON ensures movies with season==0 serialize "season": null (never S00 / specials),
// while TV subscriptions (including S00 specials) preserve their numeric season.
func (s Subscription) MarshalJSON() ([]byte, error) {
	type subscriptionAlias Subscription
	var seasonPtr *int
	if s.Type != "电影" || s.Season > 0 {
		v := s.Season
		seasonPtr = &v
	}
	return json.Marshal(struct {
		subscriptionAlias
		Season *int `json:"season"`
	}{
		subscriptionAlias: subscriptionAlias(s),
		Season:            seasonPtr,
	})
}

// UnmarshalJSON accepts MoviePilot V3 frontend payloads where flags like best_version /
// best_version_full / search_imdbid are booleans and numeric fields may be null or string.
func (s *Subscription) UnmarshalJSON(data []byte) error {
	type subscriptionAlias Subscription
	var raw struct {
		subscriptionAlias
		ID                 flexString       `json:"id"`
		TmdbID             flexInt          `json:"tmdbid"`
		MediaID            flexString       `json:"media_id"`
		Year               flexString       `json:"year"`
		Season             flexInt          `json:"season"`
		TotalEpisode       flexInt          `json:"total_episode"`
		LackEpisode        flexInt          `json:"lack_episode"`
		BestVersion        flexBoolInt      `json:"best_version"`
		BestVersionFull    flexBoolInt      `json:"best_version_full"`
		SearchIMDbID       flexBoolInt      `json:"search_imdbid"`
		StartEpisode       flexInt          `json:"start_episode"`
		ManualTotalEpisode flexInt          `json:"manual_total_episode"`
		EpisodeGroup       flexString       `json:"episode_group"`
		SavePath           flexString       `json:"save_path"`
		Downloader         flexString       `json:"downloader"`
		FilterGroups       flexFilterGroups `json:"filter_groups"`
		SearchInterval     flexOptInt       `json:"search_interval"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*s = Subscription(raw.subscriptionAlias)
	s.ID = strings.TrimSpace(string(raw.ID))
	s.TmdbID = int(raw.TmdbID)
	s.MediaID = strings.TrimSpace(string(raw.MediaID))
	s.Year = strings.TrimSpace(string(raw.Year))
	s.Season = int(raw.Season)
	s.TotalEpisode = int(raw.TotalEpisode)
	s.LackEpisode = int(raw.LackEpisode)
	s.BestVersion = int(raw.BestVersion)
	s.BestVersionFull = int(raw.BestVersionFull)
	s.SearchIMDbID = int(raw.SearchIMDbID)
	s.StartEpisode = int(raw.StartEpisode)
	s.ManualTotalEpisode = int(raw.ManualTotalEpisode)
	s.EpisodeGroup = strings.TrimSpace(string(raw.EpisodeGroup))
	s.SavePath = strings.TrimSpace(string(raw.SavePath))
	s.Downloader = strings.TrimSpace(string(raw.Downloader))
	s.FilterGroups = []string(raw.FilterGroups)
	s.SearchInterval = raw.SearchInterval.val
	s.Sites = normalizeSiteList(s.Sites)
	return nil
}

// applySubscriptionCustomWords applies simple line-based subscription custom words ("pattern => replacement" or block token)
// to a torrent title before matching.
func applySubscriptionCustomWords(text, customWords string) string {
	cw := strings.TrimSpace(customWords)
	if cw == "" || strings.TrimSpace(text) == "" {
		return text
	}
	out := text
	for _, rawLine := range strings.Split(strings.ReplaceAll(cw, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if parts := strings.SplitN(line, " => ", 2); len(parts) == 2 {
			pat := strings.TrimSpace(parts[0])
			rep := strings.TrimSpace(parts[1])
			if pat == "" {
				continue
			}
			if re, err := regexp.Compile("(?i)" + pat); err == nil {
				out = re.ReplaceAllString(out, rep)
			}
			continue
		}
		// Simple shield word (removes matching token)
		if re, err := regexp.Compile("(?i)" + line); err == nil {
			out = re.ReplaceAllString(out, "")
		}
	}
	return out
}

func matchOptionalRegexCI(pattern, text string) bool {
	pat := strings.TrimSpace(pattern)
	if pat == "" {
		return true
	}
	re, err := regexp.Compile("(?i)" + pat)
	if err != nil {
		return strings.Contains(strings.ToLower(text), strings.ToLower(pat))
	}
	return re.MatchString(text)
}

func matchesSubscriptionConstraints(sub Subscription, title, desc string) bool {
	combined := strings.TrimSpace(applySubscriptionCustomWords(title, sub.CustomWords) + " " + desc)
	if !matchOptionalRegexCI(sub.Include, combined) {
		return false
	}
	if strings.TrimSpace(sub.Exclude) != "" && matchOptionalRegexCI(sub.Exclude, combined) {
		return false
	}
	if !matchOptionalRegexCI(sub.Quality, combined) {
		return false
	}
	if !matchOptionalRegexCI(sub.Resolution, combined) {
		return false
	}
	if !matchOptionalRegexCI(sub.Effect, combined) {
		return false
	}
	return true
}
