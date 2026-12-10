package settings_test

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"bases/internal/auth"
	"bases/internal/authstore"
	"bases/internal/authui"
	"bases/internal/config"
	"bases/internal/db"
	"bases/internal/settings"
	"bases/internal/web"
)

// testCSRFToken is a fixed CSRF token used across test sessions and requests.
const testCSRFToken = "test-csrf-token" //nolint:gosec

// stubCeremony is a minimal authui.Ceremony that records calls and returns
// canned responses. Signatures must match authui.Ceremony exactly.
type stubCeremony struct {
	beginRegOptions []byte
	beginRegKey     string
	beginRegErr     error
	finishRegCred   authstore.Credential
	finishRegErr    error
}

func (s *stubCeremony) BeginLogin(_ context.Context) ([]byte, string, error) {
	return nil, "", nil
}
func (s *stubCeremony) FinishLogin(_ context.Context, _ string, _ io.Reader) ([]byte, uint32, error) {
	return nil, 0, nil
}
func (s *stubCeremony) BeginRegistration(_ context.Context, _, _ string) ([]byte, string, error) {
	return s.beginRegOptions, s.beginRegKey, s.beginRegErr
}
func (s *stubCeremony) FinishRegistration(_ context.Context, _, _, _ string, _ io.Reader) (authstore.Credential, error) {
	return s.finishRegCred, s.finishRegErr
}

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

// newTestMux builds an http.ServeMux with settings routes registered via the given deps.
func newTestMux(t *testing.T, oidcSrv *httptest.Server, database *sql.DB, ceremony authui.Ceremony) *http.ServeMux {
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
		DB:        database,
		Config:    cfg,
		Mux:       mux,
		UserStore: authstore.NewUserStore(database),
		CredStore: authstore.NewCredentialStore(database),
		Ceremony:  ceremony,
	}
	settings.Register(deps)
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

// insertCred is a test helper that inserts a credential into the credstore.
func insertCred(t *testing.T, database *sql.DB, c authstore.Credential) {
	t.Helper()
	if err := authstore.NewCredentialStore(database).Insert(context.Background(), c); err != nil {
		t.Fatalf("insertCred: %v", err)
	}
}

// --- Settings handler tests ---

// T-S-GET-01: GET /settings renders the correct active option for each stored pref.
func TestSettings_GET_ShowsActivePref(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	t.Cleanup(stub.Close)

	for _, pref := range []string{"auto", "light", "dark"} {
		t.Run(pref, func(t *testing.T) {
			t.Parallel()

			database := newTestDB(t)
			uid := "sg-" + pref
			insertUser(t, database, authstore.User{ID: uid, Username: "u" + pref, Email: uid + "@example.com", IsAdmin: false, CreatedAt: time.Now()})

			userStore := authstore.NewUserStore(database)
			if err := userStore.SetThemePref(context.Background(), uid, pref); err != nil {
				t.Fatalf("SetThemePref: %v", err)
			}

			mux := newTestMux(t, stub, database, nil)

			sess := db.Session{
				ID: uid + "-sess", UserID: uid, Username: "u" + pref,
				Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
			}
			insertSession(t, database, sess)

			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/settings", nil)
			req.AddCookie(sessionCookie(sess.ID))
			rr := httptest.NewRecorder()
			mux.ServeHTTP(rr, req)

			if rr.Code != http.StatusOK {
				t.Fatalf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
			}
			body := rr.Body.String()

			// Exactly one button should have the active CSS class.
			if strings.Count(body, `class="theme-option active"`) != 1 {
				t.Errorf("pref=%q: expected exactly 1 active button; body:\n%s", pref, body)
			}
			// Exactly one button should have aria-pressed="true".
			if strings.Count(body, `aria-pressed="true"`) != 1 {
				t.Errorf("pref=%q: expected exactly 1 aria-pressed=true; body:\n%s", pref, body)
			}
			// The page head must emit the correct data-theme-pref.
			if !strings.Contains(body, `data-theme-pref="`+pref+`"`) {
				t.Errorf("pref=%q: expected data-theme-pref=%q in page; body:\n%s", pref, pref, body)
			}
		})
	}
}

