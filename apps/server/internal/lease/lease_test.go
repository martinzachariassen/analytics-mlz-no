package lease

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/lease/leasetest"
)

// fakeClock moves forward only when someone sleeps.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	err := ctx.Err()
	if err != nil {
		return err
	}
	c.Advance(d)
	return nil
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type harness struct {
	t       *testing.T
	storage *leasetest.Storage
	clock   *fakeClock
}

func newHarness(t *testing.T) *harness {
	clock := &fakeClock{now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	return &harness{t: t, storage: leasetest.New(t), clock: clock}
}

func (h *harness) lease(owner string, rank int) *Lease {
	object, err := NewObject("gs://bucket/analytics/db")
	if err != nil {
		h.t.Fatal(err)
	}
	object.StorageURL = h.storage.StorageURL()
	object.TokenURL = h.storage.TokenURL()
	return &Lease{
		Object:   object,
		Identity: Identity{Owner: owner, Revision: "analytics-" + strconv.Itoa(rank), Rank: rank},
		Log:      slog.New(slog.DiscardHandler),
		Now:      h.clock.Now,
		Sleep:    h.clock.Sleep,
	}
}

// stored is the lease object as the fake holds it.
func (h *harness) stored(l *Lease) record {
	h.t.Helper()
	current, _, err := l.read(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return current
}

func mustAcquire(t *testing.T, l *Lease) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := l.Acquire(ctx)
	if err != nil {
		t.Fatalf("%s: Acquire: %v", l.Identity.Owner, err)
	}
}

// mustWait checks that l cannot take the lease now, and returns who holds it.
func mustWait(t *testing.T, l *Lease) record {
	t.Helper()
	holder, err := l.tryAcquire(context.Background())
	if err != nil {
		t.Fatalf("%s: tryAcquire: %v", l.Identity.Owner, err)
	}
	if holder == nil {
		t.Fatalf("%s took the lease, want it to wait", l.Identity.Owner)
	}
	return *holder
}

func mustTake(t *testing.T, l *Lease) {
	t.Helper()
	holder, err := l.tryAcquire(context.Background())
	if err != nil {
		t.Fatalf("%s: tryAcquire: %v", l.Identity.Owner, err)
	}
	if holder != nil {
		t.Fatalf("%s waits for %s, want it to take the lease", l.Identity.Owner, holder.Owner)
	}
}

func TestAcquireCreatesTheLease(t *testing.T) {
	h := newHarness(t)
	a := h.lease("a", 3)
	mustAcquire(t, a)

	got := h.stored(a)
	if got.Owner != "a" || got.Rank != 3 || !got.Expires.Equal(h.clock.Now().Add(ttl)) {
		t.Fatalf("stored %+v", got)
	}
	_, ok := h.storage.Object("analytics/db.lease")
	if !ok {
		t.Fatal("the lease is not stored as analytics/db.lease")
	}
	if a.Hold(context.Background()) != nil {
		t.Fatal("Hold failed right after Acquire")
	}
}

func TestOnlyOneTakesAFreeLease(t *testing.T) {
	h := newHarness(t)
	const contenders = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	winners := 0
	for i := range contenders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			holder, err := h.lease(strconv.Itoa(i), 1).tryAcquire(context.Background())
			if err != nil {
				t.Error(err)
				return
			}
			if holder == nil {
				mu.Lock()
				winners++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if winners != 1 {
		t.Fatalf("%d instances took the lease, want 1", winners)
	}
}

func TestAnExpiredLeaseIsTakenAfterTheGrace(t *testing.T) {
	h := newHarness(t)
	a := h.lease("a", 1)
	b := h.lease("b", 1)
	mustAcquire(t, a)

	mustWait(t, b)
	h.clock.Advance(ttl + takeoverGrace - time.Second)
	mustWait(t, b)
	h.clock.Advance(2 * time.Second)
	mustTake(t, b)

	if a.Hold(context.Background()) == nil {
		t.Fatal("a may still write after b took the lease")
	}
	if !a.Lost() {
		t.Fatal("a does not know it lost the lease")
	}
	err := a.Release(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := h.stored(b); got.Owner != "b" {
		t.Fatalf("a's Release changed b's lease to %+v", got)
	}
}

// loseAnswerToFirstWrite makes l's first write reach the storage, which stores it, while l gets
// an error instead of the answer, as when a connection drops after the request was sent.
func (h *harness) loseAnswerToFirstWrite(l *Lease) {
	var mu sync.Mutex
	lost := false
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		loseThis := r.Method == http.MethodPost && !lost
		if loseThis {
			lost = true
		}
		mu.Unlock()
		if !loseThis {
			h.storage.ServeHTTP(w, r)
			return
		}
		h.storage.ServeHTTP(httptest.NewRecorder(), r)
		http.Error(w, "backend error", http.StatusServiceUnavailable)
	}))
	h.t.Cleanup(proxy.Close)
	l.Object.StorageURL = proxy.URL
	l.Object.TokenURL = proxy.URL + "/token"
}

