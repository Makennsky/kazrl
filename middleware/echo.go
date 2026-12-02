package middleware

import (
	"net/http"

	"github.com/Makennsky/kazrl"
)

// EchoContext is the part of echo.Context the Echo middleware uses.
type EchoContext interface {
	JSON(code int, i any) error
	RealIP() string
	Path() string
}

// Echo creates a rate limiter middleware for Echo:
//
//	e.Use(middleware.Echo[echo.Context, echo.HandlerFunc](limiter))
func Echo[C EchoContext, H ~func(C) error](limiter kazrl.RateLimiter) func(next H) H {
	return func(next H) H {
		return func(c C) error {
			if !limiter.Allow() {
				return c.JSON(http.StatusTooManyRequests, map[string]string{
					"error": "Rate limit exceeded",
				})
			}
			return next(c)
		}
	}
}

// EchoWithKeyFunc creates a per-client rate limiter middleware for Echo:
//
//	e.Use(middleware.EchoWithKeyFunc[echo.Context, echo.HandlerFunc](factory, middleware.EchoKeyByIP))
func EchoWithKeyFunc[C EchoContext, H ~func(C) error](limiterFactory func() kazrl.RateLimiter, keyFunc func(C) string) func(next H) H {
	limiters := NewLimiterMap(limiterFactory)

	return func(next H) H {
		return func(c C) error {
			if !limiters.Get(keyFunc(c)).Allow() {
				return c.JSON(http.StatusTooManyRequests, map[string]string{
					"error": "Rate limit exceeded",
				})
			}
			return next(c)
		}
	}
}

// EchoKeyByIP keys a request by echo's RealIP, which reads X-Forwarded-For
// and X-Real-IP from every peer until Echo.IPExtractor is set.
func EchoKeyByIP[C EchoContext](c C) string {
	return c.RealIP()
}

// EchoKeyByPath extracts request path from Echo context.
func EchoKeyByPath[C EchoContext](c C) string {
	return c.Path()
}
