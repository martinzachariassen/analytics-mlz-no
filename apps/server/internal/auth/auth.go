// Package auth implements dashboard sign-in through an OAuth identity provider (GitHub for now)
// and server-side sessions stored in a cookie.
//
// There are no passwords: a provider username on the allowlist may sign in. An entry is "login"
// or "login:id", and the first sign-in needs the id, so a free or released username cannot be
// claimed by name alone; the login is then bound to the provider's stable account id.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/httpx"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

// CookieName must be "__session": Firebase Hosting strips every other cookie
// when proxying requests to Cloud Run. The same cookie therefore carries the
// short-lived OAuth state ("oauth.<state>.<verifier>.<issued>") during sign-in.
const CookieName = "__session"

const (
	// SessionTTL is how long a sign-in lasts without activity.
	SessionTTL = 7 * 24 * time.Hour
	// SessionRenewAfter is how much of the lifetime must have passed before an
	// authenticated request extends the session by a full SessionTTL.
	SessionRenewAfter = 24 * time.Hour
	// SessionMaxAge caps renewal: a sign-in ends this long after it started, however often
	// it is used, so a leaked cookie stops working and the user signs in again.
	SessionMaxAge = 30 * 24 * time.Hour
	// stateTTL is how long the user has to complete the provider's sign-in page.
	stateTTL    = 10 * time.Minute
	statePrefix = "oauth."
	// stateParts is the number of dot-separated fields after statePrefix: state, verifier, issued.
	stateParts = 3
	tokenBytes = 32
	// replicaWait is how long a session change waits for the replica before it is answered.
	replicaWait = 2 * time.Second
)

// Identity is a user as reported by a provider.
type Identity struct {
	ID    string // stable account id
	Login string // username
}

// Provider is an OAuth identity provider.
type Provider interface {
	// Name is used in URLs (/api/auth/{name}/login) and stored with the user.
	Name() string
	// AuthCodeURL is where the browser is sent to sign in. codeChallenge is the PKCE
	// S256 challenge; providers that do not support PKCE may ignore it.
	AuthCodeURL(state, redirectURI, codeChallenge string) string
	// Identify exchanges the callback code (and the PKCE verifier) for the user's identity.
	Identify(ctx context.Context, code, redirectURI, codeVerifier string) (Identity, error)
}

// Store is the persistence used by auth.
type Store interface {
	LoginUser(ctx context.Context, provider, providerID, login string, create bool, now time.Time) (store.User, error)
	CreateSession(ctx context.Context, tokenHash []byte, userID int64, created, expires time.Time) error
	UserBySession(ctx context.Context, tokenHash []byte, now time.Time) (store.User, store.Session, error)
	ExtendSession(ctx context.Context, tokenHash []byte, expires time.Time) error
	DeleteSession(ctx context.Context, tokenHash []byte) error
	DeleteUserSessions(ctx context.Context, userID int64) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) error
}

// Replica replicates the database (package replica).
type Replica interface {
	Sync(ctx context.Context) error
}

// Service handles sign-in, sign-out and session checks.
//
// With Replica set, a request that changed a user or a session is answered only once the
// change is in the replica (or after replicaWait), like a dashboard change in package api.
type Service struct {
	Store     Store
	Replica   Replica
	Provider  Provider // nil disables sign-in
	Allowed   []string // "login" or "login:id" entries allowed to sign in (login is case-insensitive)
	PublicURL string   // dashboard base URL, e.g. https://analytics.example.com
	// LoopbackOnly restricts the sign-in routes to requests from the loopback interface.
	// Set for the Dev provider, which signs anyone in.
	LoopbackOnly bool
	// Demo serves every request as DemoUser, without sign-in, sessions or a cookie. The server
	// makes the demo read-only; Provider must be nil.
	Demo bool
	// DemoURL and Tracking are passed on to the landing page and the demo; see config.Config.
	DemoURL  string
	Tracking Tracking
	// TrackerOrigin is the origin in the dashboard's tracking snippet; see config.Config.
	TrackerOrigin string
	Log           *slog.Logger
	Now           func() time.Time
}

