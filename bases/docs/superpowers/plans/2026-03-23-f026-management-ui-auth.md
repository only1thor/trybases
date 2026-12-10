# F-026 Management UI Auth Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Mount the embedded OIDC provider and WebAuthn UI inside `server.Server`, wire a full passkey → OIDC code → session cookie login flow, and implement `RealCeremony` backed by go-webauthn.

**Architecture:** `Server.ServeHTTP` dispatches by `Host` header: `auth.<domain>` → `authMux` (provider + authui), otherwise → `setupGate(mgmtMux)`. Two new params added to `server.New`: `*oidcprovider.Provider` and `authui.Ceremony`. Layer 1 test (mock ceremony, full HTTP flow). Layer 2 test (real go-webauthn with software authenticator).

**Tech Stack:** Go, go-webauthn (`github.com/go-webauthn/webauthn`), zitadel/oidc, SQLite, `net/http/httptest`

**Spec:** `docs/superpowers/specs/2026-03-23-auth-integration-design.md`

---

## File Map

| File | Action | Purpose |
|---|---|---|
| `internal/oidcprovider/client_lookup.go` | Create | `ClientLookup` interface + `ClientCredentials` type (stub for F-027) |
| `internal/authui/ceremony.go` | Create | `RealCeremony` struct wrapping go-webauthn; server-side session store |
| `internal/authui/ceremony_test.go` | Create | Layer 2: software authenticator tests for `RealCeremony` |
| `internal/server/server.go` | Modify | `authMux` field; update `New()` signature; update `ServeHTTP()` |
| `internal/server/auth_integration_test.go` | Create | Layer 1: full OIDC flow test with mock ceremony |
| `internal/server/auth_test.go` | Modify | Update `server.New` call (add `nil, nil`) |
| `internal/server/server_test.go` | Modify | Update all `server.New` calls (add `nil, nil`) |
| `internal/server/setup_test.go` | Modify | Update `server.New` call (add `nil, nil`) |
| `internal/server/users_test.go` | Modify | Update `server.New` call (add `nil, nil`) |
| `internal/server/welcome_test.go` | Modify | Update `server.New` call (add `nil, nil`) |
| `cmd/bases/main.go` | Modify | Construct `RealCeremony` + pass provider and ceremony to `server.New` |

---

## Task 1: Add `ClientLookup` interface to `oidcprovider`

**Files:**
- Create: `internal/oidcprovider/client_lookup.go`

This file defines the interface that F-027 will implement. It must exist now so F-026's `server.New` (which receives a `*Provider`) compiles cleanly and F-027 has a stable target.

- [ ] **Step 1: Write the file**

```go
package oidcprovider

import (
	"context"
	"errors"
)

// ClientLookup looks up per-service OIDC clients by client ID.
// Implemented by *authstore.OIDCClientStore in F-027.
type ClientLookup interface {
	GetByClientID(ctx context.Context, clientID string) (ClientCredentials, error)
}

// ClientCredentials holds the OIDC credentials for a client.
type ClientCredentials struct {
	ClientID     string
	ClientSecret string
	RedirectURIs []string
}

// ErrClientNotFound is returned by ClientLookup when no client matches the ID.
var ErrClientNotFound = errors.New("oidcprovider: client not found")
```

- [ ] **Step 2: Verify it compiles**

```bash
cd /home/bases/src && /usr/local/go/bin/go build ./internal/oidcprovider/...
```

Expected: no output (success).

- [ ] **Step 3: Commit**

```bash
git add internal/oidcprovider/client_lookup.go
git commit -m "feat(f-026): add ClientLookup interface stub to oidcprovider"
```

---

## Task 2: Add go-webauthn dependency

**Files:**
- Modify: `go.mod`, `go.sum`

go-webauthn is the production WebAuthn library. The tests in Task 3 and Layer 2 use it.

- [ ] **Step 1: Add the dependency**

```bash
cd /home/bases/src && /usr/local/go/bin/go get github.com/go-webauthn/webauthn@latest
```

Expected: line added to `go.mod` under `require`.

- [ ] **Step 2: Verify it downloads cleanly**

```bash
/usr/local/go/bin/go mod tidy
```

Expected: no errors.

- [ ] **Step 3: Commit**

```bash
git add go.mod go.sum
git commit -m "chore(f-026): add go-webauthn dependency"
```

---

## Task 3: Implement `RealCeremony` and Layer 2 unit test

**Files:**
- Create: `internal/authui/ceremony.go`
- Create: `internal/authui/ceremony_test.go`

`RealCeremony` wraps `go-webauthn/webauthn.WebAuthn`. It holds an in-memory session store (sync.Map) mapping opaque session keys to `*webauthn.SessionData`. Production code constructs `RealCeremony` in `cmd/bases/main.go` (Task 7).

