package server

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// sizeGuard reports whether the database is over its size limit. The size is read at most
// once per interval, inline on the request that notices the value is stale, so there is no
// background goroutine and a flood of requests costs one cheap PRAGMA per interval.
type sizeGuard struct {
	size     func(context.Context) (int64, error)
	max      int64
	interval time.Duration
	log      *slog.Logger

	mu      sync.Mutex
	checked time.Time
	over    bool
}

// sizeCheckTimeout bounds one read of the database size.
const sizeCheckTimeout = time.Second

// Paused reports whether ingestion should pause because the database is over its limit.
func (g *sizeGuard) Paused() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if now.Sub(g.checked) < g.interval {
		return g.over
	}
	g.checked = now
	g.check()
	return g.over
}

// check reads the size and updates over, logging only when it changes. On an error the last
// known state is kept. The caller holds mu.
func (g *sizeGuard) check() {
	ctx, cancel := context.WithTimeout(context.Background(), sizeCheckTimeout)
	size, err := g.size(ctx)
	cancel()
	if err != nil {
		g.log.Error("database size check", "err", err)
		return
	}
	over := size > g.max
	if over && !g.over {
		g.log.Error("database is over MAX_DATABASE_MB; ingestion paused", "bytes", size, "max_bytes", g.max)
	}
	if !over && g.over {
		g.log.Info("database is under MAX_DATABASE_MB again; ingestion resumed", "bytes", size)
	}
	g.over = over
}
