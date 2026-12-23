package auth

import (
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	loginFailWindow         = 15 * time.Minute
	loginMaxFailures        = 10
	loginMaxUserFailures    = 15
	loginMaxIPSprayFailures = 50
	loginLockDuration       = 5 * time.Minute
	maxRateBuckets          = 4096
)

type rateKey struct {
	key       string
	threshold int
}

type failBucket struct {
	failures    int
	windowStart time.Time
	lockedUntil time.Time
}

// loginRateLimiter tracks per-(IP,account), per-account, and high-threshold IP spray failures in memory.
type loginRateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*failBucket
	nowFn   func() time.Time
}

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{
		buckets: make(map[string]*failBucket),
		nowFn:   time.Now,
	}
}

func (l *loginRateLimiter) now() time.Time {
	if l != nil && l.nowFn != nil {
		return l.nowFn()
	}
	return time.Now()
}

// Allow checks whether any of the given keys is currently locked out.
// It returns allowed=false and the remaining retry duration when locked.
func (l *loginRateLimiter) Allow(keys ...rateKey) (bool, time.Duration) {
	if l == nil {
		return true, 0
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	var maxWait time.Duration
	for _, rk := range keys {
		if rk.key == "" {
			continue
		}
		b, ok := l.buckets[rk.key]
		if !ok {
			continue
		}
		if now.Before(b.lockedUntil) {
			if wait := b.lockedUntil.Sub(now); wait > maxWait {
				maxWait = wait
			}
		} else if now.Sub(b.windowStart) > loginFailWindow {
			delete(l.buckets, rk.key)
		}
	}
	if maxWait > 0 {
		return false, maxWait
	}
	return true, 0
}

// RecordFailure increments failure counters for all non-empty keys and locks buckets reaching their thresholds.
func (l *loginRateLimiter) RecordFailure(keys ...rateKey) {
	if l == nil {
		return
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) >= maxRateBuckets {
		l.pruneLocked(now)
	}
	for _, rk := range keys {
		if rk.key == "" {
			continue
		}
		limit := rk.threshold
		if limit <= 0 {
			limit = loginMaxFailures
		}
		b, ok := l.buckets[rk.key]
		if !ok || now.Sub(b.windowStart) > loginFailWindow {
			b = &failBucket{windowStart: now}
			l.buckets[rk.key] = b
		}
		b.failures++
		if b.failures >= limit {
			b.lockedUntil = now.Add(loginLockDuration)
			b.failures = 0
			b.windowStart = now
		}
	}
}

// Reset clears failure counters for the supplied keys after a successful login.
func (l *loginRateLimiter) Reset(keys ...rateKey) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, rk := range keys {
		if rk.key != "" {
			delete(l.buckets, rk.key)
		}
	}
}

func (l *loginRateLimiter) pruneLocked(now time.Time) {
	for k, b := range l.buckets {
		if !now.Before(b.lockedUntil) && now.Sub(b.windowStart) > loginFailWindow {
			delete(l.buckets, k)
		}
	}
	if len(l.buckets) >= maxRateBuckets {
		clear(l.buckets)
	}
}

// Default to loopback proxies only so arbitrary LAN clients cannot spoof X-Forwarded-For.
// Deployments behind a separate reverse-proxy host/Docker network can opt in via YOMUSE_TRUSTED_PROXIES.
var defaultTrustedProxyCIDRs = mustParseCIDRs([]string{
	"127.0.0.0/8",
	"::1/128",
})

func mustParseCIDRs(cidrs []string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		if _, ipNet, err := net.ParseCIDR(strings.TrimSpace(c)); err == nil {
			out = append(out, ipNet)
		}
	}
	return out
}

func trustedProxyNets() []*net.IPNet {
	raw := strings.TrimSpace(os.Getenv("YOMUSE_TRUSTED_PROXIES"))
	if raw == "" {
		return defaultTrustedProxyCIDRs
	}
	if strings.EqualFold(raw, "none") || strings.EqualFold(raw, "off") {
		return nil
	}
	var nets []*net.IPNet
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if strings.Contains(p, "/") {
			if _, ipNet, err := net.ParseCIDR(p); err == nil {
				nets = append(nets, ipNet)
			}
			continue
		}
		if ip := net.ParseIP(p); ip != nil {
			mask := net.CIDRMask(128, 128)
			if ip.To4() != nil {
				mask = net.CIDRMask(32, 32)
			}
			nets = append(nets, &net.IPNet{IP: ip, Mask: mask})
		}
	}
	return nets
}

func isTrustedProxyIP(ip net.IP, nets []*net.IPNet) bool {
	if ip == nil || len(nets) == 0 {
		return false
	}
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func clientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	host := strings.TrimSpace(r.RemoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	remoteIP := net.ParseIP(strings.Trim(host, "[]"))
	nets := trustedProxyNets()
	if remoteIP != nil && isTrustedProxyIP(remoteIP, nets) {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				cand := strings.Trim(strings.TrimSpace(parts[i]), "[]")
				if candIP := net.ParseIP(cand); candIP != nil {
					if !isTrustedProxyIP(candIP, nets) || i == 0 {
						return candIP.String()
					}
				}
			}
		}
		if xri := strings.Trim(strings.TrimSpace(r.Header.Get("X-Real-IP")), "[]"); xri != "" {
			if candIP := net.ParseIP(xri); candIP != nil {
				return candIP.String()
			}
		}
	}
	return host
}