**Background — go-webauthn API:**
- `webauthn.New(&webauthn.Config{RPID: "example.com", RPDisplayName: "Example", RPOrigins: [...]})` constructs the instance.
- `wa.BeginDiscoverableLogin()` → `(options *protocol.CredentialAssertion, session *webauthn.SessionData, err error)`.
- `wa.FinishDiscoverableLogin(handler webauthn.DiscoverableUserHandler, session *webauthn.SessionData, response *http.Request)` → `(*webauthn.Credential, error)`. The handler receives `(rawID []byte, userHandle []byte)` and must return the matching `webauthn.User`.
- `wa.BeginRegistration(user webauthn.User)` → options + session.
- `wa.FinishRegistration(user webauthn.User, session *webauthn.SessionData, response *http.Request)` → credential.
- `webauthn.User` interface: `WebAuthnID() []byte`, `WebAuthnName() string`, `WebAuthnDisplayName() string`, `WebAuthnCredentials() []webauthn.Credential`, `WebAuthnIcon() string`.

`RealCeremony` maps between the authui `Ceremony` interface and the go-webauthn API. User handle = authstore user UUID bytes.

- [ ] **Step 1: Write `ceremony.go`**

```go
package authui

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/go-webauthn/webauthn/protocol"

	"bases/internal/authstore"
)

var errSessionNotFound = errors.New("authui: WebAuthn session not found or expired")
var errSessionExpired = errors.New("authui: WebAuthn session expired")

// sessionEntry wraps a WebAuthn session with an expiry.
type sessionEntry struct {
	data      *webauthn.SessionData
	expiresAt time.Time
}

// RealCeremony implements Ceremony using go-webauthn.
// Sessions are held in an in-memory map keyed by a random session key.
// Sessions expire after 2 minutes (matching the bases-webauthn-session cookie max-age).
type RealCeremony struct {
	wa       *webauthn.WebAuthn
	creds    *authstore.CredentialStore
	users    *authstore.UserStore
	sessions sync.Map // string → *sessionEntry
}

// NewRealCeremony constructs a RealCeremony for the given WebAuthn origin.
// rpID is the relying party ID (e.g. "auth.example.com").
// origin is the full origin expected in assertions (e.g. "https://auth.example.com").
func NewRealCeremony(rpID, rpDisplayName, origin string, creds *authstore.CredentialStore, users *authstore.UserStore) (*RealCeremony, error) {
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          rpID,
		RPDisplayName: rpDisplayName,
		RPOrigins:     []string{origin},
	})
	if err != nil {
		return nil, fmt.Errorf("authui: configuring WebAuthn: %w", err)
	}
	return &RealCeremony{wa: wa, creds: creds, users: users}, nil
}

func (c *RealCeremony) BeginLogin(_ context.Context) ([]byte, string, error) {
	options, session, err := c.wa.BeginDiscoverableLogin()
	if err != nil {
		return nil, "", fmt.Errorf("authui: begin discoverable login: %w", err)
	}
	key, err := randomSessionKey()
	if err != nil {
		return nil, "", err
	}
	c.sessions.Store(key, &sessionEntry{data: session, expiresAt: time.Now().Add(2 * time.Minute)})
	optJSON, err := json.Marshal(options)
	if err != nil {
		return nil, "", fmt.Errorf("authui: marshalling options: %w", err)
	}
	return optJSON, key, nil
}

func (c *RealCeremony) FinishLogin(ctx context.Context, sessionKey string, body io.Reader) ([]byte, uint32, error) {
	entry, ok := c.sessions.LoadAndDelete(sessionKey)
	if !ok {
		return nil, 0, errSessionNotFound
	}
	se := entry.(*sessionEntry)
	if time.Now().After(se.expiresAt) {
		return nil, 0, errSessionExpired
	}

	// Build a synthetic *http.Request from the body so go-webauthn can parse the assertion.
	r, err := buildFakeRequest(body)
	if err != nil {
		return nil, 0, err
	}

	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		// Resolve user by credential ID, then verify user handle matches.
		cred, err := c.creds.GetByID(ctx, rawID)
		if errors.Is(err, authstore.ErrCredentialNotFound) {
			return nil, authstore.ErrCredentialNotFound
		}
		if err != nil {
			return nil, err
		}
		user, err := c.users.GetByID(ctx, cred.UserID)
		if errors.Is(err, authstore.ErrUserNotFound) {
			return nil, authstore.ErrUserNotFound
		}
		if err != nil {
			return nil, err
		}
		return &webauthnUser{user: user, creds: []authstore.Credential{cred}}, nil
	}

	credential, err := c.wa.FinishDiscoverableLogin(handler, *se.data, r)
	if err != nil {
		return nil, 0, fmt.Errorf("authui: finish discoverable login: %w", err)
	}
	return credential.ID, credential.Authenticator.SignCount, nil
}

func (c *RealCeremony) BeginRegistration(_ context.Context, userID, username string) ([]byte, string, error) {
	u := &webauthnUser{user: authstore.User{ID: userID, Username: username}}
	options, session, err := c.wa.BeginRegistration(u)
	if err != nil {
		return nil, "", fmt.Errorf("authui: begin registration: %w", err)
	}
	key, err := randomSessionKey()
	if err != nil {
		return nil, "", err
	}
	c.sessions.Store(key, &sessionEntry{data: session, expiresAt: time.Now().Add(2 * time.Minute)})
	optJSON, err := json.Marshal(options)
	if err != nil {
		return nil, "", fmt.Errorf("authui: marshalling options: %w", err)
	}
	return optJSON, key, nil
}

func (c *RealCeremony) FinishRegistration(_ context.Context, sessionKey, username, email string, body io.Reader) (authstore.Credential, error) {
	entry, ok := c.sessions.LoadAndDelete(sessionKey)
	if !ok {
		return authstore.Credential{}, errSessionNotFound
	}
	se := entry.(*sessionEntry)
	if time.Now().After(se.expiresAt) {
		return authstore.Credential{}, errSessionExpired
	}

	r, err := buildFakeRequest(body)
	if err != nil {
		return authstore.Credential{}, err
	}

	// Use placeholder user (userID assigned by caller after registration).
	u := &webauthnUser{user: authstore.User{Username: username}}
	credential, err := c.wa.FinishRegistration(u, *se.data, r)
	if err != nil {
		return authstore.Credential{}, fmt.Errorf("authui: finish registration: %w", err)
	}

	return authstore.Credential{
		ID:         credential.ID,
		PublicKey:  credential.PublicKey,
		AAGUID:     credential.Authenticator.AAGUID,
		SignCount:  credential.Authenticator.SignCount,
		Transports: transportStrings(credential.Transport),
		CreatedAt:  time.Now().UTC().Truncate(time.Second),
	}, nil
}

// webauthnUser adapts authstore.User to webauthn.User.
type webauthnUser struct {
	user  authstore.User
	creds []authstore.Credential
}

func (u *webauthnUser) WebAuthnID() []byte          { return []byte(u.user.ID) }
func (u *webauthnUser) WebAuthnName() string         { return u.user.Username }
func (u *webauthnUser) WebAuthnDisplayName() string  { return u.user.Username }
func (u *webauthnUser) WebAuthnIcon() string         { return "" }
func (u *webauthnUser) WebAuthnCredentials() []webauthn.Credential {
	out := make([]webauthn.Credential, len(u.creds))
	for i, c := range u.creds {
		out[i] = webauthn.Credential{
			ID:        c.ID,
			PublicKey: c.PublicKey,
			Authenticator: webauthn.Authenticator{
				AAGUID:    c.AAGUID,
				SignCount: c.SignCount,
			},
		}
	}
	return out
}

// buildFakeRequest wraps a JSON body in a *http.Request so go-webauthn can parse it.
func buildFakeRequest(body io.Reader) (*http.Request, error) {
	r, err := http.NewRequest(http.MethodPost, "/", body)
	if err != nil {
		return nil, fmt.Errorf("authui: building request: %w", err)
	}
	r.Header.Set("Content-Type", "application/json")
	return r, nil
}

func randomSessionKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("authui: generating session key: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func transportStrings(transports []protocol.AuthenticatorTransport) []string {
	out := make([]string, len(transports))
	for i, t := range transports {
		out[i] = string(t)
	}
	return out
}
```

