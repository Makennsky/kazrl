package middleware

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
	"unsafe"

	"github.com/makennsky/kazrl"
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
		name          string
		remoteAddr    string
		xForwardedFor string
		xRealIP       string
		expectedIP    string
	}{
		{
			name:       "RemoteAddr only",
			remoteAddr: "1.2.3.4:1234",
			expectedIP: "1.2.3.4",
		},
		{
			name:       "RemoteAddr without a port",
			remoteAddr: "1.2.3.4",
			expectedIP: "1.2.3.4",
		},
		{
			name:       "IPv6 RemoteAddr",
			remoteAddr: "[2001:db8::1]:1234",
			expectedIP: "2001:db8::1",
		},
		{
			name:          "X-Forwarded-For is ignored",
			remoteAddr:    "1.2.3.4:1234",
			xForwardedFor: "5.6.7.8, 9.10.11.12",
			expectedIP:    "1.2.3.4",
		},
		{
			name:       "X-Real-IP is ignored",
			remoteAddr: "1.2.3.4:1234",
			xRealIP:    "13.14.15.16",
			expectedIP: "1.2.3.4",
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

func TestKeyByIPBehindProxies(t *testing.T) {
	keyFunc := KeyByIPBehindProxies(netip.MustParsePrefix("10.0.0.0/8"))

	tests := []struct {
		name       string
		remoteAddr string
		xff        []string
		expectedIP string
	}{
		{
			name:       "untrusted peer: its header is ignored",
			remoteAddr: "1.2.3.4:1234",
			xff:        []string{"5.6.7.8"},
			expectedIP: "1.2.3.4",
		},
		{
			name:       "trusted peer: the entry it appended wins over the client's",
			remoteAddr: "10.0.0.1:1234",
			xff:        []string{"6.6.6.6, 5.6.7.8"},
			expectedIP: "5.6.7.8",
		},
		{
			name:       "chain of trusted proxies",
			remoteAddr: "10.0.0.1:1234",
			xff:        []string{"6.6.6.6, 5.6.7.8, 10.0.0.2"},
			expectedIP: "5.6.7.8",
		},
		{
			name:       "header split over several lines",
			remoteAddr: "10.0.0.1:1234",
			xff:        []string{"6.6.6.6", "5.6.7.8"},
			expectedIP: "5.6.7.8",
		},
		{
			name:       "IPv4-mapped trusted peer",
			remoteAddr: "[::ffff:10.0.0.1]:1234",
			xff:        []string{"5.6.7.8"},
			expectedIP: "5.6.7.8",
		},
		{
			name:       "trusted peer without the header",
			remoteAddr: "10.0.0.1:1234",
			expectedIP: "10.0.0.1",
		},
		{
			name:       "every hop trusted: the leftmost",
			remoteAddr: "10.0.0.1:1234",
			xff:        []string{"10.0.0.3, 10.0.0.2"},
			expectedIP: "10.0.0.3",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/test", nil)
			req.RemoteAddr = tt.remoteAddr
			for _, v := range tt.xff {
				req.Header.Add("X-Forwarded-For", v)
			}

			if ip := keyFunc(req); ip != tt.expectedIP {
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
			expectedKey:   "key:abc123",
		},
		{
			name:          "Direct key",
			authorization: "xyz789",
			expectedKey:   "key:xyz789",
		},
		{
			name:          "Key that looks like an address",
			authorization: "1.2.3.4",
			expectedKey:   "key:1.2.3.4",
		},
		{
			name:          "Empty falls back to the client's address",
			authorization: "",
			expectedKey:   "ip:1.2.3.4",
		},
		{
			name:          "Empty bearer falls back to the client's address",
			authorization: "Bearer ",
			expectedKey:   "ip:1.2.3.4",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/test", nil)
			req.RemoteAddr = "1.2.3.4:1234"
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

func TestLimiterMapDropsIdleLimiters(t *testing.T) {
	lm := NewLimiterMap(func() kazrl.RateLimiter {
		return kazrl.NewTokenBucket(20, 1) // refills in 50ms
	})
	lm.sweepEvery = 0

	a := lm.Get("a")
	a.Allow()
	time.Sleep(100 * time.Millisecond)
	lm.Get("b")

	if lm.Size() != 1 {
		t.Fatalf("Expected the idle limiter to be dropped, size %d", lm.Size())
	}
	if lm.Get("a") == a {
		t.Error("Expected a new limiter for the dropped key")
	}
}

func TestLimiterMapKeepsBusyLimiters(t *testing.T) {
	lm := NewLimiterMap(func() kazrl.RateLimiter {
		return kazrl.NewTokenBucket(1, 1) // refills in 1s
	})
	lm.sweepEvery = 0

	a := lm.Get("a")
	a.Allow()
	lm.Get("b")

	if lm.Size() != 2 {
		t.Fatalf("Expected the busy limiter to stay, size %d", lm.Size())
	}
	if lm.Get("a") != a || a.Allow() {
		t.Error("Expected the same, still exhausted limiter")
	}
}

func TestLimiterMapCopiesTheKey(t *testing.T) {
	lm := NewLimiterMap(func() kazrl.RateLimiter {
		return kazrl.NewTokenBucket(1, 1)
	})

	// A key backed by a buffer the caller reuses, as Fiber's are.
	buf := []byte("1.1.1.1")
	a := lm.Get(unsafe.String(&buf[0], len(buf)))
	copy(buf, "2.2.2.2")

	if lm.Get("1.1.1.1") != a {
		t.Error("Expected the key to survive the caller reusing its buffer")
	}
}

func TestLimiterMapSweepsAtMostOncePerInterval(t *testing.T) {
	lm := NewLimiterMap(func() kazrl.RateLimiter {
		return kazrl.NewTokenBucket(1000, 1)
	})

	lm.Get("a")
	lm.Get("b")

	if lm.Size() != 2 {
		t.Errorf("Expected no second sweep within a minute, size %d", lm.Size())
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

// limitersFunc adapts a function to Limiters.
type limitersFunc func(key string) kazrl.RateLimiter

func (f limitersFunc) Get(key string) kazrl.RateLimiter { return f(key) }

func TestHTTPWithLimiters(t *testing.T) {
	// Both keys get the one limiter, as from a store all instances share.
	shared := kazrl.NewTokenBucket(1, 1)
	var keys []string
	handler := HTTPWithLimiters(limitersFunc(func(key string) kazrl.RateLimiter {
		keys = append(keys, key)
		return shared
	}), KeyByPath)(ok)

	codes := []int{}
	for _, path := range []string{"/a", "/b"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		codes = append(codes, w.Code)
	}

	if len(keys) != 2 || keys[0] != "/a" || keys[1] != "/b" {
		t.Errorf("expected Get with keys /a and /b, got %q", keys)
	}
	if codes[0] != http.StatusOK || codes[1] != http.StatusTooManyRequests {
		t.Errorf("expected 200 then 429 from the shared limiter, got %v", codes)
	}
}
