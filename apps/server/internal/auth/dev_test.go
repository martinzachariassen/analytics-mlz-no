package auth

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

func TestDevSignIn(t *testing.T) {
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "dev.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &Service{
		Store:     st,
		Provider:  Dev{},
		Allowed:   []string{DevEntry},
		PublicURL: "http://localhost:5173",
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	mux := http.NewServeMux()
	svc.Register(mux)
	h := &harness{t: t, mux: mux, svc: svc}

	login := h.do("GET", "/api/auth/dev/login", nil)
	loc := login.Header().Get("Location")
	if login.Code != http.StatusFound || !strings.HasPrefix(loc, "http://localhost:5173/api/auth/dev/callback?") {
		t.Fatalf("login: status %d, location %q", login.Code, loc)
	}

	cb := h.do("GET", strings.TrimPrefix(loc, "http://localhost:5173"), sessionCookie(login))
	if cb.Code != http.StatusFound || cb.Header().Get("Location") != "http://localhost:5173/" {
		t.Fatalf("callback: status %d, location %q", cb.Code, cb.Header().Get("Location"))
	}
	c := sessionCookie(cb)
	if c == nil || c.Secure {
		t.Fatalf("want a non-Secure session cookie on http, got %+v", c)
	}
	if me := h.do("GET", "/api/auth/me", c); me.Code != http.StatusOK || !strings.Contains(me.Body.String(), `"login":"dev"`) {
		t.Fatalf("me: %d %s", me.Code, me.Body)
	}

	// The callback still requires the state cookie.
	if w := h.do("GET", strings.TrimPrefix(loc, "http://localhost:5173"), nil); !strings.Contains(w.Header().Get("Location"), "auth_error=state") {
		t.Fatalf("callback without state cookie: location %q", w.Header().Get("Location"))
	}
}

func TestDevSignInIsLoopbackOnly(t *testing.T) {
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "dev.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &Service{
		Store: st, Provider: Dev{}, Allowed: []string{DevEntry}, PublicURL: "http://localhost:5173", LoopbackOnly: true,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	mux := http.NewServeMux()
	svc.Register(mux)

	for remote, want := range map[string]int{
		"127.0.0.1:5000":  http.StatusFound,
		"[::1]:5000":      http.StatusFound,
		"192.168.1.20:80": http.StatusForbidden,
		"[fe80::1]:80":    http.StatusForbidden,
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/auth/dev/login", nil)
		req.RemoteAddr = remote
		req.Host = "localhost:8080"
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("login from %s = %d, want %d", remote, w.Code, want)
		}
	}
}

func TestDevSignInRefusesProxiedRequests(t *testing.T) {
	for name, tc := range map[string]struct {
		host, header, value string
		want                bool
	}{
		"direct":              {"localhost:8080", "", "", true},
		"IPv4":                {"127.0.0.1:8080", "", "", true},
		"IPv6":                {"[::1]:8080", "", "", true},
		"Vite's proxy":        {"localhost:5173", "X-Forwarded-For", "::ffff:127.0.0.1", true},
		"public host":         {"stats.example.com", "", "", false},
		"look-alike host":     {"localhost.example.com", "", "", false},
		"forwarded":           {"localhost:8080", "X-Forwarded-For", "203.0.113.5", false},
		"forwarded twice":     {"localhost:8080", "X-Forwarded-For", "203.0.113.5, 127.0.0.1", false},
		"forwarded, unnamed":  {"localhost:8080", "X-Forwarded-For", "unknown", false},
		"standard forwarding": {"localhost:8080", "Forwarded", "for=203.0.113.5", false},
	} {
		r := httptest.NewRequest(http.MethodGet, "/api/auth/dev/login", nil)
		r.RemoteAddr = "127.0.0.1:5000"
		r.Host = tc.host
		if tc.header != "" {
			r.Header.Set(tc.header, tc.value)
		}
		if got := fromThisMachine(r); got != tc.want {
			t.Errorf("%s: from this machine = %v, want %v", name, got, tc.want)
		}
	}
}
