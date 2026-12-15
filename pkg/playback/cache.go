package playback

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/pkg/cloud"
)

type cachedTarget struct {
	target  cloud.PlaybackTarget
	expires time.Time
}

type targetFlight struct {
	done   chan struct{}
	target cloud.PlaybackTarget
	err    error
}

// Cache deduplicates concurrent upstream resolves and caches short-lived 302 links.
type Cache struct {
	mu           sync.Mutex
	items        map[string]cachedTarget
	flights      map[string]*targetFlight
	hits, misses int64
	epoch        uint64
}

// NewCache initializes an empty playback target cache.
func NewCache() *Cache {
	return &Cache{
		items:   map[string]cachedTarget{},
		flights: map[string]*targetFlight{},
	}
}

// Clear drops all cached entries and bumps the epoch so in-flight resolves won't repopulate stale entries.
func (c *Cache) Clear() {
	c.mu.Lock()
	clear(c.items)
	c.epoch++
	c.mu.Unlock()
}

// Stats returns live valid entry count, cache hits, and cache misses.
func (c *Cache) Stats() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for k, v := range c.items {
		if time.Now().Before(v.expires) {
			n++
		} else {
			delete(c.items, k)
		}
	}
	return map[string]any{"entries": n, "hits": c.hits, "misses": c.misses}
}

// TargetExpiry inspects known signed-URL expiry query parameters and caps default TTL at 20s.
func TargetExpiry(t cloud.PlaybackTarget) time.Time {
	now := time.Now()
	expiry := now.Add(20 * time.Second)
	u, err := url.Parse(t.URL)
	if err != nil {
		return now
	}
	for _, key := range []string{"expires", "Expires", "expire", "e"} {
		if n, err := strconv.ParseInt(u.Query().Get(key), 10, 64); err == nil {
			if n > 1e12 {
				n /= 1000
			}
			if n > 0 {
				candidate := time.Unix(n, 0).Add(-10 * time.Second)
				if candidate.Before(expiry) {
					expiry = candidate
				}
			}
		}
	}
	return expiry
}

// CloneTarget returns a shallow copy with cloned HTTP headers.
func CloneTarget(t cloud.PlaybackTarget) cloud.PlaybackTarget {
	t.Headers = t.Headers.Clone()
	return t
}

// ResolveKey builds a cache key incorporating account fingerprint and optional 115 UA binding.
func ResolveKey(mediaID string, accountDigest string, provider, ua string) string {
	key := mediaID + ":" + accountDigest
	if provider == "115" {
		sum := sha256.Sum256([]byte(ua))
		key += ":" + hex.EncodeToString(sum[:])
	}
	return key
}

// Resolve returns a cached 302 target or coalesces concurrent callers onto one upstream resolve.
func (c *Cache) Resolve(ctx context.Context, baseKey string, force bool, loader func(context.Context) (cloud.PlaybackTarget, error)) (cloud.PlaybackTarget, bool, error) {
	c.mu.Lock()
	epoch := c.epoch
	key := baseKey + ":" + strconv.FormatUint(epoch, 10)
	if force {
		delete(c.items, key)
	}
	if v, ok := c.items[key]; ok && time.Now().Before(v.expires) {
		c.hits++
		c.mu.Unlock()
		return CloneTarget(v.target), true, nil
	}
	if f, ok := c.flights[key]; ok {
		c.hits++
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return cloud.PlaybackTarget{}, true, ctx.Err()
		case <-f.done:
			return CloneTarget(f.target), true, f.err
		}
	}
	f := &targetFlight{done: make(chan struct{})}
	c.flights[key] = f
	c.misses++
	c.mu.Unlock()

	go func() {
		bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
		defer cancel()
		target, err := loader(bounded)
		c.mu.Lock()
		defer c.mu.Unlock()
		f.target = CloneTarget(target)
		f.err = err
		if err == nil && target.Mode == "302" && epoch == c.epoch {
			if len(c.items) >= 2048 {
				for k := range c.items {
					delete(c.items, k)
					break
				}
			}
			c.items[key] = cachedTarget{target: CloneTarget(target), expires: TargetExpiry(target)}
		}
		delete(c.flights, key)
		close(f.done)
	}()

	select {
	case <-ctx.Done():
		return cloud.PlaybackTarget{}, false, ctx.Err()
	case <-f.done:
		return CloneTarget(f.target), false, f.err
	}
}
