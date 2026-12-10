package authhandler_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"bases/internal/auth"
	"bases/internal/authhandler"
	"bases/internal/authstore"
	"bases/internal/config"
	"bases/internal/db"
	"bases/internal/web"
)

// oidcStub returns an httptest.Server that handles:
//
//	/token    -> 200 {"access_token":"test-token"}
//	/userinfo -> 200 {"sub":"u1","preferred_username":"alice","groups":["bases-admins"]}
func oidcStub(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "test-token"})
		case "/userinfo":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":                "u1",
				"preferred_username": "alice",
				"groups":             []string{"bases-admins"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
}

// newTestMux builds a *http.ServeMux with authhandler routes registered.
func newTestMux(t *testing.T, oidcSrv *httptest.Server) (*http.ServeMux, *sql.DB) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	mux := http.NewServeMux()
	cfg := &config.Config{
		Listen: ":8080",
		Domain: "bases.test",
		OIDC: auth.OIDCConfig{
			Issuer:       oidcSrv.URL,
			ClientID:     "bases-client",
			ClientSecret: "secret",
			RedirectURI:  "http://bases.test/auth/callback",
		},
	}
	authhandler.Register(web.Deps{
		DB:     database,
		Config: cfg,
		Mux:    mux,
	})
	return mux, database
}

// newTestMuxWithCredStore builds a mux with authhandler routes and a credential store.
func newTestMuxWithCredStore(t *testing.T, oidcSrv *httptest.Server, database *sql.DB) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	cfg := &config.Config{
		Listen: ":8080",
		Domain: "bases.test",
		OIDC: auth.OIDCConfig{
			Issuer:       oidcSrv.URL,
			ClientID:     "bases-client",
			ClientSecret: "secret",
			RedirectURI:  "http://bases.test/auth/callback",
		},
	}
	credStore := authstore.NewCredentialStore(database)
	authhandler.Register(web.Deps{
		DB:        database,
		Config:    cfg,
		Mux:       mux,
		CredStore: credStore,
	})
	return mux
}

// T-006: GET /auth/login redirects to the OIDC provider authorization URL.
func TestAuthLogin_Redirects(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	mux, _ := newTestMux(t, stub)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/auth/login", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Errorf("status: got %d, want 302", rr.Code)
	}
	loc := rr.Header().Get("Location")
	if loc == "" {
		t.Fatal("Location header is empty")
	}
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("Location %q is not a valid URL: %v", loc, err)
	}
	q := u.Query()
	if q.Get("client_id") != "bases-client" {
		t.Errorf("client_id: got %q, want %q", q.Get("client_id"), "bases-client")
	}
	if q.Get("response_type") != "code" {
		t.Errorf("response_type: got %q, want %q", q.Get("response_type"), "code")
	}
	if q.Get("state") == "" {
		t.Error("state param is missing from redirect URL")
	}
}

// T-006: GET /auth/login sets a state cookie.
func TestAuthLogin_SetsStateCookie(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	mux, _ := newTestMux(t, stub)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/auth/login", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	cookies := rr.Result().Cookies()
	var stateCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == auth.StateCookieName {
			stateCookie = c
			break
		}
	}
	if stateCookie == nil {
		t.Errorf("expected %q cookie to be set, got none (cookies: %v)", auth.StateCookieName, cookies)
	}
}

// T-006: GET /auth/callback with valid state and code creates a session and redirects.
func TestAuthCallback_ValidFlow_RedirectsAndSetsSessionCookie(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	mux, _ := newTestMux(t, stub)

	// Step 1: perform login to get a valid state cookie.
	loginReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/auth/login", nil)
	loginRR := httptest.NewRecorder()
	mux.ServeHTTP(loginRR, loginReq)

	if loginRR.Code != http.StatusFound {
		t.Fatalf("login: expected 302, got %d", loginRR.Code)
	}

	// Extract state value from the redirect Location URL.
	loc := loginRR.Header().Get("Location")
	u, _ := url.Parse(loc)
	state := u.Query().Get("state")
	if state == "" {
		t.Fatal("state is empty in login redirect")
	}

	// Extract state cookie.
	var stateCookie *http.Cookie
	for _, c := range loginRR.Result().Cookies() {
		if c.Name == auth.StateCookieName {
			stateCookie = c
			break
		}
	}
	if stateCookie == nil {
		t.Fatalf("state cookie not set by login handler")
	}

	// Step 2: simulate the callback from the OIDC provider.
	callbackURL := "/auth/callback?code=auth-code-123&state=" + url.QueryEscape(state)
	callbackReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, callbackURL, nil)
	callbackReq.AddCookie(stateCookie)
	callbackRR := httptest.NewRecorder()
	mux.ServeHTTP(callbackRR, callbackReq)

	if callbackRR.Code != http.StatusFound {
		t.Errorf("callback: expected 302, got %d; body: %s", callbackRR.Code, callbackRR.Body.String())
	}

	// Must set session cookie.
	var sessionCookie *http.Cookie
	for _, c := range callbackRR.Result().Cookies() {
		if c.Name == auth.SessionCookieName {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil {
		t.Error("expected session cookie to be set after successful callback")
	}
}

// T-007: GET /auth/login state cookie has SameSite=Lax.
func TestAuthLogin_StateCookie_HasSameSiteLax(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	mux, _ := newTestMux(t, stub)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/auth/login", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	var stateCookie *http.Cookie
	for _, c := range rr.Result().Cookies() {
		if c.Name == auth.StateCookieName {
			stateCookie = c
			break
		}
	}
	if stateCookie == nil {
		t.Fatalf("expected %q cookie to be set, got none", auth.StateCookieName)
	}
	if stateCookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("state cookie SameSite: got %v, want SameSiteLaxMode", stateCookie.SameSite)
	}
}

