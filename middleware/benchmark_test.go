package middleware

import (
	"net/http/httptest"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/makennsky/kazrl"
)

func newBenchLimiter() kazrl.RateLimiter {
	return kazrl.NewTokenBucket(1000000, 1000)
}

func benchKeys(n int) []string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = strconv.Itoa(i)
	}
	return keys
}

// Requests from 1024 known clients on every CPU: the read-locked path.
func BenchmarkLimiterMapGetParallel(b *testing.B) {
	lm := NewLimiterMap(newBenchLimiter)
	keys := benchKeys(1024)
	for _, key := range keys {
		lm.Get(key)
	}

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for i := 0; pb.Next(); i++ {
			lm.Get(keys[i%len(keys)]).Allow()
		}
	})
}

// Every request from a new client, as in a flood of made-up keys. "keys" is
// what the map still holds at the end: with the default one-minute sweep, a
// run shorter than a minute keeps them all.
func BenchmarkLimiterMapNewKey(b *testing.B) {
	lm := NewLimiterMap(newBenchLimiter)
	keys := benchKeys(b.N)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		lm.Get(keys[i]).Allow()
	}
	b.StopTimer()
	b.ReportMetric(float64(lm.Size()), "keys")
}

// The same flood with a sweep every 10ms, to show within one run that the map
// stays at the keys of the last sweep interval and what the sweeps cost.
func BenchmarkLimiterMapNewKeySweeping(b *testing.B) {
	lm := NewLimiterMap(newBenchLimiter)
	lm.sweepEvery = 10 * time.Millisecond
	keys := benchKeys(b.N)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		lm.Get(keys[i]).Allow()
	}
	b.StopTimer()
	b.ReportMetric(float64(lm.Size()), "keys")
}

func BenchmarkKeyByIP(b *testing.B) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "6.6.6.6, 5.6.7.8, 10.0.0.2")

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		KeyByIP(req)
	}
}

func BenchmarkKeyByIPBehindProxies(b *testing.B) {
	keyFunc := KeyByIPBehindProxies(netip.MustParsePrefix("10.0.0.0/8"))
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "6.6.6.6, 5.6.7.8, 10.0.0.2")

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		keyFunc(req)
	}
}
