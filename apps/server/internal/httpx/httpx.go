// Package httpx contains small HTTP helpers: client IP extraction, JSON, per-IP rate limiting
// and Accept-Encoding negotiation.
package httpx

import (
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// ClientIP returns the client's IP address in canonical form.
//
// With proxyHops == 0 the TCP remote address is used. With proxyHops == n the n-th entry from
// the right of X-Forwarded-For is used: the address the outermost trusted proxy saw. Examples:
// Cloud Run directly = 1, Firebase Hosting -> Cloud Run = 2.
//
// A request that bypasses a proxy (say, straight to the run.app URL) can choose that entry, so
// rate limiters must also limit by PeerIP, which cannot be spoofed. The result is always a
// parsed address, never raw header text, so it is safe as a map key.
func ClientIP(r *http.Request, proxyHops int) string {
	if proxyHops <= 0 {
		return remoteHost(r)
	}
	hops := forwardedFor(r)
	if len(hops) == 0 {
		return remoteHost(r)
	}
	index := len(hops) - proxyHops
	if index < 0 {
		// Fewer entries than expected: never fall back to a client-controlled entry, use what
		// the nearest proxy saw.
		index = len(hops) - 1
	}
	ip, ok := parseIP(hops[index])
	if !ok {
		return remoteHost(r)
	}
	return ip
}

// PeerIP returns the address that connected to the nearest trusted proxy: the
// rightmost X-Forwarded-For entry when proxyHops > 0, otherwise the TCP remote
// address. Clients cannot forge it. Behind a CDN it is the CDN's edge address,
// so it is only suitable as a coarse, generous rate-limit key.
func PeerIP(r *http.Request, proxyHops int) string {
	if proxyHops <= 0 {
		return remoteHost(r)
	}
	hops := forwardedFor(r)
	if len(hops) == 0 {
		return remoteHost(r)
	}
	ip, ok := parseIP(hops[len(hops)-1])
	if !ok {
		return remoteHost(r)
	}
	return ip
}

// clientIPv6Bits is the prefix one IPv6 customer gets. Every address in it is theirs to use.
const clientIPv6Bits = 64

// RateKey is the rate limit key for an address from ClientIP or PeerIP: the address itself, or
// the /64 network of an IPv6 address, so nobody gets a fresh limit by changing address within it.
func RateKey(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil || addr.Is4() {
		return ip
	}
	network, err := addr.Prefix(clientIPv6Bits)
	if err != nil {
		return ip
	}
	return network.String()
}

func forwardedFor(r *http.Request) []string {
	var hops []string
	for _, header := range r.Header.Values("X-Forwarded-For") {
		for _, hop := range strings.Split(header, ",") {
			hop = strings.TrimSpace(hop)
			if hop != "" {
				hops = append(hops, hop)
			}
		}
	}
	return hops
}

// parseIP canonicalises an address from a header: IPv4-mapped IPv6 becomes IPv4, zones and
// ports are dropped, and anything that is not an address is rejected.
func parseIP(s string) (string, bool) {
	host, _, err := net.SplitHostPort(s)
	if err == nil {
		s = host
	}
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return "", false
	}
	return addr.Unmap().WithZone("").String(), true
}

func remoteHost(r *http.Request) string {
	ip, ok := parseIP(r.RemoteAddr)
	if !ok {
		return r.RemoteAddr
	}
	return ip
}

// RateLimiter limits requests per key (typically client IP).
type RateLimiter struct {
	rate  rate.Limit
	burst int

	mu        sync.Mutex
	limiters  map[string]*entry
	lastSweep time.Time
}

// Memory bounds for RateLimiter, kept without a background goroutine. Past sweepAbove keys, idle
// ones are swept at most once per sweepEvery. Past maxKeys the map is reset, which briefly
// forgives everyone rather than letting a flood of distinct keys grow memory without bound.
// Keys are capped in length so a caller cannot store arbitrarily large strings.
const (
	sweepAbove = 10_000
	sweepEvery = time.Minute
	idleAfter  = 10 * time.Minute
	maxKeys    = 200_000
	maxKeyLen  = 128
)

type entry struct {
	limiter *rate.Limiter
	seen    time.Time
}

// NewRateLimiter allows perSecond requests per key with the given burst.
func NewRateLimiter(perSecond float64, burst int) *RateLimiter {
	return &RateLimiter{rate: rate.Limit(perSecond), burst: burst, limiters: map[string]*entry{}}
}

// Allow reports whether a request for key may proceed.
func (rl *RateLimiter) Allow(key string) bool {
	if len(key) > maxKeyLen {
		key = key[:maxKeyLen]
	}
	now := time.Now()
	rl.mu.Lock()
	defer rl.mu.Unlock()

	e, ok := rl.limiters[key]
	if !ok {
		e = rl.add(key, now)
	}
	e.seen = now
	return e.limiter.Allow()
}

// add makes room as the memory bounds say and starts a limiter for key. The caller holds mu.
func (rl *RateLimiter) add(key string, now time.Time) *entry {
	if len(rl.limiters) > sweepAbove && now.Sub(rl.lastSweep) > sweepEvery {
		rl.sweepIdle(now)
	}
	if len(rl.limiters) >= maxKeys {
		rl.limiters = map[string]*entry{}
	}
	e := &entry{limiter: rate.NewLimiter(rl.rate, rl.burst)}
	rl.limiters[key] = e
	return e
}

func (rl *RateLimiter) sweepIdle(now time.Time) {
	rl.lastSweep = now
	for key, e := range rl.limiters {
		if now.Sub(e.seen) > idleAfter {
			delete(rl.limiters, key)
		}
	}
}

// Len returns the number of tracked keys.
func (rl *RateLimiter) Len() int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	return len(rl.limiters)
}

// AcceptsGzip reports whether an Accept-Encoding header allows gzip (and doesn't refuse it with q=0).
func AcceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		coding, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			continue
		}
		return gzipQualityAllows(params)
	}
	return false
}

// gzipQualityAllows reports whether the parameters of a gzip coding leave it acceptable: a
// q-value must parse and be above zero, and no q-value means q=1.
func gzipQualityAllows(params string) bool {
	for _, param := range strings.Split(params, ";") {
		name, value, _ := strings.Cut(strings.TrimSpace(param), "=")
		if !strings.EqualFold(name, "q") {
			continue
		}
		quality, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		return err == nil && quality > 0
	}
	return true
}
