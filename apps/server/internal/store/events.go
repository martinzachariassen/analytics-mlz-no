package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"errors"
	"time"
)

// SessionTimeout is the inactivity window after which a visitor starts a new session.
const SessionTimeout = 30 * time.Minute

// saltLen is the size of a daily salt in bytes.
const saltLen = 32

// Event is a single tracked page view or custom event.
type Event struct {
	SiteID       string
	Time         time.Time
	Type         string // "pageview" or "event"
	Name         string
	Hostname     string
	Path         string
	ReferrerHost string
	UTMSource    string
	UTMMedium    string
	UTMCampaign  string
	Country      string
	Browser      string
	OS           string
	Device       string
	VisitorID    int64
	Props        map[string]string
}

// InsertEvent stores an event. The session id is assigned automatically: the visitor's
// most recent session is reused if it had activity within SessionTimeout.
func (s *Store) InsertEvent(ctx context.Context, e Event) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	ts := e.Time.UnixMilli()

	sessionID, err := sessionFor(ctx, tx, e.SiteID, e.VisitorID, ts)
	if err != nil {
		return err
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO events (site_id, ts, type, name, hostname, path, referrer_host,
		    utm_source, utm_medium, utm_campaign, country, browser, os, device,
		    visitor_id, session_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.SiteID, ts, e.Type, e.Name, e.Hostname, e.Path, e.ReferrerHost,
		e.UTMSource, e.UTMMedium, e.UTMCampaign, e.Country, e.Browser, e.OS, e.Device,
		e.VisitorID, sessionID)
	if err != nil {
		return err
	}

	if len(e.Props) > 0 {
		eventID, err := res.LastInsertId()
		if err != nil {
			return err
		}
		err = insertProps(ctx, tx, eventID, e.Props)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

// sessionFor returns the visitor's session that was active within SessionTimeout before ts,
// or a new random session id.
func sessionFor(ctx context.Context, tx *sql.Tx, siteID string, visitorID int64, ts int64) (int64, error) {
	var sessionID int64
	err := tx.QueryRowContext(ctx,
		`SELECT session_id FROM events
		 WHERE site_id = ? AND visitor_id = ? AND ts >= ?
		 ORDER BY ts DESC LIMIT 1`,
		siteID, visitorID, ts-SessionTimeout.Milliseconds()).Scan(&sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return randomInt63(), nil
	}
	if err != nil {
		return 0, err
	}
	return sessionID, nil
}

func insertProps(ctx context.Context, tx *sql.Tx, eventID int64, props map[string]string) error {
	for key, value := range props {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO event_props (event_id, key, value) VALUES (?, ?, ?)`,
			eventID, key, value)
		if err != nil {
			return err
		}
	}
	return nil
}

// DeleteEventsBefore removes events older than t in batches and returns the number deleted.
func (s *Store) DeleteEventsBefore(ctx context.Context, t time.Time) (int64, error) {
	return s.deleteInBatches(ctx,
		`DELETE FROM events WHERE id IN (SELECT id FROM events WHERE ts < ? LIMIT 5000)`,
		t.UnixMilli())
}

// PurgeFilter selects events to delete with PurgeEvents. Path is optional (exact match).
type PurgeFilter struct {
	SiteID string
	From   time.Time // inclusive
	To     time.Time // exclusive
	Path   string
}

// PurgeEvents deletes the events matching f in batches and returns the number deleted.
// It is meant for cleaning up spam after the fact. Sessions are derived from events, so
// nothing else needs updating; event props cascade.
func (s *Store) PurgeEvents(ctx context.Context, f PurgeFilter) (int64, error) {
	where := `site_id = ? AND ts >= ? AND ts < ?`
	args := []any{f.SiteID, f.From.UnixMilli(), f.To.UnixMilli()}
	if f.Path != "" {
		where += ` AND path = ?`
		args = append(args, f.Path)
	}

	query := `DELETE FROM events WHERE id IN (SELECT id FROM events WHERE ` + where + ` LIMIT 5000)`
	return s.deleteInBatches(ctx, query, args...)
}

// deleteInBatches repeats a DELETE that removes one batch until it deletes nothing, and
// returns the number deleted.
func (s *Store) deleteInBatches(ctx context.Context, query string, args ...any) (int64, error) {
	var total int64
	for {
		res, err := s.db.ExecContext(ctx, query, args...)
		if err != nil {
			return total, err
		}
		deleted, _ := res.RowsAffected()
		total += deleted
		if deleted == 0 {
			return total, nil
		}
	}
}

// SaltForDay returns the salt for day (YYYY-MM-DD), creating it if needed,
// and deletes salts for all other days. The salt never moves back a day:
// when the next day's salt is already stored, it returns that one instead.
func (s *Store) SaltForDay(ctx context.Context, day string) ([]byte, error) {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return nil, err
	}
	nextDay := date.AddDate(0, 0, 1).Format(time.DateOnly)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var nextDayStored bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM salts WHERE day = ?)`, nextDay).Scan(&nextDayStored)
	if err != nil {
		return nil, err
	}
	// A caller that read the clock just before midnight can get here after
	// another one rotated to the new day. Creating yesterday's salt again would
	// delete today's and give every visitor of today a second id. A salt from
	// further ahead was made while the clock was wrong; keeping it would link
	// visitors across every day until then.
	if nextDayStored {
		day = nextDay
	}

	fresh := make([]byte, saltLen)
	_, _ = rand.Read(fresh)

	_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO salts (day, salt) VALUES (?, ?)`, day, fresh)
	if err != nil {
		return nil, err
	}

	_, err = tx.ExecContext(ctx, `DELETE FROM salts WHERE day <> ?`, day)
	if err != nil {
		return nil, err
	}

	var salt []byte
	err = tx.QueryRowContext(ctx, `SELECT salt FROM salts WHERE day = ?`, day).Scan(&salt)
	if err != nil {
		return nil, err
	}
	return salt, tx.Commit()
}

func randomInt63() int64 {
	var randomBytes [8]byte
	_, _ = rand.Read(randomBytes[:])
	return int64(binary.BigEndian.Uint64(randomBytes[:]) >> 1)
}
