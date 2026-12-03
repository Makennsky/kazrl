package redisrl

import (
	"context"
	"errors"
	"math"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/makennsky/kazrl"
	"github.com/makennsky/kazrl/middleware"
	"github.com/redis/rueidis"
)

// countingClient counts the scripts sent to Redis: miniredis's CommandCount
// skips the ones SetError fails.
type countingClient struct {
	rueidis.Client
	scripts atomic.Int64
}

func (c *countingClient) Do(ctx context.Context, cmd rueidis.Completed) rueidis.RedisResult {
	if cmd.Commands()[0] == "EVALSHA" {
		c.scripts.Add(1)
	}
	return c.Client.Do(ctx, cmd)
}

func TestFallback(t *testing.T) {
	for _, failClosed := range []bool{false, true} {
		t.Run("FailClosed="+strconv.FormatBool(failClosed), func(t *testing.T) {
			var errs int
			// Redis allows 5 at once, the fallback 1, so the answers tell
			// which one decided.
			m, limiters, _ := setup(t, Config{
				Config:     kazrl.Config{Rate: 1, Burst: 5},
				FailClosed: failClosed,
				Fallback:   middleware.NewLimiterMap(func() kazrl.RateLimiter { return kazrl.NewTokenBucket(1, 1) }),
				OnError:    func(error) { errs++ },
			})
			limiters.breakAfter = math.MaxInt32 // this test is about the fallback alone
			m.SetError("down")
			limiter := limiters.Get("a")

			if !limiter.Allow() {
				t.Error("expected the fallback to pass the first request")
			}
			if s := limiter.(kazrl.StatusReporter).Status(); s.Limit != 1 || s.Remaining != 0 || s.RetryAfter <= 0 {
				t.Errorf("expected the fallback's status, got %+v", s)
			}
			if limiters.Get("a").Allow() {
				t.Error("expected the fallback to deny the second request of the key")
			}
			if got := limiter.Reserve(); got <= 0 || got > 2*time.Second {
				t.Errorf("Reserve: expected the fallback's wait, got %v", got)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			defer cancel()
			if err := limiter.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("Wait: expected the fallback to wait past the deadline, got %v", err)
			}
			if !limiters.Get("b").Allow() {
				t.Error("expected another key to get its own fallback limit")
			}
			if s := limiters.Get("c").(kazrl.StatusReporter).Status(); s.Limit != 1 || s.Remaining != 1 {
				t.Errorf("Status of a new key: expected the fallback's, got %+v", s)
			}
			if errs != 6 {
				t.Errorf("expected OnError for each of the 6 Redis calls, got %d", errs)
			}

			m.SetError("")
			if !limiter.Allow() {
				t.Error("expected Redis to decide again once it answers")
			}
			if s := limiter.(kazrl.StatusReporter).Status(); s.Limit != 5 || s.Remaining != 4 {
				t.Errorf("expected Redis's status again, got %+v", s)
			}
		})
	}
}

func TestBreaker(t *testing.T) {
	for _, failClosed := range []bool{false, true} {
		t.Run("FailClosed="+strconv.FormatBool(failClosed), func(t *testing.T) {
			var errs atomic.Int32
			m, limiters, _ := setup(t, Config{
				Config:     kazrl.Config{Rate: 1, Burst: 5},
				FailClosed: failClosed,
				OnError:    func(error) { errs.Add(1) },
			})
			client := &countingClient{Client: limiters.client}
			limiters.client = client
			limiters.failingFor = 0 // TestBreakerWaitsForTimeout checks it
			limiter := limiters.Get("a")
			expire := func() { limiters.openUntil.Store(time.Now().UnixNano()) }
			calls := func(f func()) int64 {
				before := client.scripts.Load()
				f()
				return client.scripts.Load() - before
			}

			m.SetError("down")
			if got := calls(func() {
				for i := 0; i < 5; i++ {
					limiter.Allow()
				}
			}); got != 5 {
				t.Fatalf("expected 5 failed calls to reach Redis, got %d", got)
			}

			if got := calls(func() {
				for i := 0; i < 10; i++ {
					if limiter.Allow() == failClosed {
						t.Error("expected an open breaker to decide as on a Redis error")
					}
				}
				if err := limiter.Wait(context.Background()); (err != nil) != failClosed {
					t.Errorf("Wait with an open breaker: got %v", err)
				}
			}); got != 0 || errs.Load() != 5 {
				t.Errorf("expected no Redis call and no OnError while open, got %d calls and %d errors", got, errs.Load())
			}

			// Once the second is up, one call tries Redis however many come.
			expire()
			if got := calls(func() {
				var wg sync.WaitGroup
				for i := 0; i < 16; i++ {
					wg.Add(1)
					go func() {
						defer wg.Done()
						limiter.Allow()
					}()
				}
				wg.Wait()
			}); got != 1 || errs.Load() != 6 {
				t.Errorf("expected one failed try of Redis, got %d calls and %d errors", got, errs.Load())
			}
			if got := calls(func() { limiter.Allow() }); got != 0 {
				t.Errorf("expected a failed try to open the breaker again, got %d calls", got)
			}

			expire()
			m.SetError("")
			if got := calls(func() {
				for i := 0; i < 4; i++ {
					if !limiter.Allow() {
						t.Error("expected Redis to pass the burst once it answers")
					}
				}
			}); got != 4 {
				t.Errorf("expected a successful try to close the breaker, got %d calls", got)
			}

			// A success clears the count: 4 errors, a success and 4 more
			// errors all reach Redis.
			if got := calls(func() {
				m.SetError("down")
				for i := 0; i < 4; i++ {
					limiter.Allow()
				}
				m.SetError("")
				limiter.Allow()
				m.SetError("down")
				for i := 0; i < 4; i++ {
					limiter.Allow()
				}
			}); got != 9 {
				t.Errorf("expected a success to clear the error count, got %d calls", got)
			}
		})
	}
}

