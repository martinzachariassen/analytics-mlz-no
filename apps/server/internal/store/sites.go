package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"
	"time"

	"golang.org/x/net/idna"
	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/text"
)

// Errors returned by the store.
var (
	ErrNotFound       = errors.New("not found")
	ErrDomainTaken    = errors.New("a site with this domain already exists")
	ErrDomainRequired = errors.New("domain is required")
	ErrDomainInvalid  = errors.New("domain must be a hostname such as example.com")
	ErrSiteIDInvalid  = errors.New("site id must be 12 characters from the site id alphabet")
)

// Limits on site fields.
const (
	maxDomainLen = 253
	maxLabelLen  = 63
	maxNameLen   = 100
)

// Site ids: 12 characters from an alphabet without look-alikes (no 0/o, 1/l).
const (
	idAlphabet = "abcdefghijkmnopqrstuvwxyz23456789"
	siteIDLen  = 12
)

// Site is a tracked website.
type Site struct {
	ID        string
	Name      string
	Domain    string
	CreatedAt time.Time
}

// NormalizeDomain turns user input like "https://www.Example.com/" or "ærø.no" into the
// lowercase ASCII hostname ingest compares against ("example.com", "xn--r-1fa8s.no").
// It returns "" for input that is not a hostname.
func NormalizeDomain(in string) string {
	host := strings.ToLower(strings.TrimSpace(in))

	_, afterScheme, hasScheme := strings.Cut(host, "://")
	if hasScheme {
		host = afterScheme
	}

	pathStart := strings.IndexAny(host, "/?#")
	if pathStart >= 0 {
		host = host[:pathStart]
	}

	portStart := strings.LastIndex(host, ":")
	isIPv6 := strings.Contains(host, "]")
	if portStart >= 0 && !isIPv6 {
		host = host[:portStart]
	}

	host = strings.TrimSuffix(host, ".")
	if host == "" {
		return ""
	}

	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return ""
	}
	// ToASCII checks the bidi rule before it maps characters, so it can accept a name whose
	// result it rejects: "ℵ" maps to the Hebrew "א". Checking the result keeps a stored domain
	// one that normalises to itself.
	_, err = idna.Lookup.ToASCII(ascii)
	if err != nil {
		return ""
	}

	// After ToASCII, which turns look-alikes such as a full-width "ｗｗｗ" into a plain "www".
	for strings.HasPrefix(ascii, "www.") {
		ascii = strings.TrimPrefix(ascii, "www.")
	}
	if !validDomain(ascii) {
		return ""
	}
	return ascii
}

// validDomain accepts lowercase ASCII hostnames with at least one dot, plus "localhost" and
// its subdomains for local development. A bare TLD would match every site under it.
func validDomain(domain string) bool {
	if domain == "" || len(domain) > maxDomainLen {
		return false
	}
	for label := range strings.SplitSeq(domain, ".") {
		if !validLabel(label) {
			return false
		}
	}
	if domain == "localhost" || strings.HasSuffix(domain, ".localhost") {
		return true
	}
	return strings.Contains(domain, ".")
}

// validLabel accepts 1 to 63 letters, digits and hyphens that do not start or end with a hyphen.
func validLabel(label string) bool {
	if label == "" || len(label) > maxLabelLen {
		return false
	}
	if label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for i := 0; i < len(label); i++ {
		char := label[i]
		isLetter := char >= 'a' && char <= 'z'
		isDigit := char >= '0' && char <= '9'
		if !isLetter && !isDigit && char != '-' {
			return false
		}
	}
	return true
}

// ValidSiteID reports whether id has the shape of an id this store generates.
func ValidSiteID(id string) bool {
	if len(id) != siteIDLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		if !strings.ContainsRune(idAlphabet, rune(id[i])) {
			return false
		}
	}
	return true
}

