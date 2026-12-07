// Command loadtest sends synthetic page views to a running server and reports throughput and
// latency. It is a development tool for sizing a single SQLite-backed instance, not part of the
// product.
//
//	go run ./apps/server/cmd/loadtest -url http://localhost:8080 -site <site-id> -domain example.com \
//	    -concurrency 32 -duration 15s
//
// The server rate-limits per client IP (10 requests/s), per visitor and globally
// (INGEST_RATE_LIMIT, 200/s by default). To measure ingestion rather than the limiters, start the
// server with PROXY_HOPS=1 INGEST_RATE_LIMIT=0 and pass -vary-ip, which sends a different
// X-Forwarded-For (and so a different visitor) on every request. Leave the global limit on to see
// how the server sheds load: excess requests get 503 quickly instead of timing out.
//
// It writes real events, so point the server at a throwaway database, for example
// DATABASE_PATH=data/load.db.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

const (
	requestTimeout = 10 * time.Second
	// distinctPages is how many different paths the page views spread over.
	distinctPages = 200
	// pageStride spreads the workers over different pages; any prime works.
	pageStride = 7919
	userAgent  = "Mozilla/5.0 (X11; Linux x86_64) Gecko/20100101 Firefox/130.0"
)

// target is where the page views go and what they look like.
type target struct {
	baseURL string
	site    string
	domain  string
	varyIP  bool
}

// tally counts how the requests went.
type tally struct {
	latencies []time.Duration // of the successful requests
	failed    int
	limited   int
	shed      int
}

func (t *tally) add(other tally) {
	t.latencies = append(t.latencies, other.latencies...)
	t.failed += other.failed
	t.limited += other.limited
	t.shed += other.shed
}

func main() {
	base := flag.String("url", "http://localhost:8080", "server base URL")
	site := flag.String("site", "", "site id (see `analytics sites list`)")
	domain := flag.String("domain", "example.com", "the site's registered domain")
	concurrency := flag.Int("concurrency", 32, "parallel clients")
	duration := flag.Duration("duration", 15*time.Second, "how long to run")
	varyIP := flag.Bool("vary-ip", false, "send a random X-Forwarded-For per request (server needs PROXY_HOPS=1)")
	flag.Parse()
	if *site == "" {
		fmt.Fprintln(os.Stderr, "-site is required")
		os.Exit(2)
	}

	// Keep one idle connection per worker; the default (2 per host) closes the rest after every
	// request, which exhausts local ports and measures the TCP stack instead of the server.
	client := &http.Client{
		Timeout:   requestTimeout,
		Transport: &http.Transport{MaxIdleConnsPerHost: *concurrency, MaxIdleConns: *concurrency},
	}
	to := target{baseURL: *base, site: *site, domain: *domain, varyIP: *varyIP}
	deadline := time.Now().Add(*duration)

	var mu sync.Mutex
	var total tally
	var wg sync.WaitGroup
	for worker := range *concurrency {
		wg.Go(func() {
			counts := runWorker(client, to, worker, deadline)
			mu.Lock()
			total.add(counts)
			mu.Unlock()
		})
	}
	wg.Wait()

	report(total, *duration)
}

func runWorker(client *http.Client, to target, worker int, deadline time.Time) tally {
	var counts tally
	for i := 0; time.Now().Before(deadline); i++ {
		page := (worker*pageStride + i) % distinctPages
		req := newRequest(to, page)
		start := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			counts.failed++
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body) // drain so the connection is reused
		_ = resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusTooManyRequests:
			counts.limited++
		case resp.StatusCode == http.StatusServiceUnavailable:
			counts.shed++
		case resp.StatusCode >= 300:
			counts.failed++
		default:
			counts.latencies = append(counts.latencies, time.Since(start))
		}
	}
	return counts
}

func newRequest(to target, page int) *http.Request {
	body := fmt.Sprintf(`{"site":%q,"url":"https://%s/page-%d"}`, to.site, to.domain, page)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, to.baseURL+"/api/event", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Origin", "https://"+to.domain)
	if to.varyIP {
		req.Header.Set("X-Forwarded-For", randomPrivateIP())
	}
	return req
}

// randomPrivateIP returns a host address in 10.0.0.0/8.
func randomPrivateIP() string {
	//nolint:gosec // test traffic, not security-sensitive
	return fmt.Sprintf("10.%d.%d.%d", rand.IntN(256), rand.IntN(256), 1+rand.IntN(254))
}

// report prints the totals, or exits with an error when no request succeeded.
func report(total tally, duration time.Duration) {
	ok := total.latencies
	if len(ok) == 0 {
		fmt.Printf("no successful requests (failures: %d, rate limited: %d, shed: %d)\n", total.failed, total.limited, total.shed)
		os.Exit(1)
	}
	sort.Slice(ok, func(i, j int) bool { return ok[i] < ok[j] })
	fmt.Printf("requests:      %d ok, %d failed, %d rate limited (429), %d shed (503)\n", len(ok), total.failed, total.limited, total.shed)
	fmt.Printf("throughput:    %.0f events/s\n", float64(len(ok))/duration.Seconds())
	fmt.Printf("latency:       p50 %v  p95 %v  p99 %v  max %v\n",
		percentile(ok, 0.50), percentile(ok, 0.95), percentile(ok, 0.99), ok[len(ok)-1])
}

// percentile returns the p-th fraction of sorted, rounding down.
func percentile(sorted []time.Duration, p float64) time.Duration {
	return sorted[int(float64(len(sorted)-1)*p)]
}
