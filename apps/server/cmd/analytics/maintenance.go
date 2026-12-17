package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/ingest"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/lease"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

// maintenanceSyncWait bounds the wait for the replica after a maintenance run.
const maintenanceSyncWait = 5 * time.Second

// maintenanceLoop runs maintain at startup, every hour and just after each UTC midnight, so
// the previous day's visitor salt is deleted when the day ends even if no event arrives. With a
// replica lease, a run that cannot hold the lease is skipped.
func maintenanceLoop(ctx context.Context, st *store.Store, retentionDays int, replicaLease *lease.Lease, rep ingest.Replica, log *slog.Logger) {
	for {
		if mayWrite(ctx, replicaLease, log) {
			maintain(ctx, st, rep, retentionDays, time.Now(), log)
		}
		timer := time.NewTimer(untilNextRun(time.Now()))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func mayWrite(ctx context.Context, replicaLease *lease.Lease, log *slog.Logger) bool {
	if replicaLease == nil {
		return true
	}
	err := replicaLease.Hold(ctx)
	if err != nil {
		log.Warn("maintenance skipped: the replica lease is not held", "err", err)
		return false
	}
	return true
}

// untilNextRun is the time until the next hour or the next UTC midnight, whichever comes
// first, plus a second so the run lands on the new day.
func untilNextRun(now time.Time) time.Duration {
	utc := now.UTC()
	justAfterMidnight := time.Date(utc.Year(), utc.Month(), utc.Day()+1, 0, 0, 1, 0, time.UTC)
	return min(time.Hour, justAfterMidnight.Sub(utc))
}

// waitForReplica returns once maintain's changes are in the replica, or after
// maintenanceSyncWait. The replica package logs failures.
func waitForReplica(ctx context.Context, rep ingest.Replica) {
	if rep == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, maintenanceSyncWait)
	defer cancel()
	_ = rep.Sync(ctx)
}

// maintain rotates the visitor salt to today's (deleting older ones), deletes expired
// dashboard sign-in sessions and, with retentionDays > 0, events older than that. Failures are logged and
// retried on the next run.
func maintain(ctx context.Context, st *store.Store, rep ingest.Replica, retentionDays int, now time.Time, log *slog.Logger) {
	defer waitForReplica(ctx, rep)

	today := now.UTC().Format(time.DateOnly)
	_, err := st.SaltForDay(ctx, today)
	if err != nil {
		log.Error("salt rotation", "err", err)
	}

	err = st.DeleteExpiredSessions(ctx, now)
	if err != nil {
		log.Error("expired session cleanup", "err", err)
	}

	if retentionDays <= 0 {
		return
	}
	cutoff := now.AddDate(0, 0, -retentionDays)
	deleted, err := st.DeleteEventsBefore(ctx, cutoff)
	if err != nil {
		log.Error("retention cleanup", "err", err)
		return
	}
	if deleted > 0 {
		log.Info("retention cleanup", "deleted", deleted)
	}
}
