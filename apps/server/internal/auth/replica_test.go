package auth

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

type fakeReplica struct {
	calls      int
	err        error
	contextErr error
}

func (f *fakeReplica) Sync(ctx context.Context) error {
	f.calls++
	f.contextErr = ctx.Err()
	return f.err
}

// A client that hangs up must not cut the wait short: on Cloud Run the instance can lose its
// CPU once the request ends, before the change is replicated.
func TestReplicaWaitOutlivesTheClient(t *testing.T) {
	h := newHarness(t)
	replica := &fakeReplica{}
	h.svc.Replica = replica
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h.svc.waitForReplica(ctx)
	if replica.calls != 1 {
		t.Fatalf("Sync called %d times, want 1", replica.calls)
	}
	if replica.contextErr != nil {
		t.Fatalf("Sync got a done context: %v", replica.contextErr)
	}
}

// Every request that changes a user or a session waits for the replica once; one that only
// reads does not.
func TestSessionChangesWaitForReplica(t *testing.T) {
	h := newHarness(t)
	replica := &fakeReplica{}
	h.svc.Replica = replica
	expectSyncs := func(step string, want int) {
		t.Helper()
		if replica.calls != want {
			t.Fatalf("%s: Sync called %d times, want %d", step, replica.calls, want)
		}
		replica.calls = 0
	}

	session := sessionCookie(h.signIn("martin"))
	expectSyncs("sign-in", 1)

	h.now = h.now.Add(time.Hour)
	h.do("GET", "/api/auth/me", session)
	expectSyncs("request without renewal", 0)

	h.now = h.now.Add(SessionRenewAfter)
	h.do("GET", "/api/auth/me", session)
	expectSyncs("renewal", 1)

	h.do("GET", "/api/auth/github/login", session)
	expectSyncs("sign-in with a stale session", 1)

	session = sessionCookie(h.signIn("martin"))
	replica.calls = 0
	h.do("POST", "/api/auth/logout", session, "Origin", "https://stats.example.com")
	expectSyncs("sign-out", 1)

	session = sessionCookie(h.signIn("martin"))
	replica.calls = 0
	h.svc.Allowed = []string{"someone-else"}
	h.do("GET", "/api/auth/me", session)
	expectSyncs("revoke", 1)
}

// The change is committed before the wait, so a failing replica does not fail the sign-in.
func TestSignInWithFailingReplica(t *testing.T) {
	h := newHarness(t)
	h.svc.Replica = &fakeReplica{err: errors.New("litestream down")}
	session := sessionCookie(h.signIn("martin"))
	if me := h.do("GET", "/api/auth/me", session); me.Code != http.StatusOK {
		t.Fatalf("me = %d, want 200", me.Code)
	}
}
