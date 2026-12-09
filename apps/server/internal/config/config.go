// Package config loads server configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config holds all runtime configuration.
type Config struct {
	// Addr is the listen address. Defaults to ":$PORT" or ":8080".
	Addr string
	// DatabasePath is the SQLite file path.
	DatabasePath string
	// GeoIPPath is an optional path to a MaxMind-format country database (e.g. DB-IP Lite).
	GeoIPPath string
	// ProxyHops is the number of trusted reverse proxies in front of the server.
	// 0 uses the TCP remote address; n uses the n-th entry from the right of X-Forwarded-For.
	ProxyHops int
	// RetentionDays deletes events older than this many days. 0 keeps events forever.
	RetentionDays int
	// IngestRate caps accepted POST /api/event requests per second across all clients, to
	// protect the single SQLite writer. 0 disables the global limit.
	IngestRate int
	// MaxDatabaseMB pauses ingestion (503) while the database file is larger than this, so a
	// flood of events cannot fill the disk, or memory on Cloud Run where the disk is in memory.
	// The dashboard keeps working; delete events or raise the limit to resume. 0 disables it.
	MaxDatabaseMB int
	// LitestreamSocket is the control socket of the Litestream process that replicates the
	// database. When set, an accepted event is answered only once it is in the replica.
	// deploy/docker/entrypoint.sh sets it whenever it runs Litestream.
	LitestreamSocket string
	// ReplicaLease makes sure only one instance writes the database and its replica, with a
	// lease next to the replica in Cloud Storage (see internal/lease). It needs a gs:// replica.
	ReplicaLease bool
	// ReplicaURL is Litestream's replica, LITESTREAM_REPLICA_URL. The lease is stored beside it.
	ReplicaURL string
	// ReplicaLeaseOwner identifies this instance in the lease. deploy/docker/entrypoint.sh
	// makes a random one, so `analytics lease acquire` and the server it starts share it.
	ReplicaLeaseOwner string
	// Service and Revision are the Cloud Run service and revision. A newer revision asks the
	// instance holding the lease to hand it over.
	Service  string
	Revision string

	// PublicURL is the URL where users open the dashboard, e.g. https://analytics.example.com.
	// It is used for the OAuth callback and post-login redirect, and https enables Secure cookies.
	PublicURL string
	// GitHub OAuth app credentials and the GitHub usernames allowed to sign in.
	GitHubClientID     string
	GitHubClientSecret string
	AllowedGitHubUsers []string

	// DevLogin signs every visitor in as a local "dev" user without a provider.
	// Only allowed when PUBLIC_URL points to localhost, and not together with GitHub.
	DevLogin bool

	// Demo serves a public, read-only dashboard without sign-in: every request is a fixed
	// "demo" user, nothing can be changed and no events are accepted. Not with any sign-in.
	Demo bool

	// LandingPage presents the project to visitors at /, and lets search engines index it. Off
	// shows a plain sign-in page.
	LandingPage bool
	// DemoURL is where the landing page's "Try the live demo" button goes. Empty hides it.
	DemoURL string
	// TrackerScriptURL and TrackerSiteID make the landing page and the public demo count their
	// own visitors with a tracking script, such as another instance's. Signed-in pages are never
	// tracked. Both empty loads no script.
	TrackerScriptURL string
	TrackerSiteID    string
	// TrackerOrigin is where the dashboard's tracking snippet loads the script from, such as a
	// short host for the same server. Empty uses the address the dashboard is opened on.
	TrackerOrigin string

	// LogLevel is the lowest level that is logged: debug, info (default), warn or error.
	LogLevel slog.Level
}

// GitHubEnabled reports whether GitHub login is configured.
func (c Config) GitHubEnabled() bool { return c.GitHubClientID != "" }

// LogValue implements slog.LogValuer so a logged Config never shows the client secret.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("addr", c.Addr),
		slog.String("database_path", c.DatabasePath),
		slog.String("public_url", c.PublicURL),
		slog.Int("proxy_hops", c.ProxyHops),
		slog.Int("retention_days", c.RetentionDays),
		slog.Int("ingest_rate_limit", c.IngestRate),
		slog.Int("max_database_mb", c.MaxDatabaseMB),
		slog.Bool("replica_sync", c.LitestreamSocket != ""),
		slog.Bool("replica_lease", c.ReplicaLease),
		slog.Bool("github", c.GitHubEnabled()),
		slog.Bool("dev_login", c.DevLogin),
		slog.Bool("demo", c.Demo),
		slog.Bool("landing_page", c.LandingPage),
		slog.String("demo_url", c.DemoURL),
		slog.String("tracker_script_url", c.TrackerScriptURL),
		slog.String("tracker_origin", c.TrackerOrigin),
	)
}

