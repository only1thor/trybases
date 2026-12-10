package authstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrAccessTokenNotFound is returned when no access token matches the given query.
var ErrAccessTokenNotFound = errors.New("authstore: access token not found")

// ErrRefreshTokenNotFound is returned when no refresh token matches the given query.
var ErrRefreshTokenNotFound = errors.New("authstore: refresh token not found")

// AccessToken represents a stored OIDC access token.
type AccessToken struct {
	Token     string
	ClientID  string
	UserID    string
	Scope     string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// RefreshToken represents a stored OIDC refresh token.
type RefreshToken struct {
	Token     string
	ClientID  string
	UserID    string
	Scope     string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// AccessTokenManager provides store/retrieve/delete/prune operations for OIDC access tokens.
type AccessTokenManager struct {
	db *sql.DB
}

// NewAccessTokenManager returns an AccessTokenManager backed by the given database.
func NewAccessTokenManager(db *sql.DB) *AccessTokenManager {
	return &AccessTokenManager{db: db}
}

// Store persists an access token.
func (m *AccessTokenManager) Store(ctx context.Context, t AccessToken) error {
	_, err := m.db.ExecContext(ctx,
		`INSERT INTO oidc_access_tokens (token, client_id, user_id, scope, expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		t.Token, t.ClientID, t.UserID, t.Scope,
		t.ExpiresAt.UTC().Unix(), t.CreatedAt.UTC().Unix(),
	)
	if err != nil {
		return fmt.Errorf("authstore: storing access token: %w", err)
	}
	return nil
}

// Get retrieves an access token by its value. Returns ErrAccessTokenNotFound if absent.
func (m *AccessTokenManager) Get(ctx context.Context, token string) (AccessToken, error) {
	var t AccessToken
	var expiresUnix, createdUnix int64

	err := m.db.QueryRowContext(ctx,
		`SELECT token, client_id, user_id, scope, expires_at, created_at FROM oidc_access_tokens WHERE token = ?`, token,
	).Scan(&t.Token, &t.ClientID, &t.UserID, &t.Scope, &expiresUnix, &createdUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return AccessToken{}, ErrAccessTokenNotFound
	}
	if err != nil {
		return AccessToken{}, fmt.Errorf("authstore: getting access token: %w", err)
	}
	t.ExpiresAt = time.Unix(expiresUnix, 0).UTC()
	t.CreatedAt = time.Unix(createdUnix, 0).UTC()
	return t, nil
}

// Delete removes an access token by its value.
func (m *AccessTokenManager) Delete(ctx context.Context, token string) error {
	return deleteByKey(ctx, m.db, "oidc_access_tokens", "token", token, "access token")
}

// PruneExpired deletes all access tokens whose expires_at is in the past.
func (m *AccessTokenManager) PruneExpired(ctx context.Context) error {
	return pruneExpired(ctx, m.db, "oidc_access_tokens", "access tokens")
}

// RefreshTokenManager provides store/retrieve/delete/prune operations for OIDC refresh tokens.
type RefreshTokenManager struct {
	db *sql.DB
}

// NewRefreshTokenManager returns a RefreshTokenManager backed by the given database.
func NewRefreshTokenManager(db *sql.DB) *RefreshTokenManager {
	return &RefreshTokenManager{db: db}
}

// Store persists a refresh token.
func (m *RefreshTokenManager) Store(ctx context.Context, t RefreshToken) error {
	_, err := m.db.ExecContext(ctx,
		`INSERT INTO oidc_refresh_tokens (token, client_id, user_id, scope, expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		t.Token, t.ClientID, t.UserID, t.Scope,
		t.ExpiresAt.UTC().Unix(), t.CreatedAt.UTC().Unix(),
	)
	if err != nil {
		return fmt.Errorf("authstore: storing refresh token: %w", err)
	}
	return nil
}

// Get retrieves a refresh token by its value. Returns ErrRefreshTokenNotFound if absent.
func (m *RefreshTokenManager) Get(ctx context.Context, token string) (RefreshToken, error) {
	var t RefreshToken
	var expiresUnix, createdUnix int64

	err := m.db.QueryRowContext(ctx,
		`SELECT token, client_id, user_id, scope, expires_at, created_at FROM oidc_refresh_tokens WHERE token = ?`, token,
	).Scan(&t.Token, &t.ClientID, &t.UserID, &t.Scope, &expiresUnix, &createdUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return RefreshToken{}, ErrRefreshTokenNotFound
	}
	if err != nil {
		return RefreshToken{}, fmt.Errorf("authstore: getting refresh token: %w", err)
	}
	t.ExpiresAt = time.Unix(expiresUnix, 0).UTC()
	t.CreatedAt = time.Unix(createdUnix, 0).UTC()
	return t, nil
}

// Delete removes a refresh token by its value.
func (m *RefreshTokenManager) Delete(ctx context.Context, token string) error {
	return deleteByKey(ctx, m.db, "oidc_refresh_tokens", "token", token, "refresh token")
}

// PruneExpired deletes all refresh tokens whose expires_at is in the past.
func (m *RefreshTokenManager) PruneExpired(ctx context.Context) error {
	return pruneExpired(ctx, m.db, "oidc_refresh_tokens", "refresh tokens")
}