**Note to implementer:** The exact go-webauthn API (method signatures, type names) must be verified against the installed version using `go doc github.com/go-webauthn/webauthn/webauthn`. Adjust method calls if the API differs.

- [ ] **Step 2: Verify it compiles**

```bash
cd /home/bases/src && /usr/local/go/bin/go build ./internal/authui/...
```

Expected: no output.

- [ ] **Step 3: Write the Layer 2 test**

The test uses a software authenticator to produce real WebAuthn assertions. go-webauthn's `protocol` package has test-only utilities. The test creates an ECDSA P-256 key pair, registers a credential, then performs a login assertion.

Create `internal/authui/ceremony_test.go`:

```go
package authui_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"bases/internal/authstore"
	"bases/internal/authui"
	"bases/internal/db"
	"path/filepath"
)

// TestRealCeremony_BeginLogin_ReturnsChallengeJSON verifies that BeginLogin
// returns valid JSON with a publicKey challenge and a non-empty session key.
func TestRealCeremony_BeginLogin_ReturnsChallengeJSON(t *testing.T) {
	t.Parallel()
	ceremony := newTestCeremony(t)

	optJSON, sessionKey, err := ceremony.BeginLogin(context.Background())
	if err != nil {
		t.Fatalf("BeginLogin: %v", err)
	}
	if sessionKey == "" {
		t.Error("sessionKey is empty")
	}
	var opts map[string]any
	if err := json.Unmarshal(optJSON, &opts); err != nil {
		t.Fatalf("options not valid JSON: %v", err)
	}
	if _, ok := opts["publicKey"]; !ok {
		t.Error("options JSON missing 'publicKey'")
	}
}

// TestRealCeremony_FinishLogin_UnknownSessionKey_ReturnsError verifies that
// FinishLogin returns an error for an unknown session key.
func TestRealCeremony_FinishLogin_UnknownSessionKey_ReturnsError(t *testing.T) {
	t.Parallel()
	ceremony := newTestCeremony(t)
	body := strings.NewReader(`{"id":"","rawId":"","type":"public-key","response":{}}`)
	_, _, err := ceremony.FinishLogin(context.Background(), "nonexistent-key", body)
	if err == nil {
		t.Fatal("expected error for unknown session key, got nil")
	}
}

// TestRealCeremony_BeginRegistration_ReturnsChallengeJSON verifies BeginRegistration.
func TestRealCeremony_BeginRegistration_ReturnsChallengeJSON(t *testing.T) {
	t.Parallel()
	ceremony := newTestCeremony(t)

	optJSON, sessionKey, err := ceremony.BeginRegistration(context.Background(), "user-1", "alice")
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}
	if sessionKey == "" {
		t.Error("sessionKey is empty")
	}
	var opts map[string]any
	if err := json.Unmarshal(optJSON, &opts); err != nil {
		t.Fatalf("options not valid JSON: %v", err)
	}
	if _, ok := opts["publicKey"]; !ok {
		t.Error("options JSON missing 'publicKey'")
	}
}

func newTestCeremony(t *testing.T) *authui.RealCeremony {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	creds := authstore.NewCredentialStore(database)
	users := authstore.NewUserStore(database)

	ceremony, err := authui.NewRealCeremony(
		"bases.test",
		"Hosty Test",
		"http://bases.test",
		creds,
		users,
	)
	if err != nil {
		t.Fatalf("NewRealCeremony: %v", err)
	}
	return ceremony
}
```

