package web

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

var dist = fstest.MapFS{
	"index.html":             {Data: []byte("<!doctype html><title>app</title>" + strings.Repeat(" ", 200))},
	"favicon.svg":            {Data: []byte("<svg/>")},
	"assets/index-abc.js":    {Data: []byte("console.log(1)" + strings.Repeat(";", 200))},
	"assets/geist-abc.woff2": {Data: []byte("wOF2")},
	"fonts/OFL.txt":          {Data: []byte("license")},
	"landing/shot.webp":      {Data: []byte("RIFF")},
	"robots.txt":             {Data: []byte("User-agent: *\nDisallow: /\n")},
	"assets/.hidden-thing":   {Data: []byte("x")},
}

func get(t *testing.T, h http.Handler, path string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHandlerWithoutBuild(t *testing.T) {
	if Handler(fstest.MapFS{".gitkeep": {}}, Options{}) != nil {
		t.Fatal("a build without index.html must not serve a dashboard")
	}
}

func TestRouting(t *testing.T) {
	h := Handler(dist, Options{})
	for path, want := range map[string]string{
		"/":                 "<title>app</title>",
		"/sites/abc/pages":  "<title>app</title>",
		"/settings":         "<title>app</title>",
		"/assets":           "<title>app</title>",
		"/favicon.svg":      "<svg/>",
		"/../../etc/passwd": "<title>app</title>",
	} {
		w := get(t, h, path, nil)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
			t.Errorf("GET %s = %d %q, want %q", path, w.Code, w.Body, want)
		}
	}
	for _, path := range []string{"/assets/index-old.js", "/assets/gone.woff2", "/assets/.hidden-thing"} {
		if w := get(t, h, path, nil); w.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, w.Code)
		}
	}
}

func TestHeaders(t *testing.T) {
	h := Handler(dist, Options{})
	w := get(t, h, "/sites/abc", nil)
	for _, kv := range pageHeaders("") {
		if got := w.Header().Get(kv[0]); got != kv[1] {
			t.Errorf("%s = %q, want %q", kv[0], got, kv[1])
		}
	}
	if got := w.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	for path, want := range map[string]string{
		"/assets/index-abc.js":    immutableCache,
		"/assets/geist-abc.woff2": immutableCache,
		"/fonts/OFL.txt":          "no-cache",
		"/favicon.svg":            "no-cache",
	} {
		if got := get(t, h, path, nil).Header().Get("Cache-Control"); got != want {
			t.Errorf("Cache-Control for %s = %q, want %q", path, got, want)
		}
	}
	for path, want := range map[string]string{
		"/assets/geist-abc.woff2": "font/woff2",
		"/landing/shot.webp":      "image/webp",
	} {
		if got := get(t, h, path, nil).Header().Get("Content-Type"); got != want {
			t.Errorf("Content-Type for %s = %q, want %q", path, got, want)
		}
	}
	if got := w.Header().Get("Cross-Origin-Opener-Policy"); got != "same-origin" {
		t.Errorf("Cross-Origin-Opener-Policy = %q, want same-origin", got)
	}
}

func TestIndexing(t *testing.T) {
	h := Handler(dist, Options{IndexedHost: "analytics.example.com"})
	for _, tc := range []struct {
		host, path string
		indexed    bool
	}{
		{"analytics.example.com", "/", true},
		{"Analytics.Example.com", "/", true},
		{"analytics.example.com", "/sites/abc", false},
		{"analytics.example.com", "/index.html", false},
		{"analytics.example.web.app", "/", false},
		{"10.0.0.1:8080", "/", false},
	} {
		r := httptest.NewRequest(http.MethodGet, tc.path, nil)
		r.Host = tc.host
		w := httptest.NewRecorder()
		w.Header().Set("X-Robots-Tag", noindex) // as the server's own middleware sets it
		h.ServeHTTP(w, r)
		got := w.Header().Get("X-Robots-Tag")
		if tc.indexed && got != "" {
			t.Errorf("%s%s: X-Robots-Tag = %q, want none", tc.host, tc.path, got)
		}
		if !tc.indexed && got != noindex {
			t.Errorf("%s%s: X-Robots-Tag = %q, want %q", tc.host, tc.path, got, noindex)
		}
	}
	if got := get(t, Handler(dist, Options{}), "/", nil).Header().Get("X-Robots-Tag"); got != noindex {
		t.Errorf("without an indexed host: X-Robots-Tag = %q, want %q", got, noindex)
	}
}

