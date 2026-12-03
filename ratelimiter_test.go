package kazrl

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTokenBucketAllow(t *testing.T) {
	limiter := NewTokenBucket(10, 5) // 10 req/s, burst 5

	// Should allow burst requests immediately
	for i := 0; i < 5; i++ {
		if !limiter.Allow() {
			t.Errorf("request %d should be allowed", i)
		}
	}

	// 6th request should be denied (bucket empty)
	if limiter.Allow() {
		t.Error("request should be denied after burst")
	}

	// Wait for refill
	time.Sleep(200 * time.Millisecond) // ~2 tokens

	// Should allow 2 more requests
	if !limiter.Allow() {
		t.Error("request should be allowed after refill")
	}
	if !limiter.Allow() {
		t.Error("request should be allowed after refill")
	}

	// Next should be denied
	if limiter.Allow() {
		t.Error("request should be denied")
	}
}

func TestTokenBucketAllowN(t *testing.T) {
	limiter := NewTokenBucket(10, 10)

	if !limiter.AllowN(5) {
		t.Error("AllowN(5) should succeed")
	}

	if !limiter.AllowN(5) {
		t.Error("AllowN(5) should succeed")
	}

	if limiter.AllowN(1) {
		t.Error("AllowN(1) should fail after consuming all tokens")
	}
}

func TestTokenBucketWait(t *testing.T) {
	limiter := NewTokenBucket(10, 2)

	// Exhaust tokens
	limiter.AllowN(2)

	ctx := context.Background()
	start := time.Now()

	// This should wait ~100ms for 1 token
	if err := limiter.Wait(ctx); err != nil {
		t.Errorf("Wait failed: %v", err)
	}

	elapsed := time.Since(start)
	if elapsed < 50*time.Millisecond {
		t.Errorf("Wait returned too quickly: %v", elapsed)
	}
}

func TestTokenBucketWaitContextCancellation(t *testing.T) {
	limiter := NewTokenBucket(1, 1)
	limiter.Allow() // Exhaust

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := limiter.Wait(ctx)
	if err == nil {
		t.Error("Wait should return error when context is cancelled")
	}
	if err != context.DeadlineExceeded {
		t.Errorf("expected DeadlineExceeded, got %v", err)
	}
}

func TestLeakyBucketAllow(t *testing.T) {
	limiter := NewLeakyBucket(10, 5) // 10 req/s, capacity 5

	// Should allow up to capacity
	for i := 0; i < 5; i++ {
		if !limiter.Allow() {
			t.Errorf("request %d should be allowed", i)
		}
	}

	// 6th request should be denied (queue full)
	if limiter.Allow() {
		t.Error("request should be denied when queue is full")
	}

	// Wait for leak
	time.Sleep(150 * time.Millisecond) // ~1-2 items leaked

	// Should allow new request
	if !limiter.Allow() {
		t.Error("request should be allowed after leak")
	}
}

func TestLeakyBucketAllowN(t *testing.T) {
	limiter := NewLeakyBucket(10, 10)

	if !limiter.AllowN(10) {
		t.Error("AllowN(10) should succeed")
	}

	if limiter.AllowN(1) {
		t.Error("AllowN(1) should fail when queue is full")
	}
}

func TestSlidingWindowAllow(t *testing.T) {
	limiter := NewSlidingWindow(10, 5) // 10 req/s, burst 5

	// Should allow up to burst
	for i := 0; i < 5; i++ {
		if !limiter.Allow() {
			t.Errorf("request %d should be allowed", i)
		}
	}

	// Next should be denied
	if limiter.Allow() {
		t.Error("request should be denied after reaching limit")
	}

	// Wait for full window to slide (window is 0.5s for rate=10/s, burst=5)
	time.Sleep(600 * time.Millisecond)

	// Now should be allowed
	if !limiter.Allow() {
		t.Error("request should be allowed after window slides")
	}
}

