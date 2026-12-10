package server_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bases/internal/auth"
	"bases/internal/authstore"
	"bases/internal/config"
	"bases/internal/db"
	"bases/internal/install"
	"bases/internal/lifecycle"
	"bases/internal/server"
	"bases/internal/web"
)

// newUsersTestDB creates a fresh database for user management tests.
func newUsersTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	database.SetMaxOpenConns(1)
	t.Cleanup(func() { database.Close() })
	return database
}

// newTestUsersServer builds an OIDC-enabled server using the given database for authstore.
func newTestUsersServer(t *testing.T, oidcSrv *httptest.Server, database *sql.DB) http.Handler {
	t.Helper()
	userStore := authstore.NewUserStore(database)
	inviteStore := authstore.NewInviteStore(database)
	credStore := authstore.NewCredentialStore(database)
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
	installCfg := install.Config{DataBase: t.TempDir(), CaddyURL: "http://localhost:2019", Domain: "bases.test"}
	lcDeps := lifecycle.Deps{Incus: &mockLifecycleIncus{}, Caddy: &mockCaddy{}, DB: database}
	srv := server.New(web.Deps{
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
	})
	t.Cleanup(func() { srv.Close() })
	return srv
}


// --- Service visibility tests (originally in users_test.go) ---

// GET /services -- non-admin session -- no Logs or Destroy buttons.
func TestServices_NonAdminSession_NoActionButtons(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertTestServiceFull(t, database, "stopped", testSourcePath)

	nonAdminSess := db.Session{
		ID:        "services-nonadmin-sess",
		UserID:    "u2",
		Username:  "bob",
		Groups:    []string{},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	insertSession(t, database, nonAdminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/services", nil)
	req.AddCookie(sessionCookie(nonAdminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, "Logs") {
		t.Errorf("expected no Logs button for non-admin; got Logs in body")
	}
	if strings.Contains(body, "Destroy") {
		t.Errorf("expected no Destroy button for non-admin; got Destroy in body")
	}
}

// GET /services -- admin session -- action buttons present.
func TestServices_AdminSession_HasActionButtons(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertTestServiceFull(t, database, "stopped", testSourcePath)

	adminSess := db.Session{
		ID:        "services-admin-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/services", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, `data-href="/services/marki"`) {
		t.Errorf("admin session: missing data-href for service row; body: %s", body)
	}
}