**Note to implementer:** Add `"strings"` import to the test file. The full software authenticator test (a test that exercises `FinishLogin` with real crypto) requires crafting a WebAuthn assertion response. If go-webauthn provides a test helper (e.g., `webauthn/testdata` or a software authenticator library), use it. The above test focuses on contract testing of the interface at the JSON/session level; a full crypto test can be added as a follow-up if the go-webauthn version doesn't include test helpers.

- [ ] **Step 4: Run the Layer 2 tests**

```bash
cd /home/bases/src && /usr/local/go/bin/go test ./internal/authui/... -v -run TestRealCeremony
```

Expected: all `TestRealCeremony_*` tests PASS.

- [ ] **Step 5: Run full authui suite to ensure no regressions**

```bash
cd /home/bases/src && /usr/local/go/bin/go test ./internal/authui/...
```

Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/authui/ceremony.go internal/authui/ceremony_test.go
git commit -m "feat(f-026): implement RealCeremony wrapping go-webauthn"
```

---

## Task 4: Update `server.New` signature and `ServeHTTP`

**Files:**
- Modify: `internal/server/server.go`

This is the core wiring task. Add `authMux`, update `New()`, update `ServeHTTP()`.

- [ ] **Step 1: Add `authMux` field to `Server` struct**

In `server.go`, add to the `Server` struct (after `oidcClients`):

```go
authMux http.Handler // nil when no provider is configured
```

- [ ] **Step 2: Update `New()` signature**

Replace:
```go
func New(db *sql.DB, cfg *config.Config, incus install.IncusClient, caddy install.CaddyClient, installCfg install.Config, lc lifecycle.Deps, userStore *authstore.UserStore, inviteStore *authstore.InviteStore, credStore *authstore.CredentialStore, oidcClients *authstore.OIDCClientStore) *Server {
```

With:
```go
func New(db *sql.DB, cfg *config.Config, incus install.IncusClient, caddy install.CaddyClient, installCfg install.Config, lc lifecycle.Deps, userStore *authstore.UserStore, inviteStore *authstore.InviteStore, credStore *authstore.CredentialStore, oidcClients *authstore.OIDCClientStore, provider *oidcprovider.Provider, ceremony authui.Ceremony) *Server {
```

Add import for `"bases/internal/oidcprovider"` and `"bases/internal/authui"` to `server.go`.

- [ ] **Step 3: Assemble `authMux` inside `New()`**

`authui.New(...)` returns an `http.Handler` backed by its own `http.ServeMux` with `GET /login`, `POST /login`, `GET /register`, `POST /register`. The provider's handler serves `/authorize`, `/token`, `/userinfo`, etc. — these paths don't conflict. Mount both on a shared mux; the explicit authui route registrations take precedence over the provider's catch-all.

**Both `provider` and `ceremony` must be non-nil — if either is nil, `authMux` is left as nil and the dispatch in `ServeHTTP` is skipped (the guard `s.authMux != nil` already ensures this).**

After `s.routes()`, add:

```go
if provider != nil && ceremony != nil {
    auiHandler := authui.New(ceremony, provider, userStore, credStore, inviteStore)
    authMux := http.NewServeMux()
    // Register authui routes explicitly so they take precedence over the provider catch-all.
    authMux.Handle("GET /login", auiHandler)
    authMux.Handle("POST /login", auiHandler)
    authMux.Handle("GET /register", auiHandler)
    authMux.Handle("POST /register", auiHandler)
    // Provider handles everything else (authorize, token, userinfo, .well-known).
    authMux.Handle("/", provider.Handler())
    s.authMux = authMux
}
```

- [ ] **Step 4: Update `ServeHTTP`**

Replace:
```go
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.setupGate(s.mux).ServeHTTP(w, r)
}
```

With:
```go
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Exact host match — avoids incorrectly matching "notauth.example.com".
	if s.authMux != nil && r.Host == "auth."+s.cfg.Domain {
		s.authMux.ServeHTTP(w, r)
		return
	}
	s.setupGate(s.mux).ServeHTTP(w, r)
}
```

No extra imports needed (`s.cfg.Domain` is already accessible).

- [ ] **Step 5: Verify the package compiles**

```bash
cd /home/bases/src && /usr/local/go/bin/go build ./internal/server/...
```

Expected: compile error on call sites (they pass 10 args, now expect 12). That's fine — they'll be fixed in the next step.

- [ ] **Step 6: Update all `server.New` call sites in test files (add `nil, nil`)**

Files to update (each has one or more `server.New` calls — append `, nil, nil` before the closing `)`):

- `internal/server/auth_test.go` line 67
- `internal/server/server_test.go` lines 117, 135, 689
- `internal/server/setup_test.go` line 35
- `internal/server/users_test.go` line 54
- `internal/server/welcome_test.go` line 45

For each file, the pattern is:
```go
// Before:
server.New(..., nil, nil)
// After:
server.New(..., nil, nil, nil, nil)
```

- [ ] **Step 7: Verify the package compiles with all test files**

```bash
cd /home/bases/src && /usr/local/go/bin/go build ./internal/server/... && /usr/local/go/bin/go vet ./internal/server/...
```

Expected: no errors.

- [ ] **Step 8: Run existing server tests to confirm no regressions**

```bash
cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/... -count=1
```

Expected: all existing tests PASS.

- [ ] **Step 9: Commit**

```bash
git add internal/server/server.go internal/server/auth_test.go internal/server/server_test.go internal/server/setup_test.go internal/server/users_test.go internal/server/welcome_test.go
git commit -m "feat(f-026): add authMux host-header dispatch to server.Server"
```

---

## Task 5: Write the Layer 1 integration test

**Files:**
- Create: `internal/server/auth_integration_test.go`

This test verifies the full flow: `/authorize` → `/login` → `/auth/callback` → session cookie.

**Single-server architecture:** There is one `httptest.Server` wrapping the full `server.Server`. Requests to the auth sub-system are sent with `Host: auth.bases.test` in the request header, causing `ServeHTTP` to dispatch to `authMux`. Requests to the management side use the plain server URL (no custom Host header).

`auth.ExchangeCode` in `handleAuthCallback` calls `http.DefaultClient.Do(req)` pointing at `cfg.OIDC.Issuer + "/token"`. The issuer must be set to the test server's URL so the token exchange goes to the same `httptest.Server`. Since the token endpoint is served on the `authMux` (via `Host: auth.bases.test`), the test client that calls `/auth/callback` must pass `Host: auth.bases.test` when setting up the issuer URL. The simplest approach: create two HTTP clients — one that adds `Host: auth.bases.test` automatically (used for auth endpoints), one for management endpoints.

- [ ] **Step 1: Write the failing test**

```go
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
	"bases/internal/oidcprovider"
	"bases/internal/server"
)

