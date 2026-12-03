package kazrl

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"
)

// slidingWindow implements the sliding log variant of the Sliding Window
// algorithm: it keeps the timestamp of every request admitted in the last
// window, so no window of that length ever holds more than maxRequests.
// Memory per limiter grows with maxRequests.
type slidingWindow struct {
	mu sync.Mutex

	rate        float64       // requests per second
	maxRequests int           // maximum requests in window
	window      time.Duration // window duration
	requests    []time.Time   // timestamps of requests in current window
}

// NewSlidingWindow creates a new sliding window rate limiter that admits at
// most burst requests in any window of burst/rate seconds; all of them may
// arrive at once.
// rate: number of requests allowed per second
// burst: maximum number of requests allowed in the window
func NewSlidingWindow(rate float64, burst int) RateLimiter {
	if rate <= 0 {
		panic("rate must be positive")
	}
	if burst <= 0 {
		panic("burst must be positive")
	}

	// Window duration is calculated based on rate and burst
	// For example: if rate=10/s and burst=20, window=2s
	windowDuration := time.Duration(float64(burst) / rate * float64(time.Second))

	return &slidingWindow{
		rate:        rate,
		maxRequests: burst,
		window:      windowDuration,
		requests:    make([]time.Time, 0, burst),
	}
}

// cleanOldRequests removes requests outside the current window (now-window, now].
// Must be called with mu locked.
func (sw *slidingWindow) cleanOldRequests(now time.Time) {
	cutoff := now.Add(-sw.window)

	// Find first request within window
	validIdx := 0
	for validIdx < len(sw.requests) && !sw.requests[validIdx].After(cutoff) {
		validIdx++
	}

	// Reslice rather than copy: with pending reservations the log outgrows
	// maxRequests, and append drops the dead head when it reallocates.
	sw.requests = sw.requests[validIdx:]
}

// Status reports the window's state without logging a request.
func (sw *slidingWindow) Status() Status {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	now := time.Now()
	sw.cleanOldRequests(now)
	return Status{
		Limit:      sw.maxRequests,
		Remaining:  max(sw.maxRequests-len(sw.requests), 0),
		RetryAfter: sw.expiryTime(len(sw.requests)-sw.maxRequests+1, now),
		ResetAfter: sw.expiryTime(len(sw.requests), now),
	}
}

// expiryTime returns how long until the k oldest requests leave the window.
// Must be called with mu locked, right after cleanOldRequests.
func (sw *slidingWindow) expiryTime(k int, now time.Time) time.Duration {
	if k <= 0 {
		return 0
	}
	return sw.requests[k-1].Add(sw.window).Sub(now)
}

// Allow checks if a single request is allowed.
func (sw *slidingWindow) Allow() bool {
	return sw.AllowN(1)
}

// AllowN checks if n requests are allowed.
func (sw *slidingWindow) AllowN(n int) bool {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	now := time.Now()
	sw.cleanOldRequests(now)

	if len(sw.requests)+n <= sw.maxRequests {
		for i := 0; i < n; i++ {
			sw.requests = append(sw.requests, now)
		}
		return true
	}
	return false
}

// Wait blocks until a single request is allowed or context is cancelled.
func (sw *slidingWindow) Wait(ctx context.Context) error {
	return sw.WaitN(ctx, 1)
}

// WaitN blocks until n requests are allowed or context is cancelled.
func (sw *slidingWindow) WaitN(ctx context.Context, n int) error {
	if n > sw.maxRequests {
		return fmt.Errorf("kazrl: WaitN(n=%d) exceeds the window's %d requests", n, sw.maxRequests)
	}

	waitDuration := sw.ReserveN(n)
	if waitDuration == 0 {
		return nil
	}

	timer := time.NewTimer(waitDuration)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Reserve returns the duration to wait before a single request should be allowed.
func (sw *slidingWindow) Reserve() time.Duration {
	return sw.ReserveN(1)
}

// ReserveN logs n requests at the earliest time the window has room for them
// and returns the duration to wait until then. Returns 0 if they fit right
// away, and math.MaxInt64 without reserving anything if n exceeds the burst.
func (sw *slidingWindow) ReserveN(n int) time.Duration {
	if n > sw.maxRequests {
		return math.MaxInt64
	}

	sw.mu.Lock()
	defer sw.mu.Unlock()

	now := time.Now()
	sw.cleanOldRequests(now)

	// The log is sorted, so the window has room once its k-th oldest entry
	// leaves it; at is never before the last entry, which keeps the log sorted.
	at := now
	if k := len(sw.requests) + n - sw.maxRequests; k > 0 {
		at = sw.requests[k-1].Add(sw.window)
	}
	for i := 0; i < n; i++ {
		sw.requests = append(sw.requests, at)
	}
	return at.Sub(now)
}

// Idle reports whether no request is left in the window.
func (sw *slidingWindow) Idle() bool {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	sw.cleanOldRequests(time.Now())
	return len(sw.requests) == 0
}
