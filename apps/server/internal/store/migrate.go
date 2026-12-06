package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type migration struct {
	version int
	name    string
	sql     string
}

// migrate applies the embedded migrations that schema_migrations does not list yet.
func (s *Store) migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx,
		`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)`)
	if err != nil {
		return err
	}

	migrations, err := embeddedMigrations()
	if err != nil {
		return err
	}
	applied, err := s.appliedMigrations(ctx)
	if err != nil {
		return err
	}
	err = checkNotNewer(migrations, applied)
	if err != nil {
		return err
	}

	var pending []migration
	for _, m := range migrations {
		if !applied[m.version] {
			pending = append(pending, m)
		}
	}
	return s.applyMigrations(ctx, pending)
}

// checkMigrated fails unless exactly the embedded migrations have been applied, so a file
// that cannot be migrated is never served with a schema the code does not expect.
func (s *Store) checkMigrated(ctx context.Context) error {
	migrations, err := embeddedMigrations()
	if err != nil {
		return err
	}
	applied, err := s.appliedMigrations(ctx)
	if err != nil {
		return fmt.Errorf("not an analytics database: %w", err)
	}

	for _, m := range migrations {
		if !applied[m.version] {
			return fmt.Errorf("migration %s has not been applied; seed the file again with this version", m.name)
		}
	}
	if len(applied) != len(migrations) {
		return fmt.Errorf("the file has %d migrations and this version has %d; seed the file again with this version", len(applied), len(migrations))
	}
	return nil
}

// checkNotNewer fails when the database has a migration this binary does not know: a newer
// version has changed the schema, and running on it could damage the data.
func checkNotNewer(migrations []migration, applied map[int]bool) error {
	known := make(map[int]bool, len(migrations))
	for _, m := range migrations {
		known[m.version] = true
	}
	for version := range applied {
		if !known[version] {
			return fmt.Errorf("a newer version of analytics has changed this database (migration %d): start that version, or restore a backup from before the upgrade", version)
		}
	}
	return nil
}

// embeddedMigrations returns the migrations in version order.
func embeddedMigrations() ([]migration, error) {
	files, err := fs.Glob(migrationsFS, "migrations/*.sql")
	if err != nil {
		return nil, err
	}

	migrations := make([]migration, 0, len(files))
	nameByVersion := make(map[int]string, len(files))
	for _, file := range files {
		name := filepath.Base(file)
		version, err := migrationVersion(name)
		if err != nil {
			return nil, err
		}
		other, duplicate := nameByVersion[version]
		if duplicate {
			return nil, fmt.Errorf("migrations %s and %s have the same version", other, name)
		}
		nameByVersion[version] = name

		body, err := migrationsFS.ReadFile(file)
		if err != nil {
			return nil, err
		}
		migrations = append(migrations, migration{version: version, name: name, sql: string(body)})
	}

	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].version < migrations[j].version
	})
	return migrations, nil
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

func (s *Store) appliedMigrations(ctx context.Context) (map[int]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	applied := make(map[int]bool)
	for rows.Next() {
		var version int
		err := rows.Scan(&version)
		if err != nil {
			return nil, err
		}
		applied[version] = true
	}
	return applied, rows.Err()
}

// applyMigrations runs each migration in its own transaction, with foreign keys off: rebuilding
// a table drops the old one, and with foreign keys on, dropping sites would delete every event.
func (s *Store) applyMigrations(ctx context.Context, pending []migration) error {
	if len(pending) == 0 {
		return nil
	}

	// The pragma belongs to a connection and does nothing inside a transaction.
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	_, err = conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`)
	if err != nil {
		return err
	}
	for _, m := range pending {
		err := applyMigration(ctx, conn, m)
		if err != nil {
			return fmt.Errorf("migration %s: %w", m.name, err)
		}
	}
	_, err = conn.ExecContext(ctx, `PRAGMA foreign_keys = ON`)
	return err
}

func applyMigration(ctx context.Context, conn *sql.Conn, m migration) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, m.sql)
	if err != nil {
		return err
	}

	var broken int
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&broken)
	if err != nil {
		return err
	}
	if broken > 0 {
		return fmt.Errorf("%d rows refer to a row that does not exist", broken)
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES (?)`, m.version)
	if err != nil {
		return err
	}
	return tx.Commit()
}
