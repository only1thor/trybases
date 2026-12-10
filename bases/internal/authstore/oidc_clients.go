package authstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ErrOIDCClientNotFound is returned when no OIDC client matches the given lookup key.
var ErrOIDCClientNotFound = errors.New("authstore: OIDC client not found")

// OIDCClient holds the OIDC credentials registered for a service.
type OIDCClient struct {
	ServiceName  string
	ClientID     string
	ClientSecret string
	RedirectURI  string
	CreatedAt    time.Time
}

// OIDCClientStore provides operations for the oidc_clients table.
type OIDCClientStore struct {
	db *sql.DB
}

// NewOIDCClientStore returns an OIDCClientStore backed by the given database.
func NewOIDCClientStore(db *sql.DB) *OIDCClientStore {
	return &OIDCClientStore{db: db}
}

// Insert generates a new OIDC client ID and secret for the given service and persists them.
// redirectURI is the single allowed redirect URI for this client (e.g. "https://tub.bases.example.com/auth/callback").
func (s *OIDCClientStore) Insert(ctx context.Context, serviceName, redirectURI string) (OIDCClient, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return OIDCClient{}, fmt.Errorf("authstore: generating OIDC client secret: %w", err)
	}
	c := OIDCClient{
		ServiceName:  serviceName,
		ClientID:     uuid.New().String(),
		ClientSecret: base64.RawURLEncoding.EncodeToString(raw),
		RedirectURI:  redirectURI,
		CreatedAt:    time.Now().UTC().Truncate(time.Second),
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oidc_clients (service_name, client_id, client_secret, redirect_uri, created_at) VALUES (?, ?, ?, ?, ?)`,
		c.ServiceName, c.ClientID, c.ClientSecret, c.RedirectURI, c.CreatedAt.Unix(),
	)
	if err != nil {
		return OIDCClient{}, fmt.Errorf("authstore: inserting OIDC client: %w", err)
	}
	return c, nil
}

// GetByServiceName retrieves the OIDC client for the given service.
// Returns ErrOIDCClientNotFound if no client is registered for that service.
func (s *OIDCClientStore) GetByServiceName(ctx context.Context, serviceName string) (OIDCClient, error) {
	return s.scanOne(ctx, `SELECT service_name, client_id, client_secret, redirect_uri, created_at FROM oidc_clients WHERE service_name = ?`, serviceName)
}

// GetByClientID retrieves the OIDC client with the given client_id.
// Returns ErrOIDCClientNotFound if no matching client exists.
func (s *OIDCClientStore) GetByClientID(ctx context.Context, clientID string) (OIDCClient, error) {
	return s.scanOne(ctx, `SELECT service_name, client_id, client_secret, redirect_uri, created_at FROM oidc_clients WHERE client_id = ?`, clientID)
}

func (s *OIDCClientStore) scanOne(ctx context.Context, query, arg string) (OIDCClient, error) {
	var c OIDCClient
	var createdUnix int64
	err := s.db.QueryRowContext(ctx, query, arg).Scan(&c.ServiceName, &c.ClientID, &c.ClientSecret, &c.RedirectURI, &createdUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return OIDCClient{}, ErrOIDCClientNotFound
	}
	if err != nil {
		return OIDCClient{}, fmt.Errorf("authstore: getting OIDC client: %w", err)
	}
	c.CreatedAt = time.Unix(createdUnix, 0).UTC()
	return c, nil
}

// Delete removes the OIDC client registration for the given service.
// It is a no-op if no client is registered for that service.
func (s *OIDCClientStore) Delete(ctx context.Context, serviceName string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM oidc_clients WHERE service_name = ?`, serviceName)
	if err != nil {
		return fmt.Errorf("authstore: deleting OIDC client: %w", err)
	}
	return nil
}
