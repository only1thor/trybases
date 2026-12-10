package oidcprovider

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"

	"github.com/zitadel/oidc/v3/pkg/op"

	"bases/internal/authstore"
)

// ErrInvalidConfig is returned when the provider configuration is invalid.
var ErrInvalidConfig = errors.New("oidcprovider: invalid config")

// ErrAuthRequestNotFound is returned when an auth request ID is unknown.
var ErrAuthRequestNotFound = errors.New("oidcprovider: auth request not found")

// ErrManagementClient is returned by GetServiceName for auth requests from
// the management client, which has no external service name.
var ErrManagementClient = errors.New("oidcprovider: management client has no service name")

// ErrClientLookupNotConfigured is returned by GetServiceName when no OIDC
// client lookup has been configured.
var ErrClientLookupNotConfigured = errors.New("oidcprovider: no client lookup configured")

// Config holds the configuration for the embedded OIDC provider.
type Config struct {
	// Issuer is the full base URL of the OIDC provider (e.g. "https://example.com").
	Issuer string `yaml:"issuer"`
	// SigningKey is the PEM-encoded ECDSA P-256 private key used to sign JWTs.
	SigningKey string `yaml:"signing_key"`
	// ManagementClientID is the client ID used by the bases management UI.
	ManagementClientID string `yaml:"management_client_id"`
	// ManagementClientSecret is the client secret for the management UI client.
	ManagementClientSecret string `yaml:"management_client_secret"`
	// ManagementRedirectURIs is the list of allowed redirect URIs for the management client.
	ManagementRedirectURIs []string `yaml:"management_redirect_uris"`
}

// Provider is the embedded OIDC provider. It wraps zitadel/oidc and exposes
// the OIDC provider HTTP handler and the CompleteLogin integration point used
// by the WebAuthn login handler.
type Provider struct {
	opProvider *op.Provider
	stor       *storage
}

// New creates a new Provider with the given configuration and storage backends.
// The Config.Issuer must be set to the base URL of the OIDC provider before the
// test server (or production listener) is started; use httptest.NewUnstartedServer
// to obtain the address before calling New.
func New(
	cfg Config,
	users *authstore.UserStore,
	codes *authstore.CodeManager,
	access *authstore.AccessTokenManager,
	refresh *authstore.RefreshTokenManager,
	pkce *authstore.PKCEManager,
	oidcClients *authstore.OIDCClientStore,
) (*Provider, error) {
	if cfg.Issuer == "" || cfg.SigningKey == "" || cfg.ManagementClientID == "" {
		return nil, ErrInvalidConfig
	}

	signer, err := ParseSigningKey(cfg.SigningKey)
	if err != nil {
		return nil, err
	}

	// Derive an AES crypto key deterministically from the signing key material.
	// This key is used by zitadel/oidc to encrypt transient state (e.g. auth codes).
	cryptoKey := sha256.Sum256([]byte(cfg.SigningKey))

	sk := &signingKeyImpl{id: "bases-1", key: signer}

	var lookup ClientLookup
	if oidcClients != nil {
		lookup = &oidcClientStoreAdapter{store: oidcClients}
	}

	stor := &storage{
		client: &managementClient{
			id:           cfg.ManagementClientID,
			secret:       cfg.ManagementClientSecret,
			redirectURIs: cfg.ManagementRedirectURIs,
		},
		clientLookup:  lookup,
		users:         users,
		codes:         codes,
		access:        access,
		refresh:       refresh,
		signingKey:    sk,
		authRequests:  make(map[string]*authRequest),
		authCodes:     make(map[string]string),
		requestToCode: make(map[string]string),
	}

	// pkce is accepted here for API stability across phases but is handled
	// internally by zitadel/oidc via the AuthRequest code challenge fields.
	_ = pkce

	opCfg := &op.Config{
		CryptoKey:             cryptoKey,
		CodeMethodS256:        true,
		AuthMethodPost:        true,
		GrantTypeRefreshToken: true,
	}

	opProvider, err := op.NewProvider(
		opCfg,
		stor,
		op.StaticIssuer(cfg.Issuer),
		op.WithAllowInsecure(),
		op.WithCustomTokenEndpoint(op.NewEndpoint("/token")),
		op.WithCustomKeysEndpoint(op.NewEndpoint("/jwks.json")),
	)
	if err != nil {
		return nil, err
	}

	return &Provider{opProvider: opProvider, stor: stor}, nil
}

// Handler returns an http.Handler serving the OIDC endpoints:
//
//	/.well-known/openid-configuration
//	/authorize
//	/authorize/callback
//	/token
//	/userinfo
//	/jwks.json
func (p *Provider) Handler() http.Handler {
	return p.opProvider
}

// CompleteLogin marks the auth request identified by authRequestID as
// authenticated with the given userID. It is called by the WebAuthn login
// handler after a successful passkey assertion.
func (p *Provider) CompleteLogin(_ context.Context, authRequestID, userID string) error {
	return p.stor.completeLogin(authRequestID, userID)
}

// GetServiceName returns the service name for the OIDC client that initiated
// the auth request identified by authRequestID. It returns ErrManagementClient
// if the request came from the management client, ErrAuthRequestNotFound if
// the request is unknown, and ErrClientLookupNotConfigured if no client lookup
// is registered.
func (p *Provider) GetServiceName(ctx context.Context, authRequestID string) (string, error) {
	return p.stor.getServiceName(ctx, authRequestID)
}
