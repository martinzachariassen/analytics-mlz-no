package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

// db has one subcommand, check, which verifies a database file without changing it. The backup
// job runs it on every restored copy before uploading, so a damaged file fails the job.
func db(cfg config.Config, args []string) error {
	if len(args) == 0 || args[0] != "check" {
		return errors.New("usage: analytics db check [-path FILE]")
	}

	flags := flag.NewFlagSet("db check", flag.ExitOnError)
	path := flags.String("path", cfg.DatabasePath, "database file (default: DATABASE_PATH)")
	_ = flags.Parse(args[1:])

	err := store.Check(context.Background(), *path)
	if err != nil {
		return fmt.Errorf("%s: %w", *path, err)
	}

	fmt.Printf("%s: ok\n", *path)
	return nil
}
