package redisrl

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/makennsky/kazrl"
	"github.com/makennsky/kazrl/middleware"
	"github.com/redis/rueidis"
)

// setup returns the limiters of cfg on a miniredis whose clock stands still
// until advance moves it, expiring keys on the way.
func setup(t *testing.T, cfg Config) (m *miniredis.Miniredis, limiters *Limiters, advance func(time.Duration)) {
	t.Helper()
	m = miniredis.RunT(t)
	now := time.Unix(1_700_000_000, 0)
	m.SetTime(now)

	// miniredis has no CLIENT TRACKING, which rueidis's cache needs.
	client, err := rueidis.NewClient(rueidis.ClientOption{InitAddress: []string{m.Addr()}, DisableCache: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)

	cfg.Client = client
	if cfg.OnError == nil {
		// Without it a broken script would pass every request unnoticed.
		cfg.OnError = func(err error) { t.Errorf("Redis error: %v", err) }
	}
	if cfg.Prefix == "" {
		cfg.Prefix = "test:"
	}
	return m, New(cfg), func(d time.Duration) {
		now = now.Add(d)
		m.SetTime(now)
		m.FastForward(d)
	}
}

var algorithms = []struct {
	name      string
	algorithm kazrl.Algorithm
	oneReset  time.Duration // ResetAfter after one request, rate 1 burst 2
	fullRetry time.Duration // RetryAfter after two
	fullReset time.Duration // ResetAfter after two
}{
	{"TokenBucket", kazrl.TokenBucket, time.Second, time.Second, 2 * time.Second},
	{"LeakyBucket", kazrl.LeakyBucket, time.Second, time.Second, 2 * time.Second},
	{"SlidingWindow", kazrl.SlidingWindow, 2 * time.Second, 2 * time.Second, 2 * time.Second},
}

func TestAlgorithms(t *testing.T) {
	// The same expectations as the core's TestStatus, exact here because
	// the Redis clock stands still.
	for _, tt := range algorithms {
		t.Run(tt.name, func(t *testing.T) {
			m, limiters, advance := setup(t, Config{Config: kazrl.Config{Algorithm: tt.algorithm, Rate: 1, Burst: 2}})
			status := func() kazrl.Status { return limiters.Get("a").(kazrl.StatusReporter).Status() }

			if s := status(); s != (kazrl.Status{Limit: 2, Remaining: 2}) {
				t.Errorf("new key: got %+v", s)
			}
			if m.Exists("test:a") {
				t.Error("Status wrote the key")
			}

			limiter := limiters.Get("a")
			limiter.Allow()
			if s := status(); s != (kazrl.Status{Limit: 2, Remaining: 1, ResetAfter: tt.oneReset}) {
				t.Errorf("after one request: got %+v, want ResetAfter %v", s, tt.oneReset)
			}

			if !limiter.Allow() {
				t.Fatal("expected the second request to pass")
			}
			want := kazrl.Status{Limit: 2, RetryAfter: tt.fullRetry, ResetAfter: tt.fullReset}
			commands := m.CommandCount()
			if s := limiter.(kazrl.StatusReporter).Status(); s != want {
				t.Errorf("full: got %+v, want %+v", s, want)
			}
			if m.CommandCount() != commands {
				t.Error("expected Status after Allow to report without calling Redis")
			}
			if limiter.Allow() {
				t.Error("expected the third request to be denied")
			}
			if ttl := m.TTL("test:a"); ttl != tt.fullReset {
				t.Errorf("expected the key to expire in %v, got %v", tt.fullReset, ttl)
			}
			if !limiters.Get("b").Allow() {
				t.Error("expected another key to have its own limit")
			}

			advance(tt.fullReset)
			if m.Exists("test:a") {
				t.Error("expected the key to expire once the limit is back to its burst")
			}
			if !limiter.Allow() || !limiter.Allow() || limiter.Allow() {
				t.Error("expected the burst again, then a denial")
			}
		})
	}
}

func TestReserve(t *testing.T) {
	// Rate 1, burst 1: every algorithm gives the next slots 1s apart.
	for _, tt := range algorithms {
		t.Run(tt.name, func(t *testing.T) {
			m, limiters, _ := setup(t, Config{Config: kazrl.Config{Algorithm: tt.algorithm, Rate: 1, Burst: 1}})
			limiter := limiters.Get("a")

			for i, want := range []time.Duration{0, time.Second, 2 * time.Second} {
				if got := limiter.Reserve(); got != want {
					t.Errorf("reservation %d: got %v, want %v", i, got, want)
				}
			}

			if tt.algorithm != kazrl.SlidingWindow {
				return
			}
			commands := m.CommandCount()
			if got := limiter.ReserveN(2); got != math.MaxInt64 {
				t.Errorf("ReserveN above the burst: got %v, want math.MaxInt64", got)
			}
			if err := limiter.WaitN(context.Background(), 2); err == nil {
				t.Error("WaitN above the burst: expected an error")
			}
			if m.CommandCount() != commands {
				t.Error("expected no Redis call for n above the burst")
			}
		})
	}
}

func TestWait(t *testing.T) {
	_, limiters, _ := setup(t, Config{Config: kazrl.Config{Rate: 100, Burst: 1}})
	limiter := limiters.Get("a")
	limiter.Allow()

	start := time.Now()
	if err := limiter.Wait(context.Background()); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if waited := time.Since(start); waited < 10*time.Millisecond {
		t.Errorf("expected to wait 10ms for the next token, waited %v", waited)
	}

	// The clock stands still, so the next token is 20ms away now.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	if err := limiter.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected the deadline, got %v", err)
	}

	cancelled, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if err := limiter.Wait(cancelled); !errors.Is(err, context.Canceled) {
		t.Errorf("expected a cancelled caller's error, got %v", err)
	}
}