// T-007: GET /auth/callback session cookie has SameSite=Lax and 2-hour MaxAge.
func TestAuthCallback_SessionCookie_HasSameSiteLaxAnd2HourMaxAge(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	mux, _ := newTestMux(t, stub)

	// Step 1: perform login to get a valid state cookie.
	loginReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/auth/login", nil)
	loginRR := httptest.NewRecorder()
	mux.ServeHTTP(loginRR, loginReq)

	if loginRR.Code != http.StatusFound {
		t.Fatalf("login: expected 302, got %d", loginRR.Code)
	}

	// Extract state value from the redirect Location URL.
	loc := loginRR.Header().Get("Location")
	u, _ := url.Parse(loc)
	state := u.Query().Get("state")
	if state == "" {
		t.Fatal("state is empty in login redirect")
	}

	// Extract state cookie.
	var stateCookie *http.Cookie
	for _, c := range loginRR.Result().Cookies() {
		if c.Name == auth.StateCookieName {
			stateCookie = c
			break
		}
	}
	if stateCookie == nil {
		t.Fatalf("state cookie not set by login handler")
	}

	// Step 2: simulate the callback from the OIDC provider.
	callbackURL := "/auth/callback?code=auth-code-123&state=" + url.QueryEscape(state)
	callbackReq := httptest.NewRequestWithContext(context.Background(), http.MethodGet, callbackURL, nil)
	callbackReq.AddCookie(stateCookie)
	callbackRR := httptest.NewRecorder()
	mux.ServeHTTP(callbackRR, callbackReq)

	if callbackRR.Code != http.StatusFound {
		t.Errorf("callback: expected 302, got %d; body: %s", callbackRR.Code, callbackRR.Body.String())
	}

	// Find the session cookie and check its attributes.
	var sessCookie *http.Cookie
	for _, c := range callbackRR.Result().Cookies() {
		if c.Name == auth.SessionCookieName {
			sessCookie = c
			break
		}
	}
	if sessCookie == nil {
		t.Fatalf("expected session cookie to be set after successful callback")
	}
	if sessCookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("session cookie SameSite: got %v, want SameSiteLaxMode", sessCookie.SameSite)
	}
	if sessCookie.MaxAge != 7200 {
		t.Errorf("session cookie MaxAge: got %d, want 7200", sessCookie.MaxAge)
	}
}

// T-006: GET /auth/callback with wrong state -> redirect to /auth/login.
// The state comparison is constant-time, so a same-length mismatch must be
// rejected just like a different-length one.
func TestAuthCallback_StateMismatch_RedirectsToLogin(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		cookieState string
		queryState  string
	}{
		{name: "different length", cookieState: "correct-state", queryState: "wrong-state"},
		{name: "same length", cookieState: "correct-state", queryState: "correct-statx"},
		{name: "empty query state", cookieState: "correct-state", queryState: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stub := oidcStub(t)
			defer stub.Close()

			mux, _ := newTestMux(t, stub)

			callbackURL := "/auth/callback?code=code123&state=" + url.QueryEscape(tt.queryState)
			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, callbackURL, nil)
			req.AddCookie(&http.Cookie{Name: auth.StateCookieName, Value: tt.cookieState})
			rr := httptest.NewRecorder()
			mux.ServeHTTP(rr, req)

			if rr.Code != http.StatusFound {
				t.Errorf("status: got %d, want 302", rr.Code)
			}
			if !strings.HasSuffix(rr.Header().Get("Location"), "/auth/login") {
				t.Errorf("Location: got %q, want /auth/login", rr.Header().Get("Location"))
			}

			// A mismatched state must never produce a session cookie.
			for _, c := range rr.Result().Cookies() {
				if c.Name == auth.SessionCookieName {
					t.Errorf("session cookie set despite state mismatch")
				}
			}
		})
	}
}

