// Package redisrl keeps kazrl rate limits in Redis, so every instance of a
// service shares them. Each decision is one Lua script on one key, run with
// rueidis, which pipelines the scripts of concurrent requests.
package redisrl

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/makennsky/kazrl"
	"github.com/redis/rueidis"
)

// Config configures the limiters of a Limiters.
type Config struct {
	// Algorithm, Rate and Burst mean what they mean in the core package.
	kazrl.Config

	// Client is the Redis client: a single node, a cluster or a sentinel.
	Client rueidis.Client

	// Prefix starts every key, so limiters with other settings never share
	// counts. Required.
	Prefix string

	// Timeout bounds every call that takes no context: Allow, AllowN,
	// Reserve, ReserveN and Status. 100ms when zero.
	Timeout time.Duration

	// FailClosed denies requests while Redis fails. By default they pass.
	FailClosed bool

	// OnError, when set, is called with every Redis error.
	OnError func(error)
}

// Limiters hands out the limiter of a key. It implements middleware.Limiters.
type Limiters struct {
	client     rueidis.Client
	prefix     string
	timeout    time.Duration
	failClosed bool
	onError    func(error)

	burst   int
	sliding bool // ReserveN above the burst never fits, as in the core
	script  *rueidis.Lua
	params  [2]string // the script's ARGV[1] and ARGV[2]
}

// New returns the limiters of cfg. It panics on a missing Client or Prefix
// and, like the core constructors, on a rate or burst that is not positive.
func New(cfg Config) *Limiters {
	if cfg.Client == nil {
		panic("redisrl: Client is required")
	}
	if cfg.Prefix == "" {
		panic("redisrl: Prefix is required")
	}
	if cfg.Rate <= 0 {
		panic("rate must be positive")
	}
	if cfg.Burst <= 0 {
		panic("burst must be positive")
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 100 * time.Millisecond
	}

	l := &Limiters{
		client:     cfg.Client,
		prefix:     cfg.Prefix,
		timeout:    cfg.Timeout,
		failClosed: cfg.FailClosed,
		onError:    cfg.OnError,
		burst:      cfg.Burst,
	}
	burst := strconv.Itoa(cfg.Burst)
	switch cfg.Algorithm {
	case kazrl.LeakyBucket:
		interval := time.Duration(float64(time.Second) / cfg.Rate)
		l.script = rueidis.NewLuaScript(leakyBucketScript)
		l.params = [2]string{formatFloat(float64(interval) / 1e3), burst}
	case kazrl.SlidingWindow:
		window := time.Duration(float64(cfg.Burst) / cfg.Rate * float64(time.Second))
		l.sliding = true
		l.script = rueidis.NewLuaScript(slidingWindowScript)
		l.params = [2]string{strconv.FormatInt(window.Microseconds(), 10), burst}
	default:
		l.script = rueidis.NewLuaScript(tokenBucketScript)
		l.params = [2]string{formatFloat(cfg.Rate), burst}
	}
	return l
}

// Get returns the limiter of key. It is cheap: the state lives in Redis.
func (l *Limiters) Get(key string) kazrl.RateLimiter {
	return &limiter{l: l, key: l.prefix + key}
}

// formatFloat writes x without an exponent, which Lua's tonumber may not read.
func formatFloat(x float64) string {
	return strconv.FormatFloat(x, 'f', -1, 64)
}

// Script modes, ARGV[4].
const (
	report  = "0"
	admit   = "1"
	reserve = "2"
)

// limiter is one key's limiter. It implements kazrl.StatusReporter.
type limiter struct {
	l   *Limiters
	key string

	mu     sync.Mutex
	status kazrl.Status // what the last script reported
	known  bool
}

// run runs the script and keeps the status it reports. While Redis fails,
// the status holds only the limit.
func (k *limiter) run(ctx context.Context, n int, mode string) (allowed bool, wait time.Duration, err error) {
	r, err := k.l.script.Exec(ctx, k.l.client, []string{k.key}, []string{k.l.params[0], k.l.params[1], strconv.Itoa(n), mode}).AsIntSlice()
	if err == nil && len(r) != 5 {
		err = fmt.Errorf("redisrl: the script returned %d values, want 5", len(r))
	}
	status := kazrl.Status{Limit: k.l.burst}
	if err == nil {
		status.Remaining = int(r[1])
		status.RetryAfter = time.Duration(r[2]) * time.Microsecond
		status.ResetAfter = time.Duration(r[3]) * time.Microsecond
		allowed, wait = r[0] == 1, time.Duration(r[4])*time.Microsecond
	}

	k.mu.Lock()
	k.status, k.known = status, true
	k.mu.Unlock()
	return allowed, wait, err
}

// runTimeout runs the script within the configured timeout.
func (k *limiter) runTimeout(n int, mode string) (bool, time.Duration, error) {
	ctx, cancel := context.WithTimeout(context.Background(), k.l.timeout)
	defer cancel()
	allowed, wait, err := k.run(ctx, n, mode)
	if err != nil {
		k.l.report(err)
	}
	return allowed, wait, err
}

// report passes a Redis error to OnError.
func (l *Limiters) report(err error) {
	if l.onError != nil {
		l.onError(err)
	}
}

// Allow checks if a single request is allowed.
func (k *limiter) Allow() bool {
	return k.AllowN(1)
}

// AllowN checks if n requests are allowed.
func (k *limiter) AllowN(n int) bool {
	allowed, _, err := k.runTimeout(n, admit)
	if err != nil {
		return !k.l.failClosed
	}
	return allowed
}

// Wait blocks until a single request is allowed or ctx is done.
func (k *limiter) Wait(ctx context.Context) error {
	return k.WaitN(ctx, 1)
}

// WaitN blocks until n requests are allowed or ctx is done. While Redis
// fails it returns at once: the error with FailClosed, nil without.
func (k *limiter) WaitN(ctx context.Context, n int) error {
	if k.l.sliding && n > k.l.burst {
		return fmt.Errorf("kazrl: WaitN(n=%d) exceeds the window's %d requests", n, k.l.burst)
	}

	_, wait, err := k.run(ctx, n, reserve)
	if err != nil {
		// A caller that gave up is not a Redis failure.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		k.l.report(err)
		if k.l.failClosed {
			return err
		}
		return nil
	}
	if wait == 0 {
		return nil
	}

	timer := time.NewTimer(wait)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Reserve returns the duration to wait before a single request should be allowed.
func (k *limiter) Reserve() time.Duration {
	return k.ReserveN(1)
}

// ReserveN reserves n requests and returns the duration to wait until then.
// While Redis fails it returns 0, or math.MaxInt64 with FailClosed.
func (k *limiter) ReserveN(n int) time.Duration {
	if k.l.sliding && n > k.l.burst {
		return math.MaxInt64
	}

	_, wait, err := k.runTimeout(n, reserve)
	if err != nil && k.l.failClosed {
		return math.MaxInt64
	}
	return wait
}

// Status reports what the last call of this limiter saw, so the middleware
// sets its headers without a second round trip. Before any call it asks
// Redis, reserving nothing.
func (k *limiter) Status() kazrl.Status {
	k.mu.Lock()
	status, known := k.status, k.known
	k.mu.Unlock()
	if known {
		return status
	}

	k.runTimeout(0, report)
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.status
}