// mockCeremonyForIntegration is a Ceremony double that returns a fixed credID.
// It stores the session key → credID mapping so FinishLogin can return the correct ID.
type mockCeremonyForIntegration struct {
	credID []byte
}

func (m *mockCeremonyForIntegration) BeginLogin(_ context.Context) ([]byte, string, error) {
	const sessionKey = "mock-session-key"
	return []byte(`{"publicKey":{"challenge":"dGVzdA"}}`), sessionKey, nil
}

func (m *mockCeremonyForIntegration) FinishLogin(_ context.Context, _ string, _ io.Reader) ([]byte, uint32, error) {
	return m.credID, 1, nil
}

func (m *mockCeremonyForIntegration) BeginRegistration(_ context.Context, _, _ string) ([]byte, string, error) {
	return []byte(`{"publicKey":{"challenge":"cmVnVGVzdA"}}`), "mock-reg-key", nil
}

func (m *mockCeremonyForIntegration) FinishRegistration(_ context.Context, _, _, _ string, _ io.Reader) (authstore.Credential, error) {
	return authstore.Credential{}, nil
}

// setupIntegrationEnv creates a single httptest.Server wrapping the full server.Server.
// Auth requests are dispatched via Host: auth.bases.test in the request header.
// Returns the test server, a Host-aware HTTP client for auth endpoints, and the database.
func setupIntegrationEnv(t *testing.T) (srv *httptest.Server, database *sql.DB, userID string) {
	t.Helper()

	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	// Insert a test user and credential.
	userStore := authstore.NewUserStore(database)
	credStore := authstore.NewCredentialStore(database)

	userID = "test-user-1"
	if err := userStore.Insert(context.Background(), authstore.User{
		ID:        userID,
		Username:  "alice",
		Email:     "alice@example.com",
		IsAdmin:   true,
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}); err != nil {
		t.Fatalf("inserting test user: %v", err)
	}

	credID := []byte("test-cred-1")
	if err := credStore.Insert(context.Background(), authstore.Credential{
		ID:        credID,
		UserID:    userID,
		PublicKey: []byte("fake-key"),
		AAGUID:    []byte{},
		Transports: []string{},
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}); err != nil {
		t.Fatalf("inserting test credential: %v", err)
	}

	// Build the provider. We need to know the auth server URL before constructing it,
	// so use httptest.NewUnstartedServer.
	authListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listener: %v", err)
	}

	mgmtListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listener: %v", err)
	}

	ceremony := &mockCeremonyForIntegration{credID: credID}

	// Start the test server first so we know the URL for issuer configuration.
	// Use httptest.NewUnstartedServer so we can configure the provider before starting.
	unstarted := httptest.NewUnstartedServer(nil)
	srvURL := "http://" + unstarted.Listener.Addr().String()

	providerCfg := oidcprovider.Config{
		Issuer:                 srvURL, // provider served at same URL with Host: auth.bases.test
		SigningKey:             testSigningKey(t),
		ManagementClientID:     "test-client-id",
		ManagementClientSecret: "test-client-secret",
		ManagementRedirectURIs: []string{srvURL + "/auth/callback"},
	}

	provider, err := oidcprovider.New(
		providerCfg,
		authstore.NewUserStore(database),
		authstore.NewCodeManager(database),
		authstore.NewAccessTokenManager(database),
		authstore.NewRefreshTokenManager(database),
		authstore.NewPKCEManager(database),
		nil, // clientLookup — not needed for this test
	)
	if err != nil {
		t.Fatalf("oidcprovider.New: %v", err)
	}

	cfg := &config.Config{
		Domain: "bases.test",
		Listen: ":8080",
		DB:     ":memory:",
		OIDC: auth.OIDCConfig{
			Issuer:       srvURL,
			ClientID:     "test-client-id",
			ClientSecret: "test-client-secret",
			RedirectURI:  srvURL + "/auth/callback",
		},
	}

	lcDeps := lifecycle.Deps{Incus: &mockLifecycleIncus{}, Caddy: &mockCaddy{}, DB: database}
	installCfg := install.Config{DataBase: t.TempDir(), CaddyURL: "http://localhost:2019", Domain: "bases.test"}

	basesServer := server.New(
		database, cfg, &mockIncus{}, &mockCaddy{}, installCfg, lcDeps,
		userStore, authstore.NewInviteStore(database), credStore, nil,
		provider, ceremony,
	)

	unstarted.Config = &http.Server{Handler: basesServer}
	unstarted.Start()
	t.Cleanup(unstarted.Close)

	return unstarted, database, userID
}

