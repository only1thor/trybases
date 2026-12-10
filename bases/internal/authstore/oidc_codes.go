package authstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrCodeNotFound is returned when no auth code matches the given query.
var ErrCodeNotFound = errors.New("authstore: auth code not found")

// AuthCode represents a stored OIDC authorization code.
type AuthCode struct {
	Code                string
	ClientID            string
	UserID              string
	RedirectURI         string
	Scope               string
	Nonce               string
	CodeChallenge       string
	CodeChallengeMethod string
	ExpiresAt           time.Time
	CreatedAt           time.Time
}

// CodeManager provides store/retrieve/delete/prune operations for OIDC auth codes.
type CodeManager struct {
	db *sql.DB
}

// NewCodeManager returns a CodeManager backed by the given database.
func NewCodeManager(db *sql.DB) *CodeManager {
	return &CodeManager{db: db}
}

// Store persists an authorization code.
func (m *CodeManager) Store(ctx context.Context, c AuthCode) error {
	_, err := m.db.ExecContext(ctx,
		`INSERT INTO oidc_auth_codes (code, client_id, user_id, redirect_uri, scope, nonce, code_challenge, code_challenge_method, expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.Code, c.ClientID, c.UserID, c.RedirectURI, c.Scope,
		c.Nonce, c.CodeChallenge, c.CodeChallengeMethod,
		c.ExpiresAt.UTC().Unix(), c.CreatedAt.UTC().Unix(),
	)
	if err != nil {
		return fmt.Errorf("authstore: storing auth code: %w", err)
	}
	return nil
}

// Get retrieves an auth code by its code value. Returns ErrCodeNotFound if absent.
func (m *CodeManager) Get(ctx context.Context, code string) (AuthCode, error) {
	var c AuthCode
	var expiresUnix, createdUnix int64

	err := m.db.QueryRowContext(ctx,
		`SELECT code, client_id, user_id, redirect_uri, scope, nonce, code_challenge, code_challenge_method, expires_at, created_at
		 FROM oidc_auth_codes WHERE code = ?`, code,
	).Scan(&c.Code, &c.ClientID, &c.UserID, &c.RedirectURI, &c.Scope,
		&c.Nonce, &c.CodeChallenge, &c.CodeChallengeMethod, &expiresUnix, &createdUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return AuthCode{}, ErrCodeNotFound
	}
	if err != nil {
		return AuthCode{}, fmt.Errorf("authstore: getting auth code: %w", err)
	}
	c.ExpiresAt = time.Unix(expiresUnix, 0).UTC()
	c.CreatedAt = time.Unix(createdUnix, 0).UTC()
	return c, nil
}

// Delete removes an auth code by its code value.
func (m *CodeManager) Delete(ctx context.Context, code string) error {
	return deleteByKey(ctx, m.db, "oidc_auth_codes", "code", code, "auth code")
}

// PruneExpired deletes all auth codes whose expires_at is in the past.
func (m *CodeManager) PruneExpired(ctx context.Context) error {
	return pruneExpired(ctx, m.db, "oidc_auth_codes", "auth codes")
}
