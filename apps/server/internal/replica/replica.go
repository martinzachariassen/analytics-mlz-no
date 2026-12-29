// Package replica asks the Litestream process next to the server to replicate the database now
// and waits until the change is in the replica, so an accepted event never lives only on the
// instance. It talks to Litestream's control socket (POST /sync with wait), which
// deploy/docker/entrypoint.sh enables.
package replica

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"time"
)

// Syncer replicates the database on demand.
//
// Concurrent callers share syncs: a caller waits for the next sync that starts after it calls
// Sync, so its committed transaction is included, and at most one sync runs at a time. A burst
// of events therefore costs about one upload per sync, like Litestream's own interval.
type Syncer struct {
	dbPath  string
	timeout time.Duration
	client  *http.Client
	log     *slog.Logger

	mu      sync.Mutex
	running bool
	waiting []chan error
	failing bool
}

// New returns a Syncer for the database at dbPath, using the control socket at socket.
// timeout bounds one sync, including the upload; the request waits answerGrace longer for
// Litestream's answer.
func New(socket, dbPath string, timeout time.Duration, log *slog.Logger) (*Syncer, error) {
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, err
	}
	var dialer net.Dialer
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		},
	}
	return &Syncer{
		dbPath:  abs,
		timeout: timeout,
		log:     log,
		client:  &http.Client{Transport: transport},
	}, nil
}

// Sync returns once a sync that started after the call has replicated the database, or with the
// error of that sync, or when ctx is done.
func (s *Syncer) Sync(ctx context.Context) error {
	done := make(chan error, 1)
	s.mu.Lock()
	s.waiting = append(s.waiting, done)
	if !s.running {
		s.running = true
		// Not cancelled with this request: the sync also answers callers queued behind it.
		go s.loop(context.WithoutCancel(ctx))
	}
	s.mu.Unlock()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Syncer) loop(ctx context.Context) {
	for {
		s.mu.Lock()
		batch := s.waiting
		s.waiting = nil
		if len(batch) == 0 {
			s.running = false
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()

		err := s.sync(ctx)
		s.report(err)
		for _, done := range batch {
			done <- err
		}
	}
}

// report logs when syncing starts failing and when it works again, not on every event.
func (s *Syncer) report(err error) {
	switch {
	case err != nil && !s.failing:
		s.log.Error("replica sync failed; events are stored but not yet replicated", "err", err)
	case err == nil && s.failing:
		s.log.Info("replica sync works again")
	}
	s.failing = err != nil
}

// maxResponseBytes bounds what is read from Litestream's answer.
const maxResponseBytes = 4 << 10

// answerGrace is how much longer the request waits than Litestream is told to, so a sync that
// runs out of time is answered by Litestream's own error, which names the step it was stuck in.
const answerGrace = time.Second

type syncRequest struct {
	Path    string `json:"path"`
	Wait    bool   `json:"wait"`
	Timeout int    `json:"timeout"`
}

type syncResponse struct {
	Status string `json:"status"`
}

func (s *Syncer) sync(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, s.timeout+answerGrace)
	defer cancel()

	timeoutSeconds := max(1, int(s.timeout/time.Second))
	body, err := json.Marshal(syncRequest{Path: s.dbPath, Wait: true, Timeout: timeoutSeconds})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://litestream/sync", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("litestream sync: %s: %s", resp.Status, bytes.TrimSpace(raw))
	}
	var answer syncResponse
	if err := json.Unmarshal(raw, &answer); err != nil {
		return fmt.Errorf("litestream sync: %w", err)
	}
	if answer.Status != "synced" && answer.Status != "no_change" {
		return fmt.Errorf("litestream sync: status %q", answer.Status)
	}
	return nil
}
