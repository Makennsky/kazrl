package middleware_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/Makennsky/kazrl"
	"github.com/Makennsky/kazrl/middleware"
)

// Example of basic HTTP middleware usage
func Example_httpMiddleware() {
	// Create a rate limiter: 10 requests per second, burst of 20
	limiter := kazrl.New(kazrl.Config{
		Algorithm: kazrl.TokenBucket,
		Rate:      10,
		Burst:     20,
	})

	// Create middleware
	rateLimitMiddleware := middleware.HTTP(limiter)

	// Your handler
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK"))
	})

	// Apply middleware
	_ = rateLimitMiddleware(handler)

	fmt.Println("Server with rate limiting configured")
	// Output: Server with rate limiting configured
}

// Example of per-IP rate limiting
func Example_perIPRateLimiting() {
	// Create middleware with per-IP rate limiting
	rateLimitMiddleware := middleware.HTTPWithKeyFunc(
		func() kazrl.RateLimiter {
			return kazrl.NewTokenBucket(10, 20) // 10 req/s per IP
		},
		middleware.KeyByIP,
	)

	// Your handler
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK"))
	})

	// Apply middleware
	_ = rateLimitMiddleware(handler)

	fmt.Println("Per-IP rate limiting configured")
	// Output: Per-IP rate limiting configured
}

// Example of per-API-key rate limiting
func Example_perAPIKeyRateLimiting() {
	rateLimitMiddleware := middleware.HTTPWithKeyFunc(
		func() kazrl.RateLimiter {
			return kazrl.NewTokenBucket(100, 200) // 100 req/s per API key
		},
		middleware.KeyByAPIKey,
	)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK"))
	})

	_ = rateLimitMiddleware(handler)

	fmt.Println("Per-API-key rate limiting configured")
	// Output: Per-API-key rate limiting configured
}

// Example of custom key function
func Example_customKeyFunction() {
	// Custom key function that combines IP and endpoint
	customKeyFunc := func(r *http.Request) string {
		return middleware.KeyByIP(r) + ":" + r.URL.Path
	}

	rateLimitMiddleware := middleware.HTTPWithKeyFunc(
		func() kazrl.RateLimiter {
			return kazrl.NewTokenBucket(5, 10) // 5 req/s per IP+endpoint
		},
		customKeyFunc,
	)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK"))
	})

	_ = rateLimitMiddleware(handler)

	fmt.Println("Custom key rate limiting configured")
	// Output: Custom key rate limiting configured
}

// Example testing middleware
func Example_testingMiddleware() {
	limiter := kazrl.NewTokenBucket(2, 2) // Very low limit for testing
	rateLimitMiddleware := middleware.HTTP(limiter)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK"))
	})

	wrappedHandler := rateLimitMiddleware(handler)

	// First two requests should succeed
	for i := 1; i <= 2; i++ {
		req := httptest.NewRequest("GET", "/api/test", nil)
		w := httptest.NewRecorder()
		wrappedHandler.ServeHTTP(w, req)
		fmt.Printf("Request %d: Status %d\n", i, w.Code)
	}

	// Third request should be rate limited
	req := httptest.NewRequest("GET", "/api/test", nil)
	w := httptest.NewRecorder()
	wrappedHandler.ServeHTTP(w, req)
	fmt.Printf("Request 3: Status %d\n", w.Code)

	// Output:
	// Request 1: Status 200
	// Request 2: Status 200
	// Request 3: Status 429
}

// Example of multiple middleware layers
func Example_multipleMiddleware() {
	// Global rate limit: 1000 req/s
	globalLimiter := kazrl.NewTokenBucket(1000, 2000)
	globalMiddleware := middleware.HTTP(globalLimiter)

	// Per-IP rate limit: 10 req/s
	perIPMiddleware := middleware.HTTPWithKeyFunc(
		func() kazrl.RateLimiter {
			return kazrl.NewTokenBucket(10, 20)
		},
		middleware.KeyByIP,
	)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK"))
	})

	// Apply both middleware layers
	_ = globalMiddleware(perIPMiddleware(handler))

	fmt.Println("Multi-layer rate limiting configured")
	// Output: Multi-layer rate limiting configured
}
