// Package ingest implements the public event collection endpoint (POST /api/event).
package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/mileusna/useragent"
	"golang.org/x/time/rate"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/geo"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/httpx"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/text"
)

const (
	maxBodyBytes = 8 * 1024

	// How long a request waits for a free write slot before giving up.
	writeWait = 2 * time.Second

	// How long a stored event waits for the replica. The event is committed either way; past
	// this the request is answered and Litestream's own interval replicates it.
	syncWait = 2 * time.Second

	// How long an event may take once its request has arrived, whether or not the client is
	// still there.
	storeTimeout = 10 * time.Second

	retryAfterSeconds = "5"
	maxLogField       = 100
)

// Payload is the JSON body sent by the tracker.
type Payload struct {
	Site     string                     `json:"site"`
	Type     string                     `json:"type"`           // "pageview" (default) or "event"
	Name     string                     `json:"name,omitempty"` // required for "event"
	URL      string                     `json:"url"`
	Referrer string                     `json:"referrer,omitempty"`
	Props    map[string]json.RawMessage `json:"props,omitempty"`
}

// Store is what the handler needs from the database.
type Store interface {
	GetSite(ctx context.Context, id string) (store.Site, error)
	InsertEvent(ctx context.Context, e store.Event) error
}

// Replica replicates the database (package replica).
type Replica interface {
	Sync(ctx context.Context) error
}

// VisitorHasher computes anonymous visitor ids.
type VisitorHasher interface {
	ID(ctx context.Context, siteID, ip, userAgent string) (int64, error)
}

// Handler serves POST /api/event. Every limiter is optional; they run in this order:
//
//   - PeerLimiter: per address the nearest proxy saw, which cannot be forged. 429.
//   - Limiter: per client IP. 429.
//   - Global: across all clients, to protect the single SQLite writer. 503.
//   - Paused: when it reports true, for example when the database is over its size limit. 503.
//   - VisitorLimiter: per site and visitor. The excess is answered 202 but not stored, so a
//     script replaying one visitor cannot inflate counts and gets no signal.
//   - WriteSlots: bounds concurrent inserts. 503 after writeWait.
//
// With Replica set, an event is answered only once it is in the replica (or after syncWait), so
// an accepted event never lives only on the instance. On Cloud Run the instance has CPU only
// while a request is open, which is also what lets the upload run.
type Handler struct {
	Store          Store
	Visitors       VisitorHasher
	Geo            *geo.Locator
	Limiter        *httpx.RateLimiter
	PeerLimiter    *httpx.RateLimiter
	Global         *rate.Limiter
	VisitorLimiter *httpx.RateLimiter
	WriteSlots     chan struct{}
	Paused         func() bool
	Replica        Replica
	ProxyHops      int
	Log            *slog.Logger
	Now            func() time.Time
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	ip := httpx.ClientIP(r, h.ProxyHops)
	if !h.withinLimits(w, r, ip) {
		return
	}

	userAgent := r.UserAgent()
	parsedUserAgent := useragent.Parse(userAgent)
	if isBot(userAgent, parsedUserAgent) {
		// Accept silently so bots get no signal, but store nothing.
		h.reject(r, slog.LevelDebug, "bot", http.StatusAccepted, "")
		w.WriteHeader(http.StatusAccepted)
		return
	}

	payload, ok := h.readPayload(w, r)
	if !ok {
		return
	}

	// The whole event has arrived. A visitor who leaves now, such as by following the link that
	// sent it, must not cancel storing it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), storeTimeout)
	defer cancel()

	event, ok := h.eventFromPayload(ctx, w, r, payload, ip, userAgent, parsedUserAgent)
	if !ok {
		return
	}

	if h.visitorOverLimit(event) {
		h.reject(r, slog.LevelDebug, "rate limit (visitor)", http.StatusAccepted, event.SiteID)
		w.WriteHeader(http.StatusAccepted)
		return
	}

	if !h.storeEvent(ctx, w, r, event) {
		return
	}

	h.waitForReplica(ctx)
	w.WriteHeader(http.StatusAccepted)
}

// withinLimits checks the rate limits and the pause switch. When a request is over one, it has
// written the response and returns false.
func (h *Handler) withinLimits(w http.ResponseWriter, r *http.Request, ip string) bool {
	// The peer limit runs first: its key cannot be forged, so a flood of forged client
	// addresses is cut off before each one gets its own limiter entry.
	if h.PeerLimiter != nil {
		peer := httpx.PeerIP(r, h.ProxyHops)
		if peer != ip && !h.PeerLimiter.Allow(httpx.RateKey(peer)) {
			h.reject(r, slog.LevelDebug, "rate limit (upstream address)", http.StatusTooManyRequests, "")
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return false
		}
	}

	if h.Limiter != nil && !h.Limiter.Allow(httpx.RateKey(ip)) {
		h.reject(r, slog.LevelDebug, "rate limit (client)", http.StatusTooManyRequests, "")
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return false
	}

	if h.Global != nil && !h.Global.Allow() {
		h.reject(r, slog.LevelDebug, "global rate limit", http.StatusServiceUnavailable, "")
		unavailable(w)
		return false
	}

	if h.Paused != nil && h.Paused() {
		h.reject(r, slog.LevelDebug, "ingestion paused (database size)", http.StatusServiceUnavailable, "")
		unavailable(w)
		return false
	}

	return true
}

