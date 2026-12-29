package server

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// publicMutatingRoutes are the routes a browser on another site may call on purpose.
var publicMutatingRoutes = map[string]bool{
	"POST /api/event": true,
}

var routePattern = regexp.MustCompile(`\b(?:Handle|HandleFunc|handle)\("(?:([A-Z]+) )?(/[^"]*)"`)

var pathWildcard = regexp.MustCompile(`\{[^}]*\}`)

// TestEveryMutatingRouteChecksOrigin finds the route patterns in the server's source rather than
// in a list kept by hand, so a route added anywhere, including on the root mux where it would
// skip the cross-origin check, fails here until it is protected.
func TestEveryMutatingRouteChecksOrigin(t *testing.T) {
	h, c := setup(t)
	routes := mutatingRoutes(t)
	if !routes["DELETE /api/sites/{id}"] || !routes["POST /api/auth/logout"] {
		t.Fatalf("found %v; has the way routes are registered changed?", routes)
	}

	for route := range routes {
		if publicMutatingRoutes[route] {
			continue
		}
		method, pattern, _ := strings.Cut(route, " ")
		path := pathWildcard.ReplaceAllString(pattern, "x")
		req := httptest.NewRequest(method, path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		req.AddCookie(c)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("cross-site %s %s = %d, want 403: register it through API.Register or the auth mux", method, path, w.Code)
		}
	}
}

// mutatingRoutes returns every registered pattern that accepts POST, PUT, PATCH or DELETE, as
// "METHOD /path". A pattern without a method accepts them all, so it is listed as POST.
func mutatingRoutes(t *testing.T) map[string]bool {
	t.Helper()
	routes := make(map[string]bool)
	err := filepath.WalkDir("../..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, match := range routePattern.FindAllStringSubmatch(string(src), -1) {
			method := match[1]
			pattern := match[2]
			switch method {
			case "":
				routes["POST "+pattern] = true
			case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
				routes[method+" "+pattern] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return routes
}
