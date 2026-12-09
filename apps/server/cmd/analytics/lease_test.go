package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/lease"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/lease/leasetest"
)

func testLease(t *testing.T, storage *leasetest.Storage) *lease.Lease {
	t.Helper()
	cfg := config.Config{
		ReplicaLease:      true,
		ReplicaURL:        "gs://bucket/analytics/db",
		ReplicaLeaseOwner: "owner-1",
		Service:           "analytics",
		Revision:          "analytics-00007-abc",
	}
	replicaLease, err := newReplicaLease(cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	replicaLease.Object.StorageURL = storage.StorageURL()
	replicaLease.Object.TokenURL = storage.TokenURL()
	if replicaLease.Identity.Rank != 7 {
		t.Fatalf("rank %d, want 7", replicaLease.Identity.Rank)
	}
	err = replicaLease.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return replicaLease
}

func storedOwner(t *testing.T, storage *leasetest.Storage) string {
	t.Helper()
	body, ok := storage.Object("analytics/db.lease")
	if !ok {
		t.Fatal("no lease stored")
	}
	var stored struct {
		Owner string `json:"owner"`
	}
	err := json.Unmarshal(body, &stored)
	if err != nil {
		t.Fatal(err)
	}
	return stored.Owner
}

func TestLeaseAcquireKeepsTheLeaseForTheServer(t *testing.T) {
	storage := leasetest.New(t)
	replicaLease := testLease(t, storage)

	err := runHoldingLease(context.Background(), replicaLease, []string{"true"}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if owner := storedOwner(t, storage); owner != "owner-1" {
		t.Fatalf("owner %q after the command succeeded, want owner-1", owner)
	}
}

func TestLeaseAcquireReleasesTheLeaseWhenTheCommandFails(t *testing.T) {
	storage := leasetest.New(t)
	replicaLease := testLease(t, storage)

	err := runHoldingLease(context.Background(), replicaLease, []string{"false"}, slog.New(slog.DiscardHandler))
	if err == nil {
		t.Fatal("a failed command did not fail lease acquire")
	}
	if owner := storedOwner(t, storage); owner != "" {
		t.Fatalf("owner %q after the command failed, want the lease released", owner)
	}
}

func TestLeaseCommandArguments(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	on := config.Config{ReplicaLease: true, ReplicaURL: "gs://bucket/db"}
	tests := []struct {
		cfg     config.Config
		args    []string
		wantErr string
	}{
		{on, nil, "usage"},
		{on, []string{"release"}, "usage"},
		{on, []string{"acquire", "litestream"}, "usage"},
		{config.Config{}, []string{"acquire"}, "REPLICA_LEASE=1 is not set"},
		{on, []string{"acquire", "--", "true"}, "REPLICA_LEASE_OWNER"},
	}
	for _, tt := range tests {
		err := leaseCommand(tt.cfg, tt.args, log)
		if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
			t.Errorf("lease %v: %v, want %q", tt.args, err, tt.wantErr)
		}
	}
}

func TestServeNeedsTheSocketForALease(t *testing.T) {
	cfg := config.Config{ReplicaLease: true, ReplicaURL: "gs://bucket/db", ReplicaLeaseOwner: "owner-1"}
	_, err := adoptLease(context.Background(), cfg, slog.New(slog.DiscardHandler))
	if err == nil || !strings.Contains(err.Error(), "LITESTREAM_SOCKET") {
		t.Fatalf("adoptLease without a socket: %v", err)
	}
	replicaLease, err := adoptLease(context.Background(), config.Config{}, slog.New(slog.DiscardHandler))
	if replicaLease != nil || err != nil {
		t.Fatalf("adoptLease with the lease off: %v, %v", replicaLease, err)
	}
}
