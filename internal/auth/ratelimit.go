package auth

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	loginFailWindow   = 15 * time.Minute
	loginMaxFailures  = 10
	loginLockDuration = 5 * time.Minute
	maxRateBuckets    = 4096
)

type failBucket struct {
	failures    int
	windowStart time.Time
	lockedUntil time.Time
}

// loginRateLimiter tracks per-IP and per-account failed logins in memory to mitigate brute force.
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
func (l *loginRateLimiter) Allow(keys ...string) (bool, time.Duration) {
	if l == nil {
		return true, 0
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	var maxWait time.Duration
	for _, k := range keys {
		if k == "" {
			continue
		}
		b, ok := l.buckets[k]
		if !ok {
			continue
		}
		if now.Before(b.lockedUntil) {
			if wait := b.lockedUntil.Sub(now); wait > maxWait {
				maxWait = wait
			}
		} else if now.Sub(b.windowStart) > loginFailWindow {
			delete(l.buckets, k)
		}
	}
	if maxWait > 0 {
		return false, maxWait
	}
	return true, 0
}

// RecordFailure increments failure counters for all non-empty keys and locks buckets reaching threshold.
func (l *loginRateLimiter) RecordFailure(keys ...string) {
	if l == nil {
		return
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) >= maxRateBuckets {
		l.pruneLocked(now)
	}
	for _, k := range keys {
		if k == "" {
			continue
		}
		b, ok := l.buckets[k]
		if !ok || now.Sub(b.windowStart) > loginFailWindow {
			b = &failBucket{windowStart: now}
			l.buckets[k] = b
		}
		b.failures++
		if b.failures >= loginMaxFailures {
			b.lockedUntil = now.Add(loginLockDuration)
			b.failures = 0
			b.windowStart = now
		}
	}
}

// Reset clears failure counters for the supplied keys after a successful login.
func (l *loginRateLimiter) Reset(keys ...string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		if k != "" {
			delete(l.buckets, k)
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

func clientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	host := strings.TrimSpace(r.RemoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}