func TestAcquireTakesItsOwnLeaseWhenTheAnswerWasLost(t *testing.T) {
	h := newHarness(t)
	a := h.lease("a", 1)
	b := h.lease("b", 1)
	h.loseAnswerToFirstWrite(a)
	start := h.clock.Now()

	mustAcquire(t, a)

	waited := h.clock.Now().Sub(start)
	if waited > 2*acquireRetry {
		t.Fatalf("Acquire waited %v for a lease it had already taken", waited)
	}
	got := h.stored(a)
	if got.Owner != "a" || !got.Expires.Equal(h.clock.Now().Add(ttl)) {
		t.Fatalf("stored %+v, want a's lease renewed", got)
	}
	if a.Hold(context.Background()) != nil {
		t.Fatal("Hold failed right after Acquire")
	}
	mustWait(t, b)
}

func TestAcquireLeavesItsOwnLeaseOnceAnotherInstanceTookIt(t *testing.T) {
	h := newHarness(t)
	a := h.lease("a", 1)
	b := h.lease("b", 1)
	h.loseAnswerToFirstWrite(a)

	_, err := a.tryAcquire(context.Background())
	if err == nil {
		t.Fatal("the lost answer was not reported as an error")
	}
	h.clock.Advance(ttl + takeoverGrace + time.Second)
	mustTake(t, b)

	holder := mustWait(t, a)
	if holder.Owner != "b" {
		t.Fatalf("a waits for %+v, want b", holder)
	}
	if a.Hold(context.Background()) == nil {
		t.Fatal("a may write while b holds the lease")
	}
}

