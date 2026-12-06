package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func addEvent(t *testing.T, st *Store, browser string) {
	t.Helper()
	ctx := context.Background()
	site, err := st.CreateSite(ctx, "Test", "example.com")
	if err != nil {
		t.Fatal(err)
	}
	err = st.InsertEvent(ctx, Event{SiteID: site.ID, Time: time.Now(), Type: "pageview", Path: "/", Browser: browser})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOpenRefusesANewerDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "newer.db")
	st, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`INSERT INTO schema_migrations (version) VALUES (9999)`); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	_, err = Open(ctx, path)
	if err == nil || !strings.Contains(err.Error(), "newer version") {
		t.Fatalf("Open = %v, want an error about a newer version", err)
	}
}

func TestMigrationThatRebuildsATableKeepsItsEvents(t *testing.T) {
	ctx := context.Background()
	st := openTemp(t)
	addEvent(t, st, "Firefox")

	err := st.applyMigrations(ctx, []migration{{version: 9999, name: "9999_rebuild.sql", sql: `
		CREATE TABLE new_sites (id TEXT PRIMARY KEY, name TEXT NOT NULL, domain TEXT NOT NULL UNIQUE, created_at INTEGER NOT NULL);
		INSERT INTO new_sites SELECT id, name, domain, created_at FROM sites;
		DROP TABLE sites;
		ALTER TABLE new_sites RENAME TO sites;`}})
	if err != nil {
		t.Fatal(err)
	}

	var events int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Errorf("events = %d, want 1", events)
	}
	var foreignKeys int
	if err := st.db.QueryRow(`PRAGMA foreign_keys`).Scan(&foreignKeys); err != nil {
		t.Fatal(err)
	}
	if foreignKeys != 1 {
		t.Error("foreign keys are still off after the migration")
	}
}

func TestMigrationThatBreaksAReferenceIsRolledBack(t *testing.T) {
	st := openTemp(t)
	addEvent(t, st, "Firefox")

	err := st.applyMigrations(context.Background(), []migration{{version: 9999, name: "9999_bad.sql", sql: `DELETE FROM sites`}})
	if err == nil {
		t.Fatal("want an error")
	}
	var sites int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM sites`).Scan(&sites); err != nil {
		t.Fatal(err)
	}
	if sites != 1 {
		t.Errorf("sites = %d, want 1", sites)
	}
}

func TestMigrationClearsUnknownBrowsers(t *testing.T) {
	ctx := context.Background()
	for stored, want := range map[string]string{
		"Firefox":                       "Firefox",
		"":                              "",
		"AcmeIntranet-jane.doe/1.0 (x)": "",
	} {
		path := filepath.Join(t.TempDir(), "old.db")
		st, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		addEvent(t, st, stored)
		if _, err := st.db.Exec(`DELETE FROM schema_migrations WHERE version = 7`); err != nil {
			t.Fatal(err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}

		st, err = Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		var got string
		if err := st.db.QueryRow(`SELECT browser FROM events`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("browser %q became %q, want %q", stored, got, want)
		}
		_ = st.Close()
	}
}
