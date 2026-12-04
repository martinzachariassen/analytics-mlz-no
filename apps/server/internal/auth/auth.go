// Package auth implements dashboard sign-in through an OAuth identity provider
// (GitHub for now) and server-side sessions stored in a cookie.
//
// There are no passwords: a user may sign in if their provider username is on
// the allowlist. An entry is "login" or "login:id". The first sign-in of an account
// needs the id, so a username that is free or was released cannot be claimed by name
// alone. The username is then bound to the provider's stable account id, so a
// re-registered username cannot take over the account.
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

// Service handles sign-in, sign-out and session checks.
type Service struct {
	Store     Store
	Provider  Provider // nil disables sign-in
	Allowed   []string // "login" or "login:id" entries allowed to sign in (login is case-insensitive)
	PublicURL string   // dashboard base URL, e.g. https://analytics.example.com
	// LoopbackOnly restricts the sign-in routes to requests from the loopback interface.
	// Set for the Dev provider, which signs anyone in.
	LoopbackOnly bool
	Log          *slog.Logger
	Now          func() time.Time
}

// Register adds the auth routes to mux.
func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/config", s.config)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.Handle("GET /api/auth/me", s.Require(http.HandlerFunc(s.me)))
	if s.Provider != nil {
		name := s.Provider.Name()
		mux.HandleFunc("GET /api/auth/"+name+"/login", s.loopback(s.login))
		mux.HandleFunc("GET /api/auth/"+name+"/callback", s.loopback(s.callback))
	}
}

type contextKey struct{}

// UserFrom returns the authenticated user set by Require.
func UserFrom(ctx context.Context) (store.User, bool) {
	u, ok := ctx.Value(contextKey{}).(store.User)
	return u, ok
}

// Require rejects requests without a valid session with 401. The allowlist is checked on
// every request, so removing a user from it signs them out at once; their sessions are
// deleted. Sessions older than SessionRenewAfter are extended, but never past SessionMaxAge.
func (s *Service) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil || c.Value == "" || strings.HasPrefix(c.Value, statePrefix) {
			httpx.Error(w, http.StatusUnauthorized, "not signed in")
			return
		}
		now := s.now()
		hash := hashToken(c.Value)
		u, sess, err := s.Store.UserBySession(r.Context(), hash, now)
		if errors.Is(err, store.ErrNotFound) {
			httpx.Error(w, http.StatusUnauthorized, "not signed in")
			return
		}
		if err != nil {
			s.Log.Error("session lookup", "err", err)
			httpx.Error(w, http.StatusInternalServerError, "internal error")
			return
		}
		if ok, _ := s.permit(u.Login, u.ProviderID); !ok {
			s.Log.Warn("session revoked: user no longer on allowlist", "login", u.Login)
			_ = s.Store.DeleteUserSessions(r.Context(), u.ID)
			http.SetCookie(w, s.cookie("", time.Unix(0, 0)))
			httpx.Error(w, http.StatusUnauthorized, "not signed in")
			return
		}
		if renewed := renewal(now, sess); renewed.After(sess.Expires) {
			if err := s.Store.ExtendSession(r.Context(), hash, renewed); err == nil {
				http.SetCookie(w, s.cookie(c.Value, renewed))
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextKey{}, u)))
	})
}

// renewal returns the expiry a request at now should give the session: a full SessionTTL from
// now once SessionRenewAfter has passed since the last renewal, capped at SessionMaxAge after
// the sign-in. A result that is not after sess.Expires means no change.
func renewal(now time.Time, sess store.Session) time.Time {
	if sess.Expires.Sub(now) >= SessionTTL-SessionRenewAfter {
		return sess.Expires
	}
	renewed := now.Add(SessionTTL)
	if limit := sess.Created.Add(SessionMaxAge); renewed.After(limit) {
		renewed = limit
	}
	return renewed
}

// config tells the dashboard which sign-in options exist and where sign-in starts. The
// dashboard may be served on other hosts too (a tracker alias, the web.app address), but the
// state cookie must be set on the host the provider redirects back to: PUBLIC_URL.
func (s *Service) config(w http.ResponseWriter, _ *http.Request) {
	providers := []string{}
	if s.Provider != nil {
		providers = append(providers, s.Provider.Name())
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"providers": providers, "public_url": s.PublicURL})
}

