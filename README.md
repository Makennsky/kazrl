# kazrl - Kazakhstan Rate Limiter

Zero-dependency Go rate limiter library with multiple algorithm implementations.

## Features

- **Zero Dependencies**: Pure Go implementation with no external dependencies
- **Multiple Algorithms**: Token Bucket, Leaky Bucket, and Sliding Window
- **Thread-Safe**: Safe for concurrent use across multiple goroutines
- **Flexible API**: Support for blocking and non-blocking operations
- **High Performance**: Optimized for low latency and high throughput

## Installation

```bash
go get github.com/Makennsky/kazrl
```

## Quick Start

```go
package main

import (
    "fmt"
    "github.com/Makennsky/kazrl"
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

The Sliding Window algorithm tracks requests within a sliding time window and limits the total number of requests within that window. Provides more accurate rate limiting compared to fixed windows.

**Best for**: Accurate rate limiting without edge cases of fixed time windows.

```go
limiter := kazrl.NewSlidingWindow(10, 5) // 10 req/sec, max 5 in window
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

## HTTP Middleware Example

```go
func RateLimitMiddleware(limiter kazrl.RateLimiter) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            if !limiter.Allow() {
                http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
                return
            }
            next.ServeHTTP(w, r)
        })
    }
}

// Usage
limiter := kazrl.New(kazrl.Config{
    Algorithm: kazrl.TokenBucket,
    Rate:      100,  // 100 requests per second
    Burst:     20,   // Allow bursts up to 20
})

mux := http.NewServeMux()
mux.Handle("/api/", RateLimitMiddleware(limiter)(apiHandler))
```

## Per-User Rate Limiting

```go
type UserRateLimiter struct {
    limiters sync.Map
    rate     float64
    burst    int
}

func NewUserRateLimiter(rate float64, burst int) *UserRateLimiter {
    return &UserRateLimiter{
        rate:  rate,
        burst: burst,
    }
}

func (u *UserRateLimiter) GetLimiter(userID string) kazrl.RateLimiter {
    limiter, ok := u.limiters.Load(userID)
    if !ok {
        limiter = kazrl.NewTokenBucket(u.rate, u.burst)
        u.limiters.Store(userID, limiter)
    }
    return limiter.(kazrl.RateLimiter)
}

// Usage
userLimiter := NewUserRateLimiter(10, 5)
limiter := userLimiter.GetLimiter(userID)
if !limiter.Allow() {
    // Rate limited
}
```

## Benchmarks

Run benchmarks to compare algorithm performance:

```bash
go test -bench=. -benchmem
```

Example results on a modern system:

```
BenchmarkTokenBucketAllow-8      50000000    25.3 ns/op    0 B/op    0 allocs/op
BenchmarkLeakyBucketAllow-8      30000000    42.1 ns/op    0 B/op    0 allocs/op
BenchmarkSlidingWindowAllow-8    20000000    67.8 ns/op    0 B/op    0 allocs/op
```

## Algorithm Comparison

| Algorithm      | Burst Support | Smoothing | Memory Usage | Best Use Case |
|---------------|---------------|-----------|--------------|---------------|
| Token Bucket  | Yes           | No        | Low          | API rate limiting with burst tolerance |
| Leaky Bucket  | Queued        | Yes       | Medium       | Protecting downstream services |
| Sliding Window| No            | No        | High         | Strict rate enforcement |

## Testing

```bash
# Run all tests
go test -v

# Run specific test
go test -v -run TestTokenBucket

# Run tests with race detector
go test -race
```

## Contributing

Contributions are welcome! Please feel free to submit a Pull Request.

## License

MIT License - see LICENSE file for details

## Author

Maksat - [GitHub](https://github.com/Makennsky)