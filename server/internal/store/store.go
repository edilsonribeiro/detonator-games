// Package store keeps accounts, sessions and devices. The server only knows the Store interface,
// so the database can change without touching the rest (ADR 0006).
package store

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrUsernameTaken  = errors.New("username taken")
	ErrTooManyDevices = errors.New("too many devices")
	ErrPairingPending = errors.New("pairing not claimed yet")
)

// MaxDevicesPerUser bounds what one account can register.
const MaxDevicesPerUser = 10

type User struct {
	ID           int64
	Username     string
	PasswordHash string
	RecoveryHash string
	CreatedAt    time.Time
}

type Device struct {
	ID        int64
	UserID    int64
	Name      string
	CreatedAt time.Time
	LastSeen  *time.Time
}

// Store never sees a password, token or code, only their hashes.
type Store interface {
	CreateUser(ctx context.Context, username, passwordHash, recoveryHash string, now time.Time) (User, error)
	UserByUsername(ctx context.Context, username string) (User, error)
	// UpdateCredentials sets a new password and recovery code and signs the user out everywhere.
	UpdateCredentials(ctx context.Context, userID int64, passwordHash, recoveryHash string) error

	CreateSession(ctx context.Context, tokenHash string, userID int64, expires time.Time) error
	SessionUser(ctx context.Context, tokenHash string, now time.Time) (User, error)
	DeleteSession(ctx context.Context, tokenHash string) error

	// StartPairing records a pairing the device began: the code a person will type and the secret the device polls with.
	StartPairing(ctx context.Context, codeHash, pollHash, name string, expires time.Time) error
	// ClaimPairing links a pending pairing to the signed-in user and returns the device's name.
	ClaimPairing(ctx context.Context, codeHash string, userID int64, now time.Time) (string, error)
	// FinishPairing registers the device once its pairing was claimed (ErrPairingPending until then). Single use.
	FinishPairing(ctx context.Context, pollHash, tokenHash string, now time.Time) (Device, error)
	Devices(ctx context.Context, userID int64) ([]Device, error)
	// RevokeDevice only revokes a device that belongs to userID.
	RevokeDevice(ctx context.Context, userID, deviceID int64, now time.Time) error
	// DeviceByToken finds the active device for a token without writing anything.
	DeviceByToken(ctx context.Context, tokenHash string) (Device, error)
	// TouchDevice finds the active device for a token and records that it was seen.
	TouchDevice(ctx context.Context, tokenHash string, now time.Time) (Device, error)

	// Purge deletes expired sessions and pairings.
	Purge(ctx context.Context, now time.Time) error
	Close() error
}
