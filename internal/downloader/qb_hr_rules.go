package downloader

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const (
	// DefaultRatioMinSeedingSeconds enforces a minimum seeding floor before ratio-based HR release
	// so torrents are not removed before the tracker receives an announce.
	DefaultRatioMinSeedingSeconds = 900
)

var (
	builtinProtectedTags = map[string]bool{
		"yomuse":     true,
		"yomovie":    true,
		"moviepilot": true,
		"hr":         true,
		"h&r":        true,
		"保留":         true,
		"保种":         true,
		"keep":       true,
		"permanent":  true,
	}

	unsafeTorrentStates = map[string]bool{
		"checkingup":         true,
		"checkingdl":         true,
		"checkingresumedata": true,
		"moving":             true,
		"allocating":         true,
		"metadl":             true,
		"missingfiles":       true,
		"unknown":            true,
	}

	durationRe = regexp.MustCompile(`(?i)^\s*(\d+(?:\.\d+)?)\s*(days?|day|d|天|hours?|hrs?|hr|h|小时|mins?|min|m|分钟|分)?\s*$`)
)

// HRRule defines one parsed per-site or per-torrent H&R seeding requirement.
type HRRule struct {
	Pattern      string   `json:"pattern"`
	MinSeedHours float64  `json:"min_seed_hours"`
	TargetRatio  *float64 `json:"target_ratio,omitempty"`
	Mode         string   `json:"mode"` // "time" | "or" | "and"
	RawLine      string   `json:"raw_line,omitempty"`
}

// Label renders a human-readable summary of the rule including buffer hours.
func (r HRRule) Label(bufferHours float64) string {
	total := math.Max(0, r.MinSeedHours+math.Max(0, bufferHours))
	base := fmt.Sprintf("做种≥%s", FormatHours(total))
	if bufferHours > 0 {
		base += fmt.Sprintf("(含%sh缓冲)", FormatHours(bufferHours))
	}
	if r.TargetRatio != nil && *r.TargetRatio > 0 && r.Mode != "time" {
		joiner := "或"
		if r.Mode == "and" {
			joiner = "且"
		}
		return fmt.Sprintf("%s %s 分享率≥%g", base, joiner, *r.TargetRatio)
	}
	return base
}

// HRConfig holds compiled H&R evaluation settings.
type HRConfig struct {
	Enabled                 bool
	AutoTag                 bool
	Tags                    []string
	DefaultSeedHours        float64
	BufferHours             float64
	DefaultRatio            float64
	RatioMode               string // "or" | "and"
	UnknownSitePolicy       string // "default_rule" | "never_delete"
	SiteRules               []HRRule
	InvalidPatterns         []string
	HasUnscopedInvalidRules bool
	RatioMinSeedingSeconds  int
}

func (c HRConfig) PrimaryTag() string {
	for _, t := range c.Tags {
		if v := strings.TrimSpace(t); v != "" {
			return v
		}
	}
	return "H&R"
}

func (c HRConfig) TagsLower() map[string]bool {
	out := make(map[string]bool, len(c.Tags))
	for _, t := range c.Tags {
		if v := strings.ToLower(strings.TrimSpace(t)); v != "" {
			out[v] = true
		}
	}
	return out
}

func (c HRConfig) HasSiteConstraints() bool {
	return len(c.SiteRules) > 0 || len(c.InvalidPatterns) > 0
}

func (c HRConfig) HasSiteNameRules() bool {
	for _, r := range c.SiteRules {
		if !strings.Contains(r.Pattern, ".") {
			return true
		}
	}
	for _, p := range c.InvalidPatterns {
		if !strings.Contains(p, ".") {
			return true
		}
	}
	return false
}

