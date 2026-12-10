package authstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrPKCENotFound is returned when no PKCE data matches the given query.
var ErrPKCENotFound = errors.New("authstore: PKCE data not found")

// PKCEData represents a stored PKCE challenge.
type PKCEData struct {
	CodeChallenge       string
	ClientID            string
	CodeChallengeMethod string
	ExpiresAt           time.Time
}

// PKCEManager provides store/retrieve/delete/prune operations for OIDC PKCE challenges.
type PKCEManager struct {
	db *sql.DB
}

// NewPKCEManager returns a PKCEManager backed by the given database.
func NewPKCEManager(db *sql.DB) *PKCEManager {
	return &PKCEManager{db: db}
}

// Store persists a PKCE challenge.
func (m *PKCEManager) Store(ctx context.Context, p PKCEData) error {
	_, err := m.db.ExecContext(ctx,
		`INSERT INTO oidc_pkce (code_challenge, client_id, code_challenge_method, expires_at)
		 VALUES (?, ?, ?, ?)`,
		p.CodeChallenge, p.ClientID, p.CodeChallengeMethod, p.ExpiresAt.UTC().Unix(),
	)
	if err != nil {
		return fmt.Errorf("authstore: storing PKCE data: %w", err)
	}
	return nil
}

// Get retrieves PKCE data by code challenge. Returns ErrPKCENotFound if absent.
func (m *PKCEManager) Get(ctx context.Context, codeChallenge string) (PKCEData, error) {
	var p PKCEData
	var expiresUnix int64

	err := m.db.QueryRowContext(ctx,
		`SELECT code_challenge, client_id, code_challenge_method, expires_at FROM oidc_pkce WHERE code_challenge = ?`,
		codeChallenge,
	).Scan(&p.CodeChallenge, &p.ClientID, &p.CodeChallengeMethod, &expiresUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return PKCEData{}, ErrPKCENotFound
	}
	if err != nil {
		return PKCEData{}, fmt.Errorf("authstore: getting PKCE data: %w", err)
	}
	p.ExpiresAt = time.Unix(expiresUnix, 0).UTC()
	return p, nil
}

// Delete removes PKCE data by code challenge.
func (m *PKCEManager) Delete(ctx context.Context, codeChallenge string) error {
	return deleteByKey(ctx, m.db, "oidc_pkce", "code_challenge", codeChallenge, "PKCE data")
}

// PruneExpired deletes all PKCE entries whose expires_at is in the past.
func (m *PKCEManager) PruneExpired(ctx context.Context) error {
	return pruneExpired(ctx, m.db, "oidc_pkce", "PKCE data")
}
