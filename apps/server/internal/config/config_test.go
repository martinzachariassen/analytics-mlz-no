package config

import (
	"log/slog"
	"strings"
	"testing"
)

func TestDevLogin(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{"localhost", map[string]string{"PUBLIC_URL": "http://localhost:5173"}, ""},
		{"loopback ip", map[string]string{"PUBLIC_URL": "http://127.0.0.1:8080"}, ""},
		{"public host", map[string]string{"PUBLIC_URL": "https://t.example.com"}, "requires PUBLIC_URL on localhost"},
		{"https localhost", map[string]string{"PUBLIC_URL": "https://localhost"}, "requires PUBLIC_URL on localhost"},
		{"localhost lookalike", map[string]string{"PUBLIC_URL": "http://localhost.example.com"}, "requires PUBLIC_URL on localhost"},
		{"with github", map[string]string{
			"PUBLIC_URL": "http://localhost:8080", "GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "s", "ALLOWED_GITHUB_USERS": "me",
		}, "cannot be combined"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, k := range []string{"GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET", "ALLOWED_GITHUB_USERS"} {
				t.Setenv(k, "")
			}
			t.Setenv("DEV_LOGIN", "1")
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			cfg, err := Load()
			if c.wantErr == "" {
				if err != nil || !cfg.DevLogin {
					t.Fatalf("Load() = %+v, %v", cfg.DevLogin, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("Load() error = %v, want %q", err, c.wantErr)
			}
		})
	}
}

func TestDemo(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{"alone", nil, ""},
		{"public host", map[string]string{"PUBLIC_URL": "https://demo.example.com"}, ""},
		{"with dev login", map[string]string{"DEV_LOGIN": "1"}, "cannot be combined"},
		{"with github", map[string]string{
			"PUBLIC_URL": "https://demo.example.com", "GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "s", "ALLOWED_GITHUB_USERS": "me",
		}, "cannot be combined"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, k := range []string{"GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET", "ALLOWED_GITHUB_USERS", "DEV_LOGIN", "PUBLIC_URL"} {
				t.Setenv(k, "")
			}
			t.Setenv("DEMO", "1")
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			cfg, err := Load()
			if c.wantErr == "" {
				if err != nil || !cfg.Demo {
					t.Fatalf("Load() = %+v, %v", cfg.Demo, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("Load() error = %v, want %q", err, c.wantErr)
			}
		})
	}
}

func TestTracking(t *testing.T) {
	cases := []struct {
		name       string
		env        map[string]string
		wantErr    string
		wantOrigin string
	}{
		{"off", nil, "", ""},
		{"on", map[string]string{"TRACKER_SCRIPT_URL": "https://t.example.com/api/script.js", "TRACKER_SITE_ID": "abcdefghijkm"}, "", "https://t.example.com"},
		{"local", map[string]string{"TRACKER_SCRIPT_URL": "http://127.0.0.1:8080/api/script.js", "TRACKER_SITE_ID": "abcdefghijkm"}, "", "http://127.0.0.1:8080"},
		{"script alone", map[string]string{"TRACKER_SCRIPT_URL": "https://t.example.com/api/script.js"}, "set together", ""},
		{"site alone", map[string]string{"TRACKER_SITE_ID": "abcdefghijkm"}, "set together", ""},
		{"script not a URL", map[string]string{"TRACKER_SCRIPT_URL": "javascript:alert(1)", "TRACKER_SITE_ID": "abcdefghijkm"}, "TRACKER_SCRIPT_URL must be", ""},
		{"script host breaks a policy", map[string]string{"TRACKER_SCRIPT_URL": "https://t.example.com;script-src*/x.js", "TRACKER_SITE_ID": "abcdefghijkm"}, "TRACKER_SCRIPT_URL must be", ""},
		{"snippet origin", map[string]string{"TRACKER_ORIGIN": "https://t.example.com/"}, "", ""},
		{"snippet origin not a URL", map[string]string{"TRACKER_ORIGIN": "t.example.com"}, "TRACKER_ORIGIN must be an absolute", ""},
		{"snippet origin with a path", map[string]string{"TRACKER_ORIGIN": "https://t.example.com/api/script.js"}, "TRACKER_ORIGIN must be an origin", ""},
		{"snippet origin breaks out of the tag", map[string]string{"TRACKER_ORIGIN": `https://t.example.com"onload="x`}, "TRACKER_ORIGIN must be", ""},
		{"demo url", map[string]string{"DEMO_URL": "https://demo.example.com"}, "", ""},
		{"demo url not a URL", map[string]string{"DEMO_URL": "demo.example.com"}, "DEMO_URL must be", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, k := range []string{"DEMO_URL", "TRACKER_SCRIPT_URL", "TRACKER_SITE_ID", "TRACKER_ORIGIN"} {
				t.Setenv(k, "")
			}
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			cfg, err := Load()
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("Load() error = %v", err)
				}
				if got := cfg.TrackerScriptOrigin(); got != c.wantOrigin {
					t.Errorf("TrackerScriptOrigin() = %q, want %q", got, c.wantOrigin)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("Load() error = %v, want %q", err, c.wantErr)
			}
		})
	}
}

