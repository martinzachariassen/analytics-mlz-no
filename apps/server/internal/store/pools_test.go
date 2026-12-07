package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

// Reports that fill the read pool must not hold up the lookups that ingestion, sign-in and health
// checks need.
func TestLookupsDoNotWaitForReports(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	site, err := st.CreateSite(ctx, "", "example.com")
	if err != nil {
		t.Fatal(err)
	}
	occupyReaders(t, st)

	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if _, err := st.GetSite(ctx, site.ID); err != nil {
		t.Errorf("site: %v", err)
	}
	if _, _, err := st.UserBySession(ctx, []byte("x"), time.Now()); !errors.Is(err, ErrNotFound) {
		t.Errorf("session: %v, want ErrNotFound", err)
	}
	if _, err := st.Size(ctx); err != nil {
		t.Errorf("size: %v", err)
	}
	if err := st.Ping(ctx); err != nil {
		t.Errorf("ping: %v", err)
	}
}

// occupyReaders takes every read connection, as a dashboard loading a long range would.
func occupyReaders(t *testing.T, st *Store) {
	t.Helper()
	for range readConns {
		tx, err := st.rdb.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback() })
	}
}

// Slow dashboard queries must never hold the connection an incoming event needs.
func TestWritesDoNotWaitForReads(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	site, err := st.CreateSite(ctx, "", "example.com")
	if err != nil {
		t.Fatal(err)
	}

	occupyReaders(t, st)

	wctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	ev := Event{SiteID: site.ID, Time: time.Now(), Type: "pageview", Path: "/", VisitorID: 1}
	if err := st.InsertEvent(wctx, ev); err != nil {
		t.Fatalf("insert while reads are busy: %v", err)
	}
}

func TestReadPoolIsReadOnly(t *testing.T) {
	st := openTemp(t)
	if _, err := st.rdb.ExecContext(context.Background(), `DELETE FROM sites`); err == nil {
		t.Fatal("read pool accepted a write")
	}
	if _, err := st.lookups.ExecContext(context.Background(), `DELETE FROM sites`); err == nil {
		t.Fatal("lookup pool accepted a write")
	}
	if st.rdb == st.db {
		t.Fatal("a file database must have a separate read pool")
	}
}
