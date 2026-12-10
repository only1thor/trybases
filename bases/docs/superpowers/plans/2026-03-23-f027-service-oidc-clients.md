# F-027 Service OIDC Client Management Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Wire `OIDCClientStore` into the embedded OIDC provider (so per-service clients are recognised) and inject OIDC credentials as env vars into containers at install time.

**Architecture:** A `ClientLookup` interface (already in `oidcprovider` from F-026) is implemented by `authstore.OIDCClientStore`. `oidcprovider.storage` consults it for both `GetClientByClientID` and `AuthorizeClientIDSecret`. `install.run()` stores the service's redirect URI in `oidc_clients` (migration 6) and injects four env vars into the container launch.

**Tech Stack:** Go, SQLite, `net/http/httptest`

**Spec:** `docs/superpowers/specs/2026-03-23-auth-integration-design.md` (F-027 section)

**Prerequisite:** F-026 must be merged first (provides `ClientLookup` interface + `server.New` with provider param).

---

## File Map

| File | Action | Purpose |
|---|---|---|
| `internal/db/db.go` | Modify | Migration 6: `ALTER TABLE oidc_clients ADD COLUMN redirect_uri` |
| `internal/db/db_test.go` | Modify | Update migration count from 5 to 6 |
| `internal/authstore/oidc_clients.go` | Modify | Add `redirectURI` to `OIDCClient`; update `Insert`; add `GetByClientID`; add `ErrOIDCClientAlreadyExists` |
| `internal/authstore/oidc_clients_test.go` | Modify | Update existing tests; add `GetByClientID` + duplicate insert tests |
| `internal/oidcprovider/storage.go` | Modify | Update `GetClientByClientID` + `AuthorizeClientIDSecret` to consult `clientLookup` |
| `internal/oidcprovider/client.go` | Modify | Add `serviceClient` type implementing `op.Client` |
| `internal/oidcprovider/provider.go` | Modify | Add `clientLookup ClientLookup` param to `New()` |
| `internal/oidcprovider/storage_test.go` | Modify | Add tests for per-service client lookup and secret validation |
| `internal/install/install.go` | Modify | Pass `redirectURI` to `Insert`; inject OIDC env vars; extend rollback |
| `internal/install/install_test.go` | Modify | Update `Insert` call; add env var assertion tests |
| `cmd/bases/main.go` | Modify | Pass `clientLookup` to `oidcprovider.New` |

---

## Task 1: DB migration 6 — add `redirect_uri` column

**Files:**
- Modify: `internal/db/db.go`
- Modify: `internal/db/db_test.go`

The `oidc_clients` table was created in migration 5 without a `redirect_uri` column. Migration 6 adds it via `ALTER TABLE`.

- [ ] **Step 1: Write the failing test**

In `db_test.go`, update `TestOpen_Idempotent` to expect 6 migrations:
```go
// Change:
if count != 5 {
    t.Errorf("expected 5 applied migrations, got %d", count)
}
// To:
if count != 6 {
    t.Errorf("expected 6 applied migrations, got %d", count)
}
```

- [ ] **Step 2: Run to verify it fails**

```bash
cd /home/bases/src && /usr/local/go/bin/go test ./internal/db/... -run TestOpen_Idempotent -v
```

Expected: FAIL — got 5, want 6.

- [ ] **Step 3: Add migration 6 to `db.go`**

In `internal/db/db.go`, in the migrations slice, add after migration 5:

```go
// Migration 6: add redirect_uri to per-service OIDC client records.
`ALTER TABLE oidc_clients ADD COLUMN redirect_uri TEXT NOT NULL DEFAULT ''`,
```

- [ ] **Step 4: Run to verify it passes**

```bash
cd /home/bases/src && /usr/local/go/bin/go test ./internal/db/... -v -count=1
```

