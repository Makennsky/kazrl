package middleware

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// KeyByIP returns the IP address of the peer that opened the connection.
// It ignores X-Forwarded-For and X-Real-IP, which any client can set; behind
// a reverse proxy or load balancer use KeyByIPBehindProxies.
func KeyByIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

// KeyByIPBehindProxies returns a key function for a service behind the given
// proxies. While the address in hand belongs to one of them, it takes the next
// X-Forwarded-For entry from the right, so it returns the first address a
// trusted proxy saw and ignores whatever the client wrote further left.
func KeyByIPBehindProxies(proxies ...netip.Prefix) func(*http.Request) string {
	trusted := func(ip string) bool {
		addr, err := netip.ParseAddr(ip)
		if err != nil {
			return false
		}
		for _, proxy := range proxies {
			if proxy.Contains(addr.Unmap()) {
				return true
			}
		}
		return false
	}

	return func(r *http.Request) string {
		ip := KeyByIP(r)
		hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		for i := len(hops) - 1; i >= 0 && trusted(ip); i-- {
			if hop := strings.TrimSpace(hops[i]); hop != "" {
				ip = hop
			}
		}
		return ip
	}
}

// KeyByAPIKey keys a request by the API key in its Authorization header,
// "Bearer <api-key>" or the key itself. A request without one is keyed by
// KeyByIP, so anonymous clients do not share one limiter; the "key:" and "ip:"
// prefixes keep an API key from matching a client's address.
func KeyByAPIKey(r *http.Request) string {
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if key == "" {
		return "ip:" + KeyByIP(r)
	}
	return "key:" + key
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