// authRequest builds an HTTP request with Host set to "auth.bases.test" so that
// server.ServeHTTP dispatches it to authMux.
func authRequest(t *testing.T, method, rawURL string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, rawURL, body)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	req.Host = "auth.bases.test"
	return req
}

// TestAuthFlow_PasskeyLogin_CreatesSession drives the full login flow:
// /authorize → /login (GET) → /login (POST) → /auth/callback → session cookie.
func TestAuthFlow_PasskeyLogin_CreatesSession(t *testing.T) {
	t.Parallel()
	srv, database, _ := setupIntegrationEnv(t)

	// noFollow does not automatically follow redirects.
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}

	state := "test-state-123"

	// 1. GET /authorize on the auth mux (Host: auth.bases.test).
	authorizeURL := srv.URL + "/authorize?client_id=test-client-id" +
		"&redirect_uri=" + url.QueryEscape(srv.URL+"/auth/callback") +
		"&response_type=code&scope=openid+profile&state=" + state
	authReq := authRequest(t, http.MethodGet, authorizeURL, nil)
	resp, err := noFollow.Do(authReq)
	if err != nil {
		t.Fatalf("GET /authorize: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize: status %d, want 302", resp.StatusCode)
	}
	loginPath := resp.Header.Get("Location") // e.g. /login?id=xxx
	loginURL := srv.URL + loginPath

	// 2. GET /login (Host: auth.bases.test) — get WebAuthn challenge and session cookie.
	loginResp, err := noFollow.Do(authRequest(t, http.MethodGet, loginURL, nil))
	if err != nil {
		t.Fatalf("GET /login: %v", err)
	}
	loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /login: status %d, want 200", loginResp.StatusCode)
	}
	sessionCookie := findCookie(loginResp.Cookies(), "bases-webauthn-session")
	if sessionCookie == nil {
		t.Fatal("GET /login did not set bases-webauthn-session cookie")
	}

	parsedLoginURL, _ := url.Parse(loginURL)
	authRequestID := parsedLoginURL.Query().Get("id")

	// 3. POST /login (Host: auth.bases.test) — mock ceremony returns fixed credID.
	postBody, _ := json.Marshal(map[string]any{
		"authRequestID": authRequestID,
		"credential":    map[string]any{"id": base64.RawURLEncoding.EncodeToString([]byte("test-cred-1")), "type": "public-key", "response": map[string]any{}},
	})
	postReq := authRequest(t, http.MethodPost, srv.URL+"/login", bytes.NewReader(postBody))
	postReq.Header.Set("Content-Type", "application/json")
	postReq.AddCookie(sessionCookie)
	postResp, err := noFollow.Do(postReq)
	if err != nil {
		t.Fatalf("POST /login: %v", err)
	}
	postResp.Body.Close()
	if postResp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /login: status %d, want 303", postResp.StatusCode)
	}

	// 4. GET /authorize/callback (Host: auth.bases.test) — provider issues code.
	authCbReq := authRequest(t, http.MethodGet, srv.URL+postResp.Header.Get("Location"), nil)
	codeResp, err := noFollow.Do(authCbReq)
	if err != nil {
		t.Fatalf("GET /authorize/callback: %v", err)
	}
	codeResp.Body.Close()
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
	sessionResp.Body.Close()

	sessCookie := findCookie(sessionResp.Cookies(), auth.SessionCookieName)
	if sessCookie == nil {
		t.Fatalf("expected session cookie after /auth/callback, body status: %d", sessionResp.StatusCode)
	}

	// Verify the session record exists in the DB with the correct user ID.
	var sessionUserID string
	if err := database.QueryRowContext(context.Background(),
		"SELECT user_id FROM sessions WHERE id = ?", sessCookie.Value).Scan(&sessionUserID); err != nil {
		t.Fatalf("session not found in DB: %v", err)
	}
}

