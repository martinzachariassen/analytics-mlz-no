package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

// events has one subcommand, purge, which removes spam after the fact.
func events(cfg config.Config, args []string) error {
	if len(args) == 0 || args[0] != "purge" {
		return errors.New("usage: analytics events purge -site ID -from TIME -to TIME [-path PATH]")
	}

	flags := flag.NewFlagSet("events purge", flag.ExitOnError)
	site := flags.String("site", "", "site id (required)")
	from := flags.String("from", "", "start, inclusive: YYYY-MM-DD (UTC) or RFC 3339 (required)")
	to := flags.String("to", "", "end, exclusive: YYYY-MM-DD (UTC) or RFC 3339 (required)")
	path := flags.String("path", "", "only delete events for this exact path")
	err := parseFlags(flags, args[1:])
	if err != nil {
		return err
	}

	fromTime, err := parseTime(*from)
	if err != nil {
		return fmt.Errorf("-from: %w", err)
	}
	toTime, err := parseTime(*to)
	if err != nil {
		return fmt.Errorf("-to: %w", err)
	}
	if *site == "" || !fromTime.Before(toTime) {
		return errors.New("-site is required and -from must be before -to")
	}

	filter := store.PurgeFilter{
		SiteID: *site,
		From:   fromTime,
		To:     toTime,
		Path:   *path,
	}
	return purgeEvents(cfg, filter)
}

func purgeEvents(cfg config.Config, filter store.PurgeFilter) error {
	ctx := context.Background()
	st, closeStore, err := openExistingStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeStore()

	_, err = st.GetSite(ctx, filter.SiteID)
	if err != nil {
		return fmt.Errorf("site %q: %w", filter.SiteID, err)
	}

	deleted, err := st.PurgeEvents(ctx, filter)
	if err != nil {
		return err
	}

	fmt.Printf("Deleted %d events.\n", deleted)
	return nil
}

// parseTime accepts a date (midnight UTC) or a full RFC 3339 timestamp.
func parseTime(value string) (time.Time, error) {
	day, err := time.Parse(time.DateOnly, value)
	if err == nil {
		return day, nil
	}
	return time.Parse(time.RFC3339, value)
}
