package system

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/pkg/cloud"
)

const maxProxyImageBytes = 10 << 20 // 10 MiB

var allowedImageHostSuffixes = []string{
	"image.tmdb.org",
	"tmdb.org",
	"themoviedb.org",
	"doubanio.com",
	"thetvdb.com",
	"bangumi.tv",
	"bgm.tv",
	"hdslb.com",
	"gtimg.com",
	"mgtv.com",
	"iqiyipic.com",
	"fanart.tv",
	"plex.tv",
	"gravatar.com",
}

func isAllowedImageHost(host, embyHost, tmdbImageDomain string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if embyHost != "" {
		if eu, err := url.Parse(embyHost); err == nil && strings.EqualFold(eu.Hostname(), h) {
			return true
		}
	}
	if td := strings.ToLower(strings.TrimSpace(tmdbImageDomain)); td != "" {
		td = strings.TrimPrefix(strings.TrimPrefix(td, "https://"), "http://")
		td = strings.Split(td, "/")[0]
		if td != "" && (h == td || strings.HasSuffix(h, "."+td)) {
			return true
		}
	}
	for _, suf := range allowedImageHostSuffixes {
		if h == suf || strings.HasSuffix(h, "."+suf) {
			return true
		}
	}
	return false
}

func resolveImageProxyURL(proxyHost string) *url.URL {
	raw := strings.TrimSpace(proxyHost)
	if raw == "" {
		return nil
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	pu, err := url.Parse(raw)
	if err != nil || pu.Host == "" {
		return nil
	}
	return pu
}

// handleImageProxy serves GET /api/v1/system/img/{cache}?imgurl=... and /api/v1/system/cache/image?url=...
// with host allowlist and SSRF protection.
// isAllowedEmbyImagePath permits only Emby/Jellyfin item image paths to prevent
// using the image proxy to make authenticated requests to arbitrary Emby APIs.
func isAllowedEmbyImagePath(rawPath string) bool {
	cleaned := path.Clean("/" + strings.TrimSpace(rawPath))
	lower := strings.ToLower(cleaned)
	lower = strings.TrimPrefix(lower, "/emby")
	parts := strings.Split(strings.TrimPrefix(lower, "/"), "/")
	// Expected: Items/<itemID>/Images/<imageType>[/<index>]
	return len(parts) >= 4 && parts[0] == "items" && parts[1] != "" && parts[2] == "images" && parts[3] != ""
}

func (s *Service) handleImageProxy(w http.ResponseWriter, r *http.Request) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("imgurl"))
	if rawURL == "" {
		rawURL = strings.TrimSpace(r.URL.Query().Get("url"))
	}
	if rawURL == "" {
		http.NotFound(w, r)
		return
	}
	tmdbDomain, _, _ := s.store.GetSetting(r.Context(), "TMDB_IMAGE_DOMAIN")
	if strings.HasPrefix(rawURL, "/") && !strings.HasPrefix(rawURL, "//") {
		baseDomain := strings.TrimSpace(tmdbDomain)
		if baseDomain == "" {
			baseDomain = "image.tmdb.org"
		}
		baseDomain = strings.TrimPrefix(strings.TrimPrefix(baseDomain, "https://"), "http://")
		baseDomain = strings.TrimRight(baseDomain, "/")
		rawURL = "https://" + baseDomain + "/t/p/w500" + rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		http.Error(w, "invalid imgurl", http.StatusBadRequest)
		return
	}

	embyHost, _, _ := s.store.GetSetting(r.Context(), "EMBY_HOST")
	host := u.Hostname()
	matchedMediaServer, isConfiguredEmby := s.matchConfiguredMediaServerByURL(r.Context(), u)
	if isConfiguredEmby {
		if !isAllowedEmbyImagePath(u.Path) {
			http.Error(w, "emby path not allowed", http.StatusForbidden)
			return
		}
	} else if !isAllowedImageHost(host, "", tmdbDomain) {
		http.Error(w, "image host not allowed", http.StatusForbidden)
		return
	}
	// img9.doubanio.com serves EdgeOne JS challenges to non-browser TLS stacks;
	// img1.doubanio.com mirrors identical Douban paths cleanly.
	if !isConfiguredEmby && strings.EqualFold(host, "img9.doubanio.com") {
		u.Host = "img1.doubanio.com"
		host = "img1.doubanio.com"
	}

	initialOrigin := normalizedOrigin(u)
	proxyHost, _, _ := s.store.GetSetting(r.Context(), "PROXY_HOST")
	configuredProxy := resolveImageProxyURL(proxyHost)
	proxyFunc := http.ProxyFromEnvironment
	usingProxy := false
	if isConfiguredEmby {
		proxyFunc = nil
	} else if configuredProxy != nil {
		proxyFunc = http.ProxyURL(configuredProxy)
		usingProxy = true
	} else {
		if envProxy, perr := http.ProxyFromEnvironment(&http.Request{URL: u}); perr == nil && envProxy != nil {
			usingProxy = true
		}
	}

	dialer := &net.Dialer{Timeout: 8 * time.Second}
	transport := &http.Transport{
		Proxy:             proxyFunc,
		ForceAttemptHTTP2: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if !isConfiguredEmby && !usingProxy {
				h, _, _ := net.SplitHostPort(addr)
				if ip, perr := netip.ParseAddr(h); perr == nil && cloud.IsNonPublicIP(ip) {
					return nil, &net.OpError{Op: "dial", Net: network, Err: http.ErrAbortHandler}
				}
				ips, lerr := net.DefaultResolver.LookupNetIP(ctx, "ip", h)
				if lerr != nil {
					return nil, lerr
				}
				for _, ip := range ips {
					if cloud.IsNonPublicIP(ip) {
						return nil, &net.OpError{Op: "dial", Net: network, Err: http.ErrAbortHandler}
					}
				}
			}
			return dialer.DialContext(ctx, network, addr)
		},
	}
	client := &http.Client{
		Timeout:   15 * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return http.ErrUseLastResponse
			}
			if isConfiguredEmby {
				// Credentialed media-server image fetches must never follow cross-origin
				// or non-image redirects, preventing X-Emby-Token disclosure and SSRF pivot.
				if normalizedOrigin(req.URL) != initialOrigin || !isAllowedEmbyImagePath(req.URL.Path) {
					req.Header.Del("X-Emby-Token")
					return http.ErrUseLastResponse
				}
				return nil
			}
			req.Header.Del("X-Emby-Token")
			if !isAllowedImageHost(req.URL.Hostname(), "", tmdbDomain) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	_ = embyHost

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
	if err != nil {
		http.Error(w, "invalid upstream request", http.StatusBadRequest)
		return
	}
	if strings.Contains(strings.ToLower(host), "doubanio.com") {
		req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1")
		req.Header.Set("Referer", "https://m.douban.com/")
		req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
	} else {
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0 Safari/537.36")
	}
	if isConfiguredEmby && matchedMediaServer.APIKey != "" {
		req.Header.Set("X-Emby-Token", matchedMediaServer.APIKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		transport.CloseIdleConnections()
		http.Error(w, "upstream image fetch failed", http.StatusBadGateway)
		return
	}
	defer func() {
		_ = resp.Body.Close()
		transport.CloseIdleConnections()
	}()
	if resp.StatusCode != http.StatusOK {
		http.Error(w, "upstream image unavailable", http.StatusBadGateway)
		return
	}

	data, rerr := io.ReadAll(io.LimitReader(resp.Body, maxProxyImageBytes+1))
	if rerr != nil {
		http.Error(w, "upstream image read failed", http.StatusBadGateway)
		return
	}
	if len(data) > maxProxyImageBytes {
		http.Error(w, "upstream image too large", http.StatusBadGateway)
		return
	}

	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	trimmedHead := strings.TrimSpace(string(data[:min(len(data), 64)]))
	if strings.HasPrefix(ct, "text/") || strings.Contains(ct, "javascript") || strings.HasPrefix(trimmedHead, "<script") || strings.HasPrefix(trimmedHead, "<!DOCTYPE") || strings.HasPrefix(trimmedHead, "<html") {
		http.Error(w, "upstream returned non-image response", http.StatusBadGateway)
		return
	}
	if ct == "" || !strings.HasPrefix(ct, "image/") {
		ct = http.DetectContentType(data)
		if !strings.HasPrefix(strings.ToLower(ct), "image/") {
			http.Error(w, "upstream content is not an image", http.StatusBadGateway)
			return
		}
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