Expected: all PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/db/db.go internal/db/db_test.go
git commit -m "feat(f-027): migration 6 — add redirect_uri to oidc_clients"
```

---

## Task 2: Update `OIDCClientStore`

**Files:**
- Modify: `internal/authstore/oidc_clients.go`
- Modify: `internal/authstore/oidc_clients_test.go`

Four changes:
1. Add `RedirectURI string` to `OIDCClient` struct.
2. Add `ErrOIDCClientAlreadyExists` sentinel.
3. Update `Insert` to accept `redirectURI string` and persist it.
4. Add `GetByClientID(ctx, clientID)` method.

- [ ] **Step 1: Write failing tests first**

In `oidc_clients_test.go`, add at the end:

```go
// TestInsert_StoresRedirectURI verifies that Insert persists the redirect URI
// and returns it in the OIDCClient.
func TestInsert_StoresRedirectURI(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	client, err := s.Insert(context.Background(), "svc-uri", "https://svc.bases.test/auth/callback")
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}
	if client.RedirectURI != "https://svc.bases.test/auth/callback" {
		t.Errorf("RedirectURI: got %q, want %q", client.RedirectURI, "https://svc.bases.test/auth/callback")
	}
	// Verify via GetByServiceName that redirect_uri is stored.
	got, err := s.GetByServiceName(context.Background(), "svc-uri")
	if err != nil {
		t.Fatalf("GetByServiceName: %v", err)
	}
	if got.RedirectURI != "https://svc.bases.test/auth/callback" {
		t.Errorf("persisted RedirectURI: got %q, want %q", got.RedirectURI, "https://svc.bases.test/auth/callback")
	}
}

// TestInsert_DuplicateServiceName_ReturnsAlreadyExists verifies that inserting
// a service name that already exists returns ErrOIDCClientAlreadyExists.
func TestInsert_DuplicateServiceName_ReturnsAlreadyExists(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	if _, err := s.Insert(context.Background(), "dup-svc", "https://dup.bases.test/auth/callback"); err != nil {
		t.Fatalf("first Insert: %v", err)
	}
	_, err := s.Insert(context.Background(), "dup-svc", "https://dup.bases.test/auth/callback")
	if !errors.Is(err, authstore.ErrOIDCClientAlreadyExists) {
		t.Errorf("duplicate insert: got %v, want ErrOIDCClientAlreadyExists", err)
	}
}

// TestGetByClientID_Found verifies that GetByClientID returns the client
// matching the given client ID.
func TestGetByClientID_Found(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	inserted, err := s.Insert(context.Background(), "svc-lookup", "https://svc.bases.test/auth/callback")
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}
	got, err := s.GetByClientID(context.Background(), inserted.ClientID)
	if err != nil {
		t.Fatalf("GetByClientID: %v", err)
	}
	if got.ServiceName != "svc-lookup" {
		t.Errorf("ServiceName: got %q, want %q", got.ServiceName, "svc-lookup")
	}
	if got.RedirectURI != "https://svc.bases.test/auth/callback" {
		t.Errorf("RedirectURI: got %q", got.RedirectURI)
	}
}

// TestGetByClientID_NotFound verifies that GetByClientID returns
// ErrOIDCClientNotFound for an unknown client ID.
func TestGetByClientID_NotFound(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	_, err := s.GetByClientID(context.Background(), "nonexistent")
	if !errors.Is(err, authstore.ErrOIDCClientNotFound) {
		t.Errorf("got %v, want ErrOIDCClientNotFound", err)
	}
}
```

Also update the existing tests that call `s.Insert(ctx, "svc")` (without `redirectURI`) to add a redirect URI argument:
```go
// Every existing Insert call gets a second arg, e.g.:
s.Insert(ctx, "marki", "https://marki.bases.test/auth/callback")
```

- [ ] **Step 2: Run to verify tests fail**

```bash
cd /home/bases/src && /usr/local/go/bin/go test ./internal/authstore/... -run "TestInsert_Stores|TestInsert_Dup|TestGetByClientID" -v
```

Expected: compile errors (wrong number of args, missing methods). That's correct.

- [ ] **Step 3: Update `oidc_clients.go`**

```go
// Add sentinel:
var ErrOIDCClientAlreadyExists = errors.New("authstore: OIDC client already exists")

// Add RedirectURI to struct:
type OIDCClient struct {
    ServiceName  string
    ClientID     string
    ClientSecret string
    RedirectURI  string
    CreatedAt    time.Time
}

