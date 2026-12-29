package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/auth"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/geo"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/ingest"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/replica"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/server"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/web"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 10 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 120 * time.Second
	maxHeaderBytes    = 16 * 1024

	// Cloud Run allows 10 seconds after SIGTERM; the rest is left for the final sync and for
	// releasing the replica lease (finalSyncTimeout, releaseTimeout).
	shutdownTimeout = 4 * time.Second

	// Longer than each caller's own wait, so a slow upload still finishes for later changes.
	replicaSyncTimeout = 5 * time.Second
)

func serve(cfg config.Config, log *slog.Logger) error {
	signalCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, stopServer := context.WithCancelCause(signalCtx)
	defer stopServer(nil)

	// Before the database is opened: opening it runs migrations, which write.
	replicaLease, err := adoptLease(ctx, cfg, log)
	if err != nil {
		return err
	}

	st, openedStore, err := openServeStore(ctx, cfg)
	if err != nil {
		return err
	}
	closeStore := sync.OnceFunc(openedStore)
	defer closeStore()

	locator, err := geo.Open(cfg.GeoIPPath)
	if err != nil {
		return fmt.Errorf("open geoip database: %w", err)
	}
	defer func() { _ = locator.Close() }()
	if !locator.Enabled() {
		log.Warn("GEOIP_DB_PATH not set; country will not be recorded")
	}

	replicaSyncer := newReplicaSyncer(cfg, log)
	authService := newAuthService(cfg, st, replicaSyncer, log)

	if !web.Embedded() {
		log.Info("dashboard not built into this binary; serve apps/web/dist on the same origin as /api, or build with `make embed-web`")
	}

	// The demo's file is immutable: it has no salt to rotate, no sessions and no events to expire.
	maintenanceDone := make(chan struct{})
	if cfg.Demo {
		close(maintenanceDone)
	} else {
		go func() {
			defer close(maintenanceDone)
			maintenanceLoop(ctx, st, cfg.RetentionDays, replicaLease, newMaintenanceSyncer(cfg, log), log)
		}()
	}

	handler := server.New(cfg, st, authService, locator, replicaSyncer, log)
	if replicaLease != nil {
		go watchLease(ctx, replicaLease, stopServer, log)
		handler = replicaLease.Guard(handler)
	}

	srv := newHTTPServer(cfg, handler, log)
	serveErr := listen(srv, cfg, log)
	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	// Restore default signal handling, so a second signal during shutdown ends the process.
	stop()
	drained := shutdown(srv, log)
	<-maintenanceDone
	if replicaLease == nil {
		return nil
	}
	closeStore()
	return finishLease(cfg, replicaLease, drained, log)
}

// listen serves in the background; the channel gets the error that stopped it.
func listen(srv *http.Server, cfg config.Config, log *slog.Logger) <-chan error {
	serveErr := make(chan error, 1)
	go func() {
		log.Info("listening",
			"version", buildVersion(),
			"addr", cfg.Addr,
			"db", cfg.DatabasePath,
			"log_level", severity(cfg.LogLevel),
			"config", cfg,
		)
		serveErr <- srv.ListenAndServe()
	}()
	return serveErr
}

func newHTTPServer(cfg config.Config, handler http.Handler, log *slog.Logger) *http.Server {
	return &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
}

// openServeStore opens the database for serve. The public demo only reads, so it opens its file
// immutable: the year of seeded traffic stays as it was written.
func openServeStore(ctx context.Context, cfg config.Config) (*store.Store, func(), error) {
	if !cfg.Demo {
		return openStore(ctx, cfg)
	}

	st, err := store.OpenImmutable(ctx, cfg.DatabasePath)
	if err != nil {
		return nil, nil, fmt.Errorf("open the demo database (make it with `analytics seed -public`): %w", err)
	}
	closeStore := func() {
		_ = st.Close()
	}
	return st, closeStore, nil
}

// shutdown reports whether every running request finished. srv.Close does not wait for the
// ones that did not, so they may still write.
func shutdown(srv *http.Server, log *slog.Logger) bool {
	log.Info("shutting down")

	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	err := srv.Shutdown(ctx)
	if err != nil {
		log.Warn("shutdown timed out; closing open connections", "err", err)
		_ = srv.Close()
		return false
	}
	return true
}

// newReplicaSyncer returns the Syncer every request's change waits for, shared so that changes arriving
// together share one sync. It is nil without Litestream: a nil *replica.Syncer in the interface
// would not compare equal to nil.
func newReplicaSyncer(cfg config.Config, log *slog.Logger) ingest.Replica {
	if cfg.LitestreamSocket == "" {
		return nil
	}
	syncer, err := replica.New(cfg.LitestreamSocket, cfg.DatabasePath, replicaSyncTimeout, log)
	if err != nil {
		log.Error("replica sync disabled", "err", err)
		return nil
	}
	return syncer
}

// newMaintenanceSyncer returns a Syncer of maintenance's own, which logs nothing: a failed
// maintenance sync is expected on Cloud Run, and waitForReplica logs it as a warning, while the
// shared Syncer logs its failures as errors.
func newMaintenanceSyncer(cfg config.Config, log *slog.Logger) ingest.Replica {
	if cfg.LitestreamSocket == "" {
		return nil
	}
	silent := slog.New(slog.DiscardHandler)
	syncer, err := replica.New(cfg.LitestreamSocket, cfg.DatabasePath, maintenanceSyncTimeout, silent)
	if err != nil {
		log.Error("replica sync after maintenance disabled", "err", err)
		return nil
	}
	return syncer
}

func newAuthService(cfg config.Config, st *store.Store, rep ingest.Replica, log *slog.Logger) *auth.Service {
	service := &auth.Service{
		Store:         st,
		Replica:       rep,
		Allowed:       cfg.AllowedGitHubUsers,
		PublicURL:     cfg.PublicURL,
		DemoURL:       cfg.DemoURL,
		TrackerOrigin: cfg.TrackerOrigin,
		Tracking:      auth.Tracking{Script: cfg.TrackerScriptURL, Site: cfg.TrackerSiteID},
		Log:           log,
	}

	switch {
	case cfg.Demo:
		service.Demo = true
		log.Info("DEMO=1: a public, read-only dashboard without sign-in", "public_url", cfg.PublicURL)
	case cfg.DevLogin:
		// config.Load only allows this on localhost; LoopbackOnly keeps the LAN out too.
		service.Provider = auth.Dev{}
		service.Allowed = []string{auth.DevEntry}
		service.LoopbackOnly = true
		log.Warn("DEV_LOGIN=1: everyone who opens the dashboard is signed in as \"dev\"; local development only",
			"public_url", cfg.PublicURL)
	case cfg.GitHubEnabled():
		service.Provider = &auth.GitHub{
			ClientID:     cfg.GitHubClientID,
			ClientSecret: cfg.GitHubClientSecret,
		}
		log.Info("github sign-in enabled",
			"allowed", cfg.AllowedGitHubUsers,
			"callback", cfg.PublicURL+"/api/auth/github/callback")
	default:
		log.Warn("GITHUB_CLIENT_ID not set; dashboard sign-in is disabled")
	}

	return service
}
