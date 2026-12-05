// Package store wraps the SQLite database.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Store is the application's data access layer. db is the only writer, with one connection
// because SQLite has one writer; rdb is a read-only pool, so slow dashboard queries never hold
// the connection an incoming event needs.
type Store struct {
	db    *sql.DB
	rdb   *sql.DB
	sites siteCache
}

// readConns is how many read queries run at once. Each dashboard view sends a handful in
// parallel; more would only compete for the same CPU.
const readConns = 4

const (
	writeConns  = 1
	memoryPath  = ":memory:"
	dataDirPerm = 0o750
	busyTimeout = "busy_timeout(5000)" // milliseconds
)

// Open opens (or creates) the SQLite database at path and applies pending migrations.
func Open(ctx context.Context, path string) (*Store, error) {
	if path != memoryPath {
		err := os.MkdirAll(filepath.Dir(path), dataDirPerm)
		if err != nil {
			return nil, fmt.Errorf("create data dir: %w", err)
		}
	}

	db, err := openPool(ctx, writerDSN(path), writeConns)
	if err != nil {
		return nil, err
	}

	s := &Store{db: db, rdb: db}
	err = s.migrate(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	// Each connection to :memory: is a separate database, so it has to share the writer.
	if path == memoryPath {
		return s, nil
	}

	// Opened after the migrations, so the file exists and is already in WAL mode.
	rdb, err := openPool(ctx, readerDSN(path), readConns)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	s.rdb = rdb
	return s, nil
}

// OpenImmutable opens a database file that nothing may change, for the public demo. SQLite reads
// it without locks, a write-ahead log or a shared-memory file, and refuses every write, so a bug
// in demo mode cannot change it. No migrations run: the file must have been made by this
// binary's migrations and finished with Freeze.
func OpenImmutable(ctx context.Context, path string) (*Store, error) {
	_, err := os.Stat(path)
	if err != nil {
		return nil, err
	}

	db, err := openPool(ctx, immutableDSN(path), readConns)
	if err != nil {
		return nil, err
	}

	s := &Store{db: db, rdb: db}
	err = s.checkMigrated(ctx)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Freeze finishes a database file for OpenImmutable: it leaves write-ahead log mode, which an
// immutable file cannot be read in, and rebuilds the file without free pages.
func Freeze(ctx context.Context, path string) error {
	_, err := os.Stat(path)
	if err != nil {
		return err
	}

	params := url.Values{}
	params.Set("mode", "rw")
	db, err := sql.Open("sqlite", "file:"+path+"?"+params.Encode())
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)

	_, err = db.ExecContext(ctx, `PRAGMA journal_mode = DELETE`)
	if err != nil {
		return fmt.Errorf("leave WAL mode: %w", err)
	}
	_, err = db.ExecContext(ctx, `VACUUM`)
	if err != nil {
		return fmt.Errorf("vacuum: %w", err)
	}
	return db.Close()
}

func immutableDSN(path string) string {
	params := url.Values{}
	params.Set("mode", "ro")
	params.Set("immutable", "1")
	params.Add("_pragma", "query_only(1)")
	return "file:" + path + "?" + params.Encode()
}

func writerDSN(path string) string {
	params := url.Values{}
	params.Add("_pragma", "journal_mode(WAL)")
	params.Add("_pragma", busyTimeout)
	params.Add("_pragma", "foreign_keys(1)")
	params.Add("_pragma", "synchronous(NORMAL)")
	// Deleted rows, such as yesterday's visitor salt, are overwritten with zeros instead of being
	// left readable in free pages.
	params.Add("_pragma", "secure_delete(1)")
	params.Set("_txlock", "immediate")
	return "file:" + path + "?" + params.Encode()
}

func readerDSN(path string) string {
	params := url.Values{}
	params.Add("_pragma", busyTimeout)
	params.Add("_pragma", "query_only(1)")
	return "file:" + path + "?" + params.Encode()
}

func openPool(ctx context.Context, dsn string, conns int) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(conns)
	db.SetMaxIdleConns(conns)
	err = db.PingContext(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	return db, nil
}

// Size returns the bytes in use by the database: pages holding data, excluding free pages
// (so it drops right after deleting events, without a VACUUM) and the WAL.
func (s *Store) Size(ctx context.Context) (int64, error) {
	var bytes int64
	err := s.rdb.QueryRowContext(ctx,
		`SELECT (page_count - freelist_count) * page_size
		 FROM pragma_page_count(), pragma_freelist_count(), pragma_page_size()`).Scan(&bytes)
	return bytes, err
}

// Check verifies that the file at path is a sound analytics database: SQLite's quick_check
// finds no damage and the schema has been created. It never creates the file, runs no
// migrations and writes nothing, so it is safe on a backup or a restored copy.
func Check(ctx context.Context, path string) error {
	_, err := os.Stat(path)
	if err != nil {
		return err
	}

	params := url.Values{}
	// rw rather than ro: a WAL database needs its -shm file, which read-only mode cannot create.
	params.Set("mode", "rw")
	params.Add("_pragma", "query_only(1)")
	db, err := sql.Open("sqlite", "file:"+path+"?"+params.Encode())
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)

	err = quickCheck(ctx, db)
	if err != nil {
		return err
	}

	var migrations int
	err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migrations)
	if err != nil {
		return fmt.Errorf("not an analytics database: %w", err)
	}
	if migrations == 0 {
		return errors.New("not an analytics database: no migrations applied")
	}
	return nil
}

