package kazrl

import (
	"context"
	"math"
	"sync"
	"time"
)

// tokenBucket implements the Token Bucket rate limiting algorithm.
// Tokens are added to the bucket at a constant rate up to the maximum capacity.
// Each request consumes one or more tokens. If insufficient tokens are available,
// the request is denied or delayed.
type tokenBucket struct {
	mu sync.Mutex

	rate       float64   // tokens per second
	burst      int       // maximum bucket capacity
	tokens     float64   // current number of tokens
	lastUpdate time.Time // last time tokens were added
}

// NewTokenBucket creates a new token bucket rate limiter.
// rate: number of tokens added per second
// burst: maximum number of tokens the bucket can hold
func NewTokenBucket(rate float64, burst int) RateLimiter {
	if rate <= 0 {
		panic("rate must be positive")
	}
	if burst <= 0 {
		panic("burst must be positive")
	}

	return &tokenBucket{
		rate:       rate,
		burst:      burst,
		tokens:     float64(burst), // start with full bucket
		lastUpdate: time.Now(),
	}
}

// refillTokens adds tokens based on elapsed time since last update.
// Must be called with mu locked.
func (tb *tokenBucket) refillTokens(now time.Time) {
	elapsed := now.Sub(tb.lastUpdate).Seconds()
	tb.tokens += elapsed * tb.rate
	if tb.tokens > float64(tb.burst) {
		tb.tokens = float64(tb.burst)
	}
	tb.lastUpdate = now
}

// Idle reports whether the bucket has refilled to its burst.
func (tb *tokenBucket) Idle() bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	tb.refillTokens(time.Now())
	return tb.tokens >= float64(tb.burst)
}

// Status reports the bucket's state without taking a token.
func (tb *tokenBucket) Status() Status {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	tb.refillTokens(time.Now())
	return Status{
		Limit:      tb.burst,
		Remaining:  max(int(tb.tokens), 0),
		RetryAfter: tb.refillTime(1 - tb.tokens),
		ResetAfter: tb.refillTime(float64(tb.burst) - tb.tokens),
	}
}

// refillTime returns how long the bucket takes to gain the given tokens.
func (tb *tokenBucket) refillTime(tokens float64) time.Duration {
	if tokens <= 0 {
		return 0
	}
	return time.Duration(math.Ceil(tokens / tb.rate * float64(time.Second)))
}

// Allow checks if a single request is allowed.
func (tb *tokenBucket) Allow() bool {
	return tb.AllowN(1)
}

// AllowN checks if n requests are allowed.
func (tb *tokenBucket) AllowN(n int) bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	now := time.Now()
	tb.refillTokens(now)

	if tb.tokens >= float64(n) {
		tb.tokens -= float64(n)
		return true
	}
	return false
}

// Wait blocks until a single request is allowed or context is cancelled.
func (tb *tokenBucket) Wait(ctx context.Context) error {
	return tb.WaitN(ctx, 1)
}

// WaitN blocks until n requests are allowed or context is cancelled.
func (tb *tokenBucket) WaitN(ctx context.Context, n int) error {
	waitDuration := tb.ReserveN(n)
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
func (tb *tokenBucket) Reserve() time.Duration {
	return tb.ReserveN(1)
}

// ReserveN returns the duration to wait before n requests should be allowed.
// Returns 0 if the requests can be served immediately.
func (tb *tokenBucket) ReserveN(n int) time.Duration {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	now := time.Now()
	tb.refillTokens(now)

	if tb.tokens >= float64(n) {
		tb.tokens -= float64(n)
		return 0
	}

	// Calculate how long to wait for enough tokens
	tokensNeeded := float64(n) - tb.tokens
	waitSeconds := tokensNeeded / tb.rate

	// Reserve these tokens for the future
	tb.tokens = -tokensNeeded

	return time.Duration(math.Ceil(waitSeconds * float64(time.Second)))
}
