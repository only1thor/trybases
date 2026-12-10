package oidcprovider

import (
	"context"
	"errors"

	"bases/internal/authstore"
)

// ClientLookup looks up per-service OIDC clients by client ID.
type ClientLookup interface {
	GetByClientID(ctx context.Context, clientID string) (ClientCredentials, error)
}

// ClientCredentials holds the OIDC credentials for a client.
type ClientCredentials struct {
	ServiceName  string
	ClientID     string
	ClientSecret string
	RedirectURIs []string
}

// ErrClientNotFound is returned by ClientLookup when no client matches the ID.
var ErrClientNotFound = errors.New("oidcprovider: client not found")

// oidcClientStoreAdapter wraps *authstore.OIDCClientStore to satisfy ClientLookup.
type oidcClientStoreAdapter struct {
	store *authstore.OIDCClientStore
}

func (a *oidcClientStoreAdapter) GetByClientID(ctx context.Context, clientID string) (ClientCredentials, error) {
	c, err := a.store.GetByClientID(ctx, clientID)
	if errors.Is(err, authstore.ErrOIDCClientNotFound) {
		return ClientCredentials{}, ErrClientNotFound
	}
	if err != nil {
		return ClientCredentials{}, err
	}
	return ClientCredentials{
		ServiceName:  c.ServiceName,
		ClientID:     c.ClientID,
		ClientSecret: c.ClientSecret,
		RedirectURIs: []string{c.RedirectURI},
	}, nil
}
