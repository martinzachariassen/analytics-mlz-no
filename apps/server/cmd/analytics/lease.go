package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/lease"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/replica"
)

const (
	// finalSyncTimeout and releaseTimeout fit, after shutdownTimeout, in the 10 seconds Cloud Run
	// gives after SIGTERM.
	finalSyncTimeout = 2 * time.Second
	releaseTimeout   = 2 * time.Second
)

const leaseUsage = "usage: analytics lease acquire [-- command [args...]]"

// leaseCommand runs `analytics lease acquire`: it waits for the replica lease and then runs the
// command, renewing the lease meanwhile. deploy/docker/entrypoint.sh restores the database this
// way, so no instance restores while another still writes the replica. The lease is kept for
// `analytics serve`, which adopts it; it is released only if the command fails.
func leaseCommand(cfg config.Config, args []string, log *slog.Logger) error {
	if len(args) == 0 || args[0] != "acquire" {
		return errors.New(leaseUsage)
	}
	command := args[1:]
	if len(command) > 0 {
		if command[0] != "--" {
			return errors.New(leaseUsage)
		}
		command = command[1:]
	}
	if !cfg.ReplicaLease {
		return errors.New("lease acquire: REPLICA_LEASE=1 is not set")
	}
	replicaLease, err := newReplicaLease(cfg, log)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	err = replicaLease.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("lease acquire: %w", err)
	}
	if len(command) == 0 {
		return nil
	}
	return runHoldingLease(ctx, replicaLease, command, log)
}

// runHoldingLease runs command while it renews the lease. A command that fails, or loses the
// lease, has written nothing to the replica, so the lease is released for the next instance.
func runHoldingLease(ctx context.Context, replicaLease *lease.Lease, command []string, log *slog.Logger) error {
	watchCtx, stopWatching := context.WithCancel(ctx)
	defer stopWatching()
	watchErr := make(chan error, 1)
	go func() {
		watchErr <- replicaLease.Watch(watchCtx)
	}()

	child := exec.CommandContext(watchCtx, command[0], command[1:]...) //nolint:gosec // G204: the command line of whoever runs the CLI, the image's start script
	child.Stdin = os.Stdin
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	runErr := child.Run()
	stopWatching()
	lostErr := <-watchErr

	if runErr == nil && lostErr == nil {
		return nil
	}
	releaseLease(ctx, replicaLease, log)
	if lostErr != nil {
		return fmt.Errorf("lease acquire: %w", lostErr)
	}
	return fmt.Errorf("lease acquire: %s: %w", command[0], runErr)
}

func newReplicaLease(cfg config.Config, log *slog.Logger) (*lease.Lease, error) {
	if cfg.ReplicaLeaseOwner == "" {
		return nil, errors.New("REPLICA_LEASE=1 needs REPLICA_LEASE_OWNER, which deploy/docker/entrypoint.sh sets")
	}
	object, err := lease.NewObject(cfg.ReplicaURL)
	if err != nil {
		return nil, err
	}
	identity := lease.Identity{
		Owner:    cfg.ReplicaLeaseOwner,
		Revision: cfg.Revision,
		Rank:     lease.RevisionRank(cfg.Service, cfg.Revision),
	}
	return &lease.Lease{Object: object, Identity: identity, Log: log}, nil
}

// adoptLease takes over the lease `analytics lease acquire` took before the database was
// restored. It returns nil when the lease is off.
func adoptLease(ctx context.Context, cfg config.Config, log *slog.Logger) (*lease.Lease, error) {
	if !cfg.ReplicaLease {
		return nil, nil
	}
	// Without the socket, nothing could make sure the last writes are replicated before the
	// lease is released.
	if cfg.LitestreamSocket == "" {
		return nil, errors.New("REPLICA_LEASE=1 needs LITESTREAM_SOCKET, which deploy/docker/entrypoint.sh sets")
	}
	replicaLease, err := newReplicaLease(cfg, log)
	if err != nil {
		return nil, err
	}
	err = replicaLease.Adopt(ctx)
	if errors.Is(err, lease.ErrHandover) {
		log.Info("replica lease: a newer revision asked for it before this server started; handing it over")
		releaseLease(ctx, replicaLease, log)
	}
	if err != nil {
		return nil, fmt.Errorf("adopt the replica lease: %w", err)
	}
	return replicaLease, nil
}

// watchLease renews the lease and stops the server, through stopServer, when a newer revision
// asks for it or another instance has taken it.
func watchLease(ctx context.Context, replicaLease *lease.Lease, stopServer context.CancelCauseFunc, log *slog.Logger) {
	err := replicaLease.Watch(ctx)
	switch {
	case errors.Is(err, lease.ErrHandover):
		log.Info("replica lease: a newer revision asked for it; stopping to hand it over")
		stopServer(err)
	case errors.Is(err, lease.ErrLost):
		log.Error("replica lease: another instance took it; stopping without writing more")
		stopServer(err)
	}
}

// finishLease runs once the server and the database are closed. It releases the lease once
// everything is in the replica, since the next holder restores from it at once. When that
// cannot be made sure, it leaves the lease to expire instead. drained says whether every
// request finished before the server closed.
func finishLease(cfg config.Config, replicaLease *lease.Lease, drained bool, log *slog.Logger) error {
	if replicaLease.Lost() {
		return lease.ErrLost
	}
	syncer, err := replica.New(cfg.LitestreamSocket, cfg.DatabasePath, finalSyncTimeout, log)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), finalSyncTimeout)
	defer cancel()
	err = syncer.Sync(ctx)
	if err != nil {
		log.Error("replica lease: the last writes may not be replicated; leaving the lease to expire", "err", err)
		return nil
	}
	if !drained {
		log.Error("replica lease: requests still running at shutdown may write after the last sync; leaving the lease to expire")
		return nil
	}
	releaseLease(context.Background(), replicaLease, log)
	return nil
}

// releaseLease releases the lease even when ctx is already cancelled, as it is on SIGTERM.
func releaseLease(ctx context.Context, replicaLease *lease.Lease, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	err := replicaLease.Release(ctx)
	if err != nil {
		log.Warn("replica lease: could not release it; it expires by itself", "err", err)
		return
	}
	if replicaLease.Lost() {
		log.Error("replica lease: another instance took it before it was released")
		return
	}
	log.Info("replica lease released")
}
