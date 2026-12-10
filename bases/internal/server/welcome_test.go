package server_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"bases/internal/auth"
	"bases/internal/config"
	"bases/internal/db"
	"bases/internal/install"
	"bases/internal/lifecycle"
	"bases/internal/server"
	"bases/internal/web"
)

// newTestOIDCServerFull builds a server with OIDC config and returns both the
// handler and the underlying DB so callers can insert sessions directly.
func newTestOIDCServerFull(t *testing.T, oidcSrv *httptest.Server) (http.Handler, *sql.DB) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	// SQLite in-memory databases are per-connection; limit to one connection so
	// all concurrent requests see the same data.
	database.SetMaxOpenConns(1)
	t.Cleanup(func() { database.Close() })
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
		DB:         database,
		Config:     cfg,
		Mux:        http.NewServeMux(),
		Incus:      &mockIncus{},
		Caddy:      &mockCaddy{},
		InstallCfg: installCfg,
		Lifecycle:  lcDeps,
	})
	t.Cleanup(func() { srv.Close() })
	return srv, database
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
