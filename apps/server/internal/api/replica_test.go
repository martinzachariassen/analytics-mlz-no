package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

// fakeReplica records whether the response had been written when Sync was called, and
// whether the context it was given was already cancelled.
type fakeReplica struct {
	calls         int
	answeredFirst bool
	response      *httptest.ResponseRecorder
	err           error
	contextErr    error
}

func (f *fakeReplica) Sync(ctx context.Context) error {
	f.calls++
	f.contextErr = ctx.Err()
	if f.response != nil && f.response.Body.Len() > 0 {
		f.answeredFirst = true
	}
	return f.err
}

func newReplicaTestAPI(t *testing.T, replica Replica) (http.Handler, string) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	site, err := st.CreateSite(ctx, "", "mlz.no")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	a := &API{Store: st, Replica: replica, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	a.Register(mux, func(h http.Handler) http.Handler { return h })
	return mux, "/api/sites/" + site.ID
}

// Every change waits for the replica once, before it is answered; reads do not wait.
func TestChangesWaitForReplica(t *testing.T) {
	replica := &fakeReplica{}
	h, base := newReplicaTestAPI(t, replica)
	send := func(method, path, body string, wantCode, wantSyncs int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		replica.calls = 0
		replica.answeredFirst = false
		replica.response = w
		h.ServeHTTP(w, req)
		if w.Code != wantCode {
			t.Fatalf("%s %s = %d %s, want %d", method, path, w.Code, w.Body, wantCode)
		}
		if replica.calls != wantSyncs {
			t.Fatalf("%s %s: Sync called %d times, want %d", method, path, replica.calls, wantSyncs)
		}
		if replica.answeredFirst {
			t.Fatalf("%s %s: answered before the replica was synced", method, path)
		}
		return w
	}

	send("GET", "/api/sites", "", http.StatusOK, 0)
	send("GET", base, "", http.StatusOK, 0)
	send("POST", "/api/sites", `{"domain":"example.org"}`, http.StatusCreated, 1)
	send("PATCH", base, `{"name":"Blog"}`, http.StatusOK, 1)

	created := send("POST", base+"/goals", `{"kind":"event","value":"signup"}`, http.StatusCreated, 1)
	var goal struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &goal); err != nil {
		t.Fatal(err)
	}
	send("DELETE", base+"/goals/"+strconv.FormatInt(goal.ID, 10), "", http.StatusNoContent, 1)

	send("POST", base+"/purge", `{"from":"2026-01-01T00:00:00Z","to":"2026-02-01T00:00:00Z"}`, http.StatusOK, 1)
	send("DELETE", base, "", http.StatusNoContent, 1)

	// A change that was refused stored nothing and does not wait.
	send("PATCH", base, `{"name":"Gone"}`, http.StatusNotFound, 0)
}

// A client that hangs up must not cut the wait short: on Cloud Run the instance can lose its
// CPU once the request ends, before the change is replicated.
func TestReplicaWaitOutlivesTheClient(t *testing.T) {
	replica := &fakeReplica{}
	h, base := newReplicaTestAPI(t, replica)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodDelete, base, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s, want 204", w.Code, w.Body)
	}
	if replica.calls != 1 {
		t.Fatalf("Sync called %d times, want 1", replica.calls)
	}
	if replica.contextErr != nil {
		t.Fatalf("Sync got a done context: %v", replica.contextErr)
	}
}

// The change is committed before the wait, so a failing replica does not fail it.
func TestChangeWithFailingReplica(t *testing.T) {
	h, _ := newReplicaTestAPI(t, &fakeReplica{err: errors.New("litestream down")})
	req := httptest.NewRequest(http.MethodPost, "/api/sites", strings.NewReader(`{"domain":"example.org"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("create = %d %s, want 201", w.Code, w.Body)
	}
}
