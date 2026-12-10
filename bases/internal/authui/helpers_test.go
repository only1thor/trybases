package authui_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"bases/internal/authstore"
	"bases/internal/authui"
	"bases/internal/db"
)

// errCeremonyFailed is a sentinel used by fake ceremony doubles to simulate failure.
var errCeremonyFailed = errors.New("authui_test: ceremony failed")

// noFollowClient does not follow redirects.
var noFollowClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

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

func doPostJSON(t *testing.T, ctx context.Context, rawURL string, body []byte, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("building POST %s: %v", rawURL, err)
	}
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := noFollowClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", rawURL, err)
	}
	return resp
}

// sessionCookieFrom extracts the WebAuthn session cookie from a response.
func sessionCookieFrom(resp *http.Response) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == authui.SessionCookieName {
			return c
		}
	}
	return nil
}

// fakeOIDCCompleter records the most recent CompleteLogin call.
type fakeOIDCCompleter struct {
	lastAuthRequestID string
	lastUserID        string
	err               error
	getServiceNameErr error
}

func (f *fakeOIDCCompleter) CompleteLogin(_ context.Context, authRequestID, userID string) error {
	f.lastAuthRequestID = authRequestID
	f.lastUserID = userID
	return f.err
}

func (f *fakeOIDCCompleter) GetServiceName(_ context.Context, _ string) (string, error) {
	if f.getServiceNameErr != nil {
		return "", f.getServiceNameErr
	}
	return "testservice", nil
}

// fakeCeremony is a test double for authui.Ceremony.
type fakeCeremony struct {
	beginLoginOptJSON []byte
	beginLoginKey     string
	beginLoginErr     error

	finishLoginCredID []byte
	finishLoginCount  uint32
	finishLoginErr    error

	beginRegOptJSON []byte
	beginRegKey     string
	beginRegErr     error

	finishRegCred authstore.Credential
	finishRegErr  error
}

func (f *fakeCeremony) BeginLogin(_ context.Context) ([]byte, string, error) {
	return f.beginLoginOptJSON, f.beginLoginKey, f.beginLoginErr
}

func (f *fakeCeremony) FinishLogin(_ context.Context, _ string, _ io.Reader) ([]byte, uint32, error) {
	return f.finishLoginCredID, f.finishLoginCount, f.finishLoginErr
}

func (f *fakeCeremony) BeginRegistration(_ context.Context, _, _ string) ([]byte, string, error) {
	return f.beginRegOptJSON, f.beginRegKey, f.beginRegErr
}

func (f *fakeCeremony) FinishRegistration(_ context.Context, _, _, _ string, _ io.Reader) (authstore.Credential, error) {
	return f.finishRegCred, f.finishRegErr
}

// testEnv holds the shared state for an authui test.
type testEnv struct {
	server    *httptest.Server
	sqlDB     *sql.DB
	users     *authstore.UserStore
	creds     *authstore.CredentialStore
	invites   *authstore.InviteStore
	completer *fakeOIDCCompleter
	ceremony  *fakeCeremony
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	database := openTestDB(t)
	users := authstore.NewUserStore(database)
	creds := authstore.NewCredentialStore(database)
	invites := authstore.NewInviteStore(database)
	completer := &fakeOIDCCompleter{}
	ceremony := &fakeCeremony{
		beginLoginOptJSON: []byte(`{"publicKey":{"challenge":"dGVzdA"}}`),
		beginLoginKey:     "test-login-session",
		beginRegOptJSON:   []byte(`{"publicKey":{"challenge":"cmVnVGVzdA"}}`),
		beginRegKey:       "test-reg-session",
	}

	h := authui.New(ceremony, completer, "bases.test", users, creds, invites)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	return &testEnv{
		server:    srv,
		sqlDB:     database,
		users:     users,
		creds:     creds,
		invites:   invites,
		completer: completer,
		ceremony:  ceremony,
	}
}

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

// insertExpiredInvite inserts an invite token whose expiry is in the past.
func insertExpiredInvite(t *testing.T, sqlDB *sql.DB) string {
	t.Helper()
	const token = "test-expired-invite"
	past := time.Now().Add(-time.Hour).Unix()
	_, err := sqlDB.ExecContext(context.Background(),
		`INSERT INTO invite_tokens (token, user_id, created_at, expires_at, used) VALUES (?, '', ?, ?, 0)`,
		token, past, past,
	)
	if err != nil {
		t.Fatalf("inserting expired invite: %v", err)
	}
	return token
}

// insertNewUserInvite inserts a new-user invite (no UserID) and returns its token.
func insertNewUserInvite(t *testing.T, env *testEnv) string {
	t.Helper()
	inv, err := env.invites.Generate(context.Background(), time.Hour)
	if err != nil {
		t.Fatalf("Generate invite: %v", err)
	}
	return inv.Token
}

// insertExistingUserInvite inserts an existing-user invite (with UserID) and returns its token.
func insertExistingUserInvite(t *testing.T, env *testEnv, userID string) string {
	t.Helper()
	inv, err := env.invites.GenerateForUser(context.Background(), time.Hour, userID)
	if err != nil {
		t.Fatalf("GenerateForUser: %v", err)
	}
	return inv.Token
}

// insertTestUserAuthUI inserts a test user into the authui test environment and returns the user ID.
func insertTestUserAuthUI(t *testing.T, env *testEnv) string {
	t.Helper()
	u := authstore.User{
		ID:        "u-authui-test-" + t.Name(),
		Username:  "testuser",
		Email:     "test@example.com",
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}
	if err := env.users.Insert(context.Background(), u); err != nil {
		t.Fatalf("Insert user: %v", err)
	}
	return u.ID
}
