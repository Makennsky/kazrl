package middleware

import (
	"net/http"

	"github.com/makennsky/kazrl"
)

// GinContext is the part of *gin.Context the Gin middleware uses.
type GinContext interface {
	Next()
	AbortWithStatusJSON(code int, jsonObj any)
	ClientIP() string
	GetHeader(key string) string
	Header(key, value string)
}

// Gin creates a rate limiter middleware for Gin:
//
//	r.Use(middleware.Gin[*gin.Context](limiter))
func Gin[C GinContext](limiter kazrl.RateLimiter) func(C) {
	return func(c C) {
		if !allow(limiter, c.Header) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, map[string]string{
				"error": "Rate limit exceeded",
			})
			return
		}
		c.Next()
	}
}

// GinWithKeyFunc creates a per-client rate limiter middleware for Gin:
//
//	r.Use(middleware.GinWithKeyFunc(factory, middleware.GinKeyByIP[*gin.Context]))
func GinWithKeyFunc[C GinContext](limiterFactory func() kazrl.RateLimiter, keyFunc func(C) string) func(C) {
	return GinWithLimiters(NewLimiterMap(limiterFactory), keyFunc)
}

// GinWithLimiters creates a per-client rate limiter middleware for Gin that
// limits each request by limiters.Get(keyFunc(c)):
//
//	r.Use(middleware.GinWithLimiters(limiters, middleware.GinKeyByIP[*gin.Context]))
func GinWithLimiters[C GinContext](limiters Limiters, keyFunc func(C) string) func(C) {
	return func(c C) {
		if !allow(limiters.Get(keyFunc(c)), c.Header) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, map[string]string{
				"error": "Rate limit exceeded",
			})
			return
		}
		c.Next()
	}
}

// GinKeyByIP keys a request by gin's ClientIP. Gin trusts X-Forwarded-For
// from every peer until the engine's SetTrustedProxies names the proxies.
func GinKeyByIP[C GinContext](c C) string {
	return c.ClientIP()
}

// GinKeyByHeader creates a key extractor for Gin that uses a specific header.
func GinKeyByHeader[C GinContext](headerName string) func(C) string {
	return func(c C) string {
		return c.GetHeader(headerName)
	}
}
