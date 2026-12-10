package oidcprovider_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	"bases/internal/authstore"
	"bases/internal/oidcprovider"
)

// insertTestUser adds a user to the test environment's store.
func insertTestUser(t *testing.T, env testEnv, u authstore.User) {
	t.Helper()
	if err := env.users.Insert(context.Background(), u); err != nil {
		t.Fatalf("Insert user: %v", err)
	}
}

// TestProvider_WellKnown verifies that the discovery endpoint returns a JSON
// document with the correct issuer URL.
func TestProvider_WellKnown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	resp := doGet(t, ctx, env.issuer+"/.well-known/openid-configuration")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}

	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatalf("decoding discovery document: %v", err)
	}
	if doc["issuer"] != env.issuer {
		t.Errorf("issuer: got %v, want %q", doc["issuer"], env.issuer)
	}
}

// TestProvider_JWKS verifies that the JWKS endpoint returns a valid JSON web
// key set containing at least one key.
func TestProvider_JWKS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	resp := doGet(t, ctx, env.issuer+"/jwks.json")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}

	var jwks struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&jwks); err != nil {
		t.Fatalf("decoding JWKS: %v", err)
	}
	if len(jwks.Keys) == 0 {
		t.Error("expected at least one key in JWKS")
	}
}

// TestProvider_AuthorizationCodeFlow runs the full OIDC authorization code
// flow:
//  1. GET /authorize issues a redirect to the login page with an auth request ID.
//  2. CompleteLogin associates a user with the auth request.
//  3. GET /authorize/callback issues the code and redirects to the redirect URI.
//  4. POST /token exchanges the code for access and refresh tokens.
//  5. GET /userinfo returns the correct claims for the authenticated user.
func TestProvider_AuthorizationCodeFlow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	user := authstore.User{
		ID:        "u1",
		Username:  "alice",
		Email:     "alice@example.com",
		IsAdmin:   true,
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}
	insertTestUser(t, env, user)

	// Step 1: GET /authorize — expect redirect to login page.
	authParams := url.Values{
		"client_id":     {testClientID},
		"redirect_uri":  {testRedirectURI},
		"response_type": {"code"},
		"scope":         {"openid profile offline_access"},
		"state":         {"test-state"},
		"nonce":         {"test-nonce"},
	}
	resp := doGet(t, ctx, env.issuer+"/authorize?"+authParams.Encode())
	resp.Body.Close()

	if resp.StatusCode != http.StatusFound {
		t.Fatalf("GET /authorize: want 302, got %d", resp.StatusCode)
	}

	loginLoc := resp.Header.Get("Location")
	loginURL, err := url.Parse(loginLoc)
	if err != nil {
		t.Fatalf("parsing Location %q: %v", loginLoc, err)
	}
	authRequestID := loginURL.Query().Get("id")
	if authRequestID == "" {
		t.Fatalf("no auth request ID in Location: %q", loginLoc)
	}

	// Step 2: simulate WebAuthn login by completing the auth request in-process.
	if err := env.provider.CompleteLogin(ctx, authRequestID, user.ID); err != nil {
		t.Fatalf("CompleteLogin: %v", err)
	}

	// Step 3: GET /authorize/callback — expect redirect to redirect_uri with code.
	callbackURL := env.issuer + "/authorize/callback?id=" + url.QueryEscape(authRequestID)
	resp = doGet(t, ctx, callbackURL)
	resp.Body.Close()

	if resp.StatusCode != http.StatusFound {
		t.Fatalf("GET /authorize/callback: want 302, got %d", resp.StatusCode)
	}

	cbLoc := resp.Header.Get("Location")
	cbURL, err := url.Parse(cbLoc)
	if err != nil {
		t.Fatalf("parsing callback Location %q: %v", cbLoc, err)
	}
	code := cbURL.Query().Get("code")
	if code == "" {
		t.Fatalf("no code in callback redirect: %q", cbLoc)
	}
	if got := cbURL.Query().Get("state"); got != "test-state" {
		t.Errorf("state: got %q, want %q", got, "test-state")
	}

	// Step 4: POST /token — exchange code for tokens.
	tokenForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {testRedirectURI},
		"client_id":     {testClientID},
		"client_secret": {testClientSecret},
	}
	tokenResp := doPostForm(t, ctx, env.issuer+"/token", tokenForm)
	defer tokenResp.Body.Close()

	if tokenResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /token: want 200, got %d", tokenResp.StatusCode)
	}

	var tokenData struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.NewDecoder(tokenResp.Body).Decode(&tokenData); err != nil {
		t.Fatalf("decoding token response: %v", err)
	}
	if tokenData.AccessToken == "" {
		t.Error("expected non-empty access_token")
	}
	if tokenData.RefreshToken == "" {
		t.Error("expected non-empty refresh_token")
	}

	// Step 5: GET /userinfo — verify claims.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, env.issuer+"/userinfo", nil)
	if err != nil {
		t.Fatalf("building /userinfo request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+tokenData.AccessToken)

	uiResp, err := noFollowClient.Do(req)
	if err != nil {
		t.Fatalf("GET /userinfo: %v", err)
	}
	defer uiResp.Body.Close()

	if uiResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /userinfo: want 200, got %d", uiResp.StatusCode)
	}

	var claims map[string]any
	if err := json.NewDecoder(uiResp.Body).Decode(&claims); err != nil {
		t.Fatalf("decoding userinfo: %v", err)
	}
	if claims["sub"] != user.ID {
		t.Errorf("sub: got %v, want %q", claims["sub"], user.ID)
	}
	if claims["email"] != user.Email {
		t.Errorf("email: got %v, want %q", claims["email"], user.Email)
	}
	groups, _ := claims["groups"].([]any)
	if len(groups) != 1 || groups[0] != "bases-admins" {
		t.Errorf("groups: got %v, want [\"bases-admins\"]", groups)
	}
}