// HRRecord persists per-torrent H&R tracking & detail-page verification metadata.
type HRRecord struct {
	Key               string   `json:"key,omitempty"`
	Hash              string   `json:"hash,omitempty"`
	TorrentID         string   `json:"torrent_id,omitempty"`
	PageURL           string   `json:"page_url,omitempty"`
	SiteDomain        string   `json:"site_domain,omitempty"`
	SiteName          string   `json:"site_name,omitempty"`
	Title             string   `json:"title,omitempty"`
	HRPageMode        string   `json:"hr_page_mode,omitempty"` // "hnr" | "myhr" | ""
	RequiredSeedHours *float64 `json:"required_seed_hours,omitempty"`
	DetailVerifying   bool     `json:"detail_verifying,omitempty"`
	DetailStatus      string   `json:"detail_status,omitempty"` // "hr" | "non_hr" | "error" | ""
	DetailMarker      string   `json:"detail_marker,omitempty"`
	DetailReason      string   `json:"detail_reason,omitempty"`
	ExplicitHR        bool     `json:"explicit_hr,omitempty"`
	AddedAt           int64    `json:"added_at,omitempty"`
	UpdatedAt         int64    `json:"updated_at,omitempty"`
}

// HRDecision is the fail-closed evaluation outcome for one torrent.
type HRDecision struct {
	IsHR                   bool     `json:"is_hr"`
	AllowDelete            bool     `json:"allow_delete"`
	Status                 string   `json:"status"`
	Sources                []string `json:"sources,omitempty"`
	RuleLabel              string   `json:"rule_label,omitempty"`
	SeedingSeconds         *int64   `json:"seeding_seconds,omitempty"`
	RequiredSeedingSeconds *float64 `json:"required_seeding_seconds,omitempty"`
	RemainingSeconds       *float64 `json:"remaining_seconds,omitempty"`
	Ratio                  *float64 `json:"ratio,omitempty"`
	TargetRatio            *float64 `json:"target_ratio,omitempty"`
	PassedBy               string   `json:"passed_by,omitempty"`
	Reason                 string   `json:"reason,omitempty"`
	SiteDisplay            string   `json:"site_display,omitempty"`
}

// SiteDirectoryEntry is a sanitized PT site record for tag resolution and UI selection.
type SiteDirectoryEntry struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Domain     string  `json:"domain"`
	URL        string  `json:"url"`
	Kind       string  `json:"kind"`
	IsNexusPHP bool    `json:"is_nexusphp"`
	HRHours    int     `json:"hr_hours"`
	MinRatio   float64 `json:"min_ratio"`
	HasCookie  bool    `json:"has_cookie"`
	IsActive   bool    `json:"is_active"`
}

func isUnsafeTorrentState(state string) bool {
	return unsafeTorrentStates[strings.ToLower(strings.TrimSpace(state))]
}

func splitCSVTokens(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == '\n' || r == '\r'
	})
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, p := range parts {
		tok := strings.TrimSpace(p)
		if tok == "" {
			continue
		}
		key := strings.ToLower(tok)
		if !seen[key] {
			seen[key] = true
			out = append(out, tok)
		}
	}
	return out
}

func dedupStringsCI(list []string) []string {
	out := make([]string, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, raw := range list {
		for _, tok := range splitCSVTokens(raw) {
			key := strings.ToLower(tok)
			if !seen[key] {
				seen[key] = true
				out = append(out, tok)
			}
		}
	}
	return out
}

// ExtractHostname normalizes a URL or host string to lowercase hostname without leading www.
func ExtractHostname(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" || strings.HasPrefix(text, "**") {
		return ""
	}
	if !strings.Contains(text, "://") {
		if strings.Contains(text, "/") || strings.Contains(text, ":") {
			if u, err := url.Parse("http://" + text); err == nil && u.Hostname() != "" {
				return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
			}
		}
		return strings.TrimPrefix(strings.ToLower(strings.Trim(text, ".")), "www.")
	}
	u, err := url.Parse(text)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(strings.Trim(u.Hostname(), ".")), "www.")
}

// NormalizeRulePattern cleans a domain or site-name pattern; returns "" if malformed (e.g. contains spaces).
func NormalizeRulePattern(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		s = ExtractHostname(s)
	}
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return ""
	}
	s = strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(s), "*."), ".")
	s = strings.TrimSuffix(s, ".")
	return strings.TrimPrefix(s, "www.")
}

