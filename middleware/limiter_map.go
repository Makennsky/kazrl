package middleware

import (
	"strings"
	"sync"
	"time"

	"github.com/makennsky/kazrl"
)

// Limiters returns the rate limiter of a key. *LimiterMap implements it; a
// store shared by several instances of a service can too.
type Limiters interface {
	Get(key string) kazrl.RateLimiter
}

// LimiterMap manages per-key rate limiters. Adding a key also drops, at most
// once a minute, every limiter that reports kazrl.Idler.Idle: it is back in
// its initial state, so a new one decides the same. The map therefore holds
// only the keys seen within about one window. Limiters that do not implement
// kazrl.Idler stay until Remove or Clear.
type LimiterMap struct {
	mu         sync.RWMutex
	factory    func() kazrl.RateLimiter
	limiters   map[string]kazrl.RateLimiter
	sweepEvery time.Duration
	lastSweep  time.Time
}

// NewLimiterMap creates a new LimiterMap with the given limiter factory.
func NewLimiterMap(factory func() kazrl.RateLimiter) *LimiterMap {
	return &LimiterMap{
		factory:    factory,
		limiters:   make(map[string]kazrl.RateLimiter),
		sweepEvery: time.Minute,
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

	if now := time.Now(); now.Sub(lm.lastSweep) >= lm.sweepEvery {
		lm.sweep()
		lm.lastSweep = now
	}

	// Fiber hands out strings that point into a buffer it reuses for the
	// next request, so the map keeps its own copy of the key.
	limiter = lm.factory()
	lm.limiters[strings.Clone(key)] = limiter
	return limiter
}

// sweep drops the idle limiters. Must be called with mu locked.
// shortcut: a caller that got a limiter from Get just before the sweep and
// calls Allow after it spends that request on the dropped copy, so a key may
// get one extra request per sweep; per-key locking would close the gap.
func (lm *LimiterMap) sweep() {
	for key, limiter := range lm.limiters {
		if idler, ok := limiter.(kazrl.Idler); ok && idler.Idle() {
			delete(lm.limiters, key)
		}
	}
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