// Tracking is the script the landing page and the public demo count their visitors with.
// The zero value loads none.
type Tracking struct {
	Script string `json:"script"`
	Site   string `json:"site"`
}

type configResponse struct {
	Providers     []string  `json:"providers"`
	PublicURL     string    `json:"public_url"`
	DemoURL       string    `json:"demo_url,omitempty"`
	Tracking      *Tracking `json:"tracking,omitempty"`
	TrackerOrigin string    `json:"tracker_origin,omitempty"`
	SignedIn      bool      `json:"signed_in"`
}

// Register adds the auth routes to mux.
func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/config", s.config)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.Handle("GET /api/auth/me", s.Require(http.HandlerFunc(s.me)))
	if s.Provider == nil {
		return
	}
	name := s.Provider.Name()
	mux.HandleFunc("GET /api/auth/"+name+"/login", s.loopback(s.login))
	mux.HandleFunc("GET /api/auth/"+name+"/callback", s.loopback(s.callback))
}

type contextKey struct{}

// UserFrom returns the authenticated user set by Require.
func UserFrom(ctx context.Context) (store.User, bool) {
	user, ok := ctx.Value(contextKey{}).(store.User)
	return user, ok
}

// Require rejects requests without a valid session with 401. The allowlist is checked on
// every request, so removing a user from it signs them out at once; their sessions are
// deleted. Sessions older than SessionRenewAfter are extended, but never past SessionMaxAge.
func (s *Service) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Demo {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextKey{}, DemoUser)))
			return
		}
		token, ok := sessionToken(r)
		if !ok {
			httpx.Error(w, http.StatusUnauthorized, "not signed in")
			return
		}
		now := s.now()
		hash := hashToken(token)
		user, session, err := s.Store.UserBySession(r.Context(), hash, now)
		if errors.Is(err, store.ErrNotFound) {
			httpx.Error(w, http.StatusUnauthorized, "not signed in")
			return
		}
		if err != nil {
			s.Log.Error("session lookup", "err", err)
			httpx.Error(w, http.StatusInternalServerError, "internal error")
			return
		}
		allowed, _ := s.permit(user.Login, user.ProviderID)
		if !allowed {
			s.revoke(w, r, user)
			return
		}
		s.renew(w, r, token, hash, now, session)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextKey{}, user)))
	})
}

// revoke signs out a user who is no longer on the allowlist, on every device.
func (s *Service) revoke(w http.ResponseWriter, r *http.Request, user store.User) {
	s.Log.Warn("session revoked: user no longer on allowlist", "login", user.Login)
	_ = s.Store.DeleteUserSessions(r.Context(), user.ID)
	s.waitForReplica(r.Context())
	http.SetCookie(w, s.cookie("", time.Unix(0, 0)))
	httpx.Error(w, http.StatusUnauthorized, "not signed in")
}

// renew extends the session and its cookie when renewal says it is due.
func (s *Service) renew(w http.ResponseWriter, r *http.Request, token string, hash []byte, now time.Time, session store.Session) {
	renewed := renewal(now, session)
	if !renewed.After(session.Expires) {
		return
	}
	if err := s.Store.ExtendSession(r.Context(), hash, renewed); err != nil {
		return
	}
	s.waitForReplica(r.Context())
	http.SetCookie(w, s.cookie(token, renewed))
}

// renewal returns the expiry a request at now should give the session: a full SessionTTL from
// now once SessionRenewAfter has passed since the last renewal, capped at SessionMaxAge after
// the sign-in. A result that is not after sess.Expires means no change.
func renewal(now time.Time, sess store.Session) time.Time {
	if sess.Expires.Sub(now) >= SessionTTL-SessionRenewAfter {
		return sess.Expires
	}
	renewed := now.Add(SessionTTL)
	limit := sess.Created.Add(SessionMaxAge)
	if renewed.After(limit) {
		return limit
	}
	return renewed
}

