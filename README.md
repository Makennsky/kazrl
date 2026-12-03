# kazrl

[![Go Reference](https://pkg.go.dev/badge/github.com/makennsky/kazrl.svg)](https://pkg.go.dev/github.com/makennsky/kazrl)
[![Test](https://github.com/makennsky/kazrl/actions/workflows/test.yml/badge.svg)](https://github.com/makennsky/kazrl/actions/workflows/test.yml)
[![codecov](https://codecov.io/gh/makennsky/kazrl/graph/badge.svg)](https://codecov.io/gh/makennsky/kazrl)
[![Release](https://img.shields.io/github/v/release/makennsky/kazrl)](https://github.com/makennsky/kazrl/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Mentioned in Awesome Go](https://awesome.re/mentioned-badge.svg)](https://github.com/avelino/awesome-go)

Zero-dependency rate limiter for Go: token bucket, leaky bucket and sliding window behind one interface, with middleware for net/http, Gin, Echo, Fiber and Chi.

## Features

- **Zero Dependencies**: Pure Go implementation with no external dependencies
- **Multiple Algorithms**: Token Bucket, Leaky Bucket, and Sliding Window
- **Thread-Safe**: Safe for concurrent use across multiple goroutines
- **Flexible API**: Support for blocking and non-blocking operations
- **High Performance**: Optimized for low latency and high throughput
- **Ready-to-Use Middleware**: Built-in middleware for net/http, Gin, Echo, Fiber v2 and v3, and Chi, tested against the real frameworks
- **Per-Client Rate Limiting**: Support for per-IP, per-API-key, and custom key strategies
- **Rate Limit Headers**: `X-RateLimit-Limit`, `X-RateLimit-Remaining` and `X-RateLimit-Reset` on every response, `Retry-After` on 429
- **Distributed Limits**: one limit across every instance through Redis, in the separate [redisrl](redisrl/README.md) module

## Installation

```bash
go get github.com/makennsky/kazrl
```

Up to v0.1.2 the module was `github.com/Makennsky/kazrl`. To move, replace the import path and run `go get github.com/makennsky/kazrl@latest`.

## Quick Start

```go
package main

import (
    "fmt"
    "github.com/makennsky/kazrl"
)

func main() {
    // Create a rate limiter: 10 requests per second, burst of 5
    limiter := kazrl.New(kazrl.Config{
        Algorithm: kazrl.TokenBucket,
        Rate:      10,
        Burst:     5,
    })

    // Check if request is allowed
    if limiter.Allow() {
        fmt.Println("Request allowed")
    } else {
        fmt.Println("Request denied - rate limit exceeded")
    }
}
```

## Algorithms

### Token Bucket

The Token Bucket algorithm maintains a bucket of tokens that refills at a constant rate. Each request consumes one or more tokens. If the bucket is empty, requests are denied.

**Best for**: Scenarios where you want to allow bursts of traffic up to a maximum capacity.

```go
limiter := kazrl.NewTokenBucket(10, 5) // 10 tokens/sec, burst of 5
```

**Characteristics**:
- Allows burst traffic up to bucket capacity
- Tokens regenerate at constant rate
- Simple and efficient
- Good for API rate limiting with burst tolerance

### Leaky Bucket

The Leaky Bucket algorithm processes requests at a constant rate regardless of input rate. Excess requests are queued up to the bucket capacity. Overflow is rejected.

**Best for**: Smoothing out bursty traffic and enforcing a steady processing rate.

```go
limiter := kazrl.NewLeakyBucket(10, 5) // 10 req/sec, queue capacity of 5
```

**Characteristics**:
- Enforces constant output rate
- Queues excess requests
- Smooths traffic spikes
- Good for protecting downstream services

### Sliding Window

The Sliding Window is a sliding log: it keeps the timestamp of every request admitted in the last window of `burst / rate` seconds and admits at most `burst` requests in any such window. All of them may arrive at once.

**Best for**: Accurate rate limiting without edge cases of fixed time windows.

```go
limiter := kazrl.NewSlidingWindow(10, 5) // at most 5 requests in any 0.5s
```

**Characteristics**:
- No boundary issues of fixed windows
- More accurate rate limiting
- Higher memory usage (stores timestamps)
- Good for strict rate enforcement

## API Reference

### RateLimiter Interface

All algorithms implement the `RateLimiter` interface:

```go
type RateLimiter interface {
    // Allow checks if a request is allowed
    Allow() bool

    // AllowN checks if n requests are allowed
    AllowN(n int) bool

    // Wait blocks until a request is allowed
    Wait(ctx context.Context) error

    // WaitN blocks until n requests are allowed
    WaitN(ctx context.Context, n int) error

    // Reserve returns the duration to wait before proceeding
    Reserve() time.Duration

    // ReserveN returns the duration to wait for n requests
    ReserveN(n int) time.Duration
}
```

### Usage Examples

#### Non-blocking Check

```go
limiter := kazrl.NewTokenBucket(10, 5)

if limiter.Allow() {
    // Process request
    processRequest()
} else {
    // Reject request
    http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
}
```

#### Blocking Wait

```go
limiter := kazrl.NewTokenBucket(10, 5)

// Wait for permission (blocks until available)
ctx := context.Background()
if err := limiter.Wait(ctx); err != nil {
    // Context cancelled
    return err
}

// Proceed with request
processRequest()
```

#### Wait with Timeout

```go
limiter := kazrl.NewTokenBucket(10, 5)

ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
defer cancel()

if err := limiter.Wait(ctx); err != nil {
    // Timeout or context cancelled
    return fmt.Errorf("rate limit wait timeout: %w", err)
}

processRequest()
```

#### Reserve and Schedule

```go
limiter := kazrl.NewTokenBucket(10, 5)

// Check when we can proceed
waitDuration := limiter.Reserve()
if waitDuration > 0 {
    fmt.Printf("Need to wait %v before proceeding\n", waitDuration)
    time.Sleep(waitDuration)
}

processRequest()
```

#### Multiple Requests

```go
limiter := kazrl.NewTokenBucket(100, 20)

// Check if we can process 10 requests
if limiter.AllowN(10) {
    processBatch(10)
} else {
    // Not enough capacity
    return errors.New("insufficient rate limit capacity for batch")
}
```

## HTTP Middleware

### Basic Middleware (net/http)

```go
import (
    "net/http"
    "github.com/makennsky/kazrl"
    "github.com/makennsky/kazrl/middleware"
)

func main() {
    // Create rate limiter
    limiter := kazrl.NewTokenBucket(100, 200) // 100 req/s, burst 200

    // Apply middleware
    rateLimitMiddleware := middleware.HTTP(limiter)

    handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        w.Write([]byte("OK"))
    })

    http.Handle("/api/", rateLimitMiddleware(handler))
    http.ListenAndServe(":8080", nil)
}
```

### Per-IP Rate Limiting

```go
// Each IP gets its own rate limiter
rateLimitMiddleware := middleware.HTTPWithKeyFunc(
    func() kazrl.RateLimiter {
        return kazrl.NewTokenBucket(10, 20) // 10 req/s per IP
    },
    middleware.KeyByIP, // Extract key from IP address
)

http.Handle("/api/", rateLimitMiddleware(handler))
```

`KeyByIP` uses the address of the peer that opened the connection and ignores `X-Forwarded-For` and `X-Real-IP`: any client can set them. Behind a reverse proxy or load balancer, name the proxies, and the key becomes the first address one of them saw:

```go
middleware.KeyByIPBehindProxies(netip.MustParsePrefix("10.0.0.0/8"))
```

A limiter that is back in its initial state is dropped from the per-key map, at most once a minute, so the map holds only the keys seen within about one window.

`HTTPWithLimiters` takes the per-key limiters instead of a factory: any type with `Get(key string) kazrl.RateLimiter`, such as a `LimiterMap` you keep to read its size. `GinWithLimiters`, `EchoWithLimiters` and `FiberWithLimiters` do the same for the frameworks.

```go
limiters := middleware.NewLimiterMap(func() kazrl.RateLimiter {
    return kazrl.NewTokenBucket(10, 20)
})
http.Handle("/api/", middleware.HTTPWithLimiters(limiters, middleware.KeyByIP)(handler))

log.Printf("%d clients within the last window", limiters.Size())
```

### Per-API-Key Rate Limiting

```go
// Each API key gets its own rate limiter
rateLimitMiddleware := middleware.HTTPWithKeyFunc(
    func() kazrl.RateLimiter {
        return kazrl.NewTokenBucket(100, 200) // 100 req/s per API key
    },
    middleware.KeyByAPIKey, // Extract key from Authorization header
)

http.Handle("/api/", rateLimitMiddleware(handler))
```

A request without an API key is limited by its `KeyByIP` address, so anonymous clients do not share one limiter.

### Custom Key Function

```go
// Custom key: combine IP and endpoint
customKeyFunc := func(r *http.Request) string {
    return middleware.KeyByIP(r) + ":" + r.URL.Path
}

rateLimitMiddleware := middleware.HTTPWithKeyFunc(
    func() kazrl.RateLimiter {
        return kazrl.NewTokenBucket(5, 10) // 5 req/s per IP+endpoint
    },
    customKeyFunc,
)

http.Handle("/api/", rateLimitMiddleware(handler))
```

### Rate Limit Headers

Every middleware sets these headers on its responses:

| Header | Value |
|--------|-------|
| `X-RateLimit-Limit` | The limiter's burst |
| `X-RateLimit-Remaining` | Requests the limiter would allow now |
| `X-RateLimit-Reset` | Unix time, in seconds, when the limiter is full again |
| `Retry-After` | On a 429 only: seconds until the next request is allowed |

The values come from `kazrl.StatusReporter`, which all three algorithms implement. A limiter of your own that does not implement it gets no headers.

### Framework-Specific Middleware

#### Gin

```go
import "github.com/makennsky/kazrl/middleware"

r := gin.Default()

// Global rate limit
limiter := kazrl.NewTokenBucket(100, 200)
r.Use(middleware.Gin[*gin.Context](limiter))

// Per-IP rate limit
r.Use(middleware.GinWithKeyFunc(
    func() kazrl.RateLimiter {
        return kazrl.NewTokenBucket(10, 20)
    },
    middleware.GinKeyByIP[*gin.Context],
))
```

`GinKeyByIP` uses gin's `ClientIP`, which trusts `X-Forwarded-For` from every peer until you call `r.SetTrustedProxies`.

#### Echo

```go
import "github.com/makennsky/kazrl/middleware"

e := echo.New()

limiter := kazrl.NewTokenBucket(100, 200)
e.Use(middleware.Echo[echo.Context, echo.HandlerFunc](limiter))

// Per-IP rate limit
e.Use(middleware.EchoWithKeyFunc[echo.Context, echo.HandlerFunc](
    func() kazrl.RateLimiter {
        return kazrl.NewTokenBucket(10, 20)
    },
    middleware.EchoKeyByIP,
))
```

`EchoKeyByIP` uses echo's `RealIP`, which reads `X-Forwarded-For` and `X-Real-IP` from every peer until you set `e.IPExtractor`.

#### Fiber

```go
import "github.com/makennsky/kazrl/middleware"

app := fiber.New()

limiter := kazrl.NewTokenBucket(100, 200)
app.Use(middleware.Fiber[*fiber.Ctx, fiber.Handler](limiter)) // Fiber v3: [fiber.Ctx, fiber.Handler]
```

The second type argument must be `fiber.Handler`: `app.Use` accepts no other function type.

#### Chi

```go
import "github.com/makennsky/kazrl/middleware"

r := chi.NewRouter()

limiter := kazrl.NewTokenBucket(100, 200)
r.Use(middleware.Chi(limiter))
```

### Multi-Layer Rate Limiting

```go
// Global limit: 1000 req/s across all clients
globalLimiter := kazrl.NewTokenBucket(1000, 2000)
globalMiddleware := middleware.HTTP(globalLimiter)

// Per-IP limit: 10 req/s per client
perIPMiddleware := middleware.HTTPWithKeyFunc(
    func() kazrl.RateLimiter {
        return kazrl.NewTokenBucket(10, 20)
    },
    middleware.KeyByIP,
)

// Apply both layers. Per-IP goes first, so a client it blocks
// never spends the global budget.
handler := perIPMiddleware(globalMiddleware(yourHandler))
http.Handle("/api/", handler)
```

## Per-User Rate Limiting

```go
userLimiters := middleware.NewLimiterMap(func() kazrl.RateLimiter {
    return kazrl.NewTokenBucket(10, 5)
})

if !userLimiters.Get(userID).Allow() {
    // Rate limited
}
```

`LimiterMap` is safe for concurrent use, gives every key exactly one limiter and drops the idle ones.

## Distributed Rate Limiting

Each limiter above lives in one process, so behind a load balancer every instance counts on its own. [redisrl](redisrl/README.md) keeps the same algorithms in Redis, one Lua script per decision:

```bash
go get github.com/makennsky/kazrl/redisrl
```

```go
limiters := redisrl.New(redisrl.Config{
    Config: kazrl.Config{Algorithm: kazrl.TokenBucket, Rate: 10, Burst: 20},
    Client: client, // a rueidis.Client
    Prefix: "ratelimit:api:",
})

http.Handle("/api/", middleware.HTTPWithLimiters(limiters, middleware.KeyByIP)(handler))
```

It is a module of its own, so the core keeps zero dependencies.

## Benchmarks

Run benchmarks to compare algorithm performance:

```bash
go test -bench=. -benchmem -cpu 1,10 ./...
```

Medians of 6 runs on an Apple M5, `Allow` on one limiter:

| Algorithm      | 1 goroutine | 10 goroutines | Allocations |
|----------------|-------------|---------------|-------------|
| Token Bucket   | 43 ns       | 135 ns        | 0           |
| Leaky Bucket   | 35 ns       | 124 ns        | 0           |
| Sliding Window | 36 ns       | 122 ns        | 0           |

With 10 goroutines on one limiter the time goes to its mutex. Per-client middleware on 10 goroutines:

| Path                                  | Time   | Allocations |
|---------------------------------------|--------|-------------|
| Known client, 1024 clients            | 127 ns | 0           |
| New client                            | 379 ns | 1           |
| `KeyByIP`                             | 7.5 ns | 0           |
| `KeyByIPBehindProxies`, 3 hops        | 89 ns  | 1           |

The rate limit headers cost about 160 ns and 5 allocations per request: one request through `HTTPWithKeyFunc` takes 297 ns with them and 134 ns with a limiter that does not report its status.

## Algorithm Comparison

| Algorithm      | Burst Support | Smoothing | Memory Usage | Best Use Case |
|---------------|---------------|-----------|--------------|---------------|
| Token Bucket  | Yes           | No        | Low          | API rate limiting with burst tolerance |
| Leaky Bucket  | Queued        | Yes       | Low          | Protecting downstream services |
| Sliding Window| Yes           | No        | High         | Strict rate enforcement |

## Other Libraries

Checked against the source of x/time/rate v0.16.0, httprate v0.16.1 and ulule/limiter v3.11.2:

|                         | kazrl | [x/time/rate](https://pkg.go.dev/golang.org/x/time/rate) | [httprate](https://github.com/go-chi/httprate) | [ulule/limiter](https://github.com/ulule/limiter) |
|-------------------------|-------|-------------|----------|---------------|
| Algorithms              | Token bucket, leaky bucket, sliding log | Token bucket | Sliding window counter | Fixed window |
| Dependencies            | None | None | 1, xxh3 | 4: go-redis, gin, fasthttp, pkg/errors |
| Middleware              | net/http, Chi, Gin, Echo, Fiber v2 and v3 | None | net/http, so Chi | net/http, Gin, fasthttp |
| Per-client limits       | Yes | Build your own map | Yes | Yes |
| Client IP behind a proxy | `X-Forwarded-For` only from the proxies you name | n/a | Your key function; the deprecated `KeyByRealIP` trusts the headers from anyone | With `TrustForwardHeader`, `X-Forwarded-For` and `X-Real-IP` from anyone |
| Rate limit headers      | `X-RateLimit-*`, `Retry-After` | None | `X-RateLimit-*`, `Retry-After` | `X-RateLimit-*` |
| `Wait` and `Reserve`    | Yes | Yes | No | No |
| Limit shared by several instances | No | No | Redis, in httprate-redis | Redis |
| Idle clients removed    | Idle limiters swept on new keys | n/a | As the window rolls over | Background cleaner, every 30s by default |

kazrl has no shared store: behind a load balancer with N instances, a client gets N times the limit. When the limit must hold across instances, take httprate or ulule/limiter with Redis. For one limiter inside a program, x/time/rate is the standard choice.

`Allow` against x/time/rate with the same rate and burst, medians of 6 runs on an Apple M5, from [frameworktest/compare_test.go](frameworktest/compare_test.go):

|                    | 1 goroutine | 10 goroutines | Allocations |
|--------------------|-------------|---------------|-------------|
| kazrl token bucket | 38 ns       | 117 ns        | 0           |
| x/time/rate        | 43 ns       | 152 ns        | 0           |

## Testing

```bash
# Run all tests
go test -v

# Run specific test
go test -v -run TestTokenBucket

# Run tests with race detector
go test -race ./...

# Run the middleware against real Gin, Echo and Fiber v2 and v3 apps
cd frameworktest && go test -race ./...
```

`frameworktest` is a module of its own, so kazrl itself keeps zero dependencies. The coverage report merges both, since the adapters are covered by the real frameworks: the `coverage` job in [test.yml](.github/workflows/test.yml) shows the commands.

## Contributing

Contributions are welcome! Please feel free to submit a Pull Request.

Merged changes collect on master. A pull request labelled `release:patch`, `release:minor` or `release:major` releases them once CI passes on master: each module whose Go code changed since its last tag gets the next version.

## License

MIT License - see LICENSE file for details

## Author

Maksat - [GitHub](https://github.com/makennsky)