// TestProvider_ExpiredCodeRejected verifies that exchanging an expired
// authorization code at the token endpoint returns a 400-level error.
func TestProvider_ExpiredCodeRejected(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	user := authstore.User{
		ID:        "u2",
		Username:  "bob",
		Email:     "bob@example.com",
		IsAdmin:   false,
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}
	insertTestUser(t, env, user)

	// Obtain a valid code via the normal flow.
	authParams := url.Values{
		"client_id":     {testClientID},
		"redirect_uri":  {testRedirectURI},
		"response_type": {"code"},
		"scope":         {"openid profile offline_access"},
		"state":         {"expire-state"},
		"nonce":         {"expire-nonce"},
	}
	resp := doGet(t, ctx, env.issuer+"/authorize?"+authParams.Encode())
	resp.Body.Close()

	loginURL, _ := url.Parse(resp.Header.Get("Location"))
	authRequestID := loginURL.Query().Get("id")
	if authRequestID == "" {
		t.Fatalf("no auth request ID in authorize redirect")
	}

	if err := env.provider.CompleteLogin(ctx, authRequestID, user.ID); err != nil {
		t.Fatalf("CompleteLogin: %v", err)
	}

	cbResp := doGet(t, ctx, env.issuer+"/authorize/callback?id="+url.QueryEscape(authRequestID))
	cbResp.Body.Close()

	cbURL, _ := url.Parse(cbResp.Header.Get("Location"))
	code := cbURL.Query().Get("code")
	if code == "" {
		t.Fatalf("no code in callback redirect")
	}

	// Force-expire the code by zeroing its expires_at in the DB.
	_, err := env.db.ExecContext(ctx, `UPDATE oidc_auth_codes SET expires_at = 0 WHERE code = ?`, code)
	if err != nil {
		t.Fatalf("force-expiring code: %v", err)
	}

	// Attempt to exchange the expired code — expect a 4xx response.
	tokenForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {testRedirectURI},
		"client_id":     {testClientID},
		"client_secret": {testClientSecret},
	}
	tokenResp := doPostForm(t, ctx, env.issuer+"/token", tokenForm)
	defer tokenResp.Body.Close()

	if tokenResp.StatusCode < 400 {
		t.Errorf("expected 4xx for expired code, got %d", tokenResp.StatusCode)
	}
}

// TestGetServiceName_OIDCClient verifies that GetServiceName returns the
// ServiceName from the registered OIDC client.
func TestGetServiceName_OIDCClient(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	client, err := env.oidcClients.Insert(ctx, "wiki", "http://wiki.example.com/callback")
	if err != nil {
		t.Fatalf("Insert OIDCClient: %v", err)
	}

	// Create an auth request for the OIDC client via GET /authorize.
	params := url.Values{
		"client_id":     {client.ClientID},
		"redirect_uri":  {client.RedirectURI},
		"response_type": {"code"},
		"scope":         {"openid"},
		"state":         {"s1"},
	}
	resp := doGet(t, ctx, env.server.URL+"/authorize?"+params.Encode())
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("parsing Location %q: %v", loc, err)
	}
	authRequestID := u.Query().Get("id")
	if authRequestID == "" {
		t.Fatalf("no ?id= in Location %q", loc)
	}

	name, err := env.provider.GetServiceName(ctx, authRequestID)
	if err != nil {
		t.Fatalf("GetServiceName: %v", err)
	}
	if name != "wiki" {
		t.Errorf("GetServiceName: got %q, want %q", name, "wiki")
	}
}

// TestGetServiceName_ManagementClient verifies that GetServiceName returns
// ErrManagementClient for auth requests from the management client.
func TestGetServiceName_ManagementClient(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	params := url.Values{
		"client_id":     {testClientID},
		"redirect_uri":  {testRedirectURI},
		"response_type": {"code"},
		"scope":         {"openid"},
		"state":         {"s2"},
	}
	resp := doGet(t, ctx, env.server.URL+"/authorize?"+params.Encode())
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("parsing Location %q: %v", loc, err)
	}
	authRequestID := u.Query().Get("id")
	if authRequestID == "" {
		t.Fatalf("no ?id= in Location %q", loc)
	}

	_, err = env.provider.GetServiceName(ctx, authRequestID)
	if !errors.Is(err, oidcprovider.ErrManagementClient) {
		t.Errorf("GetServiceName: want ErrManagementClient, got %v", err)
	}
}

// TestGetServiceName_UnknownRequest verifies that GetServiceName returns
// ErrAuthRequestNotFound for an unknown auth request ID.
func TestGetServiceName_UnknownRequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	_, err := env.provider.GetServiceName(ctx, "does-not-exist")
	if !errors.Is(err, oidcprovider.ErrAuthRequestNotFound) {
		t.Errorf("GetServiceName: want ErrAuthRequestNotFound, got %v", err)
	}
}
