package kazrl

import (
	"context"
	"math"
	"testing"
	"time"
)

// Rate 20 with burst 1: one slot every 50ms.
var oneSlotLimiters = map[string]func() RateLimiter{
	"TokenBucket":   func() RateLimiter { return NewTokenBucket(20, 1) },
	"LeakyBucket":   func() RateLimiter { return NewLeakyBucket(20, 1) },
	"SlidingWindow": func() RateLimiter { return NewSlidingWindow(20, 1) },
}

func TestWaitReservesItsSlot(t *testing.T) {
	for name, newLimiter := range oneSlotLimiters {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			limiter := newLimiter()
			limiter.Allow()

			// Each Wait takes the next free slot, so the second one returns
			// two slots after the Allow, not one.
			for i := 0; i < 2; i++ {
				if err := limiter.Wait(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			if elapsed := time.Since(start); elapsed < 95*time.Millisecond {
				t.Errorf("Expected two waits to take 100ms, took %v", elapsed)
			}
			if limiter.Allow() {
				t.Error("Expected the slot of the last Wait to be in use")
			}
		})
	}
}

func TestSlidingWindowRefusesMoreThanItsBurst(t *testing.T) {
	limiter := NewSlidingWindow(20, 1)

	if d := limiter.ReserveN(2); d != math.MaxInt64 {
		t.Errorf("Expected ReserveN beyond the burst never to fit, got %v", d)
	}
	if err := limiter.WaitN(context.Background(), 2); err == nil {
		t.Error("Expected WaitN beyond the burst to fail")
	}
	if !limiter.Allow() {
		t.Error("Expected the refused calls to reserve nothing")
	}
}

func TestIdle(t *testing.T) {
	for name, newLimiter := range oneSlotLimiters {
		t.Run(name, func(t *testing.T) {
			limiter := newLimiter()
			idler := limiter.(Idler)

			if !idler.Idle() {
				t.Error("Expected a new limiter to be idle")
			}
			limiter.Allow()
			if idler.Idle() {
				t.Error("Expected a used limiter not to be idle")
			}
			time.Sleep(100 * time.Millisecond)
			if !idler.Idle() {
				t.Error("Expected the limiter to be idle once its slot is free again")
			}
		})
	}
}
