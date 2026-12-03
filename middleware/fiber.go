package middleware

import (
	"net/http"

	"github.com/makennsky/kazrl"
)

// FiberContext is the part of *fiber.Ctx (Fiber v2) or fiber.Ctx (Fiber v3)
// the Fiber middleware uses; C is that context type itself.
type FiberContext[C any] interface {
	Status(status int) C
	JSON(data any, ctype ...string) error
	IP() string
	Get(key string, defaultValue ...string) string
	Path(override ...string) string
	Next() error
	Set(key, val string)
}

// Fiber creates a rate limiter middleware for Fiber. H must be fiber.Handler:
// app.Use accepts no other function type.
//
//	app.Use(middleware.Fiber[*fiber.Ctx, fiber.Handler](limiter)) // v2
//	app.Use(middleware.Fiber[fiber.Ctx, fiber.Handler](limiter))  // v3
func Fiber[C FiberContext[C], H ~func(C) error](limiter kazrl.RateLimiter) H {
	return func(c C) error {
		if !allow(limiter, c.Set) {
			return c.Status(http.StatusTooManyRequests).JSON(map[string]string{
				"error": "Rate limit exceeded",
			})
		}
		return c.Next()
	}
}

// FiberWithKeyFunc creates a per-client rate limiter middleware for Fiber:
//
//	app.Use(middleware.FiberWithKeyFunc[*fiber.Ctx, fiber.Handler](factory, middleware.FiberKeyByIP))
func FiberWithKeyFunc[C FiberContext[C], H ~func(C) error](limiterFactory func() kazrl.RateLimiter, keyFunc func(C) string) H {
	return FiberWithLimiters[C, H](NewLimiterMap(limiterFactory), keyFunc)
}

// FiberWithLimiters creates a per-client rate limiter middleware for Fiber
// that limits each request by limiters.Get(keyFunc(c)):
//
//	app.Use(middleware.FiberWithLimiters[*fiber.Ctx, fiber.Handler](limiters, middleware.FiberKeyByIP))
func FiberWithLimiters[C FiberContext[C], H ~func(C) error](limiters Limiters, keyFunc func(C) string) H {
	return func(c C) error {
		if !allow(limiters.Get(keyFunc(c)), c.Set) {
			return c.Status(http.StatusTooManyRequests).JSON(map[string]string{
				"error": "Rate limit exceeded",
			})
		}
		return c.Next()
	}
}

// FiberKeyByIP keys a request by Fiber's IP: the connection's peer, unless
// the app's ProxyHeader config makes Fiber read a header.
func FiberKeyByIP[C FiberContext[C]](c C) string {
	return c.IP()
}

// FiberKeyByPath extracts request path from Fiber context.
func FiberKeyByPath[C FiberContext[C]](c C) string {
	return c.Path()
}

// FiberKeyByHeader creates a key extractor for Fiber that uses a specific header.
func FiberKeyByHeader[C FiberContext[C]](headerName string) func(C) string {
	return func(c C) string {
		return c.Get(headerName)
	}
}