func TestOnOffSettings(t *testing.T) {
	for _, key := range []string{"DEMO", "DEV_LOGIN", "LANDING_PAGE"} {
		for value, want := range map[string]bool{"": false, "0": false, "false": false, "1": true, "true": true} {
			t.Run(key+"="+value, func(t *testing.T) {
				t.Setenv("DEMO", "")
				t.Setenv("DEV_LOGIN", "")
				t.Setenv(key, value)
				cfg, err := Load()
				if err != nil {
					t.Fatal(err)
				}
				if got := cfg.Demo || cfg.DevLogin || cfg.LandingPage; got != want {
					t.Errorf("on = %v, want %v", got, want)
				}
			})
		}
		for _, value := range []string{"yes", "on", "2", " "} {
			t.Run(key+"="+value, func(t *testing.T) {
				t.Setenv(key, value)
				_, err := Load()
				if err == nil || !strings.Contains(err.Error(), key+" must be 1, true, 0 or false") {
					t.Errorf("Load() error = %v", err)
				}
			})
		}
	}
}

func TestMaxDatabaseMB(t *testing.T) {
	for value, want := range map[string]int{"": 5120, "0": 0, "200": 200} {
		t.Setenv("MAX_DATABASE_MB", value)
		cfg, err := Load()
		if err != nil || cfg.MaxDatabaseMB != want {
			t.Errorf("MAX_DATABASE_MB=%q: %d, %v, want %d", value, cfg.MaxDatabaseMB, err, want)
		}
	}
}

