package kazrl

import (
	"context"
	"sync"
	"time"
)

// leakyBucket implements the Leaky Bucket rate limiting algorithm.
// Requests are processed at a constant rate (leak rate). Incoming requests
// are queued up to the bucket capacity. If the queue is full, new requests
// are rejected.
type leakyBucket struct {
	mu sync.Mutex

	rate         float64      // requests per second (leak rate)
	capacity     int          // maximum queue size
	queue        []time.Time  // queue of pending requests
	lastLeak     time.Time    // last time we processed (leaked) a request
	leakInterval time.Duration // time between processing requests
}

// NewLeakyBucket creates a new leaky bucket rate limiter.
// rate: number of requests processed per second
// capacity: maximum number of queued requests
func NewLeakyBucket(rate float64, capacity int) RateLimiter {
	if rate <= 0 {
		panic("rate must be positive")
	}
	if capacity <= 0 {
		panic("capacity must be positive")
	}

	return &leakyBucket{
		rate:         rate,
		capacity:     capacity,
		queue:        make([]time.Time, 0, capacity),
		lastLeak:     time.Now(),
		leakInterval: time.Duration(float64(time.Second) / rate),
	}
}

// leak processes (removes) requests from the queue based on elapsed time.
// Must be called with mu locked.
func (lb *leakyBucket) leak(now time.Time) {
	elapsed := now.Sub(lb.lastLeak)
	leaksCount := int(elapsed / lb.leakInterval)

	if leaksCount > 0 {
		if leaksCount >= len(lb.queue) {
			lb.queue = lb.queue[:0]
		} else {
			lb.queue = lb.queue[leaksCount:]
		}
		lb.lastLeak = lb.lastLeak.Add(time.Duration(leaksCount) * lb.leakInterval)
	}
}

// Allow checks if a single request is allowed.
func (lb *leakyBucket) Allow() bool {
	return lb.AllowN(1)
}

// AllowN checks if n requests are allowed.
func (lb *leakyBucket) AllowN(n int) bool {
	lb.mu.Lock()
	defer lb.mu.Unlock()

	now := time.Now()
	lb.leak(now)

	if len(lb.queue)+n <= lb.capacity {
		for i := 0; i < n; i++ {
			lb.queue = append(lb.queue, now)
		}
		return true
	}
	return false
}

// Wait blocks until a single request is allowed or context is cancelled.
func (lb *leakyBucket) Wait(ctx context.Context) error {
	return lb.WaitN(ctx, 1)
}

// WaitN blocks until n requests are allowed or context is cancelled.
func (lb *leakyBucket) WaitN(ctx context.Context, n int) error {
	waitDuration := lb.ReserveN(n)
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
func (lb *leakyBucket) Reserve() time.Duration {
	return lb.ReserveN(1)
}

// ReserveN returns the duration to wait before n requests should be allowed.
// Returns 0 if the requests can be served immediately.
func (lb *leakyBucket) ReserveN(n int) time.Duration {
	lb.mu.Lock()
	defer lb.mu.Unlock()

	now := time.Now()
	lb.leak(now)

	// Check if we have space
	if len(lb.queue)+n <= lb.capacity {
		for i := 0; i < n; i++ {
			lb.queue = append(lb.queue, now)
		}
		return 0
	}

	// Calculate wait time: need to wait for enough items to leak
	itemsToLeak := len(lb.queue) + n - lb.capacity
	waitDuration := lb.leakInterval * time.Duration(itemsToLeak)

	return waitDuration
}