package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go: cross-compiles to ARM without a C toolchain
)

const schemaVersion = 1

const schema = `
CREATE TABLE users (
	id            INTEGER PRIMARY KEY,
	username      TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	recovery_hash TEXT NOT NULL,
	created_at    INTEGER NOT NULL
);
CREATE TABLE sessions (
	token_hash TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	expires_at INTEGER NOT NULL
);
CREATE TABLE pairing_codes (
	code_hash  TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	expires_at INTEGER NOT NULL
);
CREATE TABLE devices (
	id         INTEGER PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	name       TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	created_at INTEGER NOT NULL,
	last_seen  INTEGER,
	revoked_at INTEGER
);
CREATE INDEX devices_by_user ON devices(user_id);
`

type SQLite struct{ db *sql.DB }

// OpenSQLite opens (and creates, if new) the database file at path.
func OpenSQLite(ctx context.Context, path string) (*SQLite, error) {
	dsn := "file:" + url.PathEscape(path) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer at a time is plenty here and avoids lock errors
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		db.Close()
		return nil, err
	}
	switch version {
	case 0:
		if _, err := db.ExecContext(ctx, schema+fmt.Sprintf("PRAGMA user_version = %d;", schemaVersion)); err != nil {
			db.Close()
			return nil, fmt.Errorf("creating schema: %w", err)
		}
	case schemaVersion:
	default:
		db.Close()
		return nil, fmt.Errorf("database is at schema version %d, this server knows version %d", version, schemaVersion)
	}
	return &SQLite{db: db}, nil
}

func (s *SQLite) Close() error { return s.db.Close() }

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func (s *SQLite) CreateUser(ctx context.Context, username, passwordHash, recoveryHash string, now time.Time) (User, error) {
	res, err := s.db.ExecContext(ctx, "INSERT INTO users (username, password_hash, recovery_hash, created_at) VALUES (?, ?, ?, ?)",
		username, passwordHash, recoveryHash, now.Unix())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return User{}, ErrUsernameTaken
		}
		return User{}, err
	}
	id, _ := res.LastInsertId()
	return User{ID: id, Username: username, PasswordHash: passwordHash, RecoveryHash: recoveryHash, CreatedAt: now}, nil
}

const userColumns = "u.id, u.username, u.password_hash, u.recovery_hash, u.created_at"

func scanUser(row *sql.Row) (User, error) {
	var u User
	var created int64
	if err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.RecoveryHash, &created); err != nil {
		return User{}, notFound(err)
	}
	u.CreatedAt = time.Unix(created, 0)
	return u, nil
}

func (s *SQLite) UserByUsername(ctx context.Context, username string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users u WHERE u.username = ?", username))
}

func (s *SQLite) UpdateCredentials(ctx context.Context, userID int64, passwordHash, recoveryHash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE users SET password_hash = ?, recovery_hash = ? WHERE id = ?", passwordHash, recoveryHash, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ?", userID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLite) CreateSession(ctx context.Context, tokenHash string, userID int64, expires time.Time) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)", tokenHash, userID, expires.Unix())
	return err
}

func (s *SQLite) SessionUser(ctx context.Context, tokenHash string, now time.Time) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx,
		"SELECT "+userColumns+" FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ? AND s.expires_at > ?", tokenHash, now.Unix()))
}

func (s *SQLite) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", tokenHash)
	return err
}

func (s *SQLite) CreatePairingCode(ctx context.Context, codeHash string, userID int64, expires time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM pairing_codes WHERE user_id = ?", userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO pairing_codes (code_hash, user_id, expires_at) VALUES (?, ?, ?)", codeHash, userID, expires.Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLite) PairDevice(ctx context.Context, codeHash, name, tokenHash string, now time.Time) (Device, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Device{}, err
	}
	defer tx.Rollback()
	var userID int64
	err = tx.QueryRowContext(ctx, "DELETE FROM pairing_codes WHERE code_hash = ? AND expires_at > ? RETURNING user_id", codeHash, now.Unix()).Scan(&userID)
	if err != nil {
		return Device{}, notFound(err)
	}
	var active int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM devices WHERE user_id = ? AND revoked_at IS NULL", userID).Scan(&active); err != nil {
		return Device{}, err
	}
	if active >= MaxDevicesPerUser {
		return Device{}, ErrTooManyDevices // the rollback keeps the code usable after a device is removed
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO devices (user_id, name, token_hash, created_at) VALUES (?, ?, ?, ?)", userID, name, tokenHash, now.Unix())
	if err != nil {
		return Device{}, err
	}
	id, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return Device{}, err
	}
	return Device{ID: id, UserID: userID, Name: name, CreatedAt: now}, nil
}

func (s *SQLite) Devices(ctx context.Context, userID int64) ([]Device, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, created_at, last_seen FROM devices WHERE user_id = ? AND revoked_at IS NULL ORDER BY id", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		d := Device{UserID: userID}
		var created int64
		var seen sql.NullInt64
		if err := rows.Scan(&d.ID, &d.Name, &created, &seen); err != nil {
			return nil, err
		}
		d.CreatedAt = time.Unix(created, 0)
		if seen.Valid {
			t := time.Unix(seen.Int64, 0)
			d.LastSeen = &t
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *SQLite) RevokeDevice(ctx context.Context, userID, deviceID int64, now time.Time) error {
	res, err := s.db.ExecContext(ctx, "UPDATE devices SET revoked_at = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL", now.Unix(), deviceID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLite) TouchDevice(ctx context.Context, tokenHash string, now time.Time) (Device, error) {
	var d Device
	var created int64
	err := s.db.QueryRowContext(ctx,
		"UPDATE devices SET last_seen = ? WHERE token_hash = ? AND revoked_at IS NULL RETURNING id, user_id, name, created_at", now.Unix(), tokenHash).
		Scan(&d.ID, &d.UserID, &d.Name, &created)
	if err != nil {
		return Device{}, notFound(err)
	}
	d.CreatedAt, d.LastSeen = time.Unix(created, 0), &now
	return d, nil
}

func (s *SQLite) Purge(ctx context.Context, now time.Time) error {
	for _, table := range []string{"sessions", "pairing_codes"} {
		if _, err := s.db.ExecContext(ctx, "DELETE FROM "+table+" WHERE expires_at <= ?", now.Unix()); err != nil {
			return err
		}
	}
	return nil
}