// login starts the OAuth flow. Any existing session is ended first, so a stale cookie is
// never left pointing at a live session row. The state cookie replaces the session cookie,
// so a link from another site that carries a session goes to the dashboard instead: it must
// not be able to sign the user out.
func (s *Service) login(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil && isSessionValue(c.Value) {
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Redirect(w, r, s.PublicURL+"/", http.StatusFound)
			return
		}
		_ = s.Store.DeleteSession(r.Context(), hashToken(c.Value))
	}
	state, verifier := newToken(), newToken()
	issued := strconv.FormatInt(s.now().Unix(), 10)
	http.SetCookie(w, s.cookie(statePrefix+state+"."+verifier+"."+issued, s.now().Add(stateTTL)))
	http.Redirect(w, r, s.Provider.AuthCodeURL(state, s.redirectURI(), pkceChallenge(verifier)), http.StatusFound)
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
	q := r.URL.Query()
	c, err := r.Cookie(CookieName)
	if err != nil {
		s.fail(w, r, errState)
		return
	}
	verifier, ok := s.checkState(c.Value, q.Get("state"))
	if !ok {
		s.fail(w, r, errState)
		return
	}
	if q.Get("error") != "" || q.Get("code") == "" {
		s.fail(w, r, errDenied)
		return
	}

	ctx := r.Context()
	id, err := s.Provider.Identify(ctx, q.Get("code"), s.redirectURI(), verifier)
	if err != nil {
		s.Log.Error("oauth identify", "provider", s.Provider.Name(), "err", err)
		s.fail(w, r, errFailed)
		return
	}
	ok, pinned := s.permit(id.Login, id.ID)
	if !ok {
		s.Log.Warn("sign-in rejected: not on allowlist", "provider", s.Provider.Name(), "login", id.Login)
		s.fail(w, r, errNotAllowed)
		return
	}
	u, err := s.Store.LoginUser(ctx, s.Provider.Name(), id.ID, id.Login, pinned, s.now())
	if errors.Is(err, store.ErrNotBound) {
		s.Log.Warn("sign-in rejected: first sign-in needs the account id in the allowlist",
			"provider", s.Provider.Name(), "login", id.Login, "entry", id.Login+":"+id.ID)
		s.fail(w, r, errNotAllowed)
		return
	}
	if errors.Is(err, store.ErrIdentityConflict) {
		s.Log.Warn("sign-in rejected: identity conflict", "provider", s.Provider.Name(), "login", id.Login)
		s.fail(w, r, errConflict)
		return
	}
	if err != nil {
		s.Log.Error("login user", "err", err)
		s.fail(w, r, errFailed)
		return
	}

	token := newToken()
	now := s.now()
	expires := now.Add(SessionTTL)
	if err := s.Store.CreateSession(ctx, hashToken(token), u.ID, now, expires); err != nil {
		s.Log.Error("create session", "err", err)
		s.fail(w, r, errFailed)
		return
	}
	_ = s.Store.DeleteExpiredSessions(ctx, s.now())

	s.Log.Info("signed in", "provider", s.Provider.Name(), "login", u.Login)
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
	if len(parts) != 3 {
		return "", false
	}
	issued, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || s.now().Sub(time.Unix(issued, 0)) > stateTTL {
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(parts[0]), []byte(state)) != 1 {
		return "", false
	}
	return parts[1], true
}

// fail sends the browser back to the dashboard with an error code. Only a state cookie is
// cleared: a cross-site link to the callback must not sign out an existing session.
func (s *Service) fail(w http.ResponseWriter, r *http.Request, code string) {
	if c, err := r.Cookie(CookieName); err != nil || !isSessionValue(c.Value) {
		http.SetCookie(w, s.cookie("", time.Unix(0, 0)))
	}
	http.Redirect(w, r, s.PublicURL+"/?auth_error="+url.QueryEscape(code), http.StatusFound)
}

// logout ends the session. The router's cross-origin check keeps other sites from posting here.
func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil && isSessionValue(c.Value) {
		_ = s.Store.DeleteSession(r.Context(), hashToken(c.Value))
	}
	http.SetCookie(w, s.cookie("", time.Unix(0, 0)))
	w.WriteHeader(http.StatusNoContent)
}

type userResponse struct {
	Login    string `json:"login"`
	Provider string `json:"provider"`
}

func (s *Service) me(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	httpx.WriteJSON(w, http.StatusOK, userResponse{Login: u.Login, Provider: u.Provider})
}

// permit reports whether the account may sign in, and whether the entry that allows it
// names the account id (pinned). Only a pinned entry may create a user.
func (s *Service) permit(login, providerID string) (allowed, pinned bool) {
	for _, entry := range s.Allowed {
		name, id, hasID := strings.Cut(entry, ":")
		if !strings.EqualFold(name, login) || (hasID && id != providerID) {
			continue
		}
		if hasID {
			return true, true
		}
		allowed = true
	}
	return allowed, false
}

// loopback wraps a handler so that, with LoopbackOnly, only requests from 127.0.0.1 or ::1
// reach it. It looks at the TCP peer, never at forwarded headers.
func (s *Service) loopback(next http.HandlerFunc) http.HandlerFunc {
	if !s.LoopbackOnly {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if ap, err := netip.ParseAddrPort(r.RemoteAddr); err != nil || !ap.Addr().Unmap().IsLoopback() {
			httpx.Error(w, http.StatusForbidden, "development sign-in is only available from this machine")
			return
		}
		next(w, r)
	}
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

func isSessionValue(v string) bool {
	return v != "" && !strings.HasPrefix(v, statePrefix)
}

func newToken() string {
	b := make([]byte, 32)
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
