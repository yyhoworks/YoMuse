package downloader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

const (
	siteHRCacheTTL         = 30 * time.Minute
	siteVerifyHTTPTimeout  = 15 * time.Second
	maxMyHRPages           = 3
	maxSameOriginRedirects = 3
)

// SiteCreds holds decrypted PT site credentials supplied by internal/site.
type SiteCreds struct {
	Domain  string
	Name    string
	URL     string
	Cookie  string
	UA      string
	Proxy   bool
	Timeout int
}

// SiteProvider decouples internal/downloader from internal/site (single-direction dependency).
type SiteProvider interface {
	ListDirectoryEntries(ctx context.Context) ([]SiteDirectoryEntry, error)
	ResolveSiteCreds(ctx context.Context, siteDomain, siteName string) (*SiteCreds, bool)
}

// DetailHRResult captures three-state parsing output of one torrent detail page.
type DetailHRResult struct {
	Status     string   `json:"status"` // "hr" | "non_hr" | "error"
	IsHR       *bool    `json:"is_hr,omitempty"`
	SeedHours  *float64 `json:"seed_hours,omitempty"`
	Marker     string   `json:"marker,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	HRPageMode string   `json:"hr_page_mode,omitempty"` // "hnr" | "myhr" | ""
}

// SiteHRCheckResult captures pre-clean verification against myhr.php / hnr.php.
type SiteHRCheckResult struct {
	Status      string `json:"status"` // "passed" | "inspecting" | "unconfirmed" | "error"
	AllowDelete bool   `json:"allow_delete"`
	Reason      string `json:"reason"`
}

type cachedSiteHRPage struct {
	fetchedAt         time.Time
	mode              string // "myhr" | "hnr" | "error"
	inspectingIDs     map[string]bool
	passedIDs         map[string]bool
	inspectingHasMore bool
	passedHasMore     bool
	errorReason       string
}

// SiteHTTPGetter executes one HTTP GET without following redirects automatically.
type SiteHTTPGetter func(ctx context.Context, targetURL string, creds *SiteCreds) (statusCode int, location, body string, err error)

// SiteHRVerifier verifies torrent detail pages and site myhr.php / hnr.php pages with fail-closed isolation.
type SiteHRVerifier struct {
	credLoader func(ctx context.Context, domain, name string) (*SiteCreds, bool)
	proxyURL   func(ctx context.Context) string
	httpGet    SiteHTTPGetter
	cacheTTL   time.Duration

	cacheMu     sync.Mutex
	statusCache map[string]*cachedSiteHRPage
}

func NewSiteHRVerifier(credLoader func(ctx context.Context, domain, name string) (*SiteCreds, bool), proxyURL func(ctx context.Context) string) *SiteHRVerifier {
	return &SiteHRVerifier{
		credLoader:  credLoader,
		proxyURL:    proxyURL,
		cacheTTL:    siteHRCacheTTL,
		statusCache: map[string]*cachedSiteHRPage{},
	}
}

func (v *SiteHRVerifier) ClearCache() {
	v.cacheMu.Lock()
	defer v.cacheMu.Unlock()
	v.statusCache = map[string]*cachedSiteHRPage{}
}

func normalizedPort(scheme, rawPort string) int {
	if rawPort != "" {
		if p, err := strconv.Atoi(rawPort); err == nil && p > 0 {
			return p
		}
	}
	if strings.EqualFold(scheme, "https") {
		return 443
	}
	if strings.EqualFold(scheme, "http") {
		return 80
	}
	return 0
}

func extractSiteOrigin(rawURL string) (origin, scheme string, port int) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", "", 0
	}
	sc := strings.ToLower(u.Scheme)
	return sc + "://" + u.Host, sc, normalizedPort(sc, u.Port())
}

// IsSafeSameSiteURL blocks private IPs, non-HTTP schemes, cross-domain hosts, and port mismatches.
func IsSafeSameSiteURL(rawURL string, allowedDomains []string, expectedScheme string, expectedPort int) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	sc := strings.ToLower(u.Scheme)
	if sc != "http" && sc != "https" {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" || host == "localhost" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return false
		}
	}
	if expectedScheme != "" && !strings.EqualFold(sc, expectedScheme) {
		return false
	}
	if expectedPort > 0 && normalizedPort(sc, u.Port()) != expectedPort {
		return false
	}
	for _, dom := range allowedDomains {
		if DomainMatches(host, dom) {
			return true
		}
	}
	return false
}

func credFingerprint(c *SiteCreds) string {
	raw := fmt.Sprintf("%s|%s|%v", c.Cookie, c.UA, c.Proxy)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:8])
}

func (v *SiteHRVerifier) trustedSiteScope(ctx context.Context, siteDomain, siteName string) (creds *SiteCreds, allowed []string, expectedScheme string, expectedPort int) {
	if v.credLoader == nil {
		return nil, nil, "", 0
	}
	c, ok := v.credLoader(ctx, siteDomain, siteName)
	if !ok || c == nil || strings.TrimSpace(c.Cookie) == "" {
		return nil, nil, "", 0
	}
	if c.URL != "" {
		if _, sc, port := extractSiteOrigin(c.URL); sc != "" {
			expectedScheme, expectedPort = sc, port
		}
		if h := ExtractHostname(c.URL); h != "" {
			allowed = append(allowed, h)
		}
	}
	if d := NormalizeRulePattern(c.Domain); d != "" {
		allowed = append(allowed, d)
	}
	return c, dedupStringsCI(allowed), expectedScheme, expectedPort
}

func (v *SiteHRVerifier) doRawGet(ctx context.Context, targetURL string, creds *SiteCreds) (int, string, string, error) {
	if v.httpGet != nil {
		return v.httpGet(ctx, targetURL, creds)
	}
	timeout := siteVerifyHTTPTimeout
	if creds.Timeout > 0 {
		timeout = time.Duration(creds.Timeout) * time.Second
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if creds.Proxy && v.proxyURL != nil {
		if rawProxy := strings.TrimSpace(v.proxyURL(ctx)); rawProxy != "" {
			if !strings.Contains(rawProxy, "://") {
				rawProxy = "http://" + rawProxy
			}
			if pu, err := url.Parse(rawProxy); err == nil {
				tr.Proxy = http.ProxyURL(pu)
			}
		}
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return 0, "", "", err
	}
	req.Header.Set("Cookie", creds.Cookie)
	ua := strings.TrimSpace(creds.UA)
	if ua == "" {
		ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0 Safari/537.36"
	}
	req.Header.Set("User-Agent", ua)
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	return resp.StatusCode, resp.Header.Get("Location"), string(body), nil
}

func (v *SiteHRVerifier) doSameSiteGet(ctx context.Context, startURL string, creds *SiteCreds, allowed []string, expectedScheme string, expectedPort int) (int, string, string, error) {
	cur := startURL
	for hop := 0; hop <= maxSameOriginRedirects; hop++ {
		if !IsSafeSameSiteURL(cur, allowed, expectedScheme, expectedPort) {
			return 0, cur, "", errors.New("目标地址超出同站安全边界，已拦截")
		}
		code, loc, body, err := v.doRawGet(ctx, cur, creds)
		if err != nil {
			return 0, cur, "", err
		}
		if code >= 300 && code < 400 && strings.TrimSpace(loc) != "" {
			if hop == maxSameOriginRedirects {
				return 0, cur, "", errors.New("同站重定向次数超限")
			}
			base, err := url.Parse(cur)
			if err != nil {
				return 0, cur, "", err
			}
			ref, err := url.Parse(strings.TrimSpace(loc))
			if err != nil {
				return 0, cur, "", err
			}
			nextURL := base.ResolveReference(ref).String()
			if !IsSafeSameSiteURL(nextURL, allowed, expectedScheme, expectedPort) {
				return 0, nextURL, "", errors.New("发生跨站重定向，已拒绝跟随")
			}
			cur = nextURL
			continue
		}
		return code, cur, body, nil
	}
	return 0, cur, "", errors.New("同站重定向异常")
}

// VerifyDetailPage fetches one torrent details.php once with strict same-origin isolation.
func (v *SiteHRVerifier) VerifyDetailPage(ctx context.Context, pageURL, siteDomain, siteName string) DetailHRResult {
	if strings.TrimSpace(pageURL) == "" {
		return DetailHRResult{Status: "error", Reason: "缺少种子详情页链接(page_url)"}
	}
	creds, allowed, expectedScheme, expectedPort := v.trustedSiteScope(ctx, siteDomain, siteName)
	if creds == nil {
		return DetailHRResult{Status: "error", Reason: "未获取到该站有效 Cookie，保守跳过"}
	}
	if len(allowed) == 0 || !IsSafeSameSiteURL(pageURL, allowed, expectedScheme, expectedPort) {
		return DetailHRResult{Status: "error", Reason: "详情页 URL 不归属可信站点域名或端口异常，已拒绝发送 Cookie"}
	}
	tid := ExtractTorrentIDFromURL(pageURL)
	code, finalURL, body, err := v.doSameSiteGet(ctx, pageURL, creds, allowed, expectedScheme, expectedPort)
	if err != nil {
		return DetailHRResult{Status: "error", Reason: fmt.Sprintf("请求种子详情页失败：%v", err)}
	}
	if !IsSafeSameSiteURL(finalURL, allowed, expectedScheme, expectedPort) {
		return DetailHRResult{Status: "error", Reason: "详情页发生跨站跳转，保守跳过"}
	}
	return ParseDetailPageHR(body, code, finalURL, tid)
}

// VerifyBeforeClean checks site-side myhr.php / hnr.php before removing a locally-matured HR torrent.
func (v *SiteHRVerifier) VerifyBeforeClean(ctx context.Context, torrentID, siteDomain, siteName, hrPageMode string, now time.Time) SiteHRCheckResult {
	tid := strings.TrimSpace(torrentID)
	if tid == "" {
		return SiteHRCheckResult{Status: "unconfirmed", AllowDelete: false, Reason: "缺少种子 ID（torrent_id），无法核验站方 H&R 状态，保守跳过"}
	}
	if _, err := strconv.Atoi(tid); err != nil {
		return SiteHRCheckResult{Status: "unconfirmed", AllowDelete: false, Reason: "种子 ID 非纯数字，无法核验站方 H&R 状态，保守跳过"}
	}
	creds, allowed, expectedScheme, expectedPort := v.trustedSiteScope(ctx, siteDomain, siteName)
	if creds == nil {
		return SiteHRCheckResult{Status: "error", AllowDelete: false, Reason: "未获取到该站 Cookie/配置，无法核验站方 H&R 状态"}
	}
	rawOrigin := strings.TrimSpace(creds.URL)
	if rawOrigin == "" && siteDomain != "" {
		rawOrigin = "https://" + NormalizeRulePattern(siteDomain)
	}
	origin, sc, port := extractSiteOrigin(rawOrigin)
	if origin == "" || len(allowed) == 0 {
		return SiteHRCheckResult{Status: "error", AllowDelete: false, Reason: "站点 URL 无效，无法核验站方 H&R 状态"}
	}
	if expectedScheme == "" {
		expectedScheme, expectedPort = sc, port
	}

	modeHint := strings.ToLower(strings.TrimSpace(hrPageMode))
	if modeHint != "hnr" && modeHint != "myhr" {
		modeHint = "auto"
	}
	cacheKey := fmt.Sprintf("%s|%s|%s", origin, modeHint, credFingerprint(creds))

	v.cacheMu.Lock()
	cached := v.statusCache[cacheKey]
	if cached != nil && now.Sub(cached.fetchedAt) >= v.cacheTTL {
		cached = nil
	}
	v.cacheMu.Unlock()

	if cached == nil {
		fetched := v.fetchSiteHRPage(ctx, origin, creds, allowed, expectedScheme, expectedPort, modeHint, now)
		v.cacheMu.Lock()
		v.statusCache[cacheKey] = fetched
		v.cacheMu.Unlock()
		cached = fetched
	}

	if cached.mode == "error" {
		return SiteHRCheckResult{Status: "error", AllowDelete: false, Reason: "站方 H&R 状态页核验失败：" + cached.errorReason}
	}
	if cached.inspectingIDs[tid] {
		return SiteHRCheckResult{Status: "inspecting", AllowDelete: false, Reason: fmt.Sprintf("站方 H&R 状态页显示种子 #%s 仍在考核中，拦截删除", tid)}
	}
	if cached.inspectingHasMore {
		return SiteHRCheckResult{Status: "unconfirmed", AllowDelete: false, Reason: "站方 H&R 考核中列表存在未覆盖的后续分页，无法确认种子已结束考核，保守跳过"}
	}
	if cached.mode == "myhr" {
		if cached.passedIDs[tid] {
			return SiteHRCheckResult{Status: "passed", AllowDelete: true, Reason: fmt.Sprintf("站方 myhr.php 已确认种子 #%s 达标", tid)}
		}
		return SiteHRCheckResult{Status: "unconfirmed", AllowDelete: false, Reason: fmt.Sprintf("站方 myhr.php 已达标列表未确认到种子 #%s，保守跳过", tid)}
	}
	return SiteHRCheckResult{Status: "passed", AllowDelete: true, Reason: fmt.Sprintf("站方 hnr.php 有效返回且种子 #%s 不在活跃未达标列表中（已满足本地做种时长）", tid)}
}

func (v *SiteHRVerifier) fetchSiteHRPage(ctx context.Context, origin string, creds *SiteCreds, allowed []string, expectedScheme string, expectedPort int, modeHint string, now time.Time) *cachedSiteHRPage {
	if modeHint == "hnr" {
		return v.fetchHNRActivePage(ctx, origin+"/hnr.php", creds, allowed, expectedScheme, expectedPort, now, true)
	}
	inspectingIDs, hasMore1, fallbackHNR, errReason := v.fetchMyHRList(ctx, origin, 1, creds, allowed, expectedScheme, expectedPort)
	if fallbackHNR {
		return v.fetchHNRActivePage(ctx, origin+"/hnr.php", creds, allowed, expectedScheme, expectedPort, now, true)
	}
	if errReason != "" {
		return &cachedSiteHRPage{fetchedAt: now, mode: "error", errorReason: errReason}
	}
	passedIDs, hasMore2, _, errReason2 := v.fetchMyHRList(ctx, origin, 2, creds, allowed, expectedScheme, expectedPort)
	if errReason2 != "" {
		return &cachedSiteHRPage{fetchedAt: now, mode: "error", errorReason: errReason2}
	}
	return &cachedSiteHRPage{
		fetchedAt:         now,
		mode:              "myhr",
		inspectingIDs:     inspectingIDs,
		passedIDs:         passedIDs,
		inspectingHasMore: hasMore1,
		passedHasMore:     hasMore2,
	}
}

func (v *SiteHRVerifier) fetchMyHRList(ctx context.Context, origin string, hrType int, creds *SiteCreds, allowed []string, expectedScheme string, expectedPort int) (ids map[string]bool, hasMore bool, fallbackHNR bool, errReason string) {
	ids = map[string]bool{}
	for pageIdx := 0; pageIdx < maxMyHRPages; pageIdx++ {
		u := fmt.Sprintf("%s/myhr.php?hrtype=%d", origin, hrType)
		if pageIdx > 0 {
			u = fmt.Sprintf("%s/myhr.php?hrtype=%d&page=%d", origin, hrType, pageIdx)
		}
		code, finalURL, body, err := v.doSameSiteGet(ctx, u, creds, allowed, expectedScheme, expectedPort)
		if err != nil {
			if pageIdx == 0 {
				return nil, false, false, err.Error()
			}
			return ids, true, false, ""
		}
		if pageIdx == 0 && hrType == 1 && code == http.StatusNotFound {
			return nil, false, true, ""
		}
		if inv := detectInvalidPage(code, finalURL, body); inv != "" {
			if pageIdx == 0 {
				return nil, false, false, inv
			}
			return ids, true, false, ""
		}
		doc, _ := html.Parse(strings.NewReader(body))
		valid, pageIDs, next := extractTableTorrentIDsAndPaging(doc, "myhr", pageIdx)
		if !valid {
			if pageIdx == 0 {
				if hrType == 1 && detectHRPageMode(doc) == "hnr" {
					return nil, false, true, ""
				}
				return nil, false, false, fmt.Sprintf("myhr.php(hrtype=%d) 页面结构无法识别", hrType)
			}
			return ids, true, false, ""
		}
		for id := range pageIDs {
			ids[id] = true
		}
		hasMore = next
		if !next {
			break
		}
	}
	return ids, hasMore, false, ""
}

func (v *SiteHRVerifier) fetchHNRActivePage(ctx context.Context, targetURL string, creds *SiteCreds, allowed []string, expectedScheme string, expectedPort int, now time.Time, allowNavRetry bool) *cachedSiteHRPage {
	code, finalURL, body, err := v.doSameSiteGet(ctx, targetURL, creds, allowed, expectedScheme, expectedPort)
	if err != nil {
		return &cachedSiteHRPage{fetchedAt: now, mode: "error", errorReason: err.Error()}
	}
	if inv := detectInvalidPage(code, finalURL, body); inv != "" {
		return &cachedSiteHRPage{fetchedAt: now, mode: "error", errorReason: inv}
	}
	doc, _ := html.Parse(strings.NewReader(body))
	valid, activeIDs, hasMore := extractTableTorrentIDsAndPaging(doc, "hnr", 0)
	if !valid {
		if allowNavRetry {
			// Ephemeral in-memory discovery of hnr.php?id=<digits>; never persisted or logged.
			if navHref := extractHNRIDHref(doc); navHref != "" {
				if base, err := url.Parse(finalURL); err == nil {
					if ref, err := url.Parse(navHref); err == nil {
						retryURL := base.ResolveReference(ref).String()
						if retryURL != targetURL && IsSafeSameSiteURL(retryURL, allowed, expectedScheme, expectedPort) {
							return v.fetchHNRActivePage(ctx, retryURL, creds, allowed, expectedScheme, expectedPort, now, false)
						}
					}
				}
			}
		}
		return &cachedSiteHRPage{fetchedAt: now, mode: "error", errorReason: "hnr.php 页面结构无法确认"}
	}
	return &cachedSiteHRPage{
		fetchedAt:         now,
		mode:              "hnr",
		inspectingIDs:     activeIDs,
		inspectingHasMore: hasMore,
	}
}
