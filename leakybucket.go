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

	rate         float64       // requests per second (leak rate)
	capacity     int           // maximum queue size
	queued       int           // requests in the bucket, never more than capacity unless reserved
	lastLeak     time.Time     // last time we processed (leaked) a request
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
		lb.queued = max(lb.queued-leaksCount, 0)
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

	if lb.queued+n <= lb.capacity {
		lb.queued += n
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

// ReserveN queues n requests and returns the duration to wait until enough
// requests ahead of them have leaked. Returns 0 if they fit right away.
func (lb *leakyBucket) ReserveN(n int) time.Duration {
	lb.mu.Lock()
	defer lb.mu.Unlock()

	now := time.Now()
	lb.leak(now)

	itemsToLeak := lb.queued + n - lb.capacity
	lb.queued += n
	if itemsToLeak <= 0 {
		return 0
	}

	// leak keeps lastLeak within one interval of now, so this is when the
	// itemsToLeak-th request ahead of ours leaves the queue.
	return lb.lastLeak.Add(time.Duration(itemsToLeak) * lb.leakInterval).Sub(now)
}

// Status reports the bucket's state without queueing a request.
func (lb *leakyBucket) Status() Status {
	lb.mu.Lock()
	defer lb.mu.Unlock()

	now := time.Now()
	lb.leak(now)
	return Status{
		Limit:      lb.capacity,
		Remaining:  max(lb.capacity-lb.queued, 0),
		RetryAfter: lb.leakTime(lb.queued-lb.capacity+1, now),
		ResetAfter: lb.leakTime(lb.queued, now),
	}
}

// leakTime returns how long until n more requests leave the queue.
// Must be called with mu locked, right after leak.
func (lb *leakyBucket) leakTime(n int, now time.Time) time.Duration {
	if n <= 0 {
		return 0
	}
	return lb.lastLeak.Add(time.Duration(n) * lb.leakInterval).Sub(now)
}

// Idle reports whether the queue has drained.
func (lb *leakyBucket) Idle() bool {
	lb.mu.Lock()
	defer lb.mu.Unlock()

	lb.leak(time.Now())
	return lb.queued == 0
}
