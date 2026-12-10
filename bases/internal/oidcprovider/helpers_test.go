package oidcprovider_test

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"bases/internal/authstore"
	"bases/internal/db"
	"bases/internal/oidcprovider"
)

const (
	testClientID     = "bases-mgmt"
	testClientSecret = "test-secret-value"
	testRedirectURI  = "http://localhost/callback"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

// noFollowClient is an http.Client that does not follow redirects.
var noFollowClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// doGet issues a GET request using noFollowClient and fails the test on error.
func doGet(t *testing.T, ctx context.Context, rawURL string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatalf("building GET %s: %v", rawURL, err)
	}
	resp, err := noFollowClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", rawURL, err)
	}
	return resp
}

// doPostForm issues a POST with form-encoded body using noFollowClient.
func doPostForm(t *testing.T, ctx context.Context, rawURL string, form url.Values) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL,
		io.NopCloser(strings.NewReader(form.Encode())))
	if err != nil {
		t.Fatalf("building POST %s: %v", rawURL, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := noFollowClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", rawURL, err)
	}
	return resp
}

type testEnv struct {
	provider    *oidcprovider.Provider
	server      *httptest.Server
	db          *sql.DB
	users       *authstore.UserStore
	oidcClients *authstore.OIDCClientStore
	issuer      string
}

// newTestEnv creates a Provider wired to an in-memory SQLite database and an
// httptest.Server. It registers t.Cleanup to close the server and database.
func newTestEnv(t *testing.T) testEnv {
	t.Helper()
	database := openTestDB(t)

	srv := httptest.NewUnstartedServer(nil)
	issuer := "http://" + srv.Listener.Addr().String()

	signingKey, err := oidcprovider.GenerateSigningKey()
	if err != nil {
		t.Fatalf("GenerateSigningKey: %v", err)
	}

	cfg := oidcprovider.Config{
		Issuer:                 issuer,
		SigningKey:             signingKey,
		ManagementClientID:     testClientID,
		ManagementClientSecret: testClientSecret,
		ManagementRedirectURIs: []string{testRedirectURI},
	}

	users := authstore.NewUserStore(database)
	codes := authstore.NewCodeManager(database)
	access := authstore.NewAccessTokenManager(database)
	refresh := authstore.NewRefreshTokenManager(database)
	pkce := authstore.NewPKCEManager(database)
	oidcClients := authstore.NewOIDCClientStore(database)

	p, err := oidcprovider.New(cfg, users, codes, access, refresh, pkce, oidcClients)
	if err != nil {
		t.Fatalf("oidcprovider.New: %v", err)
	}

	srv.Config.Handler = p.Handler()
	srv.Start()
	t.Cleanup(srv.Close)

	return testEnv{
		provider:    p,
		server:      srv,
		db:          database,
		users:       users,
		oidcClients: oidcClients,
		issuer:      issuer,
	}
}