// DomainMatches checks exact host match or subdomain suffix match.
func DomainMatches(host, pattern string) bool {
	h := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(host)), "www.")
	p := NormalizeRulePattern(pattern)
	if h == "" || p == "" {
		return false
	}
	return h == p || strings.HasSuffix(h, "."+p)
}

// DomainLookupCandidates returns progressively broader domain candidates for tracker host resolution.
func DomainLookupCandidates(host string) []string {
	h := ExtractHostname(host)
	if h == "" {
		return nil
	}
	parts := strings.Split(h, ".")
	out := []string{h}
	for i := 1; i <= len(parts)-2; i++ {
		cand := strings.Join(parts[i:], ".")
		if cand != "" {
			out = append(out, cand)
		}
	}
	return out
}

// ParseDurationHours parses duration expressions like "72", "72h", "7d", "3day", "90m", "5天".
func ParseDurationHours(raw string) (float64, bool) {
	m := durationRe.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) < 2 {
		return 0, false
	}
	val, err := strconv.ParseFloat(m[1], 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val < 0 {
		return 0, false
	}
	unit := strings.ToLower(strings.TrimSpace(m[2]))
	switch unit {
	case "", "h", "hr", "hrs", "hour", "hours", "小时":
		return val, true
	case "d", "day", "days", "天":
		return val * 24, true
	case "m", "min", "mins", "分", "分钟":
		return val / 60.0, true
	default:
		return 0, false
	}
}

