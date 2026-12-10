package server_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bases/internal/auth"
	"bases/internal/authstore"
	"bases/internal/config"
	dbpkg "bases/internal/db"
	"bases/internal/install"
	"bases/internal/lifecycle"
	"bases/internal/oidcprovider"
	"bases/internal/server"
	"bases/internal/web"
)

// mockCeremony is a test double for authui.Ceremony that always succeeds.
type mockCeremony struct {
	credID []byte
}

func (m *mockCeremony) BeginLogin(_ context.Context) ([]byte, string, error) {
	return []byte(`{"publicKey":{"challenge":"dGVzdA"}}`), "mock-session-key", nil
}

func (m *mockCeremony) FinishLogin(_ context.Context, _ string, _ io.Reader) ([]byte, uint32, error) {
	return m.credID, 1, nil
}

func (m *mockCeremony) BeginRegistration(_ context.Context, _, _ string) ([]byte, string, error) {
	return []byte(`{"publicKey":{"challenge":"cmVnVGVzdA"}}`), "mock-reg-key", nil
}

func (m *mockCeremony) FinishRegistration(_ context.Context, _, _, _ string, _ io.Reader) (authstore.Credential, error) {
	return authstore.Credential{}, nil
}

func setupIntegrationEnv(t *testing.T) (*httptest.Server, *sql.DB) {
	t.Helper()

	database, err := dbpkg.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	// Seed a user and credential.
	userID := "test-user-id-001"
	credID := []byte("test-cred-1")
	userStore := authstore.NewUserStore(database)
	credStore := authstore.NewCredentialStore(database)
	inviteStore := authstore.NewInviteStore(database)

	if err := userStore.Insert(context.Background(), authstore.User{
		ID:        userID,
		Username:  "alice",
		Email:     "alice@example.com",
		IsAdmin:   true,
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("Insert user: %v", err)
	}
	if err := credStore.Insert(context.Background(), authstore.Credential{
		ID:        credID,
		UserID:    userID,
		PublicKey: []byte{0x01, 0x02},
		AAGUID:    []byte{},
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("Insert credential: %v", err)
	}

	// Stub server for token/userinfo exchange (avoids http.DefaultClient Host routing issue).
	stubSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "test-access-token"})
		case "/userinfo":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":                userID,
				"preferred_username": "alice",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(stubSrv.Close)

	// Use unstarted server to know the URL before constructing the provider.
	unstarted := httptest.NewUnstartedServer(nil)
	srvURL := "http://" + unstarted.Listener.Addr().String()

	signingKey, err := oidcprovider.GenerateSigningKey()
	if err != nil {
		t.Fatalf("GenerateSigningKey: %v", err)
	}

	embeddedCfg := oidcprovider.Config{
		Issuer:                 srvURL, // provider self-reference
		SigningKey:             signingKey,
		ManagementClientID:     "test-client-id",
		ManagementClientSecret: "test-client-secret",
		ManagementRedirectURIs: []string{srvURL + "/auth/callback"},
	}

	provider, err := oidcprovider.New(
		embeddedCfg,
		authstore.NewUserStore(database),
		authstore.NewCodeManager(database),
		authstore.NewAccessTokenManager(database),
		authstore.NewRefreshTokenManager(database),
		authstore.NewPKCEManager(database),
		authstore.NewOIDCClientStore(database),
	)
	if err != nil {
		t.Fatalf("oidcprovider.New: %v", err)
	}

	ceremony := &mockCeremony{credID: credID}

	cfg := &config.Config{
		Domain: "bases.test",
		Listen: ":0",
		EmbeddedAuth: embeddedCfg,
		OIDC: auth.OIDCConfig{
			Issuer:       stubSrv.URL, // token/userinfo go to stub
			ClientID:     "test-client-id",
			ClientSecret: "test-client-secret",
			RedirectURI:  srvURL + "/auth/callback",
		},
	}

	lcDeps := lifecycle.Deps{Incus: &mockLifecycleIncus{}, Caddy: &mockCaddy{}, DB: database}
	installCfg := install.Config{DataBase: t.TempDir(), CaddyURL: "http://localhost:2019", Domain: "bases.test"}

	basesServer := server.New(web.Deps{
		DB:          database,
		Config:      cfg,
		Mux:         http.NewServeMux(),
		UserStore:   userStore,
		InviteStore: inviteStore,
		CredStore:   credStore,
		Incus:       &mockIncus{},
		Caddy:       &mockCaddy{},
		InstallCfg:  installCfg,
		Lifecycle:   lcDeps,
		Ceremony:    ceremony,
		Provider:    provider,
	})
	t.Cleanup(func() { basesServer.Close() })

	unstarted.Config = &http.Server{ //nolint:gosec // test server; Slowloris not a concern
		Handler: basesServer,
	}
	unstarted.Start()
	t.Cleanup(unstarted.Close)

	return unstarted, database
}

// authRequest builds a test HTTP request for auth routes.
func authRequest(t *testing.T, method, rawURL string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, rawURL, body)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	return req
}

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestLoginRouteOnMainDomain(t *testing.T) {
	t.Parallel()
	srv, _ := setupIntegrationEnv(t)

	// /login must be reachable on the main domain.
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/login?id=test-id", nil)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	resp, err := noFollow.Do(req)
	if err != nil {
		t.Fatalf("GET /login: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /login: status %d, want 200", resp.StatusCode)
	}
}

