package middleware

import (
	"net/http"

	"github.com/makennsky/kazrl"
)

// Chi creates a rate limiter middleware for Chi router.
// Chi uses standard http.Handler interface, so this is an alias to HTTP.
func Chi(limiter kazrl.RateLimiter) func(http.Handler) http.Handler {
	return HTTP(limiter)
}

// ChiWithKeyFunc creates a per-client rate limiter middleware for Chi router.
// Chi uses standard http.Handler interface, so this is an alias to HTTPWithKeyFunc.
func ChiWithKeyFunc(limiterFactory func() kazrl.RateLimiter, keyFunc func(*http.Request) string) func(http.Handler) http.Handler {
	return HTTPWithKeyFunc(limiterFactory, keyFunc)
}
