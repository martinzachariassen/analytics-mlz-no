package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

const dbUsage = "usage: analytics db check|strip-salts [-path FILE]"

// db works on a database file that no server is using. The backup job runs both subcommands on
// every restored copy before uploading it: check, so a damaged file fails the job, and
// strip-salts, so a backup cannot be used to recompute visitor ids.
func db(cfg config.Config, args []string) error {
	if len(args) == 0 {
		return errors.New(dbUsage)
	}

	switch args[0] {
	case "check":
		path, err := dbPath(cfg, "db check", args[1:])
		if err != nil {
			return err
		}
		err = store.Check(context.Background(), path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		fmt.Printf("%s: ok\n", path)
		return nil
	case "strip-salts":
		path, err := dbPath(cfg, "db strip-salts", args[1:])
		if err != nil {
			return err
		}
		err = store.StripSalts(context.Background(), path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		fmt.Printf("%s: salts removed\n", path)
		return nil
	default:
		return errors.New(dbUsage)
	}
}

func dbPath(cfg config.Config, name string, args []string) (string, error) {
	flags := flag.NewFlagSet(name, flag.ExitOnError)
	path := flags.String("path", cfg.DatabasePath, "database file (default: DATABASE_PATH)")
	err := parseFlags(flags, args)
	if err != nil {
		return "", err
	}
	return *path, nil
}
