package replica

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeLitestream serves POST /sync on a unix socket and answers with handle.
func fakeLitestream(t *testing.T, handle func(w http.ResponseWriter, req syncRequest)) string {
	t.Helper()
	// t.TempDir paths can exceed the 104-byte limit for socket paths on macOS.
	dir, err := os.MkdirTemp("", "ls")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/sync" {
			http.NotFound(w, r)
			return
		}
		var req syncRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		handle(w, req)
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return socket
}

func newSyncer(t *testing.T, socket string) *Syncer {
	t.Helper()
	s, err := New(socket, "data/analytics.db", 2*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSyncSendsAbsolutePathAndWaits(t *testing.T) {
	var got syncRequest
	socket := fakeLitestream(t, func(w http.ResponseWriter, req syncRequest) {
		got = req
		_, _ = w.Write([]byte(`{"status":"synced","txid":3,"replicated_txid":3}`))
	})
	if err := newSyncer(t, socket).Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(got.Path) || filepath.Base(got.Path) != "analytics.db" {
		t.Errorf("path = %q, want the absolute database path", got.Path)
	}
	if !got.Wait || got.Timeout != 2 {
		t.Errorf("wait = %v, timeout = %d, want true and 2", got.Wait, got.Timeout)
	}
}

func TestSyncStatuses(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		code       int
		ok         bool
	}{
		{"synced", `{"status":"synced"}`, http.StatusOK, true},
		{"no change", `{"status":"no_change"}`, http.StatusOK, true},
		{"only local", `{"status":"synced_local"}`, http.StatusOK, false},
		{"error", `{"error":"database not found"}`, http.StatusNotFound, false},
		{"not json", `oops`, http.StatusOK, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			socket := fakeLitestream(t, func(w http.ResponseWriter, _ syncRequest) {
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte(tc.body))
			})
			err := newSyncer(t, socket).Sync(context.Background())
			if (err == nil) != tc.ok {
				t.Errorf("err = %v, want ok = %v", err, tc.ok)
			}
		})
	}
}

func TestSyncWithoutLitestream(t *testing.T) {
	s := newSyncer(t, filepath.Join(t.TempDir(), "missing.sock"))
	if err := s.Sync(context.Background()); err == nil {
		t.Fatal("want an error when nothing listens on the socket")
	}
}

// Callers that arrive while a sync runs share the next one, so a burst does not become one
// upload per event, and none of them is answered by a sync that started before it called.
func TestConcurrentCallersShareSyncs(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	started := make(chan struct{}, 10)
	socket := fakeLitestream(t, func(w http.ResponseWriter, _ syncRequest) {
		calls.Add(1)
		started <- struct{}{}
		<-release
		_, _ = w.Write([]byte(`{"status":"synced"}`))
	})
	s := newSyncer(t, socket)

	first := make(chan error, 1)
	go func() { first <- s.Sync(context.Background()) }()
	<-started

	const n = 20
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for range n {
		wg.Go(func() { errs <- s.Sync(context.Background()) })
	}
	// Wait until every caller is queued behind the running sync.
	for {
		s.mu.Lock()
		queued := len(s.waiting)
		s.mu.Unlock()
		if queued == n {
			break
		}
		time.Sleep(time.Millisecond)
	}

	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("litestream got %d syncs, want 2 (the running one and one for everyone queued)", got)
	}
}

// Litestream 0.5 answers a sync that runs past the timeout it was given with a 500 naming the
// step, as below. That answer, not a bare deadline from the client, is what gets reported.
func TestSyncReportsLitestreamTimeout(t *testing.T) {
	socket := fakeLitestream(t, func(w http.ResponseWriter, req syncRequest) {
		time.Sleep(time.Duration(req.Timeout) * time.Second)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"sync database: replica sync: context deadline exceeded"}`))
	})
	s, err := New(socket, "data/analytics.db", time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	err = s.Sync(context.Background())
	if err == nil || !strings.Contains(err.Error(), "replica sync") {
		t.Fatalf("err = %v, want Litestream's answer naming the replica sync step", err)
	}
}

func TestSyncGivesUpWhenLitestreamNeverAnswers(t *testing.T) {
	release := make(chan struct{})
	socket := fakeLitestream(t, func(_ http.ResponseWriter, _ syncRequest) {
		<-release
	})
	t.Cleanup(func() { close(release) })
	s, err := New(socket, "data/analytics.db", time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	err = s.Sync(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if waited := time.Since(start); waited > time.Second+answerGrace+time.Second {
		t.Errorf("waited %v, want about the timeout plus answerGrace", waited)
	}
}

func TestSyncGivesUpWithContext(t *testing.T) {
	release := make(chan struct{})
	socket := fakeLitestream(t, func(w http.ResponseWriter, _ syncRequest) {
		<-release
		_, _ = w.Write([]byte(`{"status":"synced"}`))
	})
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := newSyncer(t, socket).Sync(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}