// defaultIngestRateLimit is INGEST_RATE_LIMIT when it is not set, in requests per second.
const defaultIngestRateLimit = 200

// defaultMaxDatabaseMB is MAX_DATABASE_MB when it is not set: 5 GiB.
const defaultMaxDatabaseMB = 5 * 1024

// Load reads configuration from the environment.
func Load() (Config, error) {
	c, err := read()
	if err != nil {
		return c, err
	}
	if err := c.validate(); err != nil {
		return c, err
	}
	return c, nil
}

func read() (Config, error) {
	c := Config{
		Addr:               env("ADDR", ":"+env("PORT", "8080")),
		DatabasePath:       env("DATABASE_PATH", "data/analytics.db"),
		GeoIPPath:          os.Getenv("GEOIP_DB_PATH"),
		PublicURL:          strings.TrimSuffix(env("PUBLIC_URL", "http://localhost:8080"), "/"),
		GitHubClientID:     os.Getenv("GITHUB_CLIENT_ID"),
		GitHubClientSecret: os.Getenv("GITHUB_CLIENT_SECRET"),
		AllowedGitHubUsers: splitList(os.Getenv("ALLOWED_GITHUB_USERS")),
		DemoURL:            os.Getenv("DEMO_URL"),
		TrackerScriptURL:   os.Getenv("TRACKER_SCRIPT_URL"),
		TrackerSiteID:      os.Getenv("TRACKER_SITE_ID"),
		TrackerOrigin:      strings.TrimSuffix(os.Getenv("TRACKER_ORIGIN"), "/"),
		LitestreamSocket:   os.Getenv("LITESTREAM_SOCKET"),
		ReplicaURL:         os.Getenv("LITESTREAM_REPLICA_URL"),
		ReplicaLeaseOwner:  os.Getenv("REPLICA_LEASE_OWNER"),
		Service:            os.Getenv("K_SERVICE"),
		Revision:           os.Getenv("K_REVISION"),
	}
	var err error
	c.ReplicaLease, err = envBool("REPLICA_LEASE")
	if err != nil {
		return c, err
	}
	c.DevLogin, err = envBool("DEV_LOGIN")
	if err != nil {
		return c, err
	}
	c.Demo, err = envBool("DEMO")
	if err != nil {
		return c, err
	}
	c.LandingPage, err = envBool("LANDING_PAGE")
	if err != nil {
		return c, err
	}
	c.LogLevel, err = parseLogLevel(env("LOG_LEVEL", "info"))
	if err != nil {
		return c, err
	}
	c.ProxyHops, err = envInt("PROXY_HOPS", 0)
	if err != nil {
		return c, err
	}
	c.RetentionDays, err = envInt("RETENTION_DAYS", 0)
	if err != nil {
		return c, err
	}
	c.IngestRate, err = envInt("INGEST_RATE_LIMIT", defaultIngestRateLimit)
	if err != nil {
		return c, err
	}
	c.MaxDatabaseMB, err = envInt("MAX_DATABASE_MB", defaultMaxDatabaseMB)
	if err != nil {
		return c, err
	}
	return c, nil
}

func (c Config) validate() error {
	if err := validateOrigin("PUBLIC_URL", c.PublicURL); err != nil {
		return err
	}
	if (c.GitHubClientID == "") != (c.GitHubClientSecret == "") {
		return errors.New("GITHUB_CLIENT_ID and GITHUB_CLIENT_SECRET must be set together")
	}
	if c.GitHubEnabled() && len(c.AllowedGitHubUsers) == 0 {
		return errors.New("ALLOWED_GITHUB_USERS must list at least one GitHub username")
	}
	for _, entry := range c.AllowedGitHubUsers {
		if err := validateAllowedUser(entry); err != nil {
			return err
		}
	}
	// Sessions over plain HTTP would be sent without the Secure flag; only localhost is exempt.
	if c.GitHubEnabled() && strings.HasPrefix(c.PublicURL, "http://") && !isLocalhost(c.PublicURL) {
		return fmt.Errorf("PUBLIC_URL must use https when sign-in is enabled, got %q", c.PublicURL)
	}
	if err := c.validateTracking(); err != nil {
		return err
	}
	if c.Demo && (c.GitHubEnabled() || c.DevLogin) {
		return errors.New("DEMO=1 cannot be combined with GitHub sign-in or DEV_LOGIN=1")
	}
	if c.ReplicaLease && !strings.HasPrefix(c.ReplicaURL, "gs://") {
		return fmt.Errorf("REPLICA_LEASE=1 needs a gs:// LITESTREAM_REPLICA_URL, got %q", c.ReplicaURL)
	}
	if c.ReplicaLease && c.Demo {
		return errors.New("REPLICA_LEASE=1 cannot be combined with DEMO=1, which writes nothing")
	}
	if !c.DevLogin {
		return nil
	}
	if !isLocalhost(c.PublicURL) {
		return fmt.Errorf("DEV_LOGIN=1 requires PUBLIC_URL on localhost, got %q", c.PublicURL)
	}
	if c.GitHubEnabled() {
		return errors.New("DEV_LOGIN=1 cannot be combined with GitHub sign-in")
	}
	return nil
}