func TestOIDCDiscoveryOnMainDomain(t *testing.T) {
	t.Parallel()
	srv, _ := setupIntegrationEnv(t)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
		srv.URL+"/.well-known/openid-configuration", nil)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /.well-known/openid-configuration: %v", err)
	}
	defer func() { _, _ = io.Copy(io.Discard, resp.Body); _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /.well-known/openid-configuration: status %d, want 200", resp.StatusCode)
	}
	var discovery map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&discovery); err != nil {
		t.Fatalf("decoding discovery doc: %v", err)
	}
	issuer, _ := discovery["issuer"].(string)
	if strings.Contains(issuer, "auth.") {
		t.Errorf("issuer %q still contains 'auth.' — should be main domain", issuer)
	}
}

func TestAuthFlow_PasskeyLogin_CreatesSession(t *testing.T) {
	t.Parallel()
	srv, database := setupIntegrationEnv(t)

	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}

	state := "test-state-123"

	// 1. GET /authorize on the main mux.
	authorizeURL := srv.URL + "/authorize?client_id=test-client-id" +
		"&redirect_uri=" + url.QueryEscape(srv.URL+"/auth/callback") +
		"&response_type=code&scope=openid+profile&state=" + state
	authReq := authRequest(t, http.MethodGet, authorizeURL, nil)
	resp, err := noFollow.Do(authReq)
	if err != nil {
		t.Fatalf("GET /authorize: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize: status %d, want 302", resp.StatusCode)
	}
	loginLocation := resp.Header.Get("Location") // e.g. /login?id=xxx or full URL
	var loginURL string
	if strings.HasPrefix(loginLocation, "http") {
		loginURL = loginLocation
	} else {
		loginURL = srv.URL + loginLocation
	}

	// 2. GET /login — renders the page (no session cookie set here).
	loginResp, err := noFollow.Do(authRequest(t, http.MethodGet, loginURL, nil))
	if err != nil {
		t.Fatalf("GET /login: %v", err)
	}
	_, _ = io.Copy(io.Discard, loginResp.Body)
	_ = loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /login: status %d, want 200", loginResp.StatusCode)
	}

	parsedLoginURL, _ := url.Parse(loginURL)
	authRequestID := parsedLoginURL.Query().Get("id")

	// 3. GET /login/begin — start the ceremony, obtain the session cookie.
	beginResp, err := noFollow.Do(authRequest(t, http.MethodGet, srv.URL+"/login/begin", nil))
	if err != nil {
		t.Fatalf("GET /login/begin: %v", err)
	}
	_, _ = io.Copy(io.Discard, beginResp.Body)
	_ = beginResp.Body.Close()
	if beginResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /login/begin: status %d, want 200", beginResp.StatusCode)
	}
	sessionCookie := findCookie(beginResp.Cookies(), "bases-webauthn-session")
	if sessionCookie == nil {
		t.Fatal("GET /login/begin did not set bases-webauthn-session cookie")
	}

	// 4. POST /login — mock ceremony returns fixed credID.
	postBody, _ := json.Marshal(map[string]any{
		"authRequestID": authRequestID,
		"credential":    map[string]any{"id": "dGVzdC1jcmVkLTE", "type": "public-key", "response": map[string]any{}},
	})
	postReq := authRequest(t, http.MethodPost, srv.URL+"/login", bytes.NewReader(postBody))
	postReq.Header.Set("Content-Type", "application/json")
	postReq.AddCookie(sessionCookie)
	postResp, err := noFollow.Do(postReq)
	if err != nil {
		t.Fatalf("POST /login: %v", err)
	}
	_, _ = io.Copy(io.Discard, postResp.Body)
	_ = postResp.Body.Close()
	if postResp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /login: status %d, want 303", postResp.StatusCode)
	}

	// 4. GET /authorize/callback — provider issues code.
	authCbLocation := postResp.Header.Get("Location")
	var authCbURL string
	if strings.HasPrefix(authCbLocation, "http") {
		authCbURL = authCbLocation
	} else {
		authCbURL = srv.URL + authCbLocation
	}
	authCbReq := authRequest(t, http.MethodGet, authCbURL, nil)
	codeResp, err := noFollow.Do(authCbReq)
	if err != nil {
		t.Fatalf("GET /authorize/callback: %v", err)
	}
	_, _ = io.Copy(io.Discard, codeResp.Body)
	_ = codeResp.Body.Close()
	if codeResp.StatusCode != http.StatusFound {
		t.Fatalf("/authorize/callback: status %d, want 302", codeResp.StatusCode)
	}
	mgmtCallbackURL := codeResp.Header.Get("Location")
	if !strings.Contains(mgmtCallbackURL, "/auth/callback") {
		t.Fatalf("expected /auth/callback redirect, got %q", mgmtCallbackURL)
	}

	// 5. GET /auth/callback on the management mux (no special Host header).
	// Plant a state cookie matching the state in the redirect URL.
	parsedMgmt, _ := url.Parse(mgmtCallbackURL)
	cbReq, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, mgmtCallbackURL, nil)
	cbReq.AddCookie(&http.Cookie{Name: auth.StateCookieName, Value: parsedMgmt.Query().Get("state")})
	sessionResp, err := noFollow.Do(cbReq)
	if err != nil {
		t.Fatalf("GET /auth/callback: %v", err)
	}
	_, _ = io.Copy(io.Discard, sessionResp.Body)
	_ = sessionResp.Body.Close()

	sessCookie := findCookie(sessionResp.Cookies(), auth.SessionCookieName)
	if sessCookie == nil {
		t.Fatalf("expected session cookie after /auth/callback, status: %d", sessionResp.StatusCode)
	}

	// Verify the session record exists in the DB.
	var sessionUserID string
	if err := database.QueryRowContext(context.Background(),
		"SELECT user_id FROM sessions WHERE id = ?", sessCookie.Value).Scan(&sessionUserID); err != nil {
		t.Fatalf("session not found in DB: %v", err)
	}
}