func TestSlidingWindowAllowN(t *testing.T) {
	limiter := NewSlidingWindow(10, 10)

	if !limiter.AllowN(5) {
		t.Error("AllowN(5) should succeed")
	}

	if !limiter.AllowN(5) {
		t.Error("AllowN(5) should succeed")
	}

	if limiter.AllowN(1) {
		t.Error("AllowN(1) should fail after reaching limit")
	}
}

func TestNewConfig(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{
			name: "TokenBucket",
			cfg: Config{
				Algorithm: TokenBucket,
				Rate:      10,
				Burst:     5,
			},
		},
		{
			name: "LeakyBucket",
			cfg: Config{
				Algorithm: LeakyBucket,
				Rate:      10,
				Burst:     5,
			},
		},
		{
			name: "SlidingWindow",
			cfg: Config{
				Algorithm: SlidingWindow,
				Rate:      10,
				Burst:     5,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			limiter := New(tt.cfg)
			if limiter == nil {
				t.Error("New should return non-nil limiter")
			}

			// Basic functionality test
			if !limiter.Allow() {
				t.Error("first request should be allowed")
			}
		})
	}
}

// TestConcurrentAccess hammers each limiter from many goroutines with Allow,
// AllowN and Reserve. Nothing refills at this rate during the test, so
// exactly the burst passes: more is over-admission, less a lost slot.
func TestConcurrentAccess(t *testing.T) {
	const burst, goroutines, calls = 100, 64, 50
	limiters := map[string]func() RateLimiter{
		"TokenBucket":   func() RateLimiter { return NewTokenBucket(0.001, burst) },
		"LeakyBucket":   func() RateLimiter { return NewLeakyBucket(0.001, burst) },
		"SlidingWindow": func() RateLimiter { return NewSlidingWindow(0.001, burst) },
	}

	for name, newLimiter := range limiters {
		t.Run(name, func(t *testing.T) {
			if got := admitConcurrently(newLimiter(), goroutines, calls); got != burst {
				t.Errorf("expected exactly %d admitted, got %d", burst, got)
			}
		})
	}
}

// admitConcurrently calls the limiter from goroutines, calls times each,
// and returns how many requests it let through right away.
func admitConcurrently(limiter RateLimiter, goroutines, calls int) int64 {
	var admitted atomic.Int64
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < calls; i++ {
				switch i % 3 {
				case 0:
					if limiter.AllowN(2) {
						admitted.Add(2)
					}
				case 1:
					if limiter.Allow() {
						admitted.Add(1)
					}
				case 2:
					if limiter.Reserve() == 0 {
						admitted.Add(1)
					}
				}
			}
		}()
	}
	wg.Wait()
	return admitted.Load()
}

func TestReserve(t *testing.T) {
	limiter := NewTokenBucket(10, 2)

	// First 2 should be immediate
	if d := limiter.Reserve(); d != 0 {
		t.Errorf("first reserve should be immediate, got %v", d)
	}
	if d := limiter.Reserve(); d != 0 {
		t.Errorf("second reserve should be immediate, got %v", d)
	}

	// Third should require waiting
	d := limiter.Reserve()
	if d == 0 {
		t.Error("third reserve should require waiting")
	}
	if d < 50*time.Millisecond || d > 150*time.Millisecond {
		t.Errorf("wait duration out of expected range: %v", d)
	}
}

func TestPanicOnInvalidConfig(t *testing.T) {
	tests := []struct {
		name string
		fn   func()
	}{
		{
			name: "TokenBucket negative rate",
			fn:   func() { NewTokenBucket(-1, 10) },
		},
		{
			name: "TokenBucket zero rate",
			fn:   func() { NewTokenBucket(0, 10) },
		},
		{
			name: "TokenBucket negative burst",
			fn:   func() { NewTokenBucket(10, -1) },
		},
		{
			name: "TokenBucket zero burst",
			fn:   func() { NewTokenBucket(10, 0) },
		},
		{
			name: "LeakyBucket negative rate",
			fn:   func() { NewLeakyBucket(-1, 10) },
		},
		{
			name: "SlidingWindow negative rate",
			fn:   func() { NewSlidingWindow(-1, 10) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil {
					t.Error("expected panic but got none")
				}
			}()
			tt.fn()
		})
	}
}
