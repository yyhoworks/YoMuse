package site

import (
	"context"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/downloader"
)

// ListDirectoryEntries exposes sanitized site metadata (never secrets) for QB 任务管家 UI & tag resolution.
func (s *Service) ListDirectoryEntries(ctx context.Context) ([]downloader.SiteDirectoryEntry, error) {
	sites, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]downloader.SiteDirectoryEntry, 0, len(sites))
	for _, st := range sites {
		meta := s.loadSiteMeta(ctx, string(st.ID))
		domain := strings.TrimSpace(st.Domain)
		if domain == "" {
			domain = downloader.ExtractHostname(st.URL)
		}
		if domain == "" {
			domain = downloader.ExtractHostname(st.RSSURL)
		}
		hasCookie := strings.TrimSpace(meta.Cookie) != ""
		isNexus := strings.EqualFold(st.Kind, "nexusphp") ||
			(strings.TrimSpace(st.Kind) != "prowlarr" && hasCookie && strings.TrimSpace(st.URL) != "")
		out = append(out, downloader.SiteDirectoryEntry{
			ID:         string(st.ID),
			Name:       strings.TrimSpace(st.Name),
			Domain:     domain,
			URL:        strings.TrimSpace(st.URL),
			Kind:       strings.TrimSpace(st.Kind),
			IsNexusPHP: isNexus,
			HRHours:    st.HRHours,
			MinRatio:   st.MinRatio,
			HasCookie:  hasCookie,
			IsActive:   st.IsActive,
		})
	}
	return out, nil
}

// ResolveSiteCreds looks up decrypted PT site credentials strictly for trusted same-site H&R page verification.
func (s *Service) ResolveSiteCreds(ctx context.Context, siteDomain, siteName string) (*downloader.SiteCreds, bool) {
	sites, err := s.List(ctx)
	if err != nil {
		return nil, false
	}
	domNorm := downloader.NormalizeRulePattern(siteDomain)
	nameNorm := strings.TrimSpace(siteName)

	matchSite := func(st Site, byDomain bool) bool {
		if byDomain {
			if domNorm == "" {
				return false
			}
			stDom := downloader.NormalizeRulePattern(st.Domain)
			if stDom == "" {
				stDom = downloader.ExtractHostname(st.URL)
			}
			return stDom != "" && (downloader.DomainMatches(domNorm, stDom) || downloader.DomainMatches(stDom, domNorm))
		}
		return nameNorm != "" && strings.EqualFold(strings.TrimSpace(st.Name), nameNorm)
	}

	buildCreds := func(st Site) (*downloader.SiteCreds, bool) {
		meta := s.loadSiteMeta(ctx, string(st.ID))
		if strings.TrimSpace(meta.Cookie) == "" {
			return nil, false
		}
		dom := strings.TrimSpace(st.Domain)
		if dom == "" {
			dom = downloader.ExtractHostname(st.URL)
		}
		siteURL := strings.TrimSpace(st.URL)
		if siteURL == "" && dom != "" {
			siteURL = "https://" + dom
		}
		ua := ""
		if st.UA != nil {
			ua = strings.TrimSpace(*st.UA)
		} else if meta.UA != "" {
			ua = strings.TrimSpace(meta.UA)
		}
		return &downloader.SiteCreds{
			Domain:  dom,
			Name:    strings.TrimSpace(st.Name),
			URL:     siteURL,
			Cookie:  strings.TrimSpace(meta.Cookie),
			UA:      ua,
			Proxy:   int(st.Proxy) != 0 || meta.Proxy,
			Timeout: st.Timeout,
		}, true
	}

	// Priority 1: exact/suffix domain match; Priority 2: site name match.
	for _, st := range sites {
		if matchSite(st, true) {
			if c, ok := buildCreds(st); ok {
				return c, true
			}
		}
	}
	for _, st := range sites {
		if matchSite(st, false) {
			if c, ok := buildCreds(st); ok {
				return c, true
			}
		}
	}
	return nil, false
}
