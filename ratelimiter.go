// Package kazrl provides zero-dependency rate limiting with multiple algorithms.
package kazrl

import (
	"context"
	"time"
)

// RateLimiter defines the interface for all rate limiting algorithms.
type RateLimiter interface {
	// Allow checks if a request is allowed under the current rate limit.
	// Returns true if the request can proceed, false otherwise.
	Allow() bool

	// AllowN checks if n requests are allowed under the current rate limit.
	AllowN(n int) bool

	// Wait blocks until the rate limiter allows a request to proceed.
	// Returns an error if the context is cancelled.
	Wait(ctx context.Context) error

	// WaitN blocks until the rate limiter allows n requests to proceed.
	WaitN(ctx context.Context, n int) error

	// Reserve reserves a slot for a future request and returns the time
	// to wait before the request should be allowed.
	Reserve() time.Duration

	// ReserveN reserves n slots for future requests and returns the time
	// to wait before the requests should be allowed. A sliding window returns
	// math.MaxInt64 and reserves nothing when n exceeds its burst.
	ReserveN(n int) time.Duration
}

// Idler is implemented by every limiter of this package. Idle reports whether
// the limiter is back in its initial state, so a per-key map can drop it
// without changing any decision.
type Idler interface {
	Idle() bool
}

// Status is a limiter's state, as the middleware reports it in the
// X-RateLimit-* and Retry-After headers.
type Status struct {
	// Limit is the number of requests the limiter allows at once, its burst.
	Limit int
	// Remaining is the number of requests the limiter would allow now.
	Remaining int
	// RetryAfter is the wait before the next request is allowed, 0 if one is
	// allowed now.
	RetryAfter time.Duration
	// ResetAfter is the wait until Remaining is back to Limit.
	ResetAfter time.Duration
}

// StatusReporter is implemented by every limiter of this package. Status
// reserves nothing.
type StatusReporter interface {
	Status() Status
}

// Algorithm represents the type of rate limiting algorithm to use.
type Algorithm int

const (
	// TokenBucket algorithm maintains a bucket of tokens that refills at a constant rate.
	// Requests consume tokens from the bucket. If the bucket is empty, requests are denied.
	TokenBucket Algorithm = iota

	// LeakyBucket algorithm processes requests at a constant rate regardless of input rate.
	// Excess requests are queued (up to bucket capacity) and overflow is rejected.
	LeakyBucket

	// SlidingWindow algorithm tracks requests within a sliding time window.
	// It provides a more accurate rate limiting compared to fixed windows.
	SlidingWindow
)

// Config contains configuration for creating a rate limiter.
type Config struct {
	// Algorithm specifies which rate limiting algorithm to use.
	Algorithm Algorithm

	// Rate is the number of requests allowed per second.
	Rate float64

	// Burst is the maximum number of requests that can be served at once.
	// For TokenBucket: maximum bucket capacity.
	// For LeakyBucket: maximum queue size.
	// For SlidingWindow: maximum requests in the window.
	Burst int
}

// New creates a new rate limiter with the specified configuration.
func New(cfg Config) RateLimiter {
	switch cfg.Algorithm {
	case TokenBucket:
		return NewTokenBucket(cfg.Rate, cfg.Burst)
	case LeakyBucket:
		return NewLeakyBucket(cfg.Rate, cfg.Burst)
	case SlidingWindow:
		return NewSlidingWindow(cfg.Rate, cfg.Burst)
	default:
		return NewTokenBucket(cfg.Rate, cfg.Burst)
	}
}