func TestANewerRevisionGetsTheLeaseHandedOver(t *testing.T) {
	h := newHarness(t)
	old := h.lease("old", 41)
	newer := h.lease("new", 42)
	oldAgain := h.lease("old-2", 41)
	mustAcquire(t, old)

	holder := mustWait(t, newer)
	if holder.HandoverRank != 42 {
		t.Fatalf("the newer revision did not ask for a handover: %+v", holder)
	}
	err := old.Watch(context.Background())
	if !errors.Is(err, ErrHandover) {
		t.Fatalf("Watch = %v, want ErrHandover", err)
	}
	if old.Hold(context.Background()) != nil {
		t.Fatal("the holder must keep writing until it stops, while the lease lasts")
	}

	err = old.Release(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if old.Hold(context.Background()) == nil {
		t.Fatal("Hold works after Release")
	}
	mustWait(t, oldAgain)
	mustTake(t, newer)
}

func TestAReservationLapsesWhenTheNewerRevisionNeverComes(t *testing.T) {
	h := newHarness(t)
	old := h.lease("old", 41)
	newer := h.lease("new", 42)
	oldAgain := h.lease("old-2", 41)
	mustAcquire(t, old)
	mustWait(t, newer)
	_ = old.Watch(context.Background())
	err := old.Release(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	mustWait(t, oldAgain)
	h.clock.Advance(reservation + time.Second)
	mustTake(t, oldAgain)
}

func TestAnOlderOrEqualRevisionNeverAsksForAHandover(t *testing.T) {
	for _, rank := range []int{0, 41, 42} {
		h := newHarness(t)
		holder := h.lease("holder", 42)
		other := h.lease("other", rank)
		mustAcquire(t, holder)

		got := mustWait(t, other)
		if got.HandoverRank != 0 {
			t.Fatalf("rank %d asked rank 42 for a handover", rank)
		}
		err := holder.Watch(cancelledAfter(holder, 3))
		if err != nil {
			t.Fatalf("rank %d: Watch = %v", rank, err)
		}
	}
}

// cancelledAfter returns a context that ends after l has slept n times.
func cancelledAfter(l *Lease, n int) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	sleep := l.Sleep
	count := 0
	l.Sleep = func(ctx context.Context, d time.Duration) error {
		count++
		if count > n {
			cancel()
		}
		return sleep(ctx, d)
	}
	return ctx
}

func TestWatchRenewsTheLease(t *testing.T) {
	h := newHarness(t)
	a := h.lease("a", 1)
	b := h.lease("b", 1)
	mustAcquire(t, a)

	err := a.Watch(cancelledAfter(a, 60))
	if err != nil {
		t.Fatal(err)
	}
	mustWait(t, b)
	if a.Hold(context.Background()) != nil {
		t.Fatal("a cannot write after two minutes of Watch")
	}
}

func TestHoldRenewsAnIdleLease(t *testing.T) {
	h := newHarness(t)
	a := h.lease("a", 1)
	mustAcquire(t, a)

	h.clock.Advance(ttl + time.Minute)
	err := a.Hold(context.Background())
	if err != nil {
		t.Fatalf("Hold = %v, want it to renew a lease nobody took", err)
	}
	if got := h.stored(a); !got.Expires.Equal(h.clock.Now().Add(ttl)) {
		t.Fatalf("expires %v, want %v", got.Expires, h.clock.Now().Add(ttl))
	}
}

func TestHoldRefusesWhenTheLeaseCannotBeRenewed(t *testing.T) {
	h := newHarness(t)
	a := h.lease("a", 1)
	mustAcquire(t, a)

	h.storage.Server.Close()
	h.clock.Advance(ttl - writeMargin - time.Second)
	if a.Hold(context.Background()) != nil {
		t.Fatal("Hold must allow writes while enough of the lease is left")
	}
	h.clock.Advance(2 * time.Second)
	if a.Hold(context.Background()) == nil {
		t.Fatal("Hold allows a write too close to the end of a lease it cannot renew")
	}
	if a.Lost() {
		t.Fatal("an unreachable Cloud Storage is not a lost lease")
	}
}

func TestAdopt(t *testing.T) {
	h := newHarness(t)
	acquirer := h.lease("a", 1)
	mustAcquire(t, acquirer)
	h.clock.Advance(15 * time.Second)

	server := h.lease("a", 1)
	err := server.Adopt(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := h.stored(server); !got.Expires.Equal(h.clock.Now().Add(ttl)) {
		t.Fatalf("Adopt did not renew the lease: %+v", got)
	}

	stranger := h.lease("b", 1)
	err = stranger.Adopt(context.Background())
	if !errors.Is(err, ErrLost) {
		t.Fatalf("Adopt of someone else's lease = %v, want ErrLost", err)
	}
	if stranger.Hold(context.Background()) == nil {
		t.Fatal("Hold works after a failed Adopt")
	}
}

func TestGuard(t *testing.T) {
	h := newHarness(t)
	a := h.lease("a", 1)
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	guarded := a.Guard(ok)

	status := func(path string) int {
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec.Code
	}
	if got := status("/api/event"); got != http.StatusServiceUnavailable {
		t.Fatalf("without the lease: %d, want 503", got)
	}
	if got := status("/healthz"); got != http.StatusNoContent {
		t.Fatalf("health check without the lease: %d, want it passed on", got)
	}
	mustAcquire(t, a)
	if got := status("/api/event"); got != http.StatusNoContent {
		t.Fatalf("with the lease: %d, want it passed on", got)
	}
}

func TestRevisionRank(t *testing.T) {
	tests := []struct {
		service, revision string
		want              int
	}{
		{"analytics", "analytics-00042-xyz", 42},
		{"analytics", "analytics-00001-abc", 1},
		{"analytics-demo", "analytics-demo-00007-q2w", 7},
		{"analytics", "analytics-demo-00007-q2w", 0},
		{"analytics", "analytics-custom", 0},
		{"analytics", "other-00042-xyz", 0},
		{"", "analytics-00042-xyz", 0},
		{"", "", 0},
	}
	for _, tt := range tests {
		got := RevisionRank(tt.service, tt.revision)
		if got != tt.want {
			t.Errorf("RevisionRank(%q, %q) = %d, want %d", tt.service, tt.revision, got, tt.want)
		}
	}
}

func TestNewObject(t *testing.T) {
	tests := []struct {
		url, bucket, name string
	}{
		{"gs://bucket/analytics/db", "bucket", "analytics/db.lease"},
		{"gs://bucket/analytics/db/", "bucket", "analytics/db.lease"},
		{"gs://bucket", "bucket", "replica.lease"},
	}
	for _, tt := range tests {
		object, err := NewObject(tt.url)
		if err != nil {
			t.Fatalf("NewObject(%q): %v", tt.url, err)
		}
		if object.Bucket != tt.bucket || object.Name != tt.name {
			t.Errorf("NewObject(%q) = %s, want gs://%s/%s", tt.url, object, tt.bucket, tt.name)
		}
	}
	for _, bad := range []string{"", "s3://bucket/db", "file:///data/db", "gs:///db"} {
		_, err := NewObject(bad)
		if err == nil {
			t.Errorf("NewObject(%q) accepted", bad)
		}
	}
}