// Update Insert signature and body:
func (s *OIDCClientStore) Insert(ctx context.Context, serviceName, redirectURI string) (OIDCClient, error) {
    raw := make([]byte, 32)
    if _, err := rand.Read(raw); err != nil {
        return OIDCClient{}, fmt.Errorf("authstore: generating OIDC client secret: %w", err)
    }
    c := OIDCClient{
        ServiceName:  serviceName,
        ClientID:     uuid.New().String(),
        ClientSecret: base64.RawURLEncoding.EncodeToString(raw),
        RedirectURI:  redirectURI,
        CreatedAt:    time.Now().UTC().Truncate(time.Second),
    }
    _, err := s.db.ExecContext(ctx,
        `INSERT INTO oidc_clients (service_name, client_id, client_secret, redirect_uri, created_at) VALUES (?, ?, ?, ?, ?)`,
        c.ServiceName, c.ClientID, c.ClientSecret, c.RedirectURI, c.CreatedAt.Unix(),
    )
    if err != nil {
        if strings.Contains(err.Error(), "UNIQUE constraint") {
            return OIDCClient{}, ErrOIDCClientAlreadyExists
        }
        return OIDCClient{}, fmt.Errorf("authstore: inserting OIDC client: %w", err)
    }
    return c, nil
}

// Update GetByServiceName to scan redirect_uri:
func (s *OIDCClientStore) GetByServiceName(ctx context.Context, serviceName string) (OIDCClient, error) {
    var c OIDCClient
    var createdUnix int64
    err := s.db.QueryRowContext(ctx,
        `SELECT service_name, client_id, client_secret, redirect_uri, created_at FROM oidc_clients WHERE service_name = ?`,
        serviceName,
    ).Scan(&c.ServiceName, &c.ClientID, &c.ClientSecret, &c.RedirectURI, &createdUnix)
    if errors.Is(err, sql.ErrNoRows) {
        return OIDCClient{}, ErrOIDCClientNotFound
    }
    if err != nil {
        return OIDCClient{}, fmt.Errorf("authstore: getting OIDC client: %w", err)
    }
    c.CreatedAt = time.Unix(createdUnix, 0).UTC()
    return c, nil
}

// Add GetByClientID:
func (s *OIDCClientStore) GetByClientID(ctx context.Context, clientID string) (OIDCClient, error) {
    var c OIDCClient
    var createdUnix int64
    err := s.db.QueryRowContext(ctx,
        `SELECT service_name, client_id, client_secret, redirect_uri, created_at FROM oidc_clients WHERE client_id = ?`,
        clientID,
    ).Scan(&c.ServiceName, &c.ClientID, &c.ClientSecret, &c.RedirectURI, &createdUnix)
    if errors.Is(err, sql.ErrNoRows) {
        return OIDCClient{}, ErrOIDCClientNotFound
    }
    if err != nil {
        return OIDCClient{}, fmt.Errorf("authstore: getting OIDC client by client ID: %w", err)
    }
    c.CreatedAt = time.Unix(createdUnix, 0).UTC()
    return c, nil
}
```

Add `"strings"` to imports.

- [ ] **Step 4: Run tests**

```bash
cd /home/bases/src && /usr/local/go/bin/go test ./internal/authstore/... -v -count=1
```

Expected: all PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/authstore/oidc_clients.go internal/authstore/oidc_clients_test.go
git commit -m "feat(f-027): extend OIDCClientStore with redirectURI and GetByClientID"
```

---

## Task 3: Wire `ClientLookup` into `oidcprovider`

**Files:**
- Modify: `internal/oidcprovider/provider.go`
- Modify: `internal/oidcprovider/storage.go`
- Modify: `internal/oidcprovider/client.go`
- Modify: `internal/oidcprovider/storage_test.go` (or create if absent)

`OIDCClientStore` satisfies `ClientLookup` via a thin adaptor. The adaptor lives in `authstore` (Task 4 adds it). For now, write the provider changes against the `ClientLookup` interface and test with `MockClientLookup`.

- [ ] **Step 1: Write failing tests in `storage_test.go`**