func TestBreakerWaitsForTimeout(t *testing.T) {
	m, limiters, _ := setup(t, Config{Config: kazrl.Config{Rate: 1, Burst: 5}, OnError: func(error) {}})
	client := &countingClient{Client: limiters.client}
	limiters.client = client
	limiters.failingFor = 200 * time.Millisecond // wide, so a slow runner still makes 10 calls in it
	limiter := limiters.Get("a")
	calls := func(n int) int64 {
		before := client.scripts.Load()
		for i := 0; i < n; i++ {
			limiter.Allow()
		}
		return client.scripts.Load() - before
	}

	// A burst of errors, as a cluster gives between the successes of its
	// healthy nodes, keeps the breaker closed.
	m.SetError("down")
	if got := calls(10); got != 10 {
		t.Errorf("expected errors shorter than the timeout to keep calling Redis, got %d of 10", got)
	}

	// A success restarts the clock: the errors above are now older than
	// the timeout, and the next ones must not count from them.
	time.Sleep(250 * time.Millisecond)
	m.SetError("")
	calls(1)
	m.SetError("down")
	if got := calls(6); got != 6 {
		t.Errorf("expected a success to restart the clock, got %d of 6 calls", got)
	}

	time.Sleep(250 * time.Millisecond)
	calls(1)
	if got := calls(3); got != 0 {
		t.Errorf("expected errors over the timeout to open the breaker, got %d calls", got)
	}
}

func TestBreakerIgnoresCancelledCallers(t *testing.T) {
	m, limiters, _ := setup(t, Config{Config: kazrl.Config{Rate: 1, Burst: 1}})
	m.SetError("down")
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	limiter := limiters.Get("a")
	for i := 0; i < 10; i++ {
		if err := limiter.Wait(cancelled); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected the caller's error, got %v", err)
		}
	}
	if limiters.failures.Load() != 0 || limiters.openUntil.Load() != 0 {
		t.Error("expected callers that gave up to leave the breaker closed")
	}
}

func TestBreakerConcurrent(t *testing.T) {
	m, limiters, _ := setup(t, Config{
		Config:   kazrl.Config{Rate: 1e9, Burst: 1e9},
		Fallback: middleware.NewLimiterMap(func() kazrl.RateLimiter { return kazrl.NewTokenBucket(1e9, 1e9) }),
		OnError:  func(error) {},
	})
	limiters.failingFor = 0
	limiters.breakFor = time.Millisecond

	// Redis fails and recovers while 64 goroutines decide; under -race this
	// checks the breaker's state, and every decision must come back.
	done := make(chan struct{})
	go func() {
		for i := 0; ; i++ {
			select {
			case <-done:
				return
			case <-time.After(2 * time.Millisecond):
				if i%2 == 0 {
					m.SetError("down")
				} else {
					m.SetError("")
				}
			}
		}
	}()

	var admitted atomic.Int64
	var wg sync.WaitGroup
	for g := 0; g < 64; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if limiters.Get(strconv.Itoa(i % 4)).Allow() {
					admitted.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	close(done)

	if got := admitted.Load(); got != 64*50 {
		t.Errorf("expected Redis or the fallback to pass all %d requests, got %d", 64*50, got)
	}
}