func TestValidation(t *testing.T) {
	cases := map[string]struct {
		env     map[string]string
		wantErr string
	}{
		"defaults":                 {nil, ""},
		"negative hops":            {map[string]string{"PROXY_HOPS": "-1"}, "PROXY_HOPS"},
		"non-numeric rate":         {map[string]string{"INGEST_RATE_LIMIT": "lots"}, "INGEST_RATE_LIMIT"},
		"client id alone":          {map[string]string{"GITHUB_CLIENT_ID": "id"}, "must be set together"},
		"secret alone":             {map[string]string{"GITHUB_CLIENT_SECRET": "s"}, "must be set together"},
		"empty allowlist":          {map[string]string{"GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "s"}, "ALLOWED_GITHUB_USERS"},
		"allowlist id not numeric": {map[string]string{"GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "s", "ALLOWED_GITHUB_USERS": "me:abc"}, "username:numeric-id"},
		"allowlist id empty":       {map[string]string{"GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "s", "ALLOWED_GITHUB_USERS": "me:"}, "username:numeric-id"},
		"allowlist id zero-padded": {map[string]string{"GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "s", "ALLOWED_GITHUB_USERS": "me:0123"}, "username:numeric-id"},
		"allowlist id signed":      {map[string]string{"GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "s", "ALLOWED_GITHUB_USERS": "me:+123"}, "username:numeric-id"},
		"allowlist with id ok":     {map[string]string{"GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "s", "ALLOWED_GITHUB_USERS": "me:123,you"}, ""},
		"relative url":             {map[string]string{"PUBLIC_URL": "analytics.example.com"}, "absolute http(s) URL"},
		"url with path":            {map[string]string{"PUBLIC_URL": "https://example.com/stats"}, "without a path"},
		"url with query":           {map[string]string{"PUBLIC_URL": "https://example.com/?x"}, "without a path"},
		"trailing slash ok":        {map[string]string{"PUBLIC_URL": "https://example.com/"}, ""},
		"http on lan, no ui":       {map[string]string{"PUBLIC_URL": "http://stats.lan"}, ""},
		"http on lan, login":       {map[string]string{"PUBLIC_URL": "http://stats.lan", "GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "s", "ALLOWED_GITHUB_USERS": "me"}, "must use https"},
		"http localhost ok":        {map[string]string{"PUBLIC_URL": "http://localhost:5173", "GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "s", "ALLOWED_GITHUB_USERS": "me"}, ""},

		"lease without replica": {map[string]string{"REPLICA_LEASE": "1"}, "needs a gs://"},
		"lease on s3":           {map[string]string{"REPLICA_LEASE": "1", "LITESTREAM_REPLICA_URL": "s3://bucket/db"}, "needs a gs://"},
		"lease on gcs ok":       {map[string]string{"REPLICA_LEASE": "1", "LITESTREAM_REPLICA_URL": "gs://bucket/db"}, ""},
		"lease not a bool":      {map[string]string{"REPLICA_LEASE": "yes"}, "REPLICA_LEASE must be 1"},
		"lease in the demo":     {map[string]string{"REPLICA_LEASE": "1", "LITESTREAM_REPLICA_URL": "gs://bucket/db", "DEMO": "1"}, "DEMO=1"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			for _, k := range []string{"GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET", "ALLOWED_GITHUB_USERS", "DEV_LOGIN", "PUBLIC_URL", "PROXY_HOPS", "INGEST_RATE_LIMIT", "DEMO", "REPLICA_LEASE", "LITESTREAM_REPLICA_URL"} {
				t.Setenv(k, "")
			}
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			_, err := Load()
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("Load() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("Load() error = %v, want %q", err, c.wantErr)
			}
		})
	}
}

func TestLogValueHidesSecret(t *testing.T) {
	c := Config{GitHubClientID: "id", GitHubClientSecret: "hunter2", PublicURL: "https://x"}
	if s := c.LogValue().String(); strings.Contains(s, "hunter2") || !strings.Contains(s, "github=true") {
		t.Fatalf("LogValue = %s", s)
	}
}

func TestLogLevel(t *testing.T) {
	cases := map[string]struct {
		want    slog.Level
		wantErr bool
	}{
		"":        {slog.LevelInfo, false},
		"debug":   {slog.LevelDebug, false},
		"INFO":    {slog.LevelInfo, false},
		"warning": {slog.LevelWarn, false},
		"error":   {slog.LevelError, false},
		"verbose": {0, true},
	}
	for v, c := range cases {
		t.Run(v, func(t *testing.T) {
			t.Setenv("LOG_LEVEL", v)
			cfg, err := Load()
			if c.wantErr {
				if err == nil || !strings.Contains(err.Error(), "LOG_LEVEL") {
					t.Fatalf("Load() error = %v, want a LOG_LEVEL error", err)
				}
				return
			}
			if err != nil || cfg.LogLevel != c.want {
				t.Fatalf("Load() = %v, %v; want %v", cfg.LogLevel, err, c.want)
			}
		})
	}
}
