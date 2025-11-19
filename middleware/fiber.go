package middleware

import (
	"github.com/Makennsky/kazrl"
)

// FiberContext defines the minimal interface needed from fiber.Ctx
type FiberContext interface {
	Status(status int) FiberContext
	JSON(data interface{}) error
	IP() string
	Get(key string) string
	Path() string
	Method() string
	Next() error
}

// Fiber creates a rate limiter middleware for Fiber framework.
func Fiber(limiter kazrl.RateLimiter) func(FiberContext) error {
	return func(c FiberContext) error {
		if !limiter.Allow() {
			return c.Status(429).JSON(map[string]string{
				"error": "Rate limit exceeded",
			})
		}
		return c.Next()
	}
}

// FiberWithKeyFunc creates a per-client rate limiter middleware for Fiber.
func FiberWithKeyFunc(limiterFactory func() kazrl.RateLimiter, keyFunc func(FiberContext) string) func(FiberContext) error {
	limiters := NewLimiterMap(limiterFactory)

	return func(c FiberContext) error {
		key := keyFunc(c)
		limiter := limiters.Get(key)

		if !limiter.Allow() {
			return c.Status(429).JSON(map[string]string{
				"error": "Rate limit exceeded",
			})
		}
		return c.Next()
	}
}

// FiberKeyByIP extracts client IP from Fiber context.
func FiberKeyByIP(c FiberContext) string {
	return c.IP()
}

// FiberKeyByPath extracts request path from Fiber context.
func FiberKeyByPath(c FiberContext) string {
	return c.Path()
}

// FiberKeyByHeader creates a key extractor for Fiber that uses a specific header.
func FiberKeyByHeader(headerName string) func(FiberContext) string {
	return func(c FiberContext) string {
		return c.Get(headerName)
	}
}