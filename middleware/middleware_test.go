package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Makennsky/kazrl"
)

func TestHTTPMiddleware(t *testing.T) {
	limiter := kazrl.NewTokenBucket(2, 2)
	middleware := HTTP(limiter)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	wrappedHandler := middleware(handler)

	// First two requests should succeed
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest("GET", "/test", nil)
		w := httptest.NewRecorder()
		wrappedHandler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Request %d: expected status 200, got %d", i+1, w.Code)
		}
	}

	// Third request should be rate limited
	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	wrappedHandler.ServeHTTP(w, req)

	if w.Code != http.StatusTooManyRequests {
		t.Errorf("Expected status 429, got %d", w.Code)
	}
}

func TestHTTPWithKeyFunc(t *testing.T) {
	middleware := HTTPWithKeyFunc(
		func() kazrl.RateLimiter {
			return kazrl.NewTokenBucket(1, 1)
		},
		KeyByIP,
	)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	wrappedHandler := middleware(handler)

	// Request from IP 1.1.1.1 should succeed
	req1 := httptest.NewRequest("GET", "/test", nil)
	req1.RemoteAddr = "1.1.1.1:1234"
	w1 := httptest.NewRecorder()
	wrappedHandler.ServeHTTP(w1, req1)

	if w1.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w1.Code)
	}

	// Second request from same IP should be rate limited
	req2 := httptest.NewRequest("GET", "/test", nil)
	req2.RemoteAddr = "1.1.1.1:1234"
	w2 := httptest.NewRecorder()
	wrappedHandler.ServeHTTP(w2, req2)

	if w2.Code != http.StatusTooManyRequests {
		t.Errorf("Expected status 429, got %d", w2.Code)
	}

	// Request from different IP should succeed
	req3 := httptest.NewRequest("GET", "/test", nil)
	req3.RemoteAddr = "2.2.2.2:1234"
	w3 := httptest.NewRecorder()
	wrappedHandler.ServeHTTP(w3, req3)

	if w3.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w3.Code)
	}
}

func TestKeyByIP(t *testing.T) {
	tests := []struct {
		name           string
		remoteAddr     string
		xForwardedFor  string
		xRealIP        string
		expectedIP     string
	}{
		{
			name:       "RemoteAddr only",
			remoteAddr: "1.2.3.4:1234",
			expectedIP: "1.2.3.4",
		},
		{
			name:          "X-Forwarded-For",
			remoteAddr:    "1.2.3.4:1234",
			xForwardedFor: "5.6.7.8, 9.10.11.12",
			expectedIP:    "5.6.7.8",
		},
		{
			name:       "X-Real-IP",
			remoteAddr: "1.2.3.4:1234",
			xRealIP:    "13.14.15.16",
			expectedIP: "13.14.15.16",
		},
		{
			name:          "X-Forwarded-For takes precedence",
			remoteAddr:    "1.2.3.4:1234",
			xForwardedFor: "5.6.7.8",
			xRealIP:       "9.10.11.12",
			expectedIP:    "5.6.7.8",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/test", nil)
			req.RemoteAddr = tt.remoteAddr
			if tt.xForwardedFor != "" {
				req.Header.Set("X-Forwarded-For", tt.xForwardedFor)
			}
			if tt.xRealIP != "" {
				req.Header.Set("X-Real-IP", tt.xRealIP)
			}

			ip := KeyByIP(req)
			if ip != tt.expectedIP {
				t.Errorf("Expected IP %s, got %s", tt.expectedIP, ip)
			}
		})
	}
}

func TestKeyByAPIKey(t *testing.T) {
	tests := []struct {
		name          string
		authorization string
		expectedKey   string
	}{
		{
			name:          "Bearer token",
			authorization: "Bearer abc123",
			expectedKey:   "abc123",
		},
		{
			name:          "Direct key",
			authorization: "xyz789",
			expectedKey:   "xyz789",
		},
		{
			name:          "Empty",
			authorization: "",
			expectedKey:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/test", nil)
			if tt.authorization != "" {
				req.Header.Set("Authorization", tt.authorization)
			}

			key := KeyByAPIKey(req)
			if key != tt.expectedKey {
				t.Errorf("Expected key %s, got %s", tt.expectedKey, key)
			}
		})
	}
}

func TestLimiterMap(t *testing.T) {
	factory := func() kazrl.RateLimiter {
		return kazrl.NewTokenBucket(10, 10)
	}

	lm := NewLimiterMap(factory)

	// Test Get creates new limiter
	limiter1 := lm.Get("key1")
	if limiter1 == nil {
		t.Error("Expected non-nil limiter")
	}

	// Test Get returns same limiter for same key
	limiter1Again := lm.Get("key1")
	if limiter1 != limiter1Again {
		t.Error("Expected same limiter instance")
	}

	// Test Get creates different limiter for different key
	limiter2 := lm.Get("key2")
	if limiter1 == limiter2 {
		t.Error("Expected different limiter instances")
	}

	// Test Size
	if lm.Size() != 2 {
		t.Errorf("Expected size 2, got %d", lm.Size())
	}

	// Test Remove
	lm.Remove("key1")
	if lm.Size() != 1 {
		t.Errorf("Expected size 1 after remove, got %d", lm.Size())
	}

	// Test Clear
	lm.Clear()
	if lm.Size() != 0 {
		t.Errorf("Expected size 0 after clear, got %d", lm.Size())
	}
}

func BenchmarkHTTPMiddleware(b *testing.B) {
	limiter := kazrl.NewTokenBucket(1000000, 1000)
	middleware := HTTP(limiter)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	wrappedHandler := middleware(handler)

	req := httptest.NewRequest("GET", "/test", nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		wrappedHandler.ServeHTTP(w, req)
	}
}

func BenchmarkHTTPWithKeyFunc(b *testing.B) {
	middleware := HTTPWithKeyFunc(
		func() kazrl.RateLimiter {
			return kazrl.NewTokenBucket(1000000, 1000)
		},
		KeyByIP,
	)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	wrappedHandler := middleware(handler)

	req := httptest.NewRequest("GET", "/test", nil)
	req.RemoteAddr = "1.2.3.4:1234"

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		wrappedHandler.ServeHTTP(w, req)
	}
}