package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/makennsky/kazrl"
)

func TestKeyFuncs(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/orders", nil)
	req.RemoteAddr = "1.2.3.4:1234"
	req.Header.Set("X-User", "alice")

	tests := []struct {
		name    string
		keyFunc func(*http.Request) string
		want    string
	}{
		{"KeyByHeader", KeyByHeader("X-User"), "alice"},
		{"KeyByPath", KeyByPath, "/orders"},
		{"KeyByMethod", KeyByMethod, "POST"},
		{"KeyByIPAndPath", KeyByIPAndPath, "1.2.3.4:/orders"},
		{"KeyByIPAndMethod", KeyByIPAndMethod, "1.2.3.4:POST"},
	}
	for _, tt := range tests {
		if got := tt.keyFunc(req); got != tt.want {
			t.Errorf("%s: expected %q, got %q", tt.name, tt.want, got)
		}
	}
}

// The other constructors limit the same way as HTTP and HTTPWithKeyFunc.
func TestHTTPFuncAndChi(t *testing.T) {
	oneRequest := func() kazrl.RateLimiter { return kazrl.NewTokenBucket(1, 1) }
	tests := map[string]http.Handler{
		"HTTPFunc":       HTTPFunc(oneRequest())(ok),
		"Chi":            Chi(oneRequest())(ok),
		"ChiWithKeyFunc": ChiWithKeyFunc(oneRequest, KeyByIP)(ok),
	}
	for name, handler := range tests {
		if first, second := serveOnce(handler).Code, serveOnce(handler).Code; first != http.StatusOK || second != http.StatusTooManyRequests {
			t.Errorf("%s: expected 200 then 429, got %d then %d", name, first, second)
		}
	}
}
