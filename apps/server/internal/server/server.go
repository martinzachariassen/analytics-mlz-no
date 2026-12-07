// Package server wires HTTP routes.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/api"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/auth"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/geo"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/httpx"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/ingest"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/replica"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/script"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/visitor"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/web"
)

// Rate limits, in requests per second with a burst on top.
const (
	// A real visitor sends a handful of events per page; the burst covers fast navigation.
	clientEventsPerSecond = 10
	clientEventBurst      = 30

	// Behind a CDN the peer is an edge address shared by many visitors, so this is generous.
	// It only matters when a request bypasses a proxy and forges X-Forwarded-For.
	peerEventsPerSecond = 50
	peerEventBurst      = 200

	// One visitor (site + daily hash of IP and user agent): about one event a second sustained.
	visitorEventsPerSecond = 1
	visitorEventBurst      = 60

	// Sign-in is public; these keep it from being used to hammer the OAuth provider or the
	// session table.
	clientSignInsPerSecond = 5
	clientSignInBurst      = 30
	peerSignInsPerSecond   = 20
	peerSignInBurst        = 100

	// The public demo answers anyone. One dashboard page sends a dozen or so queries at once,
	// and Realtime polls; these keep a script from making the instance scale out.
	clientDemoReadsPerSecond = 10
	clientDemoReadBurst      = 60
	peerDemoReadsPerSecond   = 50
	peerDemoReadBurst        = 300
)

const (
	// SQLite has one writer; more concurrent inserts would only queue on its lock.
	concurrentInserts = 32

	databaseSizeCheckInterval = 30 * time.Second

	// Longer than the event handler's own wait, so a slow upload still finishes for later events.
	replicaSyncTimeout = 5 * time.Second

	healthCheckTimeout = 2 * time.Second
)

// New returns the root HTTP handler.
func New(cfg config.Config, st *store.Store, authn *auth.Service, loc *geo.Locator, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	if !cfg.Demo {
		events := newEventHandler(cfg, st, loc, log)
		mux.Handle("POST /api/event", events)
		mux.Handle("OPTIONS /api/event", events)
	}
	mux.Handle("GET /api/script.js", script.Handler())

	csrf := crossOrigin(cfg.PublicURL, log)

	authMux := http.NewServeMux()
	authn.Register(authMux)
	signInLimits := limit(
		httpx.NewRateLimiter(clientSignInsPerSecond, clientSignInBurst),
		httpx.NewRateLimiter(peerSignInsPerSecond, peerSignInBurst),
		cfg.ProxyHops,
		csrf.Handler(fallback(authMux, nil)),
	)
	mux.Handle("/api/auth/", signInLimits)

	protect := func(h http.Handler) http.Handler {
		return csrf.Handler(authn.Require(h))
	}
	if cfg.Demo {
		protect = demoProtect(cfg, csrf, authn)
	}
	dashboardAPI := &api.API{Store: st, Log: log}
	dashboardAPI.Register(mux, protect)

	mux.HandleFunc("GET /healthz", healthz(st, log))

	root := fallback(mux, web.Handler(web.Files, web.Options{
		TrackerOrigin: cfg.TrackerScriptOrigin(),
		LandingPage:   cfg.LandingPage,
		IndexedHost:   indexedHost(cfg),
	}))
	if cfg.Demo {
		root = readOnly(root)
	}
	return recoverPanics(log, secure(cfg, root))
}

// indexedHost is PUBLIC_URL's host, whose landing page search engines may index. Empty when
// there is no landing page, and for a demo: its made-up data is not the project's front page.
func indexedHost(cfg config.Config) string {
	if cfg.Demo || !cfg.LandingPage {
		return ""
	}
	public, err := url.Parse(cfg.PublicURL)
	if err != nil {
		return "" // config.Load validates PUBLIC_URL, so this does not happen
	}
	return public.Host
}