// newID draws each character uniformly: bytes that would bias the modulo are redrawn.
func newID(length int) string {
	const unbiasedLimit = 256 - 256%len(idAlphabet)
	out := make([]byte, 0, length)
	buf := make([]byte, 2*length)
	for len(out) < length {
		_, _ = rand.Read(buf) // crypto/rand.Read never returns an error
		for _, randomByte := range buf {
			if int(randomByte) >= unbiasedLimit {
				continue
			}
			out = append(out, idAlphabet[int(randomByte)%len(idAlphabet)])
			if len(out) == length {
				break
			}
		}
	}
	return string(out)
}

func cleanName(name, domain string) string {
	name = strings.TrimSpace(text.Clean(name))
	name = text.Truncate(name, maxNameLen)
	if name == "" {
		return domain
	}
	return name
}

// normalizeInput returns the cleaned name and the normalised domain.
func normalizeInput(name, domain string) (string, string, error) {
	if strings.TrimSpace(domain) == "" {
		return "", "", ErrDomainRequired
	}
	normalized := NormalizeDomain(domain)
	if normalized == "" {
		return "", "", ErrDomainInvalid
	}
	return cleanName(name, normalized), normalized, nil
}

// CreateSite adds a new site and returns it.
func (s *Store) CreateSite(ctx context.Context, name, domain string) (Site, error) {
	return s.CreateSiteWithID(ctx, newID(siteIDLen), name, domain)
}