// config tells the dashboard which sign-in options exist and where sign-in starts. The
// dashboard may be served on other hosts too (a tracker alias, the web.app address), but the
// state cookie must be set on the host the provider redirects back to: PUBLIC_URL.
func (s *Service) config(w http.ResponseWriter, r *http.Request) {
	response := configResponse{
		Providers:     []string{},
		PublicURL:     s.PublicURL,
		DemoURL:       s.DemoURL,
		TrackerOrigin: s.TrackerOrigin,
		SignedIn:      s.signedIn(r),
	}
	if s.Provider != nil {
		response.Providers = append(response.Providers, s.Provider.Name())
	}
	if s.Tracking.Script != "" {
		tracking := s.Tracking
		response.Tracking = &tracking
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}

// signedIn reports whether Require would let r through, without renewing or revoking anything.
// The landing page asks here rather than at /api/auth/me, whose 401 every browser logs as an
// error for a visitor who is not signed in.
func (s *Service) signedIn(r *http.Request) bool {
	if s.Demo {
		return true
	}
	token, ok := sessionToken(r)
	if !ok {
		return false
	}
	user, _, err := s.Store.UserBySession(r.Context(), hashToken(token), s.now())
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			s.Log.Error("session lookup", "err", err)
		}
		return false
	}
	allowed, _ := s.permit(user.Login, user.ProviderID)
	return allowed
}

// login starts the OAuth flow. Any existing session is ended first, so a stale cookie is
// never left pointing at a live session row. A link from another site, or from another
// subdomain of the same site, that arrives with a session goes to the dashboard instead,
// because replacing the cookie would sign the user out.
func (s *Service) login(w http.ResponseWriter, r *http.Request) {
	if token, ok := sessionToken(r); ok {
		if !fromDashboardOrUser(r) {
			http.Redirect(w, r, s.PublicURL+"/", http.StatusFound)
			return
		}
		_ = s.Store.DeleteSession(r.Context(), hashToken(token))
		s.waitForReplica(r.Context())
	}
	state := newToken()
	verifier := newToken()
	issued := strconv.FormatInt(s.now().Unix(), 10)
	http.SetCookie(w, s.cookie(statePrefix+state+"."+verifier+"."+issued, s.now().Add(stateTTL)))
	http.Redirect(w, r, s.Provider.AuthCodeURL(state, s.redirectURI(), pkceChallenge(verifier)), http.StatusFound)
}

// fromDashboardOrUser reports whether the request came from the dashboard's own pages or from
// the user (typed address, bookmark). A browser that sends no Sec-Fetch-Site is let through,
// since it sent no cross-site hint either.
func fromDashboardOrUser(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return true
	default:
		return false
	}
}

// Error codes passed to the dashboard as ?auth_error=… after a failed sign-in.
const (
	errState      = "state"       // missing/mismatched/expired state: expired or forged request
	errDenied     = "denied"      // user cancelled at the provider
	errNotAllowed = "not_allowed" // username not on the allowlist
	errConflict   = "conflict"    // username bound to a different account
	errFailed     = "failed"      // provider or server error
)

func (s *Service) callback(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	cookie, err := r.Cookie(CookieName)
	if err != nil {
		s.fail(w, r, errState)
		return
	}
	verifier, ok := s.checkState(cookie.Value, query.Get("state"))
	if !ok {
		s.fail(w, r, errState)
		return
	}
	code := query.Get("code")
	if query.Get("error") != "" || code == "" {
		s.fail(w, r, errDenied)
		return
	}
	identity, err := s.Provider.Identify(r.Context(), code, s.redirectURI(), verifier)
	if err != nil {
		s.Log.Error("oauth identify", "provider", s.Provider.Name(), "err", err)
		s.fail(w, r, errFailed)
		return
	}
	user, failure := s.admit(r.Context(), identity)
	if failure != "" {
		s.fail(w, r, failure)
		return
	}
	s.startSession(w, r, user)
}

