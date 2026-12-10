package users_test

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"bases/internal/auth"
	"bases/internal/authstore"
	"bases/internal/config"
	"bases/internal/db"
	"bases/internal/users"
	"bases/internal/web"
)

// testCSRFToken is a fixed CSRF token used across test sessions and requests.
const testCSRFToken = "test-csrf-token" //nolint:gosec

// oidcStub returns an httptest.Server that handles /token and /userinfo.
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

// newTestDB creates a fresh in-memory database for tests.
func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	database.SetMaxOpenConns(1)
	t.Cleanup(func() { database.Close() })
	return database
}

// newTestMux builds an http.ServeMux with users routes registered.
func newTestMux(t *testing.T, oidcSrv *httptest.Server, database *sql.DB) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	cfg := &config.Config{
		Listen: ":8080", Domain: "bases.test",
		OIDC: auth.OIDCConfig{
			Issuer: oidcSrv.URL, ClientID: "bases-client",
			ClientSecret: "secret", RedirectURI: "http://bases.test/auth/callback",
		},
	}
	deps := web.Deps{
		DB:          database,
		Config:      cfg,
		Mux:         mux,
		UserStore:   authstore.NewUserStore(database),
		InviteStore: authstore.NewInviteStore(database),
		CredStore:   authstore.NewCredentialStore(database),
	}
	users.Register(deps)
	return mux
}

// insertUser is a test helper that inserts a user into the authstore.
func insertUser(t *testing.T, database *sql.DB, u authstore.User) {
	t.Helper()
	if err := authstore.NewUserStore(database).Insert(context.Background(), u); err != nil {
		t.Fatalf("insertUser: %v", err)
	}
}

// insertSession inserts a pre-built session into the DB for test setup.
func insertSession(t *testing.T, database *sql.DB, sess db.Session) {
	t.Helper()
	if err := db.CreateSession(t.Context(), database, sess); err != nil {
		t.Fatalf("insertSession: %v", err)
	}
}

// sessionCookie returns an http.Cookie for the given session ID.
func sessionCookie(id string) *http.Cookie {
	return &http.Cookie{Name: auth.SessionCookieName, Value: id}
}

// --- GET /users ---

func TestUsers_AdminSession_RendersUsers(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "bob@example.com", IsAdmin: false, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "users-admin-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/users", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "alice") {
		t.Errorf("expected username 'alice' in /users body; got: %s", body)
	}
	if !strings.Contains(body, "bob") {
		t.Errorf("expected username 'bob' in /users body; got: %s", body)
	}
	if !strings.Contains(body, "Passkeys") {
		t.Errorf("expected 'Passkeys' column header in /users body; got: %s", body)
	}
}

func TestUsers_NoSession_RedirectsToLogin(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	mux := newTestMux(t, stub, newTestDB(t))

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/users", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Errorf("status: got %d, want 302", rr.Code)
	}
	if !strings.HasSuffix(rr.Header().Get("Location"), "/auth/login") {
		t.Errorf("Location: got %q, want /auth/login", rr.Header().Get("Location"))
	}
}

