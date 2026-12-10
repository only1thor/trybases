package authstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"time"
)

// ErrInviteNotFound is returned when no invite token matches the given query.
var ErrInviteNotFound = errors.New("authstore: invite token not found")

// ErrInviteExpired is returned when an invite token exists but has passed its expiry time.
var ErrInviteExpired = errors.New("authstore: invite token expired")

// ErrInviteUsed is returned when an invite token has already been used.
var ErrInviteUsed = errors.New("authstore: invite token already used")

// InviteToken represents a stored invite token.
type InviteToken struct {
	Token     string
	UserID    string
	CreatedAt time.Time
	ExpiresAt time.Time
	Used      bool
}

// InviteStore provides operations for the invite_tokens table.
type InviteStore struct {
	db *sql.DB
}

// NewInviteStore returns an InviteStore backed by the given database.
func NewInviteStore(db *sql.DB) *InviteStore {
	return &InviteStore{db: db}
}

// Generate creates a new invite token with the given TTL and persists it.
// The token is a cryptographically random, URL-safe base64 string.
func (s *InviteStore) Generate(ctx context.Context, ttl time.Duration) (InviteToken, error) {
	return s.GenerateForUser(ctx, ttl, "")
}

// GenerateForUser creates a new invite token linked to an existing user.
// Use this when the user account already exists and only needs to register a passkey.
func (s *InviteStore) GenerateForUser(ctx context.Context, ttl time.Duration, userID string) (InviteToken, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return InviteToken{}, fmt.Errorf("authstore: generating invite token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)

	now := time.Now().UTC()
	inv := InviteToken{
		Token:     token,
		UserID:    userID,
		CreatedAt: now,
		ExpiresAt: now.Add(ttl),
		Used:      false,
	}

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO invite_tokens (token, user_id, created_at, expires_at, used) VALUES (?, ?, ?, ?, 0)`,
		inv.Token, inv.UserID, inv.CreatedAt.Unix(), inv.ExpiresAt.Unix(),
	)
	if err != nil {
		return InviteToken{}, fmt.Errorf("authstore: inserting invite token: %w", err)
	}
	return inv, nil
}

// Get retrieves an invite token. Returns ErrInviteNotFound if absent, ErrInviteExpired if past its TTL.
func (s *InviteStore) Get(ctx context.Context, token string) (InviteToken, error) {
	var inv InviteToken
	var createdUnix, expiresUnix int64
	var used int64

	err := s.db.QueryRowContext(ctx,
		`SELECT token, user_id, created_at, expires_at, used FROM invite_tokens WHERE token = ?`, token,
	).Scan(&inv.Token, &inv.UserID, &createdUnix, &expiresUnix, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return InviteToken{}, ErrInviteNotFound
	}
	if err != nil {
		return InviteToken{}, fmt.Errorf("authstore: getting invite token: %w", err)
	}
	inv.CreatedAt = time.Unix(createdUnix, 0).UTC()
	inv.ExpiresAt = time.Unix(expiresUnix, 0).UTC()
	inv.Used = used != 0

	if inv.ExpiresAt.Before(time.Now()) {
		return InviteToken{}, ErrInviteExpired
	}
	return inv, nil
}

// MarkUsed marks the invite token as used.
func (s *InviteStore) MarkUsed(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE invite_tokens SET used = 1 WHERE token = ?`, token)
	if err != nil {
		return fmt.Errorf("authstore: marking invite token used: %w", err)
	}
	return nil
}