Add to the existing provider/storage tests (or create `internal/oidcprovider/storage_test.go` if it doesn't exist):

```go
package oidcprovider_test

// mockClientLookup implements ClientLookup for testing.
type mockClientLookup struct {
    clients map[string]oidcprovider.ClientCredentials
}

func newMockClientLookup(entries ...oidcprovider.ClientCredentials) *mockClientLookup {
    m := &mockClientLookup{clients: make(map[string]oidcprovider.ClientCredentials)}
    for _, e := range entries {
        m.clients[e.ClientID] = e
    }
    return m
}

func (m *mockClientLookup) GetByClientID(_ context.Context, clientID string) (oidcprovider.ClientCredentials, error) {
    c, ok := m.clients[clientID]
    if !ok {
        return oidcprovider.ClientCredentials{}, oidcprovider.ErrClientNotFound
    }
    return c, nil
}

// TestStorage_GetClientByClientID_ServiceClient verifies that GetClientByClientID
// returns a service client from the ClientLookup.
func TestStorage_GetClientByClientID_ServiceClient(t *testing.T) {
    t.Parallel()
    // Build a provider with a MockClientLookup containing one service client.
    // (Use the oidcprovider test helper to create a provider; adjust as needed.)
    // This test verifies: provider.GetClientByClientID("svc-client-id") returns non-nil.
    // Full details depend on how oidcprovider exposes its storage for testing.
    // If no helper exists, create one as part of this task.
}

// TestStorage_AuthorizeClientIDSecret_ServiceClient verifies that
// AuthorizeClientIDSecret accepts a correct per-service secret.
func TestStorage_AuthorizeClientIDSecret_ServiceClient(t *testing.T) {
    t.Parallel()
    // ...
}

// TestStorage_AuthorizeClientIDSecret_WrongSecret verifies rejection.
func TestStorage_AuthorizeClientIDSecret_WrongSecret(t *testing.T) {
    t.Parallel()
    // ...
}
```

**Note:** If `oidcprovider` does not have test helpers that expose `storage` directly, you may need to test through the `Provider.Handler()` HTTP API — issue a real `/authorize` request with a per-service client ID and verify the response. Use the same `httptest.NewUnstartedServer` pattern from the F-026 integration test.

- [ ] **Step 2: Add `clientLookup` field to `storage` and update `provider.go`**

In `storage.go`, add to the `storage` struct:
```go
clientLookup ClientLookup // nil means only the management client is known
```

In `provider.go`, update `New()` to accept a `clientLookup ClientLookup` parameter (can be nil):
```go
func New(cfg Config, users *authstore.UserStore, codes *authstore.CodeManager, access *authstore.AccessTokenManager, refresh *authstore.RefreshTokenManager, pkce *authstore.PKCEManager, clientLookup ClientLookup) (*Provider, error) {
```

Store it: `stor.clientLookup = clientLookup`.

- [ ] **Step 3: Update `GetClientByClientID` in `storage.go`**

```go
func (s *storage) GetClientByClientID(ctx context.Context, clientID string) (op.Client, error) {
    if clientID == s.client.id {
        return s.client, nil
    }
    if s.clientLookup == nil {
        return nil, errClientNotFound
    }
    creds, err := s.clientLookup.GetByClientID(ctx, clientID)
    if errors.Is(err, ErrClientNotFound) {
        return nil, errClientNotFound
    }
    if err != nil {
        return nil, err
    }
    return newServiceClient(creds), nil
}
```

- [ ] **Step 4: Update `AuthorizeClientIDSecret` in `storage.go`**

```go
func (s *storage) AuthorizeClientIDSecret(ctx context.Context, clientID, clientSecret string) error {
    if clientID == s.client.id {
        if clientSecret != s.client.secret {
            return errInvalidClientCredentials
        }
        return nil
    }
    if s.clientLookup == nil {
        return errInvalidClientCredentials
    }
    creds, err := s.clientLookup.GetByClientID(ctx, clientID)
    if errors.Is(err, ErrClientNotFound) {
        return errInvalidClientCredentials
    }
    if err != nil {
        return err
    }
    if clientSecret != creds.ClientSecret {
        return errInvalidClientCredentials
    }
    return nil
}
```

- [ ] **Step 5: Add `serviceClient` to `client.go`**

```go
// serviceClient represents a per-service OIDC client.
type serviceClient struct {
    creds ClientCredentials
}

func newServiceClient(creds ClientCredentials) *serviceClient {
    return &serviceClient{creds: creds}
}

func (c *serviceClient) GetID() string                    { return c.creds.ClientID }
func (c *serviceClient) RedirectURIs() []string           { return c.creds.RedirectURIs }
func (c *serviceClient) PostLogoutRedirectURIs() []string { return nil }
func (c *serviceClient) ApplicationType() op.ApplicationType {
    return op.ApplicationTypeWeb
}
func (c *serviceClient) AuthMethod() oidc.AuthMethod {
    return oidc.AuthMethodBasic
}
func (c *serviceClient) ResponseTypes() []oidc.ResponseType {
    return []oidc.ResponseType{oidc.ResponseTypeCode}
}
func (c *serviceClient) GrantTypes() []oidc.GrantType {
    return []oidc.GrantType{oidc.GrantTypeCode, oidc.GrantTypeRefreshToken}
}
// LoginURL returns the relative URL to the WebAuthn login page for this client.
// It resolves to auth.<domain>/login?id=<authRequestID> because authMux is served on that subdomain.
func (c *serviceClient) LoginURL(authRequestID string) string {
    return "/login?id=" + authRequestID
}
func (c *serviceClient) AccessTokenType() op.AccessTokenType {
    return op.AccessTokenTypeBearer
}
func (c *serviceClient) IDTokenLifetime() time.Duration { return time.Hour }
func (c *serviceClient) DevMode() bool                  { return false }
func (c *serviceClient) RestrictAdditionalIdTokenScopes() func(scopes []string) []string {
    return func(s []string) []string { return s }
}
func (c *serviceClient) RestrictAdditionalAccessTokenScopes() func(scopes []string) []string {
    return func(s []string) []string { return s }
}
func (c *serviceClient) IsScopeAllowed(scope string) bool {
    return slices.Contains([]string{"openid", "profile", "email", "offline_access"}, scope)
}
func (c *serviceClient) IDTokenUserinfoClaimsAssertion() bool { return false }
func (c *serviceClient) ClockSkew() time.Duration             { return 0 }
```

- [ ] **Step 6: Update all `oidcprovider.New` call sites to pass `nil` for `clientLookup`**

Current call sites (both in tests and `cmd/bases/main.go`):
```bash
grep -rn "oidcprovider.New(" /home/bases/src
```

Add `nil` as the last argument to each call that doesn't yet pass `clientLookup`.

- [ ] **Step 7: Build and test**

```bash
cd /home/bases/src && /usr/local/go/bin/go build ./... && /usr/local/go/bin/go test ./internal/oidcprovider/... -v -count=1
```

Expected: all PASS.

- [ ] **Step 8: Commit**

```bash
git add internal/oidcprovider/provider.go internal/oidcprovider/storage.go internal/oidcprovider/client.go internal/oidcprovider/storage_test.go
git commit -m "feat(f-027): wire ClientLookup into oidcprovider for per-service clients"
```

---

## Task 4: Add `ClientLookup` adaptor to `authstore`

**Files:**
- Modify: `internal/authstore/oidc_clients.go`

`*OIDCClientStore` must satisfy `oidcprovider.ClientLookup`. Add a method that adapts `GetByClientID` to the interface's `ClientCredentials` return type.

**Important:** `oidcprovider.ClientCredentials` is defined in `oidcprovider` package. `authstore` importing `oidcprovider` would create a circular import (since `oidcprovider` imports `authstore`). To avoid this, do NOT import `oidcprovider` in `authstore`.

Instead, wire the adaptor externally — in `cmd/bases/main.go` (Task 5) — using a closure or a thin wrapper type defined in `main`:

```go
// In cmd/bases/main.go (no circular import):
type oidcClientLookup struct {
    store *authstore.OIDCClientStore
}

func (l *oidcClientLookup) GetByClientID(ctx context.Context, clientID string) (oidcprovider.ClientCredentials, error) {
    c, err := l.store.GetByClientID(ctx, clientID)
    if errors.Is(err, authstore.ErrOIDCClientNotFound) {
        return oidcprovider.ClientCredentials{}, oidcprovider.ErrClientNotFound
    }
    if err != nil {
        return oidcprovider.ClientCredentials{}, err
    }
    return oidcprovider.ClientCredentials{
        ClientID:     c.ClientID,
        ClientSecret: c.ClientSecret,
        RedirectURIs: []string{c.RedirectURI},
    }, nil
}
```

No changes to `authstore/oidc_clients.go` needed for this adaptor.

- [ ] **Step 1: Add the adaptor type to `cmd/bases/main.go`** (done as part of Task 5 below)

---

## Task 5: Update `install.go` for env var injection

**Files:**
- Modify: `internal/install/install.go`
- Modify: `internal/install/install_test.go`

`install.run()` currently calls `deps.OIDCClients.Insert(ctx, bf.Name)`. Update to pass `redirectURI` and inject env vars.

- [ ] **Step 1: Write failing tests**

In `install_test.go`, add:

```go
// TestInstall_AuthOIDC_InjectsEnvVars verifies that installing a service with
// auth: oidc injects OIDC env vars into the container launch.
func TestInstall_AuthOIDC_InjectsEnvVars(t *testing.T) {
	t.Parallel()
	// ... setup mockIncus that records env vars from LaunchInstance call
	// Run install with a Basefile that has auth: oidc
	// Assert env vars OIDC_CLIENT_ID, OIDC_CLIENT_SECRET, OIDC_ISSUER, OIDC_CALLBACK_URL are set
}

// TestInstall_AuthOIDC_RollbackDeletesOIDCClient verifies that if install fails
// after OIDCClientStore.Insert, the OIDC client row is deleted.
func TestInstall_AuthOIDC_RollbackDeletesOIDCClient(t *testing.T) {
	t.Parallel()
	// Inject a failure after the OIDC insert step (e.g., Incus returns error)
	// Assert OIDCClientStore.GetByServiceName returns ErrOIDCClientNotFound
}
```

- [ ] **Step 2: Update `install.go`**

In the OIDC install step (step 11 in `run()`), update the `Insert` call:

```go
if bf.Auth == "oidc" && deps.OIDCClients != nil {
    redirectURI := "https://" + subdomain + "/auth/callback"
    oidcClient, err := deps.OIDCClients.Insert(ctx, bf.Name, redirectURI)
    if err != nil {
        return rollback(fmt.Errorf("registering OIDC client: %w", err))
    }
    // Inject credentials into container env.
    if env == nil {
        env = make(map[string]string)
    }
    env["OIDC_CLIENT_ID"]     = oidcClient.ClientID
    env["OIDC_CLIENT_SECRET"] = oidcClient.ClientSecret
    env["OIDC_ISSUER"]        = "https://auth." + cfg.Domain
    env["OIDC_CALLBACK_URL"]  = redirectURI
}
```

**Note to implementer:** `env` must be passed to the Incus `LaunchInstance` call. Inspect `install.go` to find where the container is launched and how env vars are passed. If `LaunchInstance` doesn't currently accept env vars, add a `Env map[string]string` field to the launch parameters struct. Update the mock incus client in tests to record the env map.

Also extend the `rollback` function to call `deps.OIDCClients.Delete(ctx, bf.Name)` when rolling back after step 11:
```go
// In the rollback closure, add:
if deps.OIDCClients != nil {
    if delErr := deps.OIDCClients.Delete(ctx, bf.Name); delErr != nil {
        log.Printf("rollback: deleting OIDC client for %s: %v", bf.Name, delErr)
    }
}
```

- [ ] **Step 3: Run tests**

```bash
cd /home/bases/src && /usr/local/go/bin/go test ./internal/install/... -v -count=1
```

Expected: all PASS.

- [ ] **Step 4: Commit**

```bash
git add internal/install/install.go internal/install/install_test.go
git commit -m "feat(f-027): inject OIDC env vars into container at install time"
```

---

## Task 6: Update `cmd/bases/main.go`

**Files:**
- Modify: `cmd/bases/main.go`

Pass the `clientLookup` adaptor to `oidcprovider.New`.

- [ ] **Step 1: Add the adaptor type and wire it**

In `main.go`, add the `oidcClientLookup` adaptor type (as described in Task 4), then update the `oidcprovider.New` call to pass `&oidcClientLookup{store: oidcClients}` instead of `nil`:

```go
provider, err := oidcprovider.New(
    cfg.EmbeddedAuth,
    authstore.NewUserStore(database),
    authstore.NewCodeManager(database),
    authstore.NewAccessTokenManager(database),
    authstore.NewRefreshTokenManager(database),
    authstore.NewPKCEManager(database),
    &oidcClientLookup{store: oidcClients},  // F-027: per-service client lookup
)
```

- [ ] **Step 2: Build and test**

```bash
cd /home/bases/src && /usr/local/go/bin/go build ./... && /usr/local/go/bin/go test ./... -count=1
```

Expected: all PASS.

- [ ] **Step 3: Run lint**

```bash
cd /home/bases/src && golangci-lint run ./...
```

Expected: 0 issues.

- [ ] **Step 4: Commit**

```bash
git add cmd/bases/main.go
git commit -m "feat(f-027): wire OIDCClientStore into provider ClientLookup"
```

---

## Verification Gate

Before opening a PR, run all checks:

```bash
cd /home/bases/src
/usr/local/go/bin/go build ./...
/usr/local/go/bin/go vet ./...
/usr/local/go/bin/go test ./... -count=1
golangci-lint run ./...
```

All must pass cleanly (0 lint issues, 0 test failures).