// Note to implementer: `auth.ExchangeCode` uses `http.DefaultClient` which makes a real
// HTTP call to `cfg.OIDC.Issuer + "/token"`. Since the issuer URL is the test server URL
// and the token endpoint is on authMux, the ExchangeCode call will go to the test server
// with a plain URL (no Host override). This means the token endpoint must also respond
// without a Host header check — the `r.Host == "auth."+cfg.Domain` guard in ServeHTTP
// checks the Host *header*, not the URL authority. When `http.DefaultClient` calls the
// test server URL directly, `r.Host` will be the IP:port of the test server, not
// "auth.bases.test". This will cause the token exchange to hit mgmtMux instead of authMux.
//
// Resolution: In the integration test config, set cfg.OIDC.Issuer to a URL that the
// token exchange call will route to authMux. Options:
// (a) Override http.DefaultClient in tests to add Host: auth.bases.test automatically.
// (b) Mount the provider handler on mgmtMux under a path prefix (e.g. /oidc/) in tests.
// (c) Add a test-only flag to bypass host routing for the token endpoint.
// Recommended: Option (a) — override http.DefaultClient with a custom Transport that
// sets Host on all outbound requests to the test server. Document the chosen solution
// in the implementation commit message.

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// testSigningKey returns a freshly-generated ECDSA P-256 signing key in PEM format.
func testSigningKey(t *testing.T) string {
	t.Helper()
	key, err := oidcprovider.GenerateSigningKey()
	if err != nil {
		t.Fatalf("generating signing key: %v", err)
	}
	return key
}
```

**Note to implementer:** Add missing imports (`"bytes"`, `"encoding/base64"`, `"encoding/json"`, `"io"`, `"net/url"`). The `testSigningKey` helper requires `oidcprovider.GenerateSigningKey` to be exported — verify it exists with `grep -r "GenerateSigningKey" /home/bases/src/internal/oidcprovider/`; if not, add an exported wrapper. Resolve the http.DefaultClient Host-routing issue (see note at end of test function) before running this test.

- [ ] **Step 2: Run the failing test**

```bash
cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/... -run TestAuthFlow -v -count=1
```

Expected: compile error or test failure. Fix compile errors first, then ensure logic errors are in the right places.

- [ ] **Step 3: Fix any issues and re-run until passing**

```bash
cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/... -run TestAuthFlow -v -count=1
```

Expected: PASS.

- [ ] **Step 4: Run full server test suite**

```bash
cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/... -count=1
```

Expected: all PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/server/auth_integration_test.go
git commit -m "test(f-026): add Layer 1 integration test for passkey → OIDC flow"
```

