package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ErrIdentityConflict is returned when a login name is already bound to a
// different account at the provider (e.g. a GitHub username that was released
// and re-registered by someone else).
var ErrIdentityConflict = errors.New("login is bound to a different account")

// ErrNotBound is returned when an account has not signed in before and the caller did not
// allow creating the user.
var ErrNotBound = errors.New("account has not signed in before")

// User is a dashboard user.
type User struct {
	ID         int64
	Provider   string
	ProviderID string
	Login      string
}

// LoginUser records a successful sign-in from an identity provider and returns the user.
//
// Users are identified by their stable provider id, and the login name is bound to it on first
// sign-in: the same login with another id fails with ErrIdentityConflict, and a first sign-in
// fails with ErrNotBound unless create is set, so nobody claims an unused login by name alone.
// A known user who signs in under a new login (a rename at the provider) needs create too:
// otherwise a former user could rename onto a login the allowlist names without an id.
func (s *Store) LoginUser(ctx context.Context, provider, providerID, login string, create bool, now time.Time) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	user, err := scanUser(tx.QueryRowContext(ctx,
		`SELECT id, provider, provider_id, login FROM users WHERE provider = ? AND provider_id = ?`,
		provider, providerID))
	switch {
	case err == nil:
		user, err = signInKnownUser(ctx, tx, user, login, create, now)
	case errors.Is(err, ErrNotFound):
		user, err = signInNewUser(ctx, tx, provider, providerID, login, create, now)
	}
	if err != nil {
		return User{}, err
	}
	return user, tx.Commit()
}

// signInKnownUser updates the stored login, which follows renames at the provider. A rename
// fails with ErrNotBound unless create is set.
func signInKnownUser(ctx context.Context, tx *sql.Tx, user User, login string, create bool, now time.Time) (User, error) {
	renamed := !strings.EqualFold(user.Login, login)
	if renamed && !create {
		return User{}, ErrNotBound
	}

	var other int64
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM users WHERE provider = ? AND login = ? AND id <> ?`, user.Provider, login, user.ID).Scan(&other)
	if err == nil {
		return User{}, ErrIdentityConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return User{}, err
	}

	_, err = tx.ExecContext(ctx,
		`UPDATE users SET login = ?, last_login_at = ? WHERE id = ?`, login, now.UnixMilli(), user.ID)
	if err != nil {
		return User{}, err
	}
	user.Login = login
	return user, nil
}

// signInNewUser creates the user, or fails with ErrNotBound when create is false.
func signInNewUser(ctx context.Context, tx *sql.Tx, provider, providerID, login string, create bool, now time.Time) (User, error) {
	err := loginUnclaimed(ctx, tx, provider, login)
	if err != nil {
		return User{}, err
	}
	if !create {
		return User{}, ErrNotBound
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO users (provider, provider_id, login, created_at, last_login_at) VALUES (?, ?, ?, ?, ?)`,
		provider, providerID, login, now.UnixMilli(), now.UnixMilli())
	if err != nil {
		return User{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, err
	}
	return User{ID: id, Provider: provider, ProviderID: providerID, Login: login}, nil
}

// loginUnclaimed returns ErrIdentityConflict when a user with the login already exists.
func loginUnclaimed(ctx context.Context, tx *sql.Tx, provider, login string) error {
	var existing int64
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM users WHERE provider = ? AND login = ?`, provider, login).Scan(&existing)
	if err == nil {
		return ErrIdentityConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func scanUser(row *sql.Row) (User, error) {
	var user User
	err := row.Scan(&user.ID, &user.Provider, &user.ProviderID, &user.Login)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return user, err
}

// Session is when a sign-in started and when it expires.
type Session struct {
	Created time.Time
	Expires time.Time
}

// CreateSession stores a session token hash for the user.
func (s *Store) CreateSession(ctx context.Context, tokenHash []byte, userID int64, created, expires time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		tokenHash, userID, created.UnixMilli(), expires.UnixMilli())
	return err
}

// UserBySession returns the user owning an unexpired session, and the session.
func (s *Store) UserBySession(ctx context.Context, tokenHash []byte, now time.Time) (User, Session, error) {
	var user User
	var created int64
	var expires int64
	err := s.lookups.QueryRowContext(ctx,
		`SELECT u.id, u.provider, u.provider_id, u.login, s.created_at, s.expires_at FROM sessions s
		 JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash, now.UnixMilli()).
		Scan(&user.ID, &user.Provider, &user.ProviderID, &user.Login, &created, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, Session{}, ErrNotFound
	}
	if err != nil {
		return User{}, Session{}, err
	}
	session := Session{
		Created: time.UnixMilli(created).UTC(),
		Expires: time.UnixMilli(expires).UTC(),
	}
	return user, session, nil
}

// DeleteSession removes a session (logout).
func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// ExtendSession moves a session's expiry forward (sliding renewal).
func (s *Store) ExtendSession(ctx context.Context, tokenHash []byte, expires time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET expires_at = ? WHERE token_hash = ?`, expires.UnixMilli(), tokenHash)
	return err
}

// DeleteUserSessions signs a user out everywhere.
func (s *Store) DeleteUserSessions(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	return err
}

// RevokeSessions deletes sessions: all of them when login is empty, otherwise those of the
// user with that login (case-insensitive). It returns the number deleted.
func (s *Store) RevokeSessions(ctx context.Context, login string) (int64, error) {
	if login == "" {
		res, err := s.db.ExecContext(ctx, `DELETE FROM sessions`)
		if err != nil {
			return 0, err
		}
		return res.RowsAffected()
	}

	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id IN (SELECT id FROM users WHERE login = ?)`, login)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteExpiredSessions removes sessions that expired before now.
func (s *Store) DeleteExpiredSessions(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.UnixMilli())
	return err
}