// CreateSiteWithID adds a new site with a chosen id, which ValidSiteID must accept. The public
// demo uses it so its links stay the same each time it is seeded.
func (s *Store) CreateSiteWithID(ctx context.Context, id, name, domain string) (Site, error) {
	if !ValidSiteID(id) {
		return Site{}, ErrSiteIDInvalid
	}
	name, domain, err := normalizeInput(name, domain)
	if err != nil {
		return Site{}, err
	}

	site := Site{
		ID:        id,
		Name:      name,
		Domain:    domain,
		CreatedAt: time.Now().UTC(),
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO sites (id, name, domain, created_at) VALUES (?, ?, ?, ?)`,
		site.ID, site.Name, site.Domain, site.CreatedAt.UnixMilli())
	if err != nil {
		if isUniqueViolation(err) {
			return Site{}, ErrDomainTaken
		}
		return Site{}, err
	}
	s.sites.clear()
	return site, nil
}

// GetSite returns a site by id. Results, including "not found", are cached briefly.
func (s *Store) GetSite(ctx context.Context, id string) (Site, error) {
	// The cache counts entries, not bytes, so caching a long junk id from a URL
	// would let anyone grow memory by sending many of them.
	if !ValidSiteID(id) {
		return Site{}, ErrNotFound
	}

	now := time.Now()
	cached, found, cachedOK := s.sites.get(id, now)
	if cachedOK && !found {
		return Site{}, ErrNotFound
	}
	if cachedOK {
		return cached, nil
	}

	generation := s.sites.generation()
	site, err := s.getSite(ctx, id)
	switch {
	case err == nil:
		s.sites.put(id, site, true, now, generation)
	case errors.Is(err, ErrNotFound):
		s.sites.put(id, Site{}, false, now, generation)
	}
	return site, err
}

func (s *Store) getSite(ctx context.Context, id string) (Site, error) {
	var site Site
	var created int64
	err := s.lookups.QueryRowContext(ctx,
		`SELECT id, name, domain, created_at FROM sites WHERE id = ?`, id).
		Scan(&site.ID, &site.Name, &site.Domain, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Site{}, ErrNotFound
	}
	if err != nil {
		return Site{}, err
	}
	site.CreatedAt = time.UnixMilli(created).UTC()
	return site, nil
}

// ListSites returns all sites ordered by name.
func (s *Store) ListSites(ctx context.Context) ([]Site, error) {
	rows, err := s.rdb.QueryContext(ctx,
		`SELECT id, name, domain, created_at FROM sites ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var sites []Site
	for rows.Next() {
		var site Site
		var created int64
		if err := rows.Scan(&site.ID, &site.Name, &site.Domain, &created); err != nil {
			return nil, err
		}
		site.CreatedAt = time.UnixMilli(created).UTC()
		sites = append(sites, site)
	}
	return sites, rows.Err()
}

// Activity is when a site's oldest and newest stored events happened, up to now (the public
// demo's file holds a year ahead); both are zero when it has none. It is read fresh on every call, unlike GetSite, so a waiting dashboard sees
// the first event as soon as it is stored.
type Activity struct {
	FirstEvent time.Time
	LastEvent  time.Time
}

// Each bound is a single seek on events_site_ts; SQLite only optimises a MIN or MAX that
// stands alone, hence the two subqueries.
const siteActivitySQL = `SELECT (SELECT MIN(ts) FROM events WHERE site_id = ?1),
	(SELECT MAX(ts) FROM events WHERE site_id = ?1 AND ts <= ?2)`

// The same two seeks per site, correlated, so the site list costs one query.
const allSiteActivitySQL = `SELECT id,
	(SELECT MIN(ts) FROM events WHERE site_id = sites.id),
	(SELECT MAX(ts) FROM events WHERE site_id = sites.id AND ts <= ?1)
	FROM sites`

// SiteActivity returns the site's Activity.
func (s *Store) SiteActivity(ctx context.Context, siteID string) (Activity, error) {
	var first sql.NullInt64
	var last sql.NullInt64
	now := time.Now().UnixMilli()
	err := s.rdb.QueryRowContext(ctx, siteActivitySQL, siteID, now).Scan(&first, &last)
	if err != nil {
		return Activity{}, err
	}
	return toActivity(first, last), nil
}

// AllSiteActivity returns the Activity of every site, keyed by site id.
func (s *Store) AllSiteActivity(ctx context.Context) (map[string]Activity, error) {
	now := time.Now().UnixMilli()
	rows, err := s.rdb.QueryContext(ctx, allSiteActivitySQL, now)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := map[string]Activity{}
	for rows.Next() {
		var id string
		var first sql.NullInt64
		var last sql.NullInt64
		if err := rows.Scan(&id, &first, &last); err != nil {
			return nil, err
		}
		out[id] = toActivity(first, last)
	}
	return out, rows.Err()
}

func toActivity(first, last sql.NullInt64) Activity {
	var activity Activity
	if first.Valid {
		activity.FirstEvent = time.UnixMilli(first.Int64).UTC()
	}
	if last.Valid {
		activity.LastEvent = time.UnixMilli(last.Int64).UTC()
	}
	return activity
}

// SiteUpdate holds the fields UpdateSite changes. A nil field keeps its current value, and so
// does an empty domain. An empty name becomes the domain.
type SiteUpdate struct {
	Name   *string
	Domain *string
}

// UpdateSite changes a site's name, domain or both.
func (s *Store) UpdateSite(ctx context.Context, id string, update SiteUpdate) (Site, error) {
	current, err := s.getSite(ctx, id)
	if err != nil {
		return Site{}, err
	}

	name := current.Name
	if update.Name != nil {
		name = *update.Name
	}
	domain := current.Domain
	if update.Domain != nil && strings.TrimSpace(*update.Domain) != "" {
		domain = *update.Domain
	}

	name, domain, err = normalizeInput(name, domain)
	if err != nil {
		return Site{}, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE sites SET name = ?, domain = ? WHERE id = ?`, name, domain, id)
	if err != nil {
		if isUniqueViolation(err) {
			return Site{}, ErrDomainTaken
		}
		return Site{}, err
	}
	updated, _ := res.RowsAffected()
	if updated == 0 {
		return Site{}, ErrNotFound
	}
	s.sites.clear()
	return s.getSite(ctx, id)
}

// DeleteSite removes a site and all its events. The events go first, in batches: left to the
// cascade, a large site would hold the only writer for seconds and turn new events away.
func (s *Store) DeleteSite(ctx context.Context, id string) error {
	_, err := s.deleteInBatches(ctx,
		`DELETE FROM events WHERE id IN (SELECT id FROM events WHERE site_id = ? LIMIT 5000)`, id)
	if err != nil {
		return err
	}

	res, err := s.db.ExecContext(ctx, `DELETE FROM sites WHERE id = ?`, id)
	if err != nil {
		return err
	}
	s.sites.clear()
	deleted, _ := res.RowsAffected()
	if deleted == 0 {
		return ErrNotFound
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	return sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
