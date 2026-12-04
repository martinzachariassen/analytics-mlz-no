package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestCheck(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	good := filepath.Join(dir, "good.db")
	st, err := Open(ctx, good)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateSite(ctx, "Test", "example.com"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Check(ctx, good); err != nil {
		t.Fatalf("a fresh database failed the check: %v", err)
	}

	missing := filepath.Join(dir, "missing.db")
	if err := Check(ctx, missing); err == nil {
		t.Error("a missing file passed the check")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Error("Check created the missing file")
	}

	notSQLite := filepath.Join(dir, "text.db")
	if err := os.WriteFile(notSQLite, []byte("hello, this is not a database at all, not even close"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Check(ctx, notSQLite); err == nil {
		t.Error("a text file passed the check")
	}

	other := filepath.Join(dir, "other.db")
	db, err := sql.Open("sqlite", other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE t (x)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := Check(ctx, other); err == nil {
		t.Error("a SQLite file without the analytics schema passed the check")
	}

	damaged := filepath.Join(dir, "damaged.db")
	raw, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	pageSize := 4096
	if len(raw) <= 2*pageSize {
		t.Fatalf("database has %d bytes, too small to damage a later page", len(raw))
	}
	for i := pageSize; i < len(raw); i++ {
		raw[i] = 0xff
	}
	if err := os.WriteFile(damaged, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Check(ctx, damaged); err == nil {
		t.Error("a damaged database passed the check")
	}
}
