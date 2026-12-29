package server

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/auth"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/geo"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

const (
	userAgentMarker = "uamarker-q7z3"
	markedUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; " + userAgentMarker + ") AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36"
	probePath       = "/privacy-probe"
)

func TestNoIPAddressOrUserAgentIsStored(t *testing.T) {
	cases := []struct {
		name         string
		proxyHops    int
		remoteAddr   string
		forwardedFor string
		clientIP     string
	}{
		{name: "remote address", proxyHops: 0, remoteAddr: "203.0.113.77:41234", clientIP: "203.0.113.77"},
		{name: "forwarded for", proxyHops: 1, remoteAddr: "192.0.2.1:1234", forwardedFor: "2001:db8::7a3f:c0de", clientIP: "2001:db8::7a3f:c0de"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "privacy.db")
			st, err := store.Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			site, err := st.CreateSite(ctx, "Test", "example.com")
			if err != nil {
				t.Fatal(err)
			}

			log := slog.New(slog.NewTextHandler(io.Discard, nil))
			loc, _ := geo.Open("")
			authn := &auth.Service{Store: st, PublicURL: publicURL, Log: log}
			h := New(config.Config{PublicURL: publicURL, ProxyHops: tc.proxyHops}, st, authn, loc, nil, log)

			body := `{"site":"` + site.ID + `","url":"https://example.com` + probePath + `"}`
			req := httptest.NewRequest(http.MethodPost, "/api/event", strings.NewReader(body))
			req.RemoteAddr = tc.remoteAddr
			req.Header.Set("User-Agent", markedUserAgent)
			req.Header.Set("Origin", "https://example.com")
			if tc.forwardedFor != "" {
				req.Header.Set("X-Forwarded-For", tc.forwardedFor)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusAccepted {
				t.Fatalf("event = %d %s", w.Code, w.Body)
			}
			requireStoredAsChrome(t, st, site.ID)

			forbidden := ipEncodings(t, tc.clientIP)
			forbidden = append(forbidden, []byte(userAgentMarker))
			assertNotInDatabaseFiles(t, path, forbidden)

			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			assertNotInDatabaseFiles(t, path, forbidden)
		})
	}
}

// requireStoredAsChrome proves the event was stored with the marked user agent parsed as a
// normal browser, so the search below has a stored event to look through.
func requireStoredAsChrome(t *testing.T, st *store.Store, siteID string) {
	t.Helper()
	// A range ends at the current millisecond, exclusive, so an event stored within the same
	// millisecond would not be counted yet.
	time.Sleep(time.Millisecond)
	now := time.Now()
	period := store.Range{From: now.Add(-time.Hour), To: now.Add(time.Hour)}
	rows, err := st.Breakdown(context.Background(), siteID, period, "browser", store.BreakdownOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Value != "Chrome" {
		t.Fatalf("browsers = %+v, want one stored event from Chrome", rows)
	}
}

func ipEncodings(t *testing.T, text string) [][]byte {
	t.Helper()
	addr, err := netip.ParseAddr(text)
	if err != nil {
		t.Fatal(err)
	}
	sixteenBytes := addr.As16()
	return [][]byte{
		[]byte(addr.String()),
		[]byte(addr.StringExpanded()),
		[]byte(hex.EncodeToString(addr.AsSlice())),
		sixteenBytes[:],
	}
}

// assertNotInDatabaseFiles searches the database and its write-ahead log and shared memory
// files, because a fresh write sits in the log until a checkpoint copies it into the database.
func assertNotInDatabaseFiles(t *testing.T, path string, forbidden [][]byte) {
	t.Helper()
	var all []byte
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		content, err := os.ReadFile(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, content...)
		for _, needle := range forbidden {
			if bytes.Contains(content, needle) {
				t.Errorf("%s contains %q", filepath.Base(name), needle)
			}
		}
	}
	if !bytes.Contains(all, []byte(probePath)) {
		t.Fatal("the stored path is not in the database files; the search would prove nothing")
	}
}
