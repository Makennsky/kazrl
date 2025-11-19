package middleware

import (
	"sync"

	"github.com/Makennsky/kazrl"
)

// LimiterMap manages per-key rate limiters with automatic cleanup.
type LimiterMap struct {
	mu      sync.RWMutex
	factory func() kazrl.RateLimiter
	limiters map[string]kazrl.RateLimiter
}

// NewLimiterMap creates a new LimiterMap with the given limiter factory.
func NewLimiterMap(factory func() kazrl.RateLimiter) *LimiterMap {
	return &LimiterMap{
		factory:  factory,
		limiters: make(map[string]kazrl.RateLimiter),
	}
}

// Get returns a rate limiter for the given key, creating one if it doesn't exist.
func (lm *LimiterMap) Get(key string) kazrl.RateLimiter {
	lm.mu.RLock()
	limiter, exists := lm.limiters[key]
	lm.mu.RUnlock()

	if exists {
		return limiter
	}

	lm.mu.Lock()
	defer lm.mu.Unlock()

	// Double-check after acquiring write lock
	if limiter, exists := lm.limiters[key]; exists {
		return limiter
	}

	limiter = lm.factory()
	lm.limiters[key] = limiter
	return limiter
}

// Clear removes all rate limiters from the map.
func (lm *LimiterMap) Clear() {
	lm.mu.Lock()
	defer lm.mu.Unlock()
	lm.limiters = make(map[string]kazrl.RateLimiter)
}

// Remove removes the rate limiter for the given key.
func (lm *LimiterMap) Remove(key string) {
	lm.mu.Lock()
	defer lm.mu.Unlock()
	delete(lm.limiters, key)
}

// Size returns the number of active rate limiters.
func (lm *LimiterMap) Size() int {
	lm.mu.RLock()
	defer lm.mu.RUnlock()
	return len(lm.limiters)
}