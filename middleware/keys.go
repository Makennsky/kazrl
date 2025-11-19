package middleware

import (
	"net"
	"net/http"
	"strings"
)

// KeyByIP extracts the client IP address from the request.
// It checks X-Forwarded-For, X-Real-IP headers, and falls back to RemoteAddr.
func KeyByIP(r *http.Request) string {
	// Check X-Forwarded-For header
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		ips := strings.Split(xff, ",")
		if len(ips) > 0 {
			return strings.TrimSpace(ips[0])
		}
	}

	// Check X-Real-IP header
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return xri
	}

	// Fall back to RemoteAddr
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

// KeyByAPIKey extracts the API key from the Authorization header.
// Expected format: "Bearer <api-key>" or just the key itself.
func KeyByAPIKey(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if auth == "" {
		return ""
	}

	// Handle "Bearer <token>" format
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimPrefix(auth, "Bearer ")
	}

	return auth
}

// KeyByHeader extracts a value from the specified header.
func KeyByHeader(headerName string) func(*http.Request) string {
	return func(r *http.Request) string {
		return r.Header.Get(headerName)
	}
}

// KeyByPath extracts the request path.
func KeyByPath(r *http.Request) string {
	return r.URL.Path
}

// KeyByMethod extracts the HTTP method.
func KeyByMethod(r *http.Request) string {
	return r.Method
}

// KeyByIPAndPath combines IP address and request path.
func KeyByIPAndPath(r *http.Request) string {
	return KeyByIP(r) + ":" + r.URL.Path
}

// KeyByIPAndMethod combines IP address and HTTP method.
func KeyByIPAndMethod(r *http.Request) string {
	return KeyByIP(r) + ":" + r.Method
}