func TestUsers_NonAdminSession_RedirectsToServices(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	mux := newTestMux(t, stub, database)

	nonAdminSess := db.Session{
		ID:        "users-nonadmin-sess",
		UserID:    "u2",
		Username:  "bob",
		Groups:    []string{},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	insertSession(t, database, nonAdminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/users", nil)
	req.AddCookie(sessionCookie(nonAdminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Errorf("status: got %d, want 302", rr.Code)
	}
	if !strings.HasSuffix(rr.Header().Get("Location"), "/services") {
		t.Errorf("Location: got %q, want /services", rr.Header().Get("Location"))
	}
}

// --- POST /users/invite ---

func TestInviteUser_Admin_ReturnsURL(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "invite-admin-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/invite", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "https://bases.test/register?token=") {
		t.Errorf("expected register URL in invite response; body: %s", rr.Body.String())
	}
}

func TestInviteUser_NonAdmin_Redirect(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	mux := newTestMux(t, stub, database)

	nonAdminSess := db.Session{
		ID:        "invite-nonadmin-sess",
		UserID:    "u2",
		Username:  "bob",
		Groups:    []string{},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, nonAdminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/invite", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(nonAdminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Errorf("status: got %d, want 302", rr.Code)
	}
	if rr.Header().Get("Location") != "/services" {
		t.Errorf("Location: got %q, want /services", rr.Header().Get("Location"))
	}
}

// --- POST /users/:id/grant-admin ---

func TestGrantAdmin_SetsAdminAndInvalidatesSessions(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "bob@example.com", IsAdmin: false, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "grant-admin-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	bobSess := db.Session{
		ID:        "bob-sess",
		UserID:    "u2",
		Username:  "bob",
		Groups:    []string{},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	insertSession(t, database, adminSess)
	insertSession(t, database, bobSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2/grant-admin", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}

	user, err := authstore.NewUserStore(database).GetByID(context.Background(), "u2")
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if !user.IsAdmin {
		t.Error("expected user.IsAdmin = true after grant-admin")
	}

	if _, err := db.GetSession(t.Context(), database, bobSess.ID); err == nil {
		t.Error("expected bob's session to be invalidated after grant-admin")
	}
}

func TestGrantAdmin_Failure_ReturnsErrorRow(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "grant-fail-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/nonexistent/grant-admin", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(strings.ToLower(body), "error") {
		t.Errorf("expected error content in grant-admin failure body; got: %s", body)
	}
}

// --- POST /users/:id/revoke-admin ---

func TestRevokeAdmin_SetsNonAdminAndInvalidatesSessions(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "bob@example.com", IsAdmin: true, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "revoke-admin-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	bobSess := db.Session{
		ID:        "bob-admin-sess",
		UserID:    "u2",
		Username:  "bob",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	insertSession(t, database, adminSess)
	insertSession(t, database, bobSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2/revoke-admin", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}

	user, err := authstore.NewUserStore(database).GetByID(context.Background(), "u2")
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if user.IsAdmin {
		t.Error("expected user.IsAdmin = false after revoke-admin")
	}

	if _, err := db.GetSession(t.Context(), database, bobSess.ID); err == nil {
		t.Error("expected bob's session to be invalidated after revoke-admin")
	}
}

func TestRevokeAdmin_Failure_ReturnsErrorRow(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "revoke-fail-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/nonexistent/revoke-admin", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}
}

// --- DELETE /users/:id ---

func TestRemoveUser_DeletesUserAndInvalidatesSessions(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "bob@example.com", IsAdmin: false, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "del-admin-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	bobSess := db.Session{
		ID:        "del-bob-sess",
		UserID:    "u2",
		Username:  "bob",
		Groups:    []string{},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	insertSession(t, database, adminSess)
	insertSession(t, database, bobSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/users/u2", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}

	_, err := authstore.NewUserStore(database).GetByID(context.Background(), "u2")
	if err == nil {
		t.Error("expected user 'u2' to be deleted")
	}

	if _, err := db.GetSession(t.Context(), database, bobSess.ID); err == nil {
		t.Error("expected bob's session to be deleted after user removal")
	}
}

func TestRemoveUser_CannotDeleteOwnAccount(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "self-del-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/users/u1", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "cannot delete your own account") {
		t.Errorf("expected error message in body; got: %s", rr.Body.String())
	}

	if _, err := authstore.NewUserStore(database).GetByID(context.Background(), "u1"); err != nil {
		t.Errorf("user should not be deleted when trying to delete own account: %v", err)
	}
}

// --- Page header counts ---

func TestUsers_PageHeaderCounts(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newTestDB(t)
	mux := newTestMux(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u3", Username: "carol", Email: "c@example.com", IsAdmin: true, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "count-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/users", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	body := rr.Body.String()
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if !strings.Contains(body, "3 accounts") {
		t.Errorf("expected '3 accounts' in subtitle; got: %s", body)
	}
	if !strings.Contains(body, "2 admins") {
		t.Errorf("expected '2 admins' in subtitle; got: %s", body)
	}
}

func TestUsers_RowLinksAndPips(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newTestDB(t)
	mux := newTestMux(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "row-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/users", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	body := rr.Body.String()
	if !strings.Contains(body, `href="/users/u1"`) {
		t.Errorf("expected link to /users/u1; got: %s", body)
	}
	if !strings.Contains(body, "passkey-none") {
		t.Errorf("expected passkey-none class for user with 0 passkeys; got: %s", body)
	}
}

// --- GET /users/{id} ---

func TestUserEdit_RendersPage(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newTestDB(t)
	mux := newTestMux(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "bob@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "edit-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/users/u2", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	body := rr.Body.String()
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body: %s", rr.Code, body)
	}
	if !strings.Contains(body, "bob") {
		t.Errorf("expected username 'bob' on edit page; got: %s", body)
	}
	if !strings.Contains(body, "bob@example.com") {
		t.Errorf("expected email on edit page; got: %s", body)
	}
	if !strings.Contains(body, "back-link") {
		t.Errorf("expected back-link to /users; got: %s", body)
	}
}

func TestUserEdit_NotFound(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newTestDB(t)
	mux := newTestMux(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "edit404-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/users/nobody", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
}

// --- POST /users/{id} ---

func TestUserUpdate_SetsUsernameAndEmail(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newTestDB(t)
	mux := newTestMux(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "update-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour), CSRFToken: testCSRFToken}
	insertSession(t, database, adminSess)

	form := url.Values{"username": {"bobby"}, "email": {"bobby@example.com"}}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2",
		strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d; body: %s", rr.Code, rr.Body.String())
	}
	u, err := authstore.NewUserStore(database).GetByID(context.Background(), "u2")
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if u.Username != "bobby" {
		t.Errorf("expected username 'bobby', got %q", u.Username)
	}
	if u.Email != "bobby@example.com" {
		t.Errorf("expected email 'bobby@example.com', got %q", u.Email)
	}
}

func TestUserUpdate_DuplicateUsername_RedirectsWithHumanMessage(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newTestDB(t)
	mux := newTestMux(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "update-dup-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour), CSRFToken: testCSRFToken}
	insertSession(t, database, adminSess)

	// Rename bob to alice — collides with the existing username.
	form := url.Values{"username": {"alice"}, "email": {"b@example.com"}}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2",
		strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d; body: %s", rr.Code, rr.Body.String())
	}
	loc := rr.Header().Get("Location")
	if !strings.HasPrefix(loc, "/users/u2?error=") {
		t.Fatalf("Location: got %q, want /users/u2?error=...", loc)
	}
	if !strings.Contains(loc, url.QueryEscape("That username is already taken.")) {
		t.Errorf("Location: got %q, want human-readable duplicate-username message", loc)
	}
	if strings.Contains(loc, "UNIQUE") {
		t.Errorf("Location leaks raw SQL error: %q", loc)
	}
}

// --- POST /users/{id}/passkeys/{credid}/remove ---

func TestPasskeyRemove_DeletesCredential(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newTestDB(t)
	mux := newTestMux(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "pkremove-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour), CSRFToken: testCSRFToken}
	insertSession(t, database, adminSess)

	credID := []byte("test-credential-id-01")
	cs := authstore.NewCredentialStore(database)
	if err := cs.Insert(context.Background(), authstore.Credential{
		ID: credID, UserID: "u2", PublicKey: []byte("pk"),
		AAGUID:    make([]byte, 16),
		CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("inserting credential: %v", err)
	}
	encodedID := base64.RawURLEncoding.EncodeToString(credID)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/users/u2/passkeys/"+encodedID+"/remove", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d; body: %s", rr.Code, rr.Body.String())
	}
	creds, err := cs.GetByUserID(context.Background(), "u2")
	if err != nil {
		t.Fatalf("GetByUserID: %v", err)
	}
	if len(creds) != 0 {
		t.Errorf("expected 0 credentials after remove, got %d", len(creds))
	}
}

// --- POST /users/{id}/remove ---

func TestUserRemove_DeletesAndRedirects(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newTestDB(t)
	mux := newTestMux(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "remove-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour), CSRFToken: testCSRFToken}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2/remove", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d; body: %s", rr.Code, rr.Body.String())
	}
	if loc := rr.Header().Get("Location"); loc != "/users" {
		t.Errorf("expected redirect to /users, got %q", loc)
	}
}

// --- POST /users/{id}/invite ---

func TestUserInvite_ReturnsURL(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newTestDB(t)
	mux := newTestMux(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "invite-per-user-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour), CSRFToken: testCSRFToken}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2/invite", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "register") {
		t.Errorf("expected register URL in response; got: %s", rr.Body.String())
	}
}

func TestUserInvite_TokenLinkedToUser(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newTestDB(t)
	mux := newTestMux(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "linked-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour), CSRFToken: testCSRFToken}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2/invite", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	var gotUserID string
	err := database.QueryRowContext(context.Background(),
		`SELECT user_id FROM invite_tokens WHERE user_id = 'u2' LIMIT 1`,
	).Scan(&gotUserID)
	if err != nil {
		t.Fatalf("querying invite token: %v", err)
	}
	if gotUserID != "u2" {
		t.Errorf("invite token user_id: got %q, want %q", gotUserID, "u2")
	}
}

func TestUserInvite_URLContainsToken(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newTestDB(t)
	mux := newTestMux(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "url-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour), CSRFToken: testCSRFToken}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2/invite", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "/register?token=") {
		t.Errorf("expected register URL in response; got: %s", rr.Body.String())
	}
}

// --- DELETE /users/:id — not found ---

func TestRemoveUser_NotFound_TreatedAsSuccess(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "notfound-del-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/users/nonexistent", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}
}

// --- Hardening: self-revoke, last-admin checks ---

func TestRevokeAdmin_Self_ReturnsError(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "self-revoke-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u1/revoke-admin", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "cannot revoke your own admin status") {
		t.Errorf("expected error message in body; got: %s", rr.Body.String())
	}
	u, _ := authstore.NewUserStore(database).GetByID(context.Background(), "u1")
	if !u.IsAdmin {
		t.Error("expected alice to remain admin after blocked self-revoke")
	}
}

func TestToggleAdmin_SelfRevokeHTMX_ReturnsForbidden(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "self-toggle-htmx-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u1/admin-toggle", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	req.Header.Set("HX-Request", "true")
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("status: got %d, want 403", rr.Code)
	}
	u, _ := authstore.NewUserStore(database).GetByID(context.Background(), "u1")
	if !u.IsAdmin {
		t.Error("expected alice to remain admin after blocked self-toggle")
	}
}

func TestToggleAdmin_SelfRevokeNoJS_Redirects(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "self-toggle-nojs-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u1/admin-toggle", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303", rr.Code)
	}
	u, _ := authstore.NewUserStore(database).GetByID(context.Background(), "u1")
	if !u.IsAdmin {
		t.Error("expected alice to remain admin after blocked self-toggle")
	}
}

func TestRevokeAdmin_LastAdmin_ReturnsError(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "bob@example.com", IsAdmin: true, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "last-admin-revoke-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2/revoke-admin", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "cannot remove the last admin") {
		t.Errorf("expected last-admin error in body; got: %s", rr.Body.String())
	}
	u, _ := authstore.NewUserStore(database).GetByID(context.Background(), "u2")
	if !u.IsAdmin {
		t.Error("expected bob to remain admin after blocked revoke")
	}
}

func TestRemoveUser_LastAdmin_ReturnsError(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "bob@example.com", IsAdmin: true, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "last-admin-delete-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/users/u2", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "cannot delete the last admin") {
		t.Errorf("expected last-admin error in body; got: %s", rr.Body.String())
	}
	_, err := authstore.NewUserStore(database).GetByID(context.Background(), "u2")
	if err != nil {
		t.Error("expected bob to still exist after blocked delete")
	}
}

func TestRemoveUser_LastAdmin_NoJS_Redirects(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "bob@example.com", IsAdmin: true, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database)

	adminSess := db.Session{
		ID:        "last-admin-nojs-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2/remove", nil)
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303", rr.Code)
	}
	_, err := authstore.NewUserStore(database).GetByID(context.Background(), "u2")
	if err != nil {
		t.Error("expected bob to still exist after blocked delete")
	}
}
