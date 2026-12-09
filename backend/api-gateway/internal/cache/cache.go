package cache

import (
	"sync"
	"time"
)

type entry struct {
	UserID      string
	ValidatedAt time.Time
}

// Cache is a thread-safe in-memory cache of validated tokens
// Entries older than TTL are treated as missing
type Cache struct {
	mu      sync.RWMutex
	entries map[string]entry
	ttl     time.Duration
}

func New(ttl time.Duration) *Cache {
	return &Cache{
		entries: make(map[string]entry),
		ttl:     ttl,
	}
}

// Get returns the cached user ID if the token was validated within TTL
func (c *Cache) Get(token string) (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.entries[token]
	if !ok {
		return "", false
	}
	if time.Since(e.ValidatedAt) > c.ttl {
		return "", false
	}
	return e.UserID, true
}

// Set records a successful validation for the given token
func (c *Cache) Set(token, userID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[token] = entry{
		UserID:      userID,
		ValidatedAt: time.Now(),
	}
}