// admit checks identity against the allowlist and loads or creates its user. On refusal it
// returns the error code for the dashboard.
func (s *Service) admit(ctx context.Context, identity Identity) (store.User, string) {
	allowed, pinned := s.permit(identity.Login, identity.ID)
	if !allowed {
		s.Log.Warn("sign-in rejected: not on allowlist", "provider", s.Provider.Name(), "login", identity.Login)
		return store.User{}, errNotAllowed
	}
	user, err := s.Store.LoginUser(ctx, s.Provider.Name(), identity.ID, identity.Login, pinned, s.now())
	if errors.Is(err, store.ErrNotBound) {
		s.Log.Warn("sign-in rejected: first sign-in needs the account id in the allowlist",
			"provider", s.Provider.Name(), "login", identity.Login, "entry", identity.Login+":"+identity.ID)
		return store.User{}, errNotAllowed
	}
	if errors.Is(err, store.ErrIdentityConflict) {
		s.Log.Warn("sign-in rejected: identity conflict", "provider", s.Provider.Name(), "login", identity.Login)
		return store.User{}, errConflict
	}
	if err != nil {
		s.Log.Error("login user", "err", err)
		return store.User{}, errFailed
	}
	return user, ""
}

// startSession creates a session for user, sets its cookie and sends the browser to the dashboard.
func (s *Service) startSession(w http.ResponseWriter, r *http.Request, user store.User) {
	ctx := r.Context()
	token := newToken()
	now := s.now()
	expires := now.Add(SessionTTL)
	if err := s.Store.CreateSession(ctx, hashToken(token), user.ID, now, expires); err != nil {
		s.Log.Error("create session", "err", err)
		// LoginUser has already stored the user.
		s.waitForReplica(ctx)
		s.fail(w, r, errFailed)
		return
	}
	_ = s.Store.DeleteExpiredSessions(ctx, s.now())
	s.waitForReplica(ctx)

	s.Log.Info("signed in", "provider", s.Provider.Name(), "login", user.Login)
	http.SetCookie(w, s.cookie(token, expires))
	http.Redirect(w, r, s.PublicURL+"/", http.StatusFound)
}

// checkState validates the state cookie against the state query parameter and returns the
// PKCE verifier. The cookie's own expiry is not trusted: the issue time inside it is checked.
func (s *Service) checkState(cookie, state string) (string, bool) {
	if state == "" || !strings.HasPrefix(cookie, statePrefix) {
		return "", false
	}
	parts := strings.Split(strings.TrimPrefix(cookie, statePrefix), ".")
	if len(parts) != stateParts {
		return "", false
	}
	cookieState := parts[0]
	verifier := parts[1]
	issued, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || s.now().Sub(time.Unix(issued, 0)) > stateTTL {
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(cookieState), []byte(state)) != 1 {
		return "", false
	}
	return verifier, true
}

// fail sends the browser back to the dashboard with an error code. Only a state cookie is
// cleared: a cross-site link to the callback must not sign out an existing session.
func (s *Service) fail(w http.ResponseWriter, r *http.Request, code string) {
	if _, ok := sessionToken(r); !ok {
		http.SetCookie(w, s.cookie("", time.Unix(0, 0)))
	}
	http.Redirect(w, r, s.PublicURL+"/?auth_error="+url.QueryEscape(code), http.StatusFound)
}

// logout ends the session. The router's cross-origin check keeps other sites from posting here.
func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	if token, ok := sessionToken(r); ok {
		_ = s.Store.DeleteSession(r.Context(), hashToken(token))
		s.waitForReplica(r.Context())
	}
	http.SetCookie(w, s.cookie("", time.Unix(0, 0)))
	w.WriteHeader(http.StatusNoContent)
}