func TestLandingPage(t *testing.T) {
	index, err := os.ReadFile("../../../web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	build := fstest.MapFS{"index.html": {Data: index}}
	off := get(t, Handler(build, Options{}), "/", nil)
	if !strings.Contains(off.Body.String(), landingPageOff) {
		t.Errorf("by default, the page does not contain %s", landingPageOff)
	}
	on := get(t, Handler(build, Options{LandingPage: true}), "/", nil)
	if !strings.Contains(on.Body.String(), landingPageOn) {
		t.Errorf("with the landing page, the page does not contain %s", landingPageOn)
	}
	if on.Header().Get("ETag") == off.Header().Get("ETag") {
		t.Error("a browser would keep the old page when the setting changes")
	}
}

func TestGzipAndETag(t *testing.T) {
	h := Handler(dist, Options{})
	w := get(t, h, "/assets/index-abc.js", map[string]string{"Accept-Encoding": "gzip"})
	if w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("headers = %v", w.Header())
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(zr)
	if !bytes.Equal(body, dist["assets/index-abc.js"].Data) {
		t.Fatal("gzip body differs from the file")
	}
	plain := get(t, h, "/assets/index-abc.js", nil)
	if plain.Header().Get("Content-Encoding") != "" || plain.Header().Get("ETag") == w.Header().Get("ETag") {
		t.Fatalf("identity response must not share the gzip ETag: %v", plain.Header())
	}
	if w := get(t, h, "/assets/index-abc.js", map[string]string{"If-None-Match": plain.Header().Get("ETag")}); w.Code != http.StatusNotModified {
		t.Fatalf("revalidation = %d, want 304", w.Code)
	}
	if w := get(t, h, "/assets/geist-abc.woff2", map[string]string{"Accept-Encoding": "gzip"}); w.Header().Get("Content-Encoding") != "" {
		t.Fatal("fonts are compressed already")
	}
}

// firebase.json is what production serves the dashboard with; the binary must answer the same.
func TestMatchesFirebaseHosting(t *testing.T) {
	raw, err := os.ReadFile("../../../web/firebase.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Hosting struct {
			Rewrites []struct {
				Source, Destination string
			}
			Headers []struct {
				Source  string
				Regex   string
				Headers []struct{ Key, Value string }
			}
		}
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}

	for _, hdr := range cfg.Hosting.Headers {
		switch {
		case hdr.Source == "**":
			var got [][2]string
			for _, kv := range hdr.Headers {
				if kv.Key != "Strict-Transport-Security" {
					got = append(got, [2]string{kv.Key, kv.Value})
				}
			}
			if !slices.Equal(got, pageHeaders("")) {
				t.Errorf("headers for ** differ from firebase.json:\n got %v\nwant %v", pageHeaders(""), got)
			}
		case len(hdr.Headers) == 1 && hdr.Headers[0].Key == "X-Robots-Tag" && hdr.Headers[0].Value == noindex:
			pattern, err := regexp.Compile(hdr.Regex)
			if err != nil {
				t.Fatalf("firebase.json noindex regex %q: %v", hdr.Regex, err)
			}
			for path, want := range map[string]bool{"/": false, "/sites/abc": true, "/index.html": true, "/robots.txt": true} {
				if got := pattern.MatchString(path); got != want {
					t.Errorf("firebase.json noindex on %s = %v, want %v, as indexable decides", path, got, want)
				}
			}
		case len(hdr.Headers) == 1 && hdr.Headers[0].Key == "Cache-Control" && hdr.Headers[0].Value == immutableCache:
			dir := strings.TrimSuffix(strings.TrimPrefix(hdr.Source, "/"), "**")
			if !slices.Contains(immutable, dir) {
				t.Errorf("firebase.json caches %s for good; add %q to immutable", hdr.Source, dir)
			}
		default:
			t.Errorf("firebase.json sets headers on %s that the embedded dashboard does not know", hdr.Source)
		}
	}

	// A missing file in an immutable folder is a 404, never the dashboard's HTML.
	var folders []string
	for _, dir := range immutable {
		folders = append(folders, strings.TrimSuffix(dir, "/"))
	}
	everythingElse := "!/@(" + strings.Join(folders, "|") + ")/**"

	h := Handler(dist, Options{})
	for _, rw := range cfg.Hosting.Rewrites {
		if rw.Destination == "" {
			continue // the /api/** rewrite to Cloud Run; the server answers /api itself
		}
		path := strings.ReplaceAll(rw.Source, "**", "some/route")
		if rw.Source == everythingElse {
			path = "/some/route"
		}
		if !strings.HasPrefix(path, "/") {
			t.Fatalf("firebase.json rewrites %q; want %q, so missing files in %v are a 404", rw.Source, everythingElse, immutable)
		}
		want := dist[strings.TrimPrefix(rw.Destination, "/")]
		if want == nil {
			t.Fatalf("rewrite %s -> %s: destination missing from the test build", rw.Source, rw.Destination)
		}
		if w := get(t, h, path, nil); w.Body.String() != string(want.Data) {
			t.Errorf("rewrite %s -> %s: GET %s served %q", rw.Source, rw.Destination, path, w.Body)
		}
	}
}

func TestTrackerOriginInPolicy(t *testing.T) {
	h := Handler(dist, Options{TrackerOrigin: "https://t.example.com"})
	w := get(t, h, "/", nil)
	csp := w.Header().Get("Content-Security-Policy")
	for _, directive := range []string{"connect-src 'self' https://t.example.com", "https://t.example.com;"} {
		if !strings.Contains(csp, directive) {
			t.Errorf("Content-Security-Policy %q lacks %q", csp, directive)
		}
	}
	if !strings.Contains(csp, "script-src 'self' 'sha256-") {
		t.Errorf("Content-Security-Policy %q lost the inline script hash", csp)
	}
}
