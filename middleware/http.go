// Package middleware provides ready-to-use rate limiter middleware for popular Go web frameworks.
package middleware

import (
	"net/http"

	"github.com/makennsky/kazrl"
)

// HTTP creates a rate limiter middleware for standard net/http.
// Returns 429 Too Many Requests when rate limit is exceeded.
func HTTP(limiter kazrl.RateLimiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !allow(limiter, w.Header().Set) {
				http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// HTTPFunc creates a rate limiter middleware for standard net/http handler functions.
func HTTPFunc(limiter kazrl.RateLimiter) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !allow(limiter, w.Header().Set) {
				http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
				return
			}
			next(w, r)
		}
	}
}

// HTTPWithKeyFunc creates a per-client rate limiter middleware using a key extraction function.
// Common key functions: by IP, by user ID, by API key, etc.
func HTTPWithKeyFunc(limiterFactory func() kazrl.RateLimiter, keyFunc func(*http.Request) string) func(http.Handler) http.Handler {
	return HTTPWithLimiters(NewLimiterMap(limiterFactory), keyFunc)
}

// HTTPWithLimiters creates a per-client rate limiter middleware that limits
// each request by limiters.Get(keyFunc(r)).
func HTTPWithLimiters(limiters Limiters, keyFunc func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !allow(limiters.Get(keyFunc(r)), w.Header().Set) {
				http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
