package middleware

import (
	"net/http"

	"github.com/Makennsky/kazrl"
)

// GinContext defines the minimal interface needed from gin.Context
type GinContext interface {
	Next()
	AbortWithStatusJSON(code int, jsonObj interface{})
	ClientIP() string
	GetHeader(key string) string
	Request() *http.Request
}

// Gin creates a rate limiter middleware for Gin framework.
func Gin(limiter kazrl.RateLimiter) func(GinContext) {
	return func(c GinContext) {
		if !limiter.Allow() {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, map[string]string{
				"error": "Rate limit exceeded",
			})
			return
		}
		c.Next()
	}
}

// GinWithKeyFunc creates a per-client rate limiter middleware for Gin.
func GinWithKeyFunc(limiterFactory func() kazrl.RateLimiter, keyFunc func(GinContext) string) func(GinContext) {
	limiters := NewLimiterMap(limiterFactory)

	return func(c GinContext) {
		key := keyFunc(c)
		limiter := limiters.Get(key)

		if !limiter.Allow() {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, map[string]string{
				"error": "Rate limit exceeded",
			})
			return
		}
		c.Next()
	}
}

// GinKeyByIP extracts client IP from Gin context.
func GinKeyByIP(c GinContext) string {
	return c.ClientIP()
}

// GinKeyByHeader creates a key extractor for Gin that uses a specific header.
func GinKeyByHeader(headerName string) func(GinContext) string {
	return func(c GinContext) string {
		return c.GetHeader(headerName)
	}
}