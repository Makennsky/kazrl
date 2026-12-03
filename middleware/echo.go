package middleware

import (
	"net/http"

	"github.com/makennsky/kazrl"
)

// EchoResponse is the part of *echo.Response the Echo middleware uses.
type EchoResponse interface {
	Header() http.Header
}

// EchoContext is the part of echo.Context the Echo middleware uses. R is
// *echo.Response; Go infers it from echo.Context.
type EchoContext[R EchoResponse] interface {
	JSON(code int, i any) error
	RealIP() string
	Path() string
	Response() R
}

// Echo creates a rate limiter middleware for Echo:
//
//	e.Use(middleware.Echo[echo.Context, echo.HandlerFunc](limiter))
func Echo[C EchoContext[R], H ~func(C) error, R EchoResponse](limiter kazrl.RateLimiter) func(next H) H {
	return func(next H) H {
		return func(c C) error {
			if !allow(limiter, c.Response().Header().Set) {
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
func EchoWithKeyFunc[C EchoContext[R], H ~func(C) error, R EchoResponse](limiterFactory func() kazrl.RateLimiter, keyFunc func(C) string) func(next H) H {
	limiters := NewLimiterMap(limiterFactory)

	return func(next H) H {
		return func(c C) error {
			if !allow(limiters.Get(keyFunc(c)), c.Response().Header().Set) {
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
func EchoKeyByIP[C EchoContext[R], R EchoResponse](c C) string {
	return c.RealIP()
}

// EchoKeyByPath extracts request path from Echo context.
func EchoKeyByPath[C EchoContext[R], R EchoResponse](c C) string {
	return c.Path()
}
