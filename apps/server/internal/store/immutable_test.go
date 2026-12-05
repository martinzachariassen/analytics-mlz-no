package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenImmutable(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "demo.db")

	st, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	site, err := st.CreateSite(ctx, "Demo", "demo.example")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Freeze(ctx, path); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + suffix); !os.IsNotExist(err) {
			t.Errorf("Freeze left %s behind", suffix)
		}
	}

	frozen, err := OpenImmutable(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = frozen.Close() })

	got, err := frozen.GetSite(ctx, site.ID)
	if err != nil || got.Name != "Demo" {
		t.Fatalf("GetSite = %+v, %v; want the site", got, err)
	}
	if _, err := frozen.CreateSite(ctx, "Other", "other.example"); err == nil {
		t.Error("CreateSite on an immutable store: want an error")
	}
	if _, err := frozen.SaltForDay(ctx, "2026-12-05"); err == nil {
		t.Error("SaltForDay on an immutable store: want an error")
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Stat(path + suffix); !os.IsNotExist(err) {
			t.Errorf("an immutable store created %s", suffix)
		}
	}
}

func TestOpenImmutableRefusesAnOutdatedFile(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	if _, err := OpenImmutable(ctx, filepath.Join(dir, "missing.db")); err == nil {
		t.Error("a missing file: want an error")
	}

	path := filepath.Join(dir, "old.db")
	st, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version = (SELECT MAX(version) FROM schema_migrations)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := Freeze(ctx, path); err != nil {
		t.Fatal(err)
	}

	if _, err := OpenImmutable(ctx, path); err == nil {
		t.Error("a file missing a migration: want an error")
	}
}

func TestQueriesLeaveOutEventsAheadOfNow(t *testing.T) {
	ctx := context.Background()
	st := openTemp(t)
	site, err := st.CreateSite(ctx, "Demo", "demo.example")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	for i, offset := range []time.Duration{-2 * time.Minute, 2 * time.Minute, 2 * time.Hour} {
		ev := Event{
			SiteID:    site.ID,
			Time:      now.Add(offset),
			Type:      "pageview",
			Hostname:  "demo.example",
			Path:      "/",
			VisitorID: int64(i + 1),
		}
		if err := st.InsertEvent(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}

	day := Range{From: now.Add(-time.Hour), To: now.Add(3 * time.Hour)}
	summary, err := st.Summary(ctx, site.ID, day, nil)
	if err != nil || summary.Pageviews != 1 {
		t.Fatalf("Summary = %+v, %v; want only the page view that has happened", summary, err)
	}

	visitors, err := st.CurrentVisitors(ctx, site.ID, now.Add(-5*time.Minute), now)
	if err != nil || visitors != 1 {
		t.Fatalf("CurrentVisitors = %d, %v; want 1", visitors, err)
	}

	activity, err := st.SiteActivity(ctx, site.ID)
	if err != nil || activity.LastEvent.After(now) {
		t.Fatalf("SiteActivity = %+v, %v; want the last event no later than now", activity, err)
	}
	all, err := st.AllSiteActivity(ctx)
	if err != nil || all[site.ID].LastEvent.After(now) {
		t.Fatalf("AllSiteActivity = %+v, %v; want the last event no later than now", all, err)
	}
}
