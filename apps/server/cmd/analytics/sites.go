package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

func sites(cfg config.Config, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: analytics sites add|list")
	}

	ctx := context.Background()
	st, closeStore, err := openExistingStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeStore()

	switch args[0] {
	case "add":
		return addSite(ctx, st, args[1:])
	case "list":
		err := rejectArguments("sites list", args[1:])
		if err != nil {
			return err
		}
		return listSites(ctx, st)
	default:
		return fmt.Errorf("unknown sites command %q", args[0])
	}
}

func addSite(ctx context.Context, st *store.Store, args []string) error {
	flags := flag.NewFlagSet("sites add", flag.ExitOnError)
	domain := flags.String("domain", "", "site domain, e.g. mlz.no (required)")
	name := flags.String("name", "", "display name (defaults to domain)")
	err := parseFlags(flags, args)
	if err != nil {
		return err
	}

	site, err := st.CreateSite(ctx, *name, *domain)
	if err != nil {
		return err
	}

	fmt.Printf("Created site %q (%s)\nSite ID: %s\n", site.Name, site.Domain, site.ID)
	return nil
}

func listSites(ctx context.Context, st *store.Store) error {
	list, err := st.ListSites(ctx)
	if err != nil {
		return err
	}

	table := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(table, "ID\tNAME\tDOMAIN\tCREATED")
	for _, site := range list {
		created := site.CreatedAt.Format(time.DateOnly)
		_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", site.ID, site.Name, site.Domain, created)
	}
	return table.Flush()
}
