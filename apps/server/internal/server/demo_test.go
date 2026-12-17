package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/auth"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/geo"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

const demoURL = "https://demo.example.com"

func setupDemo(t *testing.T) (http.Handler, store.Site) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "demo.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	site, err := st.CreateSite(ctx, "Nordlys Coffee", "nordlys.example")
	if err != nil {
		t.Fatal(err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	loc, _ := geo.Open("")
	authn := &auth.Service{Store: st, PublicURL: demoURL, Demo: true, Log: log}
	cfg := config.Config{PublicURL: demoURL, Demo: true}
	return New(cfg, st, authn, loc, nil, log), site
}

func TestDemoReadsWithoutSignIn(t *testing.T) {
	h, site := setupDemo(t)
	for _, path := range []string{
		"/api/auth/me",
		"/api/sites",
		"/api/sites/" + site.ID,
		"/api/sites/" + site.ID + "/stats",
		"/api/sites/" + site.ID + "/breakdown?dim=path",
		"/api/sites/" + site.ID + "/goals",
	} {
		w := call(h, http.MethodGet, path, "", nil, "")
		if w.Code != http.StatusOK {
			t.Errorf("GET %s = %d %s, want 200", path, w.Code, w.Body)
		}
		if cookies := w.Result().Cookies(); len(cookies) != 0 {
			t.Errorf("GET %s set %d cookies, want none", path, len(cookies))
		}
	}
}

func TestDemoIsReadOnly(t *testing.T) {
	h, site := setupDemo(t)
	requests := []struct{ method, path, body string }{
		{http.MethodPost, "/api/sites", `{"name":"x","domain":"x.example"}`},
		{http.MethodPatch, "/api/sites/" + site.ID, `{"name":"renamed"}`},
		{http.MethodDelete, "/api/sites/" + site.ID, ""},
		{http.MethodPost, "/api/sites/" + site.ID + "/purge", `{"path":"/"}`},
		{http.MethodPost, "/api/sites/" + site.ID + "/goals", `{"kind":"path","value":"/"}`},
		{http.MethodDelete, "/api/sites/" + site.ID + "/goals/1", ""},
		{http.MethodPost, "/api/auth/logout", "{}"},
		{http.MethodPost, "/api/event", `{"site":"` + site.ID + `","url":"https://nordlys.example/"}`},
		{http.MethodOptions, "/api/event", ""},
		{http.MethodPut, "/api/not-yet-written", "{}"},
	}
	for _, req := range requests {
		w := call(h, req.method, req.path, req.body, nil, "application/json")
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "read-only") {
			t.Errorf("%s %s = %d %s, want 403 read-only", req.method, req.path, w.Code, w.Body)
		}
	}

	w := call(h, http.MethodGet, "/api/sites/"+site.ID, "", nil, "")
	if !strings.Contains(w.Body.String(), `"name":"Nordlys Coffee"`) {
		t.Errorf("site changed: %s", w.Body)
	}
}

func TestDemoHasNoSignIn(t *testing.T) {
	h, _ := setupDemo(t)
	w := call(h, http.MethodGet, "/api/auth/config", "", nil, "")
	if !strings.Contains(w.Body.String(), `"providers":[]`) {
		t.Errorf("config = %s, want no providers", w.Body)
	}
}

func TestDemoReadsAreRateLimited(t *testing.T) {
	h, _ := setupDemo(t)
	var last int
	for range clientDemoReadBurst + 10 {
		last = call(h, http.MethodGet, "/api/sites", "", nil, "").Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429 after a burst", last)
	}
}
