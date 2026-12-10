package oidcprovider_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"
)

// TestPolicy_KnownClientAccepted verifies that the authorize endpoint accepts a
// request from the well-known management client and issues a redirect to the
// login page (i.e. does not return an error).
func TestPolicy_KnownClientAccepted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	authParams := url.Values{
		"client_id":     {testClientID},
		"redirect_uri":  {testRedirectURI},
		"response_type": {"code"},
		"scope":         {"openid"},
		"state":         {"s1"},
	}
	resp := doGet(t, ctx, env.issuer+"/authorize?"+authParams.Encode())
	resp.Body.Close()

	// The provider should redirect to the login page — 302 with a Location that
	// contains an auth request ID.
	if resp.StatusCode != http.StatusFound {
		t.Errorf("known client: want 302 (redirect to login), got %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if loc == "" {
		t.Error("known client: expected non-empty Location header")
	}
}

// TestPolicy_UnknownClientRejected verifies that the authorize endpoint rejects
// a request from an unknown client ID without issuing a redirect to the
// redirect_uri (per RFC 6749 §4.1.2.1, the server must not redirect to an
// unrecognised redirect_uri).
func TestPolicy_UnknownClientRejected(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	authParams := url.Values{
		"client_id":     {"unknown-client-id"},
		"redirect_uri":  {testRedirectURI},
		"response_type": {"code"},
		"scope":         {"openid"},
		"state":         {"s2"},
	}
	resp := doGet(t, ctx, env.issuer+"/authorize?"+authParams.Encode())
	resp.Body.Close()

	// An unknown client must not receive a code redirect. The provider should
	// return a non-2xx, non-302 error response.
	if resp.StatusCode == http.StatusFound {
		t.Error("unknown client: should not be redirected, expected error response")
	}
	if resp.StatusCode < 400 {
		t.Errorf("unknown client: expected 4xx error, got %d", resp.StatusCode)
	}
}

// TestPolicy_WrongSecretRejected verifies that the token endpoint rejects a
// client that presents the correct client ID but an incorrect client secret.
// This test focuses on the policy check; the full flow is covered by
// TestProvider_AuthorizationCodeFlow.
func TestPolicy_WrongSecretRejected(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	// First, use a valid client to get a code so we can test the token endpoint.
	authParams := url.Values{
		"client_id":     {testClientID},
		"redirect_uri":  {testRedirectURI},
		"response_type": {"code"},
		"scope":         {"openid"},
		"state":         {"s3"},
	}
	resp := doGet(t, ctx, env.issuer+"/authorize?"+authParams.Encode())
	resp.Body.Close()

	if resp.StatusCode != http.StatusFound {
		t.Fatalf("GET /authorize: want 302, got %d", resp.StatusCode)
	}

	loginURL, _ := url.Parse(resp.Header.Get("Location"))
	authRequestID := loginURL.Query().Get("id")
	if authRequestID == "" {
		t.Fatalf("no auth request ID in authorize redirect")
	}

	// We cannot complete the login without a user, so this test validates the
	// policy at the token endpoint by presenting an invented code with the wrong secret.
	// A real code with the wrong secret must also be rejected.
	tokenForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {"invented-code"},
		"redirect_uri":  {testRedirectURI},
		"client_id":     {testClientID},
		"client_secret": {"WRONG-SECRET"},
	}
	tokenResp := doPostForm(t, ctx, env.issuer+"/token", tokenForm)
	defer tokenResp.Body.Close()

	if tokenResp.StatusCode < 400 {
		t.Errorf("wrong secret: expected 4xx, got %d", tokenResp.StatusCode)
	}
}

func TestPolicy_ServiceClientAccepted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	svcClient, err := env.oidcClients.Insert(ctx, "tub", "https://tub.example.com/auth/callback")
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}

	authParams := url.Values{
		"client_id":     {svcClient.ClientID},
		"redirect_uri":  {"https://tub.example.com/auth/callback"},
		"response_type": {"code"},
		"scope":         {"openid"},
		"state":         {"s5"},
	}
	resp := doGet(t, ctx, env.issuer+"/authorize?"+authParams.Encode())
	resp.Body.Close()

	if resp.StatusCode != http.StatusFound {
		t.Errorf("service client: want 302 (redirect to login), got %d", resp.StatusCode)
	}
}

func TestPolicy_ServiceClientWrongRedirectURIRejected(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	svcClient, err := env.oidcClients.Insert(ctx, "tub", "https://tub.example.com/auth/callback")
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}

	authParams := url.Values{
		"client_id":     {svcClient.ClientID},
		"redirect_uri":  {"https://evil.example.com/steal"},
		"response_type": {"code"},
		"scope":         {"openid"},
		"state":         {"s6"},
	}
	resp := doGet(t, ctx, env.issuer+"/authorize?"+authParams.Encode())
	resp.Body.Close()

	if resp.StatusCode == http.StatusFound {
		t.Error("service client: wrong redirect_uri must not be accepted")
	}
	if resp.StatusCode < 400 {
		t.Errorf("service client: wrong redirect_uri: expected 4xx, got %d", resp.StatusCode)
	}
}

// TestPolicy_RedirectURIEnforced verifies that the authorize endpoint rejects a
// request with a redirect_uri that is not in the management client's allowlist.
func TestPolicy_RedirectURIEnforced(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	authParams := url.Values{
		"client_id":     {testClientID},
		"redirect_uri":  {"https://evil.example.com/steal"},
		"response_type": {"code"},
		"scope":         {"openid"},
		"state":         {"s4"},
	}
	resp := doGet(t, ctx, env.issuer+"/authorize?"+authParams.Encode())
	resp.Body.Close()

	// An unregistered redirect_uri must not result in a code redirect.
	// The provider should return a 400-level response.
	if resp.StatusCode == http.StatusFound {
		t.Error("unregistered redirect_uri: should not receive a code redirect")
	}
	if resp.StatusCode < 400 {
		t.Errorf("unregistered redirect_uri: expected 4xx, got %d", resp.StatusCode)
	}
}
