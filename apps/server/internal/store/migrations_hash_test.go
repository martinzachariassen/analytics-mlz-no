package store

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

const migrationHashesFile = "testdata/migrations.sha256"

// TestMigrationsAreAppendOnly fails when a migration that has shipped is edited, renamed or
// removed. A deployed database records only the version it applied, so an edit would never
// reach it and its schema would silently differ from a new one.
func TestMigrationsAreAppendOnly(t *testing.T) {
	migrations, err := embeddedMigrations()
	if err != nil {
		t.Fatal(err)
	}
	recorded := readMigrationHashes(t)

	for i, line := range recorded {
		if i >= len(migrations) {
			t.Errorf("%s lists %q, but that migration is gone. Migrations are append-only: restore the file and add a new migration for the change", migrationHashesFile, line)
			continue
		}
		want := migrationHashLine(migrations[i])
		if line != want {
			t.Errorf("%s has changed: recorded %q, now %q. Migrations are append-only: restore the file and add a new migration for the change", migrations[i].name, line, want)
		}
	}

	for _, m := range migrations[min(len(recorded), len(migrations)):] {
		t.Errorf("new migration %s: append this line to %s:\n%s", m.name, migrationHashesFile, migrationHashLine(m))
	}
}

func readMigrationHashes(t *testing.T) []string {
	t.Helper()
	body, err := os.ReadFile(migrationHashesFile)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(body)), "\n")
}

func migrationHashLine(m migration) string {
	sum := sha256.Sum256([]byte(m.sql))
	return hex.EncodeToString(sum[:]) + "  " + m.name
}
