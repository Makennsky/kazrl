package middleware

import (
	"strconv"
	"time"

	"github.com/makennsky/kazrl"
)

// allow asks limiter for one request. If the limiter is a
// kazrl.StatusReporter, it also writes through set the X-RateLimit-Limit,
// X-RateLimit-Remaining and X-RateLimit-Reset headers, Reset as a Unix time
// in seconds, and Retry-After in seconds when the request is denied. Both
// round up.
//
// The status is read after Allow, so under concurrent requests the numbers
// may be off by the requests in between: they advise the client, Allow decides.
func allow(limiter kazrl.RateLimiter, set func(key, value string)) bool {
	allowed := limiter.Allow()
	reporter, ok := limiter.(kazrl.StatusReporter)
	if !ok {
		return allowed
	}

	// Keys in canonical form: http.Header.Set allocates a copy of any other.
	s := reporter.Status()
	set("X-Ratelimit-Limit", strconv.Itoa(s.Limit))
	set("X-Ratelimit-Remaining", strconv.Itoa(s.Remaining))
	set("X-Ratelimit-Reset", strconv.FormatInt(time.Now().Add(s.ResetAfter+time.Second-1).Unix(), 10))
	if !allowed {
		set("Retry-After", strconv.FormatInt(max(int64((s.RetryAfter+time.Second-1)/time.Second), 1), 10))
	}
	return allowed
}
