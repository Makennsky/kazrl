package kazrl_test

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/Makennsky/kazrl"
)

// Example of basic usage with Allow()
func Example_basicUsage() {
	limiter := kazrl.New(kazrl.Config{
		Algorithm: kazrl.TokenBucket,
		Rate:      2,  // 2 requests per second
		Burst:     5,  // allow burst of 5
	})

	// Simulate 10 requests
	for i := 0; i < 10; i++ {
		if limiter.Allow() {
			fmt.Printf("Request %d: allowed\n", i+1)
		} else {
			fmt.Printf("Request %d: denied\n", i+1)
		}
	}

	// Output:
	// Request 1: allowed
	// Request 2: allowed
	// Request 3: allowed
	// Request 4: allowed
	// Request 5: allowed
	// Request 6: denied
	// Request 7: denied
	// Request 8: denied
	// Request 9: denied
	// Request 10: denied
}

// Example of using Wait() to block until allowed
func Example_waitUsage() {
	limiter := kazrl.NewTokenBucket(1, 2) // 1 req/s, burst 2

	ctx := context.Background()

	// First two requests are immediate (burst)
	limiter.Wait(ctx)
	fmt.Println("Request 1: processed")

	limiter.Wait(ctx)
	fmt.Println("Request 2: processed")

	// Third request will wait ~1 second
	start := time.Now()
	limiter.Wait(ctx)
	elapsed := time.Since(start)
	// Round to nearest 100ms for stable test output
	roundedMs := (elapsed.Milliseconds() + 50) / 100 * 100
	fmt.Printf("Request 3: processed after ~%dms\n", roundedMs)

	// Output:
	// Request 1: processed
	// Request 2: processed
	// Request 3: processed after ~1000ms
}

// Example of HTTP middleware
func Example_httpMiddleware() {
	limiter := kazrl.NewTokenBucket(10, 5)

	middleware := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !limiter.Allow() {
				http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
				return
			}
			next(w, r)
		}
	}

	handler := middleware(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK"))
	})

	// Create test server
	mux := http.NewServeMux()
	mux.HandleFunc("/api", handler)

	fmt.Println("Middleware configured successfully")
	// Output: Middleware configured successfully
}

// Example of per-user rate limiting
func Example_perUserRateLimiting() {
	type UserLimiter struct {
		limiters sync.Map
		rate     float64
		burst    int
	}

	newUserLimiter := func(rate float64, burst int) *UserLimiter {
		return &UserLimiter{
			rate:  rate,
			burst: burst,
		}
	}

	getLimiter := func(ul *UserLimiter, userID string) kazrl.RateLimiter {
		limiter, ok := ul.limiters.Load(userID)
		if !ok {
			limiter = kazrl.NewTokenBucket(ul.rate, ul.burst)
			ul.limiters.Store(userID, limiter)
		}
		return limiter.(kazrl.RateLimiter)
	}

	userLimiter := newUserLimiter(5, 10)

	// Each user gets their own rate limiter
	user1Limiter := getLimiter(userLimiter, "user1")
	user2Limiter := getLimiter(userLimiter, "user2")

	// User1 makes requests
	for i := 0; i < 12; i++ {
		if user1Limiter.Allow() {
			fmt.Printf("User1 request %d: allowed\n", i+1)
		}
	}

	// User2 still has full capacity
	if user2Limiter.Allow() {
		fmt.Println("User2 request 1: allowed")
	}

	// Output:
	// User1 request 1: allowed
	// User1 request 2: allowed
	// User1 request 3: allowed
	// User1 request 4: allowed
	// User1 request 5: allowed
	// User1 request 6: allowed
	// User1 request 7: allowed
	// User1 request 8: allowed
	// User1 request 9: allowed
	// User1 request 10: allowed
	// User2 request 1: allowed
}

// Example comparing different algorithms
func Example_algorithmComparison() {
	rate := 5.0  // 5 requests per second
	burst := 10

	tb := kazrl.NewTokenBucket(rate, burst)
	lb := kazrl.NewLeakyBucket(rate, burst)
	sw := kazrl.NewSlidingWindow(rate, burst)

	fmt.Println("Token Bucket:")
	for i := 0; i < 12; i++ {
		if tb.Allow() {
			fmt.Printf("  Request %d: allowed\n", i+1)
		}
	}

	fmt.Println("Leaky Bucket:")
	for i := 0; i < 12; i++ {
		if lb.Allow() {
			fmt.Printf("  Request %d: allowed\n", i+1)
		}
	}

	fmt.Println("Sliding Window:")
	for i := 0; i < 12; i++ {
		if sw.Allow() {
			fmt.Printf("  Request %d: allowed\n", i+1)
		}
	}

	// Output:
	// Token Bucket:
	//   Request 1: allowed
	//   Request 2: allowed
	//   Request 3: allowed
	//   Request 4: allowed
	//   Request 5: allowed
	//   Request 6: allowed
	//   Request 7: allowed
	//   Request 8: allowed
	//   Request 9: allowed
	//   Request 10: allowed
	// Leaky Bucket:
	//   Request 1: allowed
	//   Request 2: allowed
	//   Request 3: allowed
	//   Request 4: allowed
	//   Request 5: allowed
	//   Request 6: allowed
	//   Request 7: allowed
	//   Request 8: allowed
	//   Request 9: allowed
	//   Request 10: allowed
	// Sliding Window:
	//   Request 1: allowed
	//   Request 2: allowed
	//   Request 3: allowed
	//   Request 4: allowed
	//   Request 5: allowed
	//   Request 6: allowed
	//   Request 7: allowed
	//   Request 8: allowed
	//   Request 9: allowed
	//   Request 10: allowed
}

// Example of using Reserve() for scheduling
func Example_reserveUsage() {
	limiter := kazrl.NewTokenBucket(2, 3) // 2 req/s, burst 3

	// First 3 are immediate (burst)
	d1 := limiter.Reserve()
	d2 := limiter.Reserve()
	d3 := limiter.Reserve()

	fmt.Printf("Request 1: wait %v\n", d1)
	fmt.Printf("Request 2: wait %v\n", d2)
	fmt.Printf("Request 3: wait %v\n", d3)

	// Fourth needs to wait
	d4 := limiter.Reserve()
	// Round to nearest 100ms for stable test output
	roundedMs := (d4.Milliseconds() + 50) / 100 * 100
	fmt.Printf("Request 4: wait ~%dms\n", roundedMs)

	// Output:
	// Request 1: wait 0s
	// Request 2: wait 0s
	// Request 3: wait 0s
	// Request 4: wait ~500ms
}

// Example of concurrent usage
func Example_concurrentUsage() {
	limiter := kazrl.NewTokenBucket(10, 5)

	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed := 0

	// Launch 20 concurrent requests
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			if limiter.Allow() {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}(i)
	}

	wg.Wait()
	fmt.Printf("Allowed %d out of 20 concurrent requests\n", allowed)

	// Output:
	// Allowed 5 out of 20 concurrent requests
}