func (h *Handler) readPayload(w http.ResponseWriter, r *http.Request) (Payload, bool) {
	// The tracker sends text/plain to avoid a CORS preflight, so any content type is accepted.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		h.reject(r, slog.LevelInfo, "payload too large", http.StatusRequestEntityTooLarge, "")
		http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
		return Payload{}, false
	}
	if err != nil {
		h.reject(r, slog.LevelInfo, "unreadable body", http.StatusBadRequest, "")
		http.Error(w, "unreadable body", http.StatusBadRequest)
		return Payload{}, false
	}

	var payload Payload
	err = json.Unmarshal(body, &payload)
	if err != nil {
		h.reject(r, slog.LevelInfo, "invalid json", http.StatusBadRequest, "")
		http.Error(w, "invalid json", http.StatusBadRequest)
		return Payload{}, false
	}
	return payload, true
}

func (h *Handler) eventFromPayload(ctx context.Context, w http.ResponseWriter, r *http.Request, payload Payload, ip, userAgent string, parsed useragent.UserAgent) (store.Event, bool) {
	event, err := h.buildEvent(ctx, r, payload, ip, userAgent, parsed)

	var clientErr clientError
	if errors.As(err, &clientErr) {
		h.reject(r, slog.LevelInfo, clientErr.reason, http.StatusBadRequest, payload.Site)
		http.Error(w, clientErr.Error(), http.StatusBadRequest)
		return store.Event{}, false
	}
	if err != nil {
		h.Log.Error("build event", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return store.Event{}, false
	}
	return event, true
}

func (h *Handler) visitorOverLimit(event store.Event) bool {
	if h.VisitorLimiter == nil {
		return false
	}
	key := event.SiteID + ":" + strconv.FormatInt(event.VisitorID, 10)
	return !h.VisitorLimiter.Allow(key)
}

// storeEvent waits for a write slot and inserts the event. When it cannot, it has written the
// response and returns false.
func (h *Handler) storeEvent(ctx context.Context, w http.ResponseWriter, r *http.Request, event store.Event) bool {
	if h.WriteSlots != nil {
		timer := time.NewTimer(writeWait)
		select {
		case h.WriteSlots <- struct{}{}:
			timer.Stop()
		case <-timer.C:
			h.reject(r, slog.LevelDebug, "write queue full", http.StatusServiceUnavailable, event.SiteID)
			unavailable(w)
			return false
		}
	}

	err := h.insert(ctx, event)
	if err != nil {
		h.Log.Error("insert event", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return false
	}
	return true
}

// insert stores the event and frees the write slot taken for it. The slot is freed before the
// wait for the replica, so a slow upload never holds up other inserts.
func (h *Handler) insert(ctx context.Context, event store.Event) error {
	if h.WriteSlots != nil {
		defer func() { <-h.WriteSlots }()
	}
	return h.Store.InsertEvent(ctx, event)
}

func (h *Handler) waitForReplica(ctx context.Context) {
	if h.Replica == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, syncWait)
	defer cancel()

	// The replica package logs failures. The event is stored, so it is still a 202.
	_ = h.Replica.Sync(ctx)
}

func (h *Handler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func unavailable(w http.ResponseWriter) {
	w.Header().Set("Retry-After", retryAfterSeconds)
	http.Error(w, "server busy", http.StatusServiceUnavailable)
}

func setCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Max-Age", "86400") // one day
}

// reject logs why an event was not stored. It records only coarse facts: the reason, the status
// sent, the Origin's hostname and the site id from the payload, never the IP address or the user
// agent (see docs/privacy.md). Floods log at DEBUG, so they only show with LOG_LEVEL=debug.
func (h *Handler) reject(r *http.Request, level slog.Level, reason string, status int, site string) {
	if h.Log == nil || !h.Log.Enabled(r.Context(), level) {
		return
	}

	attrs := []slog.Attr{
		slog.String("reason", reason),
		slog.Int("status", status),
	}

	origin := r.Header.Get("Origin")
	if origin != "" {
		attrs = append(attrs, slog.String("origin", forLog(originHostname(origin))))
	}
	if site != "" {
		attrs = append(attrs, slog.String("site", forLog(site)))
	}

	h.Log.LogAttrs(r.Context(), level, "event rejected", attrs...)
}

func originHostname(origin string) string {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return origin
	}
	return parsed.Hostname()
}

func forLog(value string) string {
	return text.Truncate(text.Clean(value), maxLogField)
}

// clientError is an error caused by the client's payload. The client sees public; reason is the
// specific cause, for the log only.
type clientError struct {
	public string
	reason string
}

func (e clientError) Error() string {
	return e.public
}

// notForThisSite is the deliberately vague answer for an event that does not belong to a site,
// so a prober learns nothing about which check failed.
func notForThisSite(reason string) clientError {
	return clientError{public: "invalid event", reason: reason}
}

// badPayload is a client error whose message is safe to show as is.
func badPayload(message string) clientError {
	return clientError{public: message, reason: message}
}