// T-S-GET-02: GET /settings unauthenticated -> 302 to /auth/login.
func TestSettings_GET_Unauthenticated_RedirectsToLogin(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	mux := newTestMux(t, stub, newTestDB(t), nil)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/settings", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Errorf("status: got %d, want 302", rr.Code)
	}
	if !strings.HasSuffix(rr.Header().Get("Location"), "/auth/login") {
		t.Errorf("Location: got %q, want /auth/login", rr.Header().Get("Location"))
	}
}

// T-S-POST-01: POST /settings with valid pref -> 303 redirect to /settings.
func TestSettings_POST_ValidPref_Redirects(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "sp1s", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database, nil)

	sess := db.Session{
		ID: "sp1s-sess", UserID: "sp1s", Username: "alice",
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, sess)

	for _, pref := range []string{"auto", "light", "dark"} {
		form := url.Values{"theme": {pref}}
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/settings",
			strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-CSRF-Token", testCSRFToken)
		req.AddCookie(sessionCookie(sess.ID))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)

		if rr.Code != http.StatusSeeOther {
			t.Errorf("pref=%q: status: got %d, want 303; body: %s", pref, rr.Code, rr.Body.String())
		}
		if rr.Header().Get("Location") != "/settings" {
			t.Errorf("pref=%q: Location: got %q, want /settings", pref, rr.Header().Get("Location"))
		}

		// Verify the preference was stored.
		userStore := authstore.NewUserStore(database)
		got, err := userStore.GetThemePref(context.Background(), "sp1s")
		if err != nil {
			t.Fatalf("pref=%q: GetThemePref: %v", pref, err)
		}
		if got != pref {
			t.Errorf("pref=%q: stored %q", pref, got)
		}
	}
}

// T-S-POST-02: POST /settings with invalid pref -> 400.
func TestSettings_POST_InvalidPref_Returns400(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "sp2s", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Now()})

	mux := newTestMux(t, stub, database, nil)

	sess := db.Session{
		ID: "sp2s-sess", UserID: "sp2s", Username: "alice",
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, sess)

	form := url.Values{"theme": {"invalid"}}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/settings",
		strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(sess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", rr.Code)
	}
}

// T-S-POST-03: POST /settings unauthenticated -> 302 to /auth/login.
func TestSettings_POST_Unauthenticated_RedirectsToLogin(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()

	mux := newTestMux(t, stub, newTestDB(t), nil)

	form := url.Values{"theme": {"dark"}}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/settings",
		strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Errorf("status: got %d, want 302", rr.Code)
	}
	if !strings.HasSuffix(rr.Header().Get("Location"), "/auth/login") {
		t.Errorf("Location: got %q, want /auth/login", rr.Header().Get("Location"))
	}
}

// --- Passkey handler tests ---

// T-PK-BEGIN-01: GET /settings/passkeys/begin-add unauthenticated -> 302.
func TestHandleBeginAddPasskey_Unauthenticated(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()

	mux := newTestMux(t, stub, newTestDB(t), &stubCeremony{})
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/settings/passkeys/begin-add", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusFound {
		t.Errorf("status: got %d, want 302", rr.Code)
	}
}

