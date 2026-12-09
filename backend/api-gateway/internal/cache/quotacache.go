package cache

import (
	"sync"
	"time"
)

type quotaEntry struct {
	Quota       int32
	ValidatedAt time.Time
}

// QuotaCache is a thread-safe in-memory cache of last-known storage quotas for user
// Entries older than TTL are treated as missing
type QuotaCache struct {
	mu      sync.RWMutex
	entries map[string]quotaEntry
	ttl     time.Duration
}

func NewQuotaCache(ttl time.Duration) *QuotaCache {
	return &QuotaCache{
		entries: make(map[string]quotaEntry),
		ttl:     ttl,
	}
}

// Get returns the cached quota if it was recorded within TTL
func (c *QuotaCache) Get(userID string) (int32, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.entries[userID]
	if !ok {
		return 0, false
	}
	if time.Since(e.ValidatedAt) > c.ttl {
		return 0, false
	}
	return e.Quota, true
}

// Set records the last-known quota for the user
func (c *QuotaCache) Set(userID string, quota int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[userID] = quotaEntry{
		Quota:       quota,
		ValidatedAt: time.Now(),
	}
}