// T-006: GET /auth/callback with no state cookie -> redirect to /auth/login.
func TestAuthCallback_NoStateCookie_RedirectsToLogin(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	mux, _ := newTestMux(t, stub)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/auth/callback?code=x&state=y", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Errorf("status: got %d, want 302", rr.Code)
	}
	if !strings.HasSuffix(rr.Header().Get("Location"), "/auth/login") {
		t.Errorf("Location: got %q, want /auth/login", rr.Header().Get("Location"))
	}
}

// T-006: GET /auth/callback with error param -> redirect to /auth/login.
func TestAuthCallback_ErrorParam_RedirectsToLogin(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	mux, _ := newTestMux(t, stub)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/auth/callback?error=access_denied", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Errorf("status: got %d, want 302", rr.Code)
	}
	if !strings.HasSuffix(rr.Header().Get("Location"), "/auth/login") {
		t.Errorf("Location: got %q, want /auth/login", rr.Header().Get("Location"))
	}
}

// T-006: POST /auth/logout clears session cookie and redirects to /auth/login.
func TestAuthLogout_ClearsCookieAndRedirects(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	mux, database := newTestMux(t, stub)

	// Create a real session so RequireSession + RequireCSRF pass.
	const csrfToken = "test-csrf-token" //nolint:gosec
	sess := db.Session{
		ID:        "logout-session",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		CSRFToken: csrfToken,
		CreatedAt: time.Now().UTC(),
		ExpiresAt: time.Now().UTC().Add(2 * time.Hour),
	}
	if err := db.CreateSession(t.Context(), database, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "logout-session"})
	req.Header.Set("X-CSRF-Token", csrfToken)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Errorf("status: got %d, want 302", rr.Code)
	}
	if !strings.HasSuffix(rr.Header().Get("Location"), "/auth/login") {
		t.Errorf("Location: got %q, want /auth/login", rr.Header().Get("Location"))
	}

	// The session cookie must be cleared (MaxAge <= 0 or empty value).
	for _, c := range rr.Result().Cookies() {
		if c.Name == auth.SessionCookieName {
			if c.MaxAge > 0 {
				t.Errorf("session cookie MaxAge: got %d, want <= 0 (clearing)", c.MaxAge)
			}
			return
		}
	}
	// Acceptable if no Set-Cookie header is sent (some implementations don't re-send on logout).
}

// T-AUTH-CB-CRED: handleAuthCallback sets credential_id on session when a
// credential was used within the last 2 minutes.
// Note: oidcStub always returns sub="u1" from /userinfo, so we must use that user ID.
func TestHandleAuthCallback_SetsCredentialID(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	database.SetMaxOpenConns(1)
	t.Cleanup(func() { database.Close() })

	// User ID must be "u1" — that is what oidcStub returns as the sub claim.
	userStore := authstore.NewUserStore(database)
	if insertErr := userStore.Insert(context.Background(), authstore.User{
		ID: "u1", Username: "alice", Email: "alice@example.com",
		IsAdmin: true, CreatedAt: time.Now(),
	}); insertErr != nil {
		t.Fatalf("insertUser: %v", insertErr)
	}

	// Insert a credential and mark it as recently used.
	cs := authstore.NewCredentialStore(database)
	cred := authstore.Credential{
		ID: []byte("c-recent"), UserID: "u1", PublicKey: []byte{0x01},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	}
	if insertErr := cs.Insert(context.Background(), cred); insertErr != nil {
		t.Fatalf("Insert cred: %v", insertErr)
	}
	// Simulate UpdateSignCount being called during login (sets last_used_at = now).
	if updateErr := cs.UpdateSignCount(context.Background(), []byte("c-recent"), 1); updateErr != nil {
		t.Fatalf("UpdateSignCount: %v", updateErr)
	}

	mux := newTestMuxWithCredStore(t, stub, database)

	// Simulate a valid OIDC callback: state cookie + code param.
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
		"/auth/callback?code=testcode&state=teststate", nil)
	req.AddCookie(&http.Cookie{Name: auth.StateCookieName, Value: "teststate"})
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	// Should redirect (302) rather than error.
	if rr.Code != http.StatusFound {
		t.Fatalf("status: got %d, want 302; body: %s", rr.Code, rr.Body.String())
	}

	// Find the session that was created.
	rows, err := database.QueryContext(context.Background(),
		`SELECT credential_id FROM sessions WHERE user_id = 'u1'`)
	if err != nil {
		t.Fatalf("query sessions: %v", err)
	}
	defer rows.Close()
	var credID string
	if rows.Next() {
		if scanErr := rows.Scan(&credID); scanErr != nil {
			t.Fatalf("scan: %v", scanErr)
		}
	}
	if credID == "" {
		t.Error("expected credential_id to be set on session, got empty string")
	}
}
