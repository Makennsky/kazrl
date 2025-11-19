package kazrl

import (
	"context"
	"sync"
	"time"
)

// slidingWindow implements the Sliding Window rate limiting algorithm.
// It tracks requests within a sliding time window and limits the total
// number of requests within that window. This provides more accurate
// rate limiting compared to fixed window counters.
type slidingWindow struct {
	mu sync.Mutex

	rate       float64     // requests per second
	maxRequests int        // maximum requests in window
	window     time.Duration // window duration
	requests   []time.Time // timestamps of requests in current window
}

// NewSlidingWindow creates a new sliding window rate limiter.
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
	windowDuration := time.Duration(float64(burst)/rate * float64(time.Second))

	return &slidingWindow{
		rate:        rate,
		maxRequests: burst,
		window:      windowDuration,
		requests:    make([]time.Time, 0, burst),
	}
}

// cleanOldRequests removes requests outside the current window.
// Must be called with mu locked.
func (sw *slidingWindow) cleanOldRequests(now time.Time) {
	cutoff := now.Add(-sw.window)

	// Find first request within window
	validIdx := 0
	for validIdx < len(sw.requests) && sw.requests[validIdx].Before(cutoff) {
		validIdx++
	}

	// Remove old requests
	if validIdx > 0 {
		copy(sw.requests, sw.requests[validIdx:])
		sw.requests = sw.requests[:len(sw.requests)-validIdx]
	}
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

// ReserveN returns the duration to wait before n requests should be allowed.
// Returns 0 if the requests can be served immediately.
func (sw *slidingWindow) ReserveN(n int) time.Duration {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	now := time.Now()
	sw.cleanOldRequests(now)

	// Check if we have space
	if len(sw.requests)+n <= sw.maxRequests {
		for i := 0; i < n; i++ {
			sw.requests = append(sw.requests, now)
		}
		return 0
	}

	// Calculate wait time: need to wait until oldest request expires
	if len(sw.requests) > 0 {
		oldestRequest := sw.requests[0]
		expiryTime := oldestRequest.Add(sw.window)
		waitDuration := expiryTime.Sub(now)

		if waitDuration > 0 {
			return waitDuration
		}
	}

	return 0
}