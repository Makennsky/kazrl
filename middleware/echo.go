package middleware

import (
	"net/http"

	"github.com/Makennsky/kazrl"
)

// EchoContext defines the minimal interface needed from echo.Context
type EchoContext interface {
	JSON(code int, i interface{}) error
	RealIP() string
	Request() *http.Request
	Path() string
}

// Echo creates a rate limiter middleware for Echo framework.
func Echo(limiter kazrl.RateLimiter) func(EchoContext) error {
	return func(c EchoContext) error {
		if !limiter.Allow() {
			return c.JSON(http.StatusTooManyRequests, map[string]string{
				"error": "Rate limit exceeded",
			})
		}
		return nil
	}
}

// EchoWithKeyFunc creates a per-client rate limiter middleware for Echo.
func EchoWithKeyFunc(limiterFactory func() kazrl.RateLimiter, keyFunc func(EchoContext) string) func(EchoContext) error {
	limiters := NewLimiterMap(limiterFactory)

	return func(c EchoContext) error {
		key := keyFunc(c)
		limiter := limiters.Get(key)

		if !limiter.Allow() {
			return c.JSON(http.StatusTooManyRequests, map[string]string{
				"error": "Rate limit exceeded",
			})
		}
		return nil
	}
}

// EchoKeyByIP extracts client IP from Echo context.
func EchoKeyByIP(c EchoContext) string {
	return c.RealIP()
}

// EchoKeyByPath extracts request path from Echo context.
func EchoKeyByPath(c EchoContext) string {
	return c.Path()
}