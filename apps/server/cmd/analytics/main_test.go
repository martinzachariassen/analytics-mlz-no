package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

func TestParseTime(t *testing.T) {
	day, err := parseTime("2026-11-04")
	if err != nil || !day.Equal(time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("date: %v, %v", day, err)
	}
	ts, err := parseTime("2026-11-04T10:30:00+01:00")
	if err != nil || !ts.Equal(time.Date(2026, 11, 4, 9, 30, 0, 0, time.UTC)) {
		t.Fatalf("rfc3339: %v, %v", ts, err)
	}
	for _, bad := range []string{"", "yesterday", "2026-13-01", "04.11.2026"} {
		if _, err := parseTime(bad); err == nil {
			t.Errorf("parseTime(%q) accepted", bad)
		}
	}
}

func TestCLI(t *testing.T) {
	t.Setenv("DATABASE_PATH", filepath.Join(t.TempDir(), "cli.db"))
	t.Setenv("PUBLIC_URL", "http://localhost:8080")
	createDatabase(t, os.Getenv("DATABASE_PATH"))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	level := new(slog.LevelVar)

	run := func(args ...string) (string, error) {
		t.Helper()
		r, w, _ := os.Pipe()
		stdout := os.Stdout
		os.Stdout = w
		err := run(args, log, level)
		os.Stdout = stdout
		_ = w.Close()
		out, _ := io.ReadAll(r)
		return string(out), err
	}

	if out, err := run("version"); err != nil || !strings.HasPrefix(out, "analytics ") {
		t.Fatalf("version: %q, %v", out, err)
	}
	if _, err := run("bogus"); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("bogus: %v", err)
	}
	if _, err := run("serve", "-h"); err == nil || !strings.Contains(err.Error(), "usage: analytics serve") {
		t.Fatalf("serve -h: %v", err)
	}
	out, err := run("sites", "add", "-domain", "https://www.mlz.no/", "-name", "Blog")
	if err != nil || !strings.Contains(out, "Site ID: ") {
		t.Fatalf("sites add: %q, %v", out, err)
	}
	id := strings.TrimSpace(strings.SplitN(out, "Site ID: ", 2)[1])
	if _, err := run("sites", "add", "-domain", "mlz.no"); err == nil {
		t.Fatal("duplicate domain accepted")
	}
	if _, err := run("sites", "add", "-domain", "not a domain"); err == nil {
		t.Fatal("invalid domain accepted")
	}
	if out, err := run("sites", "list"); err != nil || !strings.Contains(out, id) || !strings.Contains(out, "Blog") {
		t.Fatalf("sites list: %q, %v", out, err)
	}
	if out, err := run("events", "purge", "-site", id, "-from", "2026-11-01", "-to", "2026-11-02"); err != nil || !strings.Contains(out, "Deleted 0 events") {
		t.Fatalf("purge: %q, %v", out, err)
	}
	if _, err := run("events", "purge", "-site", id, "-from", "2026-11-02", "-to", "2026-11-01"); err == nil {
		t.Fatal("reversed purge accepted")
	}
	if _, err := run("events", "purge", "-site", "nope", "-from", "2026-11-01", "-to", "2026-11-02"); err == nil {
		t.Fatal("purge of unknown site accepted")
	}
	if out, err := run("sessions", "revoke"); err != nil || !strings.Contains(out, "Revoked 0 sessions") {
		t.Fatalf("sessions revoke: %q, %v", out, err)
	}
	if _, err := run("sessions", "list"); err == nil {
		t.Fatal("unknown sessions subcommand accepted")
	}
	if out, err := run("db", "check"); err != nil || !strings.HasSuffix(strings.TrimSpace(out), ": ok") {
		t.Fatalf("db check: %q, %v", out, err)
	}
	if _, err := run("db", "check", "-path", filepath.Join(t.TempDir(), "missing.db")); err == nil {
		t.Fatal("db check passed a missing file")
	}
	if _, err := run("db", "strip-salts"); err == nil || !strings.Contains(err.Error(), "-path is required") {
		t.Fatalf("db strip-salts without -path: %v, want it refused", err)
	}
	if out, err := run("db", "strip-salts", "-path", os.Getenv("DATABASE_PATH")); err != nil || !strings.HasSuffix(strings.TrimSpace(out), ": salts removed") {
		t.Fatalf("db strip-salts: %q, %v", out, err)
	}
	if _, err := run("db", "strip-salts", "-path", filepath.Join(t.TempDir(), "missing.db")); err == nil {
		t.Fatal("db strip-salts accepted a missing file")
	}
	if _, err := run("db"); err == nil {
		t.Fatal("db without a subcommand accepted")
	}
	if _, err := run("db", "vacuum"); err == nil {
		t.Fatal("unknown db subcommand accepted")
	}
	if _, err := run("seed", "-reset"); err == nil || !strings.Contains(err.Error(), "DEV_LOGIN") {
		t.Fatalf("seed -reset without DEV_LOGIN: %v", err)
	}
	if _, err := run("seed", "-days", "1", "-scale", "0.05"); err == nil || !strings.Contains(err.Error(), "DEV_LOGIN") {
		t.Fatalf("seed without DEV_LOGIN: %v, want it refused", err)
	}
	if _, err := run("seed", "-public", "-days", "1", "-scale", "0.05"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("seed -public into a database with a real site: %v, want it refused", err)
	}
	if out, err := run("sites", "list"); err != nil || strings.Contains(out, "demo") || strings.Contains(out, "fjordwriting") {
		t.Fatalf("a refused seed added sites: %q, %v", out, err)
	}

	// Two users with a session each: -user signs out only one of them.
	ctx := context.Background()
	st, err := store.Open(ctx, os.Getenv("DATABASE_PATH"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i, login := range []string{"alice", "bob"} {
		u, err := st.LoginUser(ctx, "github", login, login, true, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.CreateSession(ctx, []byte{byte(i)}, u.ID, now, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.Close()
	for _, args := range [][]string{
		{"version", "extra"},
		{"sites", "add", "-domain", "extra.example", "extra"},
		{"sites", "list", "extra"},
		{"events", "purge", "-site", id, "-from", "2026-11-01", "-to", "2026-11-02", "/spam"},
		{"sessions", "revoke", "alice"},
		{"db", "check", "extra.db"},
		{"db", "strip-salts", "extra.db"},
		{"seed", "extra"},
	} {
		if _, err := run(args...); err == nil || !strings.Contains(err.Error(), "unexpected argument") {
			t.Errorf("%v: %v, want an unexpected argument error", args, err)
		}
	}
	// Also proves that the refused `sessions revoke alice` left both sessions alone.
	if out, err := run("sessions", "revoke", "-user", "alice"); err != nil || !strings.Contains(out, "Revoked 1 sessions") {
		t.Fatalf("sessions revoke -user: %q, %v", out, err)
	}
	if out, err := run("sessions", "revoke", "-user", "nobody"); err != nil || !strings.Contains(out, "Revoked 0 sessions") {
		t.Fatalf("sessions revoke -user nobody: %q, %v", out, err)
	}
	if out, err := run("sessions", "revoke"); err != nil || !strings.Contains(out, "Revoked 1 sessions") {
		t.Fatalf("sessions revoke everyone: %q, %v", out, err)
	}

	t.Setenv("DEV_LOGIN", "1")
	if out, err := run("seed", "-days", "2", "-scale", "0.05"); err != nil || strings.Count(out, "over 2 days") != 3 || !strings.Contains(out, "Side Project (demo)") {
		t.Fatalf("seed: %q, %v", out, err)
	}
	if out, err := run("seed", "-days", "2", "-scale", "0.05"); err != nil || !strings.Contains(out, "already has data") {
		t.Fatalf("seed again: %q, %v", out, err)
	}
	if out, err := run("seed", "-reset", "-days", "1", "-scale", "0.05"); err != nil || strings.Count(out, "over 1 days") != 3 {
		t.Fatalf("seed -reset: %q, %v", out, err)
	}
	if out, err := run("sites", "list"); err != nil || !strings.Contains(out, "Fjord Labs Blog (demo)") || !strings.Contains(out, id) {
		t.Fatalf("sites list after seed: %q, %v", out, err)
	}

	devPath := os.Getenv("DATABASE_PATH")
	publicPath := filepath.Join(t.TempDir(), "public.db")
	t.Setenv("DATABASE_PATH", publicPath)
	out, err = run("seed", "-public", "-days", "2", "-scale", "0.05")
	if err != nil || !strings.Contains(out, "Fjord Labs Blog (fjordwriting,") || !strings.Contains(out, "Nordlys Coffee (coffeeroasts,") {
		t.Fatalf("seed -public: %q, %v", out, err)
	}
	if !strings.Contains(out, "over 2 days back and 365 ahead") {
		t.Fatalf("seed -public did not seed a year ahead: %q", out)
	}
	frozen, err := store.OpenImmutable(ctx, publicPath)
	if err != nil {
		t.Fatalf("seed -public left a file DEMO=1 cannot open: %v", err)
	}
	_ = frozen.Close()
	t.Setenv("DATABASE_PATH", devPath)
	if _, err := run("seed", "-public", "-live", "-demo", "127.0.0.1:0"); err == nil || !strings.Contains(err.Error(), "-public") {
		t.Fatalf("seed -public -demo: %v", err)
	}
	if _, err := run("seed", "-public", "-live"); err == nil || !strings.Contains(err.Error(), "-public") {
		t.Fatalf("seed -public -live: %v", err)
	}

	// -live runs until interrupted; here the "interrupt" is a timeout.
	notifyContext = func(parent context.Context, _ ...os.Signal) (context.Context, context.CancelFunc) {
		return context.WithTimeout(parent, 1500*time.Millisecond)
	}
	t.Cleanup(func() { notifyContext = signal.NotifyContext })
	start := time.Now()
	if out, err := run("seed", "-live", "-days", "1", "-scale", "0.05"); err != nil || !strings.Contains(out, "Sending live visits") {
		t.Fatalf("seed -live: %q, %v", out, err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("seed -live did not stop when its context ended")
	}

	if _, err := run("seed", "-demo", "127.0.0.1:0"); err == nil || !strings.Contains(err.Error(), "-live") {
		t.Fatalf("seed -demo without -live: %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	got := make(chan string, 1)
	go func() {
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		for range 50 {
			if resp, err := client.Get("http://" + addr + "/blog"); err == nil {
				_ = resp.Body.Close()
				got <- resp.Header.Get("Location")
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		got <- ""
	}()
	if out, err := run("seed", "-live", "-demo", addr, "-days", "1", "-scale", "0.05"); err != nil || !strings.Contains(out, "Demo site: http://"+addr) {
		t.Fatalf("seed -live -demo: %q, %v", out, err)
	}
	if loc := <-got; !strings.HasPrefix(loc, "?site=") {
		t.Fatalf("demo site redirected to %q, want ?site=<id>", loc)
	}
}

func TestNewLoggerDebugLevel(t *testing.T) {
	var buf bytes.Buffer
	level := new(slog.LevelVar)
	log := newLogger(&buf, level)
	log.Debug("before")
	level.Set(slog.LevelDebug)
	log.Debug("after")

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("want one JSON line, got %q: %v", buf.String(), err)
	}
	if entry["severity"] != "DEBUG" || entry["message"] != "after" {
		t.Fatalf("got %s, want the DEBUG line logged after the level change", buf.String())
	}
}

func TestNewLoggerUsesCloudLoggingFields(t *testing.T) {
	var buf bytes.Buffer
	log := newLogger(&buf, slog.LevelInfo)
	log.Debug("hidden at info")
	log.Info("listening", "addr", ":8080")
	log.Warn("careful")
	log.Error("insert event", "err", "boom")

	want := []struct{ severity, message string }{
		{"INFO", "listening"},
		{"WARNING", "careful"},
		{"ERROR", "insert event"},
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != len(want) {
		t.Fatalf("got %d lines, want %d:\n%s", len(lines), len(want), buf.String())
	}
	for i, line := range lines {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("line %d is not JSON: %v", i, err)
		}
		if entry["severity"] != want[i].severity || entry["message"] != want[i].message {
			t.Errorf("line %d = %s, want severity %q message %q", i, line, want[i].severity, want[i].message)
		}
		if _, ok := entry["level"]; ok {
			t.Errorf("line %d still has a level field: %s", i, line)
		}
		if _, ok := entry["msg"]; ok {
			t.Errorf("line %d still has a msg field: %s", i, line)
		}
	}
}

func TestAdminCommandsNeedAnExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "analytics.db")
	t.Setenv("DATABASE_PATH", path)
	t.Setenv("PUBLIC_URL", "http://localhost:8080")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	level := new(slog.LevelVar)

	for _, args := range [][]string{
		{"sessions", "revoke"},
		{"sessions", "revoke", "-user", "octocat"},
		{"sites", "list"},
		{"sites", "add", "-domain", "example.com"},
		{"events", "purge", "-site", "k3f9c7a2bq4x", "-from", "2026-11-01", "-to", "2026-11-02"},
	} {
		err := run(args, log, level)
		if err == nil || !strings.Contains(err.Error(), "no database at "+path) {
			t.Errorf("%v: %v, want an error naming %s", args, err, path)
		}
	}
	_, err := os.Stat(filepath.Dir(path))
	if !os.IsNotExist(err) {
		t.Fatalf("an admin command created the database folder: %v", err)
	}
}

func createDatabase(t *testing.T, path string) {
	t.Helper()
	st, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
}