// validateTracking checks the landing page and demo settings. The URLs end up in links and in
// the dashboard's Content-Security-Policy, so they must be plain http(s) addresses.
func (c Config) validateTracking() error {
	if c.DemoURL != "" && !isHTTPURL(c.DemoURL) {
		return fmt.Errorf("DEMO_URL must be an absolute http(s) URL, got %q", c.DemoURL)
	}
	if c.TrackerOrigin != "" {
		if !isHTTPURL(c.TrackerOrigin) {
			return fmt.Errorf("TRACKER_ORIGIN must be an absolute http(s) URL, got %q", c.TrackerOrigin)
		}
		if err := validateOrigin("TRACKER_ORIGIN", c.TrackerOrigin); err != nil {
			return err
		}
	}
	if (c.TrackerScriptURL == "") != (c.TrackerSiteID == "") {
		return errors.New("TRACKER_SCRIPT_URL and TRACKER_SITE_ID must be set together")
	}
	if c.TrackerScriptURL != "" && !isHTTPURL(c.TrackerScriptURL) {
		return fmt.Errorf("TRACKER_SCRIPT_URL must be an absolute http(s) URL, got %q", c.TrackerScriptURL)
	}
	return nil
}

func isHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return isPlainHost(u.Host)
}

// isPlainHost reports whether host is a name or address with an optional port. url.Parse lets
// characters such as ; and ' through, which would break out of a Content-Security-Policy.
func isPlainHost(host string) bool {
	for _, r := range host {
		isLetter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		isDigit := r >= '0' && r <= '9'
		if !isLetter && !isDigit && !strings.ContainsRune(".-:[]", r) {
			return false
		}
	}
	return true
}

// TrackerScriptOrigin is the scheme and host of TRACKER_SCRIPT_URL, which the dashboard must be
// allowed to load the script from and send events to. Empty when tracking is off.
func (c Config) TrackerScriptOrigin() string {
	if c.TrackerScriptURL == "" {
		return ""
	}
	u, err := url.Parse(c.TrackerScriptURL)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// validateAllowedUser accepts "login" or "login:id" with a GitHub account id in the form GitHub
// returns it (decimal, no leading zeros), so an entry can never silently fail to match.
func validateAllowedUser(entry string) error {
	login, id, hasID := SplitAllowEntry(entry)
	if login == "" || (hasID && !isCanonicalID(id)) {
		return fmt.Errorf("ALLOWED_GITHUB_USERS entry %q must be a username or username:numeric-id", entry)
	}
	return nil
}

// isCanonicalID reports whether id is a positive decimal int64 without leading zeros or a sign.
func isCanonicalID(id string) bool {
	n, err := strconv.ParseUint(id, 10, 63)
	if err != nil || n == 0 {
		return false
	}
	return strconv.FormatUint(n, 10) == id
}

// validateOrigin requires an absolute origin with no path, query or fragment.
func validateOrigin(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s must be an absolute http(s) URL, got %q", name, raw)
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("%s must be an origin without a path, got %q", name, raw)
	}
	return nil
}

// isLocalhost reports whether rawURL is a plain-HTTP URL on the loopback interface.
func isLocalhost(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "http" {
		return false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

func splitList(list string) []string {
	var items []string
	for _, item := range strings.Split(list, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			items = append(items, item)
		}
	}
	return items
}

func env(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func parseLogLevel(v string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return 0, fmt.Errorf("LOG_LEVEL must be debug, info, warn or error, got %q", v)
}

func envBool(key string) (bool, error) {
	value := os.Getenv(key)
	switch value {
	case "1", "true":
		return true, nil
	case "", "0", "false":
		return false, nil
	}
	return false, fmt.Errorf("%s must be 1, true, 0 or false, got %q", key, value)
}

func envInt(key string, fallback int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer, got %q", key, v)
	}
	return n, nil
}

// SplitAllowEntry splits an ALLOWED_GITHUB_USERS entry, "login" or "login:id", into its parts.
func SplitAllowEntry(entry string) (login, id string, hasID bool) {
	return strings.Cut(entry, ":")
}
