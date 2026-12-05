package auth

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDemoNeedsNoSignIn(t *testing.T) {
	svc := &Service{
		PublicURL: "https://demo.example.com",
		Demo:      true,
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	mux := http.NewServeMux()
	svc.Register(mux)

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/auth/me", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("me: status %d, want 200", w.Code)
	}
	if body := w.Body.String(); !strings.Contains(body, `"login":"demo"`) || !strings.Contains(body, `"demo":true`) {
		t.Errorf("me: body %s, want the demo user", body)
	}
	if cookies := w.Result().Cookies(); len(cookies) != 0 {
		t.Errorf("me: set %d cookies, want none", len(cookies))
	}
}

func TestDemoUserReachesHandler(t *testing.T) {
	svc := &Service{Demo: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	var got string
	handler := svc.Require(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		user, _ := UserFrom(r.Context())
		got = user.Login
	}))

	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/sites", nil))

	if got != DemoUser.Login {
		t.Errorf("user = %q, want %q", got, DemoUser.Login)
	}
}