func TestRedisFailure(t *testing.T) {
	for _, failClosed := range []bool{false, true} {
		t.Run("FailClosed="+strconv.FormatBool(failClosed), func(t *testing.T) {
			var errs int
			m, limiters, _ := setup(t, Config{
				Config:     kazrl.Config{Rate: 1, Burst: 1},
				FailClosed: failClosed,
				OnError:    func(error) { errs++ },
			})
			m.SetError("down")
			limiter := limiters.Get("a")

			if got := limiter.Allow(); got == failClosed {
				t.Errorf("Allow: got %v", got)
			}
			if s := limiter.(kazrl.StatusReporter).Status(); s != (kazrl.Status{Limit: 1}) {
				t.Errorf("Status: got %+v, want only the limit", s)
			}
			wantWait := time.Duration(0)
			if failClosed {
				wantWait = math.MaxInt64
			}
			if got := limiter.Reserve(); got != wantWait {
				t.Errorf("Reserve: got %v, want %v", got, wantWait)
			}
			if err := limiter.Wait(context.Background()); (err != nil) != failClosed {
				t.Errorf("Wait: got %v", err)
			}
			if errs != 3 {
				t.Errorf("expected OnError for Allow, Reserve and Wait, got %d calls", errs)
			}
		})
	}
}

func TestMiddleware(t *testing.T) {
	_, limiters, _ := setup(t, Config{Config: kazrl.Config{Rate: 1, Burst: 1}})
	handler := middleware.HTTPWithLimiters(limiters, middleware.KeyByIP)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	serve := func(remoteAddr string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = remoteAddr
		handler.ServeHTTP(w, r)
		return w
	}

	serve("10.0.0.1:1234")
	denied := serve("10.0.0.1:1234")
	if denied.Code != http.StatusTooManyRequests || denied.Header().Get("Retry-After") != "1" || denied.Header().Get("X-RateLimit-Limit") != "1" {
		t.Errorf("expected 429 with Retry-After 1 and X-RateLimit-Limit 1, got %d %v", denied.Code, denied.Header())
	}
	if other := serve("10.0.0.2:1234"); other.Code != http.StatusOK || other.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Errorf("expected another client to pass with Remaining 0, got %d %v", other.Code, other.Header())
	}
}

func TestNewPanics(t *testing.T) {
	_, limiters, _ := setup(t, Config{Config: kazrl.Config{Rate: 1, Burst: 1}})
	valid := Config{Config: kazrl.Config{Rate: 1, Burst: 1}, Client: limiters.client, Prefix: "p:"}

	for name, change := range map[string]func(*Config){
		"no client": func(c *Config) { c.Client = nil },
		"no prefix": func(c *Config) { c.Prefix = "" },
		"no rate":   func(c *Config) { c.Rate = 0 },
		"no burst":  func(c *Config) { c.Burst = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := valid
			change(&cfg)
			defer func() {
				if recover() == nil {
					t.Error("expected a panic")
				}
			}()
			New(cfg)
		})
	}
}

// TestRealRedis runs against the Redis at KAZRL_REDIS_ADDR, to catch what
// miniredis's Lua does differently.
func TestRealRedis(t *testing.T) {
	addr := os.Getenv("KAZRL_REDIS_ADDR")
	if addr == "" {
		t.Skip("KAZRL_REDIS_ADDR is not set")
	}
	client, err := rueidis.NewClient(rueidis.ClientOption{InitAddress: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	for _, tt := range algorithms {
		t.Run(tt.name, func(t *testing.T) {
			prefix := "kazrl-test:" + strconv.FormatInt(time.Now().UnixNano(), 10) + ":"
			limiters := New(Config{Config: kazrl.Config{Algorithm: tt.algorithm, Rate: 1, Burst: 2}, Client: client, Prefix: prefix})
			defer client.Do(context.Background(), client.B().Del().Key(prefix+"a").Build())

			limiter := limiters.Get("a")
			if !limiter.Allow() || !limiter.Allow() || limiter.Allow() {
				t.Fatal("expected two requests to pass and the third to be denied")
			}
			s := limiter.(kazrl.StatusReporter).Status()
			if s.Limit != 2 || s.Remaining != 0 || s.RetryAfter <= 0 || s.RetryAfter > tt.fullRetry || s.ResetAfter > tt.fullReset {
				t.Errorf("got %+v, want Remaining 0, RetryAfter up to %v, ResetAfter up to %v", s, tt.fullRetry, tt.fullReset)
			}
			ttl, err := client.Do(context.Background(), client.B().Pttl().Key(prefix+"a").Build()).AsInt64()
			if err != nil || ttl <= 0 || ttl > tt.fullReset.Milliseconds() {
				t.Errorf("expected the key to expire within %v, got %dms (%v)", tt.fullReset, ttl, err)
			}
		})
	}
}
