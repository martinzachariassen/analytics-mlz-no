// Command analytics runs the analytics server and provides admin subcommands.
//
//	analytics [serve]                         start the HTTP server (default)
//	analytics sites add -domain mlz.no [-name "My site"]
//	analytics sites list
//	analytics events purge -site ID -from 2026-11-01 -to 2026-11-02 [-path /x]   delete spam
//	analytics sessions revoke [-user LOGIN]   sign a user (or everyone) out everywhere
//	analytics db check [-path FILE]           verify a database file (backup.sh runs it on every backup)
//	analytics db strip-salts [-path FILE]     remove the visitor salts from a backup copy
//	analytics seed [-days 730] [-scale 1] [-reset] [-live [-demo ADDR]]   demo sites with synthetic data for local development
//	analytics lease acquire [-- command...]   wait for the replica lease, then run command (deploy/docker/entrypoint.sh)
//	analytics version                         print the version
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	_ "time/tzdata" // embed time zones so stats work on minimal hosts

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

// version is set at release time with -ldflags "-X main.version=v1.2.3".
var version = "dev"

func main() {
	level := new(slog.LevelVar)
	log := newLogger(os.Stdout, level)

	err := run(os.Args[1:], log, level)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string, log *slog.Logger, level *slog.LevelVar) error {
	// Handled before config.Load so it works without any environment.
	if len(args) > 0 && isVersionCommand(args[0]) {
		err := rejectArguments("version", args[1:])
		if err != nil {
			return err
		}
		fmt.Println("analytics", buildVersion())
		return nil
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	level.Set(cfg.LogLevel)

	command := "serve"
	if len(args) > 0 {
		command = args[0]
		args = args[1:]
	}

	switch command {
	case "serve":
		if len(args) > 0 {
			return errors.New("usage: analytics serve (it takes no flags; settings come from the environment)")
		}
		return serve(cfg, log)
	case "sites":
		return sites(cfg, args)
	case "events":
		return events(cfg, args)
	case "sessions":
		return sessions(cfg, args)
	case "db":
		return db(cfg, args)
	case "seed":
		return seed(cfg, args)
	case "lease":
		return leaseCommand(cfg, args, log)
	default:
		return fmt.Errorf("unknown command %q (want: serve, sites, events, sessions, db, seed, lease, version)", command)
	}
}

// parseFlags rejects leftover arguments. Ignoring them is dangerous: `sessions revoke octocat`,
// with -user forgotten, would sign everyone out.
func parseFlags(flags *flag.FlagSet, args []string) error {
	err := flags.Parse(args)
	if err != nil {
		return err
	}
	return rejectArguments(flags.Name(), flags.Args())
}

func rejectArguments(command string, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("%s: unexpected argument %q", command, args[0])
	}
	return nil
}

func isVersionCommand(arg string) bool {
	return arg == "version" || arg == "-version" || arg == "--version"
}

// buildVersion returns the release version, or the VCS revision for local builds.
func buildVersion() string {
	if version != "dev" {
		return version
	}

	info, ok := debug.ReadBuildInfo()
	if !ok {
		return version
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && len(setting.Value) >= 7 {
			return "dev-" + setting.Value[:7]
		}
	}
	return version
}

func openStore(ctx context.Context, cfg config.Config) (*store.Store, func(), error) {
	st, err := store.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return nil, nil, err
	}

	closeStore := func() {
		_ = st.Close()
	}
	return st, closeStore, nil
}

// openExistingStore opens the database for an admin command. Run from the wrong folder,
// store.Open would create a new, empty file there and the command would report success:
// `sessions revoke` would revoke nothing while a leaked session stayed valid.
func openExistingStore(ctx context.Context, cfg config.Config) (*store.Store, func(), error) {
	_, err := os.Stat(cfg.DatabasePath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("no database at %s: set DATABASE_PATH to the server's database file", absolutePath(cfg.DatabasePath))
	}
	if err != nil {
		return nil, nil, err
	}
	return openStore(ctx, cfg)
}

func absolutePath(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return absolute
}