func FormatHours(hours float64) string {
	if hours < 0 {
		hours = 0
	}
	if math.Abs(hours-math.Round(hours)) < 1e-6 {
		return fmt.Sprintf("%d", int64(math.Round(hours)))
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.1f", hours), "0"), ".")
}

func FormatDuration(sec *float64) string {
	if sec == nil {
		return "未知"
	}
	total := int64(math.Max(0, math.Round(*sec)))
	days := total / 86400
	hours := (total % 86400) / 3600
	mins := (total % 3600) / 60
	if days > 0 {
		if hours > 0 {
			return fmt.Sprintf("%d天%d小时", days, hours)
		}
		return fmt.Sprintf("%d天", days)
	}
	if hours > 0 {
		if mins > 0 {
			return fmt.Sprintf("%d小时%d分", hours, mins)
		}
		return fmt.Sprintf("%d小时", hours)
	}
	return fmt.Sprintf("%d分钟", mins)
}

func FormatSiteTag(siteName, prefix string) string {
	sn := strings.TrimSpace(siteName)
	if sn == "" {
		return ""
	}
	pf := strings.TrimSpace(prefix)
	if pf == "" {
		return sn
	}
	return pf + sn
}

// ParseHRRules parses multi-line site H&R rules with strict fail-closed invalid tracking.
func ParseHRRules(rawText, defaultRatioMode string) (rules []HRRule, invalidPatterns []string, warnings []string, hasUnscopedInvalid bool) {
	ratioDefault := "or"
	if strings.EqualFold(strings.TrimSpace(defaultRatioMode), "and") || strings.EqualFold(strings.TrimSpace(defaultRatioMode), "all") {
		ratioDefault = "and"
	}
	if strings.TrimSpace(rawText) == "" {
		return nil, nil, nil, false
	}
	seenInvalid := map[string]bool{}
	addInvalid := func(pat string) {
		if pat != "" && !seenInvalid[pat] {
			seenInvalid[pat] = true
			invalidPatterns = append(invalidPatterns, pat)
		}
	}

	lines := strings.Split(strings.ReplaceAll(rawText, "\r\n", "\n"), "\n")
	for idx, rawLine := range lines {
		lineno := idx + 1
		stripped := strings.TrimSpace(rawLine)
		if stripped == "" || strings.HasPrefix(stripped, "#") {
			continue
		}
		if pos := strings.Index(stripped, " #"); pos >= 0 {
			stripped = strings.TrimSpace(stripped[:pos])
		}
		if stripped == "" {
			continue
		}

		var parts []string
		switch {
		case strings.Contains(stripped, "|"):
			for _, p := range strings.Split(stripped, "|") {
				parts = append(parts, strings.TrimSpace(p))
			}
		case strings.Contains(stripped, "="):
			kv := strings.SplitN(stripped, "=", 2)
			parts = append(parts, strings.TrimSpace(kv[0]))
			for _, p := range strings.Split(strings.ReplaceAll(kv[1], "，", ","), ",") {
				parts = append(parts, strings.TrimSpace(p))
			}
		default:
			for _, p := range strings.Split(strings.ReplaceAll(stripped, "，", ","), ",") {
				parts = append(parts, strings.TrimSpace(p))
			}
		}

		pattern := ""
		if len(parts) > 0 {
			pattern = NormalizeRulePattern(parts[0])
		}
		if pattern == "" {
			warnings = append(warnings, fmt.Sprintf("第 %d 行站点模式无效（无法确定作用站点，已全局暂停自动删除直至修正）：%s", lineno, strings.TrimSpace(rawLine)))
			hasUnscopedInvalid = true
			continue
		}
		if len(parts) > 4 {
			warnings = append(warnings, fmt.Sprintf("第 %d 行列数过多（最多 4 列，已保守保护 %s）：%s", lineno, pattern, strings.TrimSpace(rawLine)))
			addInvalid(pattern)
			continue
		}
		if len(parts) < 2 || parts[1] == "" {
			warnings = append(warnings, fmt.Sprintf("第 %d 行缺少最少做种时长（已保守保护 %s）：%s", lineno, pattern, strings.TrimSpace(rawLine)))
			addInvalid(pattern)
			continue
		}
		minSeedHours, ok := ParseDurationHours(parts[1])
		if !ok {
			warnings = append(warnings, fmt.Sprintf("第 %d 行做种时长「%s」无效（已保守保护 %s）：%s", lineno, parts[1], pattern, strings.TrimSpace(rawLine)))
			addInvalid(pattern)
			continue
		}
		if len(parts) == 4 && parts[3] == "" {
			warnings = append(warnings, fmt.Sprintf("第 %d 行第 4 列判定模式为空（已保守保护 %s）：%s", lineno, pattern, strings.TrimSpace(rawLine)))
			addInvalid(pattern)
			continue
		}

		var targetRatio *float64
		if len(parts) >= 3 {
			if parts[2] == "" {
				warnings = append(warnings, fmt.Sprintf("第 %d 行第 3 列分享率为空（不需要请省略或填 0，已保守保护 %s）：%s", lineno, pattern, strings.TrimSpace(rawLine)))
				addInvalid(pattern)
				continue
			}
			rv, err := strconv.ParseFloat(parts[2], 64)
			if err != nil || math.IsNaN(rv) || math.IsInf(rv, 0) || rv < 0 {
				warnings = append(warnings, fmt.Sprintf("第 %d 行分享率「%s」无效（已保守保护 %s）：%s", lineno, parts[2], pattern, strings.TrimSpace(rawLine)))
				addInvalid(pattern)
				continue
			}
			if rv > 0 {
				v := rv
				targetRatio = &v
			}
		}

		mode := "time"
		if len(parts) == 4 {
			switch strings.ToLower(strings.TrimSpace(parts[3])) {
			case "or", "any", "或":
				mode = "or"
			case "and", "all", "且":
				mode = "and"
			case "time", "仅时长":
				mode = "time"
				targetRatio = nil
			default:
				warnings = append(warnings, fmt.Sprintf("第 %d 行判定模式「%s」无效，应为 or/and/time（已保守保护 %s）", lineno, parts[3], pattern))
				addInvalid(pattern)
				continue
			}
		} else if targetRatio != nil {
			mode = ratioDefault
		}

		rules = append(rules, HRRule{
			Pattern:      pattern,
			MinSeedHours: minSeedHours,
			TargetRatio:  targetRatio,
			Mode:         mode,
			RawLine:      strings.TrimSpace(rawLine),
		})
	}
	return rules, invalidPatterns, warnings, hasUnscopedInvalid
}


