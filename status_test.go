package kazrl

import (
	"testing"
	"time"
)

// near reports whether got is want or a little less: time passes between
// the request and the Status call.
func near(got, want time.Duration) bool {
	return got > want-100*time.Millisecond && got <= want
}

func TestStatus(t *testing.T) {
	// Rate 1 with burst 2. The token and leaky buckets free one slot per
	// second; the sliding window frees a slot 2s after the request took it.
	tests := []struct {
		name       string
		newLimiter func() RateLimiter
		oneReset   time.Duration // ResetAfter after one request
		fullRetry  time.Duration // RetryAfter after two
		fullReset  time.Duration // ResetAfter after two
	}{
		{"TokenBucket", func() RateLimiter { return NewTokenBucket(1, 2) }, time.Second, time.Second, 2 * time.Second},
		{"LeakyBucket", func() RateLimiter { return NewLeakyBucket(1, 2) }, time.Second, time.Second, 2 * time.Second},
		{"SlidingWindow", func() RateLimiter { return NewSlidingWindow(1, 2) }, 2 * time.Second, 2 * time.Second, 2 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			limiter := tt.newLimiter()
			status := limiter.(StatusReporter).Status

			if s := status(); s != (Status{Limit: 2, Remaining: 2}) {
				t.Errorf("new limiter: got %+v", s)
			}

			limiter.Allow()
			if s := status(); s.Limit != 2 || s.Remaining != 1 || s.RetryAfter != 0 || !near(s.ResetAfter, tt.oneReset) {
				t.Errorf("after one request: got %+v, want Remaining 1, RetryAfter 0, ResetAfter about %v", s, tt.oneReset)
			}

			// The two Status calls above took nothing, so the second request passes.
			if !limiter.Allow() {
				t.Fatal("expected the second request to pass")
			}
			if s := status(); s.Remaining != 0 || !near(s.RetryAfter, tt.fullRetry) || !near(s.ResetAfter, tt.fullReset) {
				t.Errorf("full: got %+v, want Remaining 0, RetryAfter about %v, ResetAfter about %v", s, tt.fullRetry, tt.fullReset)
			}
		})
	}
}
