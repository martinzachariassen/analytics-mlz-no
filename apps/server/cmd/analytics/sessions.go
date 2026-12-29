package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
)

// sessions has one subcommand, revoke. It signs a user out everywhere, or everyone when no
// user is given: use it after removing someone from ALLOWED_GITHUB_USERS, or if a session token
// may have leaked.
func sessions(cfg config.Config, args []string) error {
	if len(args) == 0 || args[0] != "revoke" {
		return errors.New("usage: analytics sessions revoke [-user LOGIN]")
	}

	flags := flag.NewFlagSet("sessions revoke", flag.ExitOnError)
	user := flags.String("user", "", "only this user's sessions (default: everyone's)")
	err := parseFlags(flags, args[1:])
	if err != nil {
		return err
	}

	ctx := context.Background()
	st, closeStore, err := openExistingStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeStore()

	revoked, err := st.RevokeSessions(ctx, *user)
	if err != nil {
		return err
	}

	fmt.Printf("Revoked %d sessions.\n", revoked)
	return nil
}
