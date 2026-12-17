package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// fakeLitestream answers every sync on a unix socket as Litestream does once it has replicated.
func fakeLitestream(t *testing.T) string {
	t.Helper()
	// t.TempDir paths can exceed the 104-byte limit for socket paths on macOS.
	dir, err := os.MkdirTemp("", "ls")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"synced"}`))
	})}
	go func() { _ = srv.Serve(listener) }()
	t.Cleanup(func() { _ = srv.Close() })
	return socket
}

func TestFinishLeaseReleasesOnlyAfterACleanShutdown(t *testing.T) {
	cfg := config.Config{LitestreamSocket: fakeLitestream(t), DatabasePath: "data/analytics.db"}
	tests := []struct {
		name      string
		drained   bool
		wantOwner string
	}{
		{name: "every request finished", drained: true, wantOwner: ""},
		{name: "requests still running", drained: false, wantOwner: "owner-1"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			storage := leasetest.New(t)
			replicaLease := testLease(t, storage)

			err := finishLease(cfg, replicaLease, test.drained, slog.New(slog.DiscardHandler))
			if err != nil {
				t.Fatal(err)
			}
			if owner := storedOwner(t, storage); owner != test.wantOwner {
				t.Fatalf("owner %q, want %q", owner, test.wantOwner)
			}
		})
	}
}

func TestReleaseLeaseSaysWhenAnotherInstanceTookIt(t *testing.T) {
	storage := leasetest.New(t)
	replicaLease := testLease(t, storage)
	takeOverLater(t, storage, "owner-2")
	if owner := storedOwner(t, storage); owner != "owner-2" {
		t.Fatalf("owner %q, want owner-2 to have taken the expired lease", owner)
	}

	var logged bytes.Buffer
	releaseLease(context.Background(), replicaLease, slog.New(slog.NewJSONHandler(&logged, nil)))

	if strings.Contains(logged.String(), "replica lease released") {
		t.Fatalf("logged %q for a lease another instance holds", logged.String())
	}
	if !strings.Contains(logged.String(), "another instance took it") {
		t.Fatalf("logged %q, want it to say the lease was taken", logged.String())
	}
	if owner := storedOwner(t, storage); owner != "owner-2" {
		t.Fatalf("owner %q after releasing a lost lease, want owner-2 untouched", owner)
	}
}

// takeOverLater has another instance take the lease once it has long expired.
func takeOverLater(t *testing.T, storage *leasetest.Storage, owner string) {
	t.Helper()
	cfg := config.Config{
		ReplicaLease:      true,
		ReplicaURL:        "gs://bucket/analytics/db",
		ReplicaLeaseOwner: owner,
		Service:           "analytics",
		Revision:          "analytics-00008-def",
	}
	other, err := newReplicaLease(cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	other.Object.StorageURL = storage.StorageURL()
	other.Object.TokenURL = storage.TokenURL()
	other.Now = func() time.Time { return time.Now().Add(time.Hour) }
	err = other.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
}