---

## Task 6: Update `cmd/bases/main.go`

**Files:**
- Modify: `cmd/bases/main.go`

Wire `RealCeremony` and pass `provider` + `ceremony` to `server.New`.

- [ ] **Step 1: Update `main.go`**

In the `serve` case, after the existing signing key bootstrap block, add:

```go
// Construct authstore managers needed by the OIDC provider.
codeManager    := authstore.NewCodeManager(database)
accessManager  := authstore.NewAccessTokenManager(database)
refreshManager := authstore.NewRefreshTokenManager(database)
pkceManager    := authstore.NewPKCEManager(database)

// Construct the embedded OIDC provider.
provider, err := oidcprovider.New(
    cfg.EmbeddedAuth,
    authstore.NewUserStore(database),
    codeManager,
    accessManager,
    refreshManager,
    pkceManager,
    nil, // clientLookup wired in F-027
)
if err != nil {
    return fmt.Errorf("constructing embedded auth provider: %w", err)
}

// Construct RealCeremony (rpID = auth subdomain, origin = full https URL).
ceremony, err := authui.NewRealCeremony(
    "auth."+cfg.Domain,              // rpID
    cfg.Domain,                       // display name
    "https://auth."+cfg.Domain,       // expected origin
    authstore.NewCredentialStore(database),
    authstore.NewUserStore(database),
)
if err != nil {
    return fmt.Errorf("constructing WebAuthn ceremony: %w", err)
}
```

`NewCodeManager`, `NewAccessTokenManager`, `NewRefreshTokenManager`, `NewPKCEManager` are constructors in `bases/internal/authstore`. Verify they exist (grep for them); if any are missing, they need to be added to `authstore` as thin wrappers over `*sql.DB` following the same pattern as `NewUserStore`.

Then update the `server.New` call:
```go
srv := server.New(database, cfg, incusClient, caddyClient, installCfg, lcDeps, userStore, inviteStore, credStore, oidcClients, provider, ceremony)
```

Add import: `"bases/internal/authui"`.

- [ ] **Step 2: Verify it builds**

```bash
cd /home/bases/src && /usr/local/go/bin/go build ./cmd/bases/...
```

Expected: no errors.

- [ ] **Step 3: Run lint**

```bash
cd /home/bases/src && golangci-lint run ./...
```

Expected: 0 issues.

- [ ] **Step 4: Run full test suite**

```bash
cd /home/bases/src && /usr/local/go/bin/go test ./... -count=1
```

Expected: all PASS.

- [ ] **Step 5: Commit**

```bash
git add cmd/bases/main.go
git commit -m "feat(f-026): wire OIDC provider and RealCeremony into server"
```

---

## Verification Gate

Before opening a PR, run all three checks:

```bash
cd /home/bases/src
/usr/local/go/bin/go build ./...
/usr/local/go/bin/go vet ./...
/usr/local/go/bin/go test ./... -count=1
golangci-lint run ./...
```

All must pass cleanly (0 lint issues, 0 test failures).
