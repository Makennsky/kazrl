// Package redisrl keeps kazrl rate limits in Redis, so every instance of a
// service shares them. Each decision is one Lua script on one key, run with
// rueidis, which pipelines the scripts of concurrent requests.
package redisrl

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/makennsky/kazrl"
	"github.com/makennsky/kazrl/middleware"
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

	// FailClosed denies requests while Redis fails and no Fallback is set.
	// By default they pass.
	FailClosed bool

	// Fallback, when set, decides while Redis fails: a limit per instance,
	// such as a middleware.LimiterMap with the shared limit divided by the
	// instance count. Redis never learns what it admitted.
	Fallback middleware.Limiters

	// OnError, when set, is called with every Redis error.
	OnError func(error)
}

// Limiters hands out the limiter of a key. It implements middleware.Limiters.
//
// Once Redis has failed at least 5 calls in a row over a Timeout, its
// limiters skip Redis for 250ms and decide as on an error, without
// calling OnError; then one call tries Redis again. A success in between,
// such as a key on another node of a cluster, keeps them calling Redis.
type Limiters struct {
	client     rueidis.Client
	prefix     string
	timeout    time.Duration
	failClosed bool
	fallback   middleware.Limiters
	onError    func(error)

	breakAfter   int32         // errors in a row that open the breaker
	failingFor   time.Duration // and how long they must go on
	breakFor     time.Duration // how long it stays open
	failures     atomic.Int32  // errors in a row
	failingSince atomic.Int64  // unix nanoseconds of the first, 0 after a success
	openUntil    atomic.Int64  // unix nanoseconds, 0 while closed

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
		fallback:   cfg.Fallback,
		onError:    cfg.OnError,
		breakAfter: 5,
		failingFor: cfg.Timeout,
		breakFor:   250 * time.Millisecond,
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

// errOpen stands for the Redis call a call skips while the breaker is open.
var errOpen = errors.New("redisrl: Redis failed repeatedly, skipping it for now")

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
// the status holds only the limit. While the breaker is open it returns
// errOpen without calling Redis.
func (k *limiter) run(ctx context.Context, n int, mode string) (allowed bool, wait time.Duration, err error) {
	var r []int64
	if k.l.closed() {
		r, err = k.l.script.Exec(ctx, k.l.client, []string{k.key}, []string{k.l.params[0], k.l.params[1], strconv.Itoa(n), mode}).AsIntSlice()
		if err == nil && len(r) != 5 {
			err = fmt.Errorf("redisrl: the script returned %d values, want 5", len(r))
		}
	} else {
		err = errOpen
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
	k.l.record(err)
	return allowed, wait, err
}

// closed reports whether a call may go to Redis: the breaker is closed, or
// its time is up and this call is the one that tries Redis. That call holds
// the breaker open for its timeout, so the others keep skipping meanwhile.
func (l *Limiters) closed() bool {
	until := l.openUntil.Load()
	if until == 0 {
		return true
	}
	now := time.Now().UnixNano()
	return now >= until && l.openUntil.CompareAndSwap(until, now+int64(l.timeout))
}

// record counts the outcome of a call for the breaker and passes a Redis
// error to OnError.
func (l *Limiters) record(err error) {
	switch {
	case err == nil:
		// Loads first, so a healthy limiter writes no shared memory.
		if l.failures.Load() != 0 {
			l.failures.Store(0)
		}
		if l.failingSince.Load() != 0 {
			l.failingSince.Store(0)
		}
		if l.openUntil.Load() != 0 {
			l.openUntil.Store(0)
		}
	case err == errOpen:
	default:
		if l.onError != nil {
			l.onError(err)
		}
		now := time.Now().UnixNano()
		l.failingSince.CompareAndSwap(0, now)
		if l.failures.Add(1) >= l.breakAfter {
			// 0 when a success has just cleared it.
			if since := l.failingSince.Load(); since != 0 && now-since >= int64(l.failingFor) {
				l.openUntil.Store(now + int64(l.breakFor))
			}
		}
	}
}

// local returns the Fallback's limiter of this key, or nil without one.
func (k *limiter) local() kazrl.RateLimiter {
	if k.l.fallback == nil {
		return nil
	}
	return k.l.fallback.Get(k.key[len(k.l.prefix):])
}

// keepStatus keeps what the Fallback's limiter reports, so the headers
// follow the limit that decided.
func (k *limiter) keepStatus(local kazrl.RateLimiter) {
	if r, ok := local.(kazrl.StatusReporter); ok {
		status := r.Status()
		k.mu.Lock()
		k.status, k.known = status, true
		k.mu.Unlock()
	}
}

// Allow checks if a single request is allowed.
func (k *limiter) Allow() bool {
	return k.AllowN(1)
}

// AllowN checks if n requests are allowed.
func (k *limiter) AllowN(n int) bool {
	allowed, _, err := k.runTimeout(n, admit)
	if err == nil {
		return allowed
	}
	if local := k.local(); local != nil {
		allowed = local.AllowN(n)
		k.keepStatus(local)
		return allowed
	}
	return !k.l.failClosed
}

// Wait blocks until a single request is allowed or ctx is done.
func (k *limiter) Wait(ctx context.Context) error {
	return k.WaitN(ctx, 1)
}

// WaitN blocks until n requests are allowed or ctx is done. While Redis
// fails the Fallback waits; without one it returns at once: the error with
// FailClosed, nil without.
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
		k.l.record(err)
		if local := k.local(); local != nil {
			err = local.WaitN(ctx, n)
			k.keepStatus(local)
			return err
		}
		if k.l.failClosed {
			return err
		}
		return nil
	}
	k.l.record(nil)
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
// While Redis fails the Fallback reserves; without one it returns 0, or
// math.MaxInt64 with FailClosed.
func (k *limiter) ReserveN(n int) time.Duration {
	if k.l.sliding && n > k.l.burst {
		return math.MaxInt64
	}

	_, wait, err := k.runTimeout(n, reserve)
	if err == nil {
		return wait
	}
	if local := k.local(); local != nil {
		wait = local.ReserveN(n)
		k.keepStatus(local)
		return wait
	}
	if k.l.failClosed {
		return math.MaxInt64
	}
	return 0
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

	if _, _, err := k.runTimeout(0, report); err != nil {
		if local := k.local(); local != nil {
			k.keepStatus(local)
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.status
}