// waitForReplica returns once the change is in the replica, or after replicaWait. The replica
// package logs failures.
func (s *Service) waitForReplica(ctx context.Context) {
	if s.Replica == nil {
		return
	}
	// Not cancelled when the client hangs up: on Cloud Run the instance can lose its CPU once
	// the request ends, before the change is replicated.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), replicaWait)
	defer cancel()
	_ = s.Replica.Sync(ctx)
}

type userResponse struct {
	Login    string `json:"login"`
	Provider string `json:"provider"`
	Demo     bool   `json:"demo,omitempty"`
}

func (s *Service) me(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	httpx.WriteJSON(w, http.StatusOK, userResponse{Login: user.Login, Provider: user.Provider, Demo: s.Demo})
}

// permit reports whether the account may sign in, and whether the entry that allows it
// names the account id (pinned). Only a pinned entry may create a user.
func (s *Service) permit(login, providerID string) (allowed, pinned bool) {
	for _, entry := range s.Allowed {
		entryLogin, entryID, hasID := config.SplitAllowEntry(entry)
		if !strings.EqualFold(entryLogin, login) {
			continue
		}
		if !hasID {
			allowed = true
			continue
		}
		if entryID == providerID {
			return true, true
		}
	}
	return allowed, false
}

// loopback wraps a handler so that, with LoopbackOnly, only requests from 127.0.0.1 or ::1
// reach it. The TCP peer must be this machine, and so must the Host and every address a proxy
// names: a tunnel or reverse proxy on this machine connects from loopback too.
func (s *Service) loopback(next http.HandlerFunc) http.HandlerFunc {
	if !s.LoopbackOnly {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if !fromThisMachine(r) {
			httpx.Error(w, http.StatusForbidden, "development sign-in is only available from this machine")
			return
		}
		next(w, r)
	}
}

func fromThisMachine(r *http.Request) bool {
	if !isLoopback(r.RemoteAddr) || !isLoopbackHost(r.Host) {
		return false
	}
	if r.Header.Get("Forwarded") != "" {
		return false
	}
	for _, header := range r.Header.Values("X-Forwarded-For") {
		for _, hop := range strings.Split(header, ",") {
			addr, err := netip.ParseAddr(strings.TrimSpace(hop))
			if err != nil || !addr.Unmap().IsLoopback() {
				return false
			}
		}
	}
	return true
}

func isLoopbackHost(host string) bool {
	name := (&url.URL{Host: host}).Hostname()
	if name == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(name)
	return err == nil && addr.IsLoopback()
}

func isLoopback(remoteAddr string) bool {
	addrPort, err := netip.ParseAddrPort(remoteAddr)
	if err != nil {
		return false
	}
	return addrPort.Addr().Unmap().IsLoopback()
}

func (s *Service) redirectURI() string {
	return s.PublicURL + "/api/auth/" + s.Provider.Name() + "/callback"
}

func (s *Service) cookie(value string, expires time.Time) *http.Cookie {
	// Secure is on whenever PUBLIC_URL is https; it is off only for plain-HTTP local development.
	return &http.Cookie{ //nolint:gosec // G124: Secure is set dynamically
		Name:     CookieName,
		Value:    value,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   strings.HasPrefix(s.PublicURL, "https://"),
		SameSite: http.SameSiteLaxMode, // Lax: the cookie is sent on the top-level redirect back from the provider
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// sessionToken returns the session token in the request's cookie, if it holds one rather than
// OAuth state.
func sessionToken(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(CookieName)
	if err != nil || !isSessionValue(cookie.Value) {
		return "", false
	}
	return cookie.Value, true
}

func isSessionValue(v string) bool {
	return v != "" && !strings.HasPrefix(v, statePrefix)
}

func newToken() string {
	b := make([]byte, tokenBytes)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// pkceChallenge is the S256 code challenge for a verifier (RFC 7636).
func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