// T-PK-BEGIN-02: GET /settings/passkeys/begin-add authenticated -> 200 JSON.
func TestHandleBeginAddPasskey_Authenticated(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
	ceremony := &stubCeremony{
		beginRegOptions: []byte(`{"challenge":"dGVzdA"}`),
		beginRegKey:     "session-key-1",
	}
	mux := newTestMux(t, stub, database, ceremony)
	sess := db.Session{
		ID: "s1", UserID: "u1", Username: "alice",
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
	}
	insertSession(t, database, sess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/settings/passkeys/begin-add", nil)
	req.AddCookie(sessionCookie(sess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type: got %q, want application/json", ct)
	}
	var resp struct {
		Options    json.RawMessage `json:"options"`
		SessionKey string          `json:"sessionKey"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.SessionKey != "session-key-1" {
		t.Errorf("sessionKey = %q, want %q", resp.SessionKey, "session-key-1")
	}
}

// T-PK-RENAME-01: POST /settings/passkeys/{id}/rename with valid name -> 303 redirect.
func TestHandleRenamePasskey_Valid(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
	insertCred(t, database, authstore.Credential{
		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})

	mux := newTestMux(t, stub, database, &stubCeremony{})
	sess := db.Session{
		ID: "s1", UserID: "u1", Username: "alice",
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, sess)

	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
	form := url.Values{"name": {"My MacBook"}}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/settings/passkeys/"+credIDStr+"/rename", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(sess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("status: got %d, want 303; body: %s", rr.Code, rr.Body.String())
	}

	cs := authstore.NewCredentialStore(database)
	got, err := cs.GetByID(context.Background(), []byte("c1"))
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Name != "My MacBook" {
		t.Errorf("Name = %q, want %q", got.Name, "My MacBook")
	}
}

// T-PK-RENAME-02: POST rename with empty name -> 400.
func TestHandleRenamePasskey_EmptyName(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
	insertCred(t, database, authstore.Credential{
		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})
	mux := newTestMux(t, stub, database, &stubCeremony{})
	sess := db.Session{
		ID: "s1", UserID: "u1", Username: "alice",
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, sess)

	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
	form := url.Values{"name": {""}}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/settings/passkeys/"+credIDStr+"/rename", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(sess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", rr.Code)
	}
}

// T-PK-DELETE-01: POST delete with 2 credentials -> 303.
func TestHandleDeletePasskey_Valid(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
	insertCred(t, database, authstore.Credential{
		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})
	insertCred(t, database, authstore.Credential{
		ID: []byte("c2"), UserID: "u1", PublicKey: []byte{0x02},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})
	mux := newTestMux(t, stub, database, &stubCeremony{})
	sess := db.Session{
		ID: "s1", UserID: "u1", Username: "alice", CredentialID: "other-cred",
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, sess)

	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
	form := url.Values{}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/settings/passkeys/"+credIDStr+"/delete", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(sess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("status: got %d, want 303; body: %s", rr.Code, rr.Body.String())
	}
	cs := authstore.NewCredentialStore(database)
	if _, err := cs.GetByID(context.Background(), []byte("c1")); !errors.Is(err, authstore.ErrCredentialNotFound) {
		t.Errorf("expected credential to be deleted, got: %v", err)
	}
}

// T-PK-DELETE-02: POST delete last credential -> 400.
func TestHandleDeletePasskey_Last(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
	insertCred(t, database, authstore.Credential{
		ID: []byte("only"), UserID: "u1", PublicKey: []byte{0x01},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})
	mux := newTestMux(t, stub, database, &stubCeremony{})
	sess := db.Session{
		ID: "s1", UserID: "u1", Username: "alice",
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, sess)

	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("only"))
	form := url.Values{}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/settings/passkeys/"+credIDStr+"/delete", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(sess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", rr.Code)
	}
}

// T-PK-DELETE-04: POST delete with HX-Request header -> 200 empty body (HTMX removes element).
func TestHandleDeletePasskey_HTMX_ReturnsEmpty200(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
	insertCred(t, database, authstore.Credential{
		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})
	insertCred(t, database, authstore.Credential{
		ID: []byte("c2"), UserID: "u1", PublicKey: []byte{0x02},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})
	mux := newTestMux(t, stub, database, &stubCeremony{})
	sess := db.Session{
		ID: "s1", UserID: "u1", Username: "alice", CredentialID: "other-cred",
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, sess)

	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/settings/passkeys/"+credIDStr+"/delete", strings.NewReader(""))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(sess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", rr.Code)
	}
	if rr.Body.Len() != 0 {
		t.Errorf("body: got %q, want empty", rr.Body.String())
	}
}

// T-PK-EDIT-01: GET /settings/passkeys/{id}/edit returns edit-mode partial HTML.
func TestHandleGetPasskeyEdit_ReturnsEditPartial(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
	insertCred(t, database, authstore.Credential{
		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01}, Name: "My Key",
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})
	mux := newTestMux(t, stub, database, &stubCeremony{})
	sess := db.Session{
		ID: "s1", UserID: "u1", Username: "alice",
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
	}
	insertSession(t, database, sess)

	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
		"/settings/passkeys/"+credIDStr+"/edit", nil)
	req.AddCookie(sessionCookie(sess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, `passkey-rename-input`) {
		t.Errorf("expected passkey-rename-input in body; got:\n%s", body)
	}
	if !strings.Contains(body, `value="My Key"`) {
		t.Errorf("expected value=\"My Key\" in body; got:\n%s", body)
	}
	if !strings.Contains(body, `/rename`) {
		t.Errorf("expected /rename in form action; got:\n%s", body)
	}
}

// T-PK-EDIT-02: GET /settings/passkeys/{id}/edit for wrong user -> 404.
func TestHandleGetPasskeyEdit_WrongUser_Returns404(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@b.com", IsAdmin: false, CreatedAt: time.Now()})
	insertCred(t, database, authstore.Credential{
		ID: []byte("c1"), UserID: "u2", PublicKey: []byte{0x01},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})
	mux := newTestMux(t, stub, database, &stubCeremony{})
	// alice's session tries to access bob's credential
	sess := db.Session{
		ID: "s1", UserID: "u1", Username: "alice",
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
	}
	insertSession(t, database, sess)

	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
		"/settings/passkeys/"+credIDStr+"/edit", nil)
	req.AddCookie(sessionCookie(sess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", rr.Code)
	}
}

// T-PK-ITEM-01: GET /settings/passkeys/{id} returns view-mode partial HTML.
func TestHandleGetPasskeyItem_ReturnsViewPartial(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
	insertCred(t, database, authstore.Credential{
		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01}, Name: "My Key",
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})
	mux := newTestMux(t, stub, database, &stubCeremony{})
	sess := db.Session{
		ID: "s1", UserID: "u1", Username: "alice",
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
	}
	insertSession(t, database, sess)

	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
		"/settings/passkeys/"+credIDStr, nil)
	req.AddCookie(sessionCookie(sess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, `passkey-item`) {
		t.Errorf("expected passkey-item class in body; got:\n%s", body)
	}
	if !strings.Contains(body, `My Key`) {
		t.Errorf("expected passkey name in body; got:\n%s", body)
	}
	if strings.Contains(body, `passkey-rename-input`) {
		t.Errorf("unexpected passkey-rename-input in view mode; got:\n%s", body)
	}
}

// T-PK-ITEM-02: GET /settings/passkeys/{id} for wrong user -> 404.
func TestHandleGetPasskeyItem_WrongUser_Returns404(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@b.com", IsAdmin: false, CreatedAt: time.Now()})
	insertCred(t, database, authstore.Credential{
		ID: []byte("c1"), UserID: "u2", PublicKey: []byte{0x01},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})
	mux := newTestMux(t, stub, database, &stubCeremony{})
	sess := db.Session{
		ID: "s1", UserID: "u1", Username: "alice",
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
	}
	insertSession(t, database, sess)

	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
		"/settings/passkeys/"+credIDStr, nil)
	req.AddCookie(sessionCookie(sess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", rr.Code)
	}
}

// T-PK-RENAME-03: POST rename with HX-Request -> 200 with passkey-item partial containing the new name.
func TestHandleRenamePasskey_HTMX_ReturnsViewPartial(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
	insertCred(t, database, authstore.Credential{
		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})

	mux := newTestMux(t, stub, database, &stubCeremony{})
	sess := db.Session{
		ID: "s1", UserID: "u1", Username: "alice",
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, sess)

	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
	form := url.Values{"name": {"My MacBook"}}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/settings/passkeys/"+credIDStr+"/rename", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(sess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "passkey-item") {
		t.Errorf("body missing passkey-item class; got: %s", body)
	}
	if !strings.Contains(body, "My MacBook") {
		t.Errorf("body missing new name %q; got: %s", "My MacBook", body)
	}
}

// T-PK-DELETE-03: POST delete the current session's credential -> 400.
func TestHandleDeletePasskey_CurrentSession(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()

	database := newTestDB(t)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Now()})
	credIDStr := base64.RawURLEncoding.EncodeToString([]byte("c1"))
	insertCred(t, database, authstore.Credential{
		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})
	insertCred(t, database, authstore.Credential{
		ID: []byte("c2"), UserID: "u1", PublicKey: []byte{0x02},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Now(),
	})
	mux := newTestMux(t, stub, database, &stubCeremony{})
	// Session credentialID matches c1 -- trying to delete c1 should be rejected.
	sess := db.Session{
		ID: "s1", UserID: "u1", Username: "alice", CredentialID: credIDStr,
		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, sess)

	form := url.Values{}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/settings/passkeys/"+credIDStr+"/delete", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.AddCookie(sessionCookie(sess.ID))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", rr.Code)
	}
}
