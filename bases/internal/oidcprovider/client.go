package oidcprovider

import (
	"slices"
	"time"

	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

// managementClient represents the bases management UI as an OIDC client.
type managementClient struct {
	id           string
	secret       string
	redirectURIs []string
}

func (c *managementClient) GetID() string                    { return c.id }
func (c *managementClient) RedirectURIs() []string           { return c.redirectURIs }
func (c *managementClient) PostLogoutRedirectURIs() []string { return nil }
func (c *managementClient) ApplicationType() op.ApplicationType {
	return op.ApplicationTypeWeb
}
func (c *managementClient) AuthMethod() oidc.AuthMethod {
	return oidc.AuthMethodBasic
}
func (c *managementClient) ResponseTypes() []oidc.ResponseType {
	return []oidc.ResponseType{oidc.ResponseTypeCode}
}
func (c *managementClient) GrantTypes() []oidc.GrantType {
	return []oidc.GrantType{oidc.GrantTypeCode, oidc.GrantTypeRefreshToken}
}

// LoginURL returns the URL to which the provider redirects the user to
// authenticate. The login handler calls CompleteLogin after WebAuthn
// verification, then redirects to /authorize/callback?id=<authRequestID>.
func (c *managementClient) LoginURL(authRequestID string) string {
	return "/login?id=" + authRequestID
}

func (c *managementClient) AccessTokenType() op.AccessTokenType {
	return op.AccessTokenTypeBearer
}
func (c *managementClient) IDTokenLifetime() time.Duration { return time.Hour }
func (c *managementClient) DevMode() bool                  { return false }
func (c *managementClient) RestrictAdditionalIdTokenScopes() func(scopes []string) []string {
	return func(s []string) []string { return s }
}
func (c *managementClient) RestrictAdditionalAccessTokenScopes() func(scopes []string) []string {
	return func(s []string) []string { return s }
}
func (c *managementClient) IsScopeAllowed(scope string) bool {
	return slices.Contains([]string{"openid", "profile", "email", "offline_access"}, scope)
}
func (c *managementClient) IDTokenUserinfoClaimsAssertion() bool { return false }
func (c *managementClient) ClockSkew() time.Duration             { return 0 }

// serviceClient represents a per-service OIDC client registered during install.
type serviceClient struct {
	id           string
	secret       string
	redirectURIs []string
}

func (c *serviceClient) GetID() string                    { return c.id }
func (c *serviceClient) RedirectURIs() []string           { return c.redirectURIs }
func (c *serviceClient) PostLogoutRedirectURIs() []string { return nil }
func (c *serviceClient) ApplicationType() op.ApplicationType {
	return op.ApplicationTypeWeb
}
func (c *serviceClient) AuthMethod() oidc.AuthMethod {
	return oidc.AuthMethodBasic
}
func (c *serviceClient) ResponseTypes() []oidc.ResponseType {
	return []oidc.ResponseType{oidc.ResponseTypeCode}
}
func (c *serviceClient) GrantTypes() []oidc.GrantType {
	return []oidc.GrantType{oidc.GrantTypeCode, oidc.GrantTypeRefreshToken}
}

// LoginURL returns the URL to which the provider redirects the user to
// authenticate. The login handler calls CompleteLogin after WebAuthn
// verification, then redirects to /authorize/callback?id=<authRequestID>.
func (c *serviceClient) LoginURL(authRequestID string) string {
	return "/login?id=" + authRequestID
}
func (c *serviceClient) AccessTokenType() op.AccessTokenType {
	return op.AccessTokenTypeBearer
}
func (c *serviceClient) IDTokenLifetime() time.Duration { return time.Hour }
func (c *serviceClient) DevMode() bool                  { return false }
func (c *serviceClient) RestrictAdditionalIdTokenScopes() func(scopes []string) []string {
	return func(s []string) []string { return s }
}
func (c *serviceClient) RestrictAdditionalAccessTokenScopes() func(scopes []string) []string {
	return func(s []string) []string { return s }
}
func (c *serviceClient) IsScopeAllowed(scope string) bool {
	return slices.Contains([]string{"openid", "profile", "email", "offline_access"}, scope)
}
func (c *serviceClient) IDTokenUserinfoClaimsAssertion() bool { return false }
func (c *serviceClient) ClockSkew() time.Duration             { return 0 }