// demoProtect is the dashboard API's wrapper in demo mode, where anyone may read: it adds a
// rate limit in front of the usual checks.
func demoProtect(cfg config.Config, csrf *http.CrossOriginProtection, authn *auth.Service) func(http.Handler) http.Handler {
	client := httpx.NewRateLimiter(clientDemoReadsPerSecond, clientDemoReadBurst)
	peer := httpx.NewRateLimiter(peerDemoReadsPerSecond, peerDemoReadBurst)
	return func(h http.Handler) http.Handler {
		return limit(client, peer, cfg.ProxyHops, csrf.Handler(authn.Require(h)))
	}
}

// readOnly refuses every API request that could change something, so an endpoint added later
// is covered without remembering the demo.
func readOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isRead := r.Method == http.MethodGet || r.Method == http.MethodHead
		isAPI := r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/")
		if isAPI && !isRead {
			httpx.Error(w, http.StatusForbidden, "demo is read-only")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func newEventHandler(cfg config.Config, st *store.Store, loc *geo.Locator, log *slog.Logger) *ingest.Handler {
	events := &ingest.Handler{
		Store:          st,
		Visitors:       visitor.NewHasher(st),
		Geo:            loc,
		Limiter:        httpx.NewRateLimiter(clientEventsPerSecond, clientEventBurst),
		PeerLimiter:    httpx.NewRateLimiter(peerEventsPerSecond, peerEventBurst),
		VisitorLimiter: httpx.NewRateLimiter(visitorEventsPerSecond, visitorEventBurst),
		WriteSlots:     make(chan struct{}, concurrentInserts),
		ProxyHops:      cfg.ProxyHops,
		Log:            log,
	}

	if cfg.MaxDatabaseMB > 0 {
		guard := &sizeGuard{
			size:     st.Size,
			max:      int64(cfg.MaxDatabaseMB) * 1024 * 1024,
			interval: databaseSizeCheckInterval,
			log:      log,
		}
		events.Paused = guard.Paused
	}

	if cfg.LitestreamSocket != "" {
		syncer, err := replica.New(cfg.LitestreamSocket, cfg.DatabasePath, replicaSyncTimeout, log)
		if err != nil {
			log.Error("replica sync disabled", "err", err)
		} else {
			events.Replica = syncer
		}
	}

	if cfg.IngestRate > 0 {
		burst := 2 * cfg.IngestRate
		events.Global = rate.NewLimiter(rate.Limit(cfg.IngestRate), burst)
	}

	return events
}

func healthz(st *store.Store, log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
		defer cancel()

		err := st.Ping(ctx)
		if err != nil {
			log.Error("health check failed", "err", err)
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{
				"status": "unavailable",
				"error":  "database unavailable",
			})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

// crossOrigin is the CSRF protection for the dashboard and sign-in routes. It rejects
// non-safe requests that a browser marks as cross-origin (Sec-Fetch-Site, or an Origin that
// differs from Host), whatever their content type or body. The dashboard origin is trusted
// explicitly because behind Firebase Hosting the Host header can be the Cloud Run address.
// POST /api/event and the tracking script are cross-origin by design and are not wrapped.
func crossOrigin(publicURL string, log *slog.Logger) *http.CrossOriginProtection {
	protection := http.NewCrossOriginProtection()

	err := protection.AddTrustedOrigin(publicURL)
	if err != nil {
		// config.Load has already validated PUBLIC_URL as an origin.
		log.Error("PUBLIC_URL is not a valid origin for the CSRF check", "err", err)
	}

	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpx.Error(w, http.StatusForbidden, "cross-origin request")
	}))
	return protection
}

// secure adds the response headers every response gets, whether or not a CDN in front
// adds its own. The API serves JSON and a script, never HTML, so the policy is "nothing":
// no embedding, no scripts, no referrer. The embedded dashboard replaces these with its own
// (package web). HSTS is sent when the dashboard is served over https.
func secure(cfg config.Config, next http.Handler) http.Handler {
	hsts := strings.HasPrefix(cfg.PublicURL, "https://")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Robots-Tag", "noindex, nofollow")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		header.Set("X-Frame-Options", "DENY")
		if hsts {
			header.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains") // one year
		}
		next.ServeHTTP(w, r)
	})
}