func quickCheck(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA quick_check`)
	if err != nil {
		return fmt.Errorf("quick_check: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var problems []string
	for rows.Next() {
		var message string
		err := rows.Scan(&message)
		if err != nil {
			return err
		}
		if message != "ok" {
			problems = append(problems, message)
		}
	}
	err = rows.Err()
	if err != nil {
		return fmt.Errorf("quick_check: %w", err)
	}
	if len(problems) > 0 {
		return fmt.Errorf("quick_check: %s", strings.Join(problems, "; "))
	}
	return nil
}

// StripSalts deletes the visitor salts from the database file at path and rebuilds the file, so
// no copy of a salt is left in it. The backup job runs it on each restored copy: a backup kept
// for months must not let anyone recompute that day's visitor ids. A server restored from such a
// copy creates a new salt, and visitors already counted that day are counted again.
func StripSalts(ctx context.Context, path string) error {
	_, err := os.Stat(path)
	if err != nil {
		return err
	}

	params := url.Values{}
	params.Set("mode", "rw")
	params.Add("_pragma", "secure_delete(1)")
	db, err := sql.Open("sqlite", "file:"+path+"?"+params.Encode())
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)

	_, err = db.ExecContext(ctx, `DELETE FROM salts`)
	if err != nil {
		return fmt.Errorf("delete salts: %w", err)
	}
	// VACUUM writes a fresh copy of every live page, so the deleted salt survives neither in
	// free pages nor in the write-ahead log, which is checkpointed and removed on close.
	_, err = db.ExecContext(ctx, `VACUUM`)
	if err != nil {
		return fmt.Errorf("vacuum: %w", err)
	}
	return db.Close()
}

// Close closes the database.
func (s *Store) Close() error {
	if s.rdb != s.db {
		_ = s.rdb.Close()
	}
	return s.db.Close()
}

// Ping checks database connectivity. It uses the read pool, so a busy writer does not fail
// health checks.
func (s *Store) Ping(ctx context.Context) error {
	return s.rdb.PingContext(ctx)
}

// migrate applies the embedded migrations that schema_migrations does not list yet, in
// version order, each in its own transaction.
func (s *Store) migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx,
		`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)`)
	if err != nil {
		return err
	}

	files, err := fs.Glob(migrationsFS, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(files)

	fileByVersion := make(map[int]string, len(files))
	for _, file := range files {
		name := filepath.Base(file)
		version, err := migrationVersion(name)
		if err != nil {
			return err
		}
		other, duplicate := fileByVersion[version]
		if duplicate {
			return fmt.Errorf("migrations %s and %s have the same version", other, name)
		}
		fileByVersion[version] = name

		applied, err := s.migrationApplied(ctx, version)
		if err != nil {
			return err
		}
		if applied {
			continue
		}

		err = s.applyMigration(ctx, file, version)
		if err != nil {
			return err
		}
	}
	return nil
}

// checkMigrated fails unless exactly the embedded migrations have been applied, so a file
// that cannot be migrated is never served with a schema the code does not expect.
func (s *Store) checkMigrated(ctx context.Context) error {
	files, err := fs.Glob(migrationsFS, "migrations/*.sql")
	if err != nil {
		return err
	}

	var applied int
	err = s.rdb.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&applied)
	if err != nil {
		return fmt.Errorf("not an analytics database: %w", err)
	}

	for _, file := range files {
		version, err := migrationVersion(filepath.Base(file))
		if err != nil {
			return err
		}
		done, err := s.migrationApplied(ctx, version)
		if err != nil {
			return err
		}
		if !done {
			return fmt.Errorf("migration %s has not been applied; seed the file again with this version", filepath.Base(file))
		}
	}
	if applied != len(files) {
		return fmt.Errorf("the file has %d migrations and this version has %d; seed the file again with this version", applied, len(files))
	}
	return nil
}

// migrationVersion reads the number a migration file name starts with, as in 0003_goals.sql.
func migrationVersion(name string) (int, error) {
	prefix, _, _ := strings.Cut(name, "_")
	version, err := strconv.Atoi(prefix)
	if err != nil {
		return 0, fmt.Errorf("migration %s: name must start with a number", name)
	}
	return version, nil
}

func (s *Store) migrationApplied(ctx context.Context, version int) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *Store) applyMigration(ctx context.Context, file string, version int) error {
	body, err := migrationsFS.ReadFile(file)
	if err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx, string(body))
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("migration %s: %w", filepath.Base(file), err)
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES (?)`, version)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}
