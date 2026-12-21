package downloader

import (
	"fmt"
	"strings"
)

// PatternMatchesTorrent matches a normalized domain or site-name pattern against torrent trackers & resolved site names.
func PatternMatchesTorrent(pattern string, hosts, trackerURLs, siteNames []string, siteDomain string) bool {
	pat := NormalizeRulePattern(pattern)
	if pat == "" {
		return false
	}
	isDomain := strings.Contains(pat, ".")
	if isDomain {
		if siteDomain != "" && DomainMatches(siteDomain, pat) {
			return true
		}
		for _, h := range hosts {
			if DomainMatches(h, pat) {
				return true
			}
		}
		for _, u := range trackerURLs {
			if h := ExtractHostname(u); h != "" && DomainMatches(h, pat) {
				return true
			}
		}
		return false
	}
	for _, sn := range siteNames {
		if strings.EqualFold(strings.TrimSpace(sn), pat) {
			return true
		}
	}
	for _, h := range hosts {
		if strings.Contains(strings.ToLower(h), pat) {
			return true
		}
	}
	return false
}

// MatchesExcludeDomains checks whether any tracker host, URL, site domain, or resolved site name is permanently exempt.
func MatchesExcludeDomains(trackerURLs, trackerHosts, excludeDomains []string, siteDomain string, siteNames []string) bool {
	for _, raw := range excludeDomains {
		pat := NormalizeRulePattern(raw)
		if pat == "" {
			continue
		}
		if PatternMatchesTorrent(pat, trackerHosts, trackerURLs, siteNames, siteDomain) {
			return true
		}
	}
	return false
}

// FindConfigOverlaps warns when permanent exclude tags/domains override H&R auto-release rules.
func FindConfigOverlaps(excludeTags, excludeDomains []string, cfg HRConfig) []string {
	var warnings []string
	hrLower := cfg.TagsLower()
	for _, t := range excludeTags {
		if hrLower[strings.ToLower(strings.TrimSpace(t))] {
			warnings = append(warnings, fmt.Sprintf("永久排除标签「%s」与 H&R 标签重叠，命中该标签的任务将被永久跳过而不会满期自动清理", t))
		}
	}
	for _, dom := range excludeDomains {
		pat := NormalizeRulePattern(dom)
		if pat == "" {
			continue
		}
		for _, r := range cfg.SiteRules {
			if r.Pattern == pat || DomainMatches(r.Pattern, pat) || DomainMatches(pat, r.Pattern) {
				warnings = append(warnings, fmt.Sprintf("永久排除域名「%s」与 H&R 站点规则「%s」重叠，该站任务将永久保留", dom, r.Pattern))
				break
			}
		}
	}
	return warnings
}

// ShouldVerifyDetailPage checks if a site matches the configured detail-page verification domain filter.
func ShouldVerifyDetailPage(siteDomain, siteName string, domainsFilter []string) bool {
	if len(domainsFilter) == 0 {
		return true
	}
	domNorm := NormalizeRulePattern(siteDomain)
	nameLow := strings.ToLower(strings.TrimSpace(siteName))
	for _, raw := range domainsFilter {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			continue
		}
		if tok == "*" {
			return true
		}
		pat := NormalizeRulePattern(tok)
		if pat == "" {
			continue
		}
		if domNorm != "" && DomainMatches(domNorm, pat) {
			return true
		}
		if nameLow != "" && nameLow == pat {
			return true
		}
	}
	return false
}

// ComputeUnusedTags computes orphaned qBittorrent tags safe to delete.
func ComputeUnusedTags(allTags, usedTags, protectedTags []string) []string {
	usedLower := make(map[string]bool, len(usedTags))
	for _, t := range usedTags {
		if k := strings.ToLower(strings.TrimSpace(t)); k != "" {
			usedLower[k] = true
		}
	}
	protLower := make(map[string]bool, len(protectedTags)+len(builtinProtectedTags))
	for k := range builtinProtectedTags {
		protLower[k] = true
	}
	for _, t := range protectedTags {
		if k := strings.ToLower(strings.TrimSpace(t)); k != "" {
			protLower[k] = true
		}
	}
	var unused []string
	seen := map[string]bool{}
	for _, raw := range allTags {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			continue
		}
		key := strings.ToLower(tag)
		if seen[key] || usedLower[key] || protLower[key] {
			continue
		}
		seen[key] = true
		unused = append(unused, tag)
	}
	return unused
}
