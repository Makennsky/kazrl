package middleware

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/makennsky/kazrl"
)

func serveOnce(h http.Handler) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	return w
}

var ok = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})

func TestHeaders(t *testing.T) {
	// Rate 1 with burst 2: the bucket is full again 1s after one request.
	handler := HTTP(kazrl.NewTokenBucket(1, 2))(ok)
	now := time.Now().Unix()
	first := serveOnce(handler)
	serveOnce(handler)
	denied := serveOnce(handler)

	if got := first.Header().Get("X-RateLimit-Limit"); got != "2" {
		t.Errorf("expected X-RateLimit-Limit 2, got %q", got)
	}
	if got := first.Header().Get("X-RateLimit-Remaining"); got != "1" {
		t.Errorf("expected X-RateLimit-Remaining 1, got %q", got)
	}
	if reset, err := strconv.ParseInt(first.Header().Get("X-RateLimit-Reset"), 10, 64); err != nil || reset < now+1 || reset > now+3 {
		t.Errorf("expected X-RateLimit-Reset about %d, got %d (%v)", now+1, reset, err)
	}
	if got := first.Header().Get("Retry-After"); got != "" {
		t.Errorf("expected no Retry-After on an allowed request, got %q", got)
	}

	if denied.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", denied.Code)
	}
	if got := denied.Header().Get("X-RateLimit-Remaining"); got != "0" {
		t.Errorf("expected X-RateLimit-Remaining 0, got %q", got)
	}
	if got := denied.Header().Get("Retry-After"); got != "1" {
		t.Errorf("expected Retry-After 1, got %q", got)
	}
}

func TestHeadersRoundRetryAfterUp(t *testing.T) {
	// Rate 0.4: the next token comes in 2.5s, so the client waits 3.
	handler := HTTP(kazrl.NewTokenBucket(0.4, 1))(ok)
	serveOnce(handler)

	if got := serveOnce(handler).Header().Get("Retry-After"); got != "3" {
		t.Errorf("expected Retry-After 3, got %q", got)
	}
}

func TestNoHeadersWithoutStatus(t *testing.T) {
	// The embedded interface hides Status, like a limiter from another package.
	handler := HTTP(struct{ kazrl.RateLimiter }{kazrl.NewTokenBucket(1, 1)})(ok)
	serveOnce(handler)
	denied := serveOnce(handler)

	if denied.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", denied.Code)
	}
	for _, key := range []string{"X-RateLimit-Limit", "X-RateLimit-Remaining", "X-RateLimit-Reset", "Retry-After"} {
		if got := denied.Header().Get(key); got != "" {
			t.Errorf("expected no %s, got %q", key, got)
		}
	}
}