// fallback answers requests no route matches. GET and HEAD outside /api go to the embedded
// dashboard when the binary has one (nil otherwise). Everything else gets the API's JSON 404
// or 405 instead of the mux's text ones, keeping the Allow header the mux sets on a 405.
func fallback(mux *http.ServeMux, dashboard http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pattern := mux.Handler(r)
		if pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}

		isRead := r.Method == http.MethodGet || r.Method == http.MethodHead
		isAPI := r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/")
		if dashboard != nil && isRead && !isAPI {
			dashboard.ServeHTTP(w, r)
			return
		}

		probe := &headerOnly{header: http.Header{}}
		mux.ServeHTTP(probe, r)
		allow := probe.header.Get("Allow")
		if allow != "" {
			w.Header().Set("Allow", allow)
		}
		if probe.status == http.StatusMethodNotAllowed {
			httpx.Error(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		httpx.Error(w, http.StatusNotFound, "not found")
	})
}

// recoverPanics answers a handler panic with a 500 and logs it without the client's address.
// Left to net/http, the panic would be logged as "http: panic serving <remote address>", which
// is the visitor's IP address when no proxy is in front.
func recoverPanics(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tracked := &startedWriter{ResponseWriter: w}
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}
			err, isError := recovered.(error)
			if isError && errors.Is(err, http.ErrAbortHandler) {
				panic(recovered)
			}
			log.Error("panic serving request",
				"method", r.Method,
				"route", r.Pattern,
				"panic", fmt.Sprint(recovered),
				"stack", string(debug.Stack()),
			)
			// Once part of the response is out, a 500 would be glued onto it. Aborting the
			// connection tells the client that the response is incomplete.
			if tracked.started {
				panic(http.ErrAbortHandler)
			}
			discardBodyHeaders(w.Header())
			httpx.Error(w, http.StatusInternalServerError, "internal error")
		}()
		next.ServeHTTP(tracked, r)
	})
}

// discardBodyHeaders removes headers that described the body the handler meant to send, so they
// do not travel with the error that replaces it.
func discardBodyHeaders(header http.Header) {
	header.Del("Content-Encoding")
	header.Del("Content-Disposition")
	header.Del("Content-Length")
	header.Del("ETag")
}

// startedWriter notes whether a handler has begun its response.
type startedWriter struct {
	http.ResponseWriter
	started bool
}

func (w *startedWriter) WriteHeader(status int) {
	w.started = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *startedWriter) Write(body []byte) (int, error) {
	w.started = true
	return w.ResponseWriter.Write(body)
}

// Flush counts as starting the response: it sends the headers.
func (w *startedWriter) Flush() {
	w.started = true
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *startedWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// headerOnly records a response's status and headers and discards its body.
type headerOnly struct {
	header http.Header
	status int
}

func (h *headerOnly) Header() http.Header         { return h.header }
func (h *headerOnly) Write(b []byte) (int, error) { return len(b), nil }
func (h *headerOnly) WriteHeader(status int)      { h.status = status }

// limit rate limits by client IP and, separately, by the unforgeable upstream address, so a
// client that forges X-Forwarded-For on a direct connection still hits a ceiling.
func limit(client, peer *httpx.RateLimiter, proxyHops int, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := httpx.ClientIP(r, proxyHops)
		peerIP := httpx.PeerIP(r, proxyHops)
		if peerIP != ip && !peer.Allow(httpx.RateKey(peerIP)) {
			httpx.Error(w, http.StatusTooManyRequests, "too many requests")
			return
		}
		if !client.Allow(httpx.RateKey(ip)) {
			httpx.Error(w, http.StatusTooManyRequests, "too many requests")
			return
		}
		next.ServeHTTP(w, r)
	})
}
