package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

func TestMaintainRotatesSaltWithoutTraffic(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	day1 := time.Date(2026, 11, 12, 23, 59, 0, 0, time.UTC)
	old, err := st.SaltForDay(ctx, day1.Format(time.DateOnly))
	if err != nil {
		t.Fatal(err)
	}
	u, _ := st.LoginUser(ctx, "github", "1", "martin", true, day1)
	_ = st.CreateSession(ctx, []byte("expired"), u.ID, day1, day1.Add(time.Minute))

	// No events arrive; the maintenance run after midnight replaces the salt on its own.
	day2 := day1.Add(2 * time.Minute)
	maintain(ctx, st, nil, 0, day2, log)

	if again, _ := st.SaltForDay(ctx, day1.Format(time.DateOnly)); bytes.Equal(again, old) {
		t.Fatal("yesterday's salt survived the maintenance run")
	}
	if _, _, err := st.UserBySession(ctx, []byte("expired"), day1); err == nil {
		t.Fatal("expired session was not deleted")
	}
}

func TestMaintainDeletesEventsPastRetention(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	site, err := st.CreateSite(ctx, "", "mlz.no")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	for _, age := range []int{31, 29} {
		at := now.AddDate(0, 0, -age)
		if err := st.InsertEvent(ctx, store.Event{SiteID: site.ID, Time: at, Type: "pageview", Path: "/", VisitorID: int64(age)}); err != nil {
			t.Fatal(err)
		}
	}

	maintain(ctx, st, nil, 0, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if a, _ := st.SiteActivity(ctx, site.ID); !a.FirstEvent.Equal(now.AddDate(0, 0, -31)) {
		t.Fatalf("retention 0 deleted events: first event %v", a.FirstEvent)
	}
	maintain(ctx, st, nil, 30, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a, _ := st.SiteActivity(ctx, site.ID)
	if !a.FirstEvent.Equal(now.AddDate(0, 0, -29)) || !a.LastEvent.Equal(a.FirstEvent) {
		t.Fatalf("after 30-day retention: first %v, last %v; want only the 29-day-old event", a.FirstEvent, a.LastEvent)
	}
}

func TestUntilNextRun(t *testing.T) {
	for _, c := range []struct {
		now  time.Time
		want time.Duration
	}{
		{time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC), time.Hour},
		{time.Date(2026, 11, 12, 23, 30, 0, 0, time.UTC), 30*time.Minute + time.Second},
		{time.Date(2026, 11, 13, 0, 30, 0, 0, time.FixedZone("CET", 3600)), 30*time.Minute + time.Second},
	} {
		if got := untilNextRun(c.now); got != c.want {
			t.Errorf("untilNextRun(%v) = %v, want %v", c.now, got, c.want)
		}
	}
}

func TestMaintainLogsFailuresAndKeepsGoing(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))

	maintain(ctx, st, nil, 30, time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC), log)

	for _, step := range []string{"salt rotation", "expired session cleanup", "retention cleanup"} {
		if !bytes.Contains(out.Bytes(), []byte(step)) {
			t.Errorf("a failing %q step was not logged:\n%s", step, out.String())
		}
	}
}

func TestMaintenanceLoopStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	done := make(chan struct{})
	go func() {
		maintenanceLoop(ctx, st, 0, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("maintenanceLoop kept running after its context was cancelled")
	}
}

// countingReplica records how many events were left when Sync was called.
type countingReplica struct {
	st         *store.Store
	siteID     string
	calls      int
	firstEvent time.Time
}

func (r *countingReplica) Sync(ctx context.Context) error {
	r.calls++
	activity, err := r.st.SiteActivity(ctx, r.siteID)
	r.firstEvent = activity.FirstEvent
	return err
}

func TestMaintainWaitsForReplicaAfterItsChanges(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	site, err := st.CreateSite(ctx, "", "mlz.no")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	for _, age := range []int{31, 29} {
		at := now.AddDate(0, 0, -age)
		if err := st.InsertEvent(ctx, store.Event{SiteID: site.ID, Time: at, Type: "pageview", Path: "/", VisitorID: int64(age)}); err != nil {
			t.Fatal(err)
		}
	}

	replica := &countingReplica{st: st, siteID: site.ID}
	maintain(ctx, st, replica, 30, now, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if replica.calls != 1 {
		t.Fatalf("Sync called %d times, want once", replica.calls)
	}
	if !replica.firstEvent.Equal(now.AddDate(0, 0, -29)) {
		t.Fatalf("Sync ran before the retention cleanup: first event %v", replica.firstEvent)
	}
}

type failingReplica struct{}

func (failingReplica) Sync(context.Context) error {
	return errors.New("litestream sync: 500 Internal Server Error: context deadline exceeded")
}

// On Cloud Run a run on the timer often has no CPU and cannot replicate; that must not page anyone.
func TestMaintainWarnsWhenReplicaSyncFails(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))

	maintain(ctx, st, failingReplica{}, 0, time.Date(2026, 12, 29, 0, 0, 1, 0, time.UTC), log)

	logged := out.String()
	if !strings.Contains(logged, "level=WARN") || !strings.Contains(logged, "not yet replicated") {
		t.Errorf("a failed sync was not logged as a warning:\n%s", logged)
	}
	if strings.Contains(logged, "level=ERROR") {
		t.Errorf("a failed maintenance sync was logged as an error:\n%s", logged)
	}
}

func TestMaintainLogsNothingWhenReplicaSyncWorks(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))

	maintain(ctx, st, &countingReplica{st: st}, 0, time.Date(2026, 12, 29, 0, 0, 1, 0, time.UTC), log)

	if out.Len() > 0 {
		t.Errorf("a working maintenance run logged:\n%s", out.String())
	}
}
