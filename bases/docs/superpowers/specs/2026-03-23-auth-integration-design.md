# Auth Integration Design: F-026 + F-027

**Date:** 2026-03-23
**Branch:** feature/f-025-embedded-auth (F-026 and F-027 follow on their own branches)
**Status:** Approved

---

## Overview

F-025 delivered the storage layer and embedded OIDC provider in isolation. This spec covers the two integration features that complete the end-to-end auth system:

- **F-026 — Management UI Auth:** Mount the OIDC provider and WebAuthn UI inside the management server; wire a passkey → OIDC code → session cookie login flow.
- **F-027 — Service OIDC Client Management:** Teach the OIDC provider to recognise per-service credentials; inject them as env vars at install time.

Primary verification: automated integration tests on in-memory SQLite. VM deploys are reserved for final smoke-testing.

---

## F-026 — Management UI Auth

### Architecture

`server.Server` handles both `bases.example.com` and `auth.bases.example.com` on the same listener. A new `authMux http.Handler` field is added. `Server.ServeHTTP` becomes an explicit `if/else` dispatch on `r.Host`:

```go
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
    if strings.HasSuffix(r.Host, "auth."+s.cfg.Domain) || r.Host == "auth."+s.cfg.Domain {
        s.authMux.ServeHTTP(w, r)
        return
    }
    s.setupGate(s.mux).ServeHTTP(w, r)
}
```

Auth endpoints are excluded from `setupGate` intentionally. The management auth routes (`/auth/login`, `/auth/callback`, `/auth/logout`) live on `mgmtMux` inside `setupGate` — this is acceptable because these routes are only reachable after setup is complete (setup_complete transitions to true before any login flow begins, and the management UI redirects to /setup until then).

`authMux` is assembled inside `Server.New` by mounting:
- `provider.Handler()` — handles `/authorize`, `/authorize/callback`, `/token`, `/userinfo`, `/jwks.json`, `/.well-known/openid-configuration`
- `authui.New(ceremony, provider, userStore, credStore, inviteStore)` — handles `/login`, `/register`

### Changes to `server.New`

Two parameters are added:

```go
func New(
    db *sql.DB,
    cfg *config.Config,
    incus install.IncusClient,
    caddy install.CaddyClient,
    installCfg install.Config,
    lc lifecycle.Deps,
    userStore *authstore.UserStore,
    inviteStore *authstore.InviteStore,
    credStore *authstore.CredentialStore,
    oidcClients *authstore.OIDCClientStore,
    provider *oidcprovider.Provider,  // NEW
    ceremony authui.Ceremony,         // NEW
) *Server
```

When `provider` is nil (existing tests that don't need auth), `authMux` is set to an `http.NotFoundHandler()`.

### Ceremony Interface and Session Cookie

The existing `authui.Ceremony` interface (`BeginLogin`, `FinishLogin`, `BeginRegistration`, `FinishRegistration`) and the `bases-webauthn-session` cookie pattern (opaque session key in cookie, ceremony-owned server-side state) are **not changed**.

### Data Flow (Login)

1. Client hits `GET https://auth.<domain>/authorize?client_id=...&redirect_uri=...&code_challenge=...`
2. Provider validates client and redirect URI, stores auth request, redirects to `/login?id=<authRequestID>`
3. `GET /login` — authui calls `Ceremony.BeginLogin(ctx)`, writes `sessionKey` to `bases-webauthn-session` cookie, returns WebAuthn challenge JSON
4. Browser calls `navigator.credentials.get()`
5. `POST /login` — authui reads `sessionKey` from cookie; calls `Ceremony.FinishLogin(ctx, sessionKey, body)` → `credID`; calls `creds.GetByID(ctx, credID)` → `userID`; calls `provider.CompleteLogin(ctx, authRequestID, userID)`; redirects to `/authorize/callback?id=<authRequestID>`
6. Provider issues code, redirects to `https://<domain>/auth/callback?code=...&state=...`
7. Existing `/auth/callback` handler exchanges code for token using `cfg.OIDC` credentials, validates ID token, creates session — **no changes**

**PKCE note:** The provider is configured with `CodeMethodS256: true`, enabling PKCE support. The management client uses `AuthMethodBasic` (client secret), so PKCE is optional for it. The integration test and the production `/auth/callback` handler must be verified to handle PKCE consistently: either both use PKCE (preferred) or neither does. This is an implementation decision for F-026 rather than a spec constraint.

**Prerequisite:** `cfg.EmbeddedAuth.ManagementRedirectURIs` must include `"https://<domain>/auth/callback"` — already set by the first-run bootstrap in `main.go`. The integration test must seed this value in the provider config.

**Known pre-existing issue (out of scope):** `postRegister` calls `CompleteLogin(ctx, req.AuthRequestID, userID)`. When `req.AuthRequestID` is empty (standalone registration not triggered by an OIDC flow), this returns `ErrAuthRequestNotFound` → 500. The current setup-page registration link does not initiate an OIDC flow first. This is a pre-existing design gap not introduced by F-026; it will be addressed in a future feature.

**Error paths:**
- Step 5: missing `bases-webauthn-session` cookie → 401 (existing)
- Step 5: `FinishLogin` error (expired/unknown session key) → 401 (existing)
- Step 5: `ErrCredentialNotFound` from `creds.GetByID` → 401 (existing)
- Step 5: `CompleteLogin` returns `ErrAuthRequestNotFound` → 500 (acceptable: expired auth request; user restarts login)

### Test Strategy

**Layer 1 — Integration (mock Ceremony):**
File: `internal/server/auth_integration_test.go`
- Full `server.Server` with real `oidcprovider.Provider`, real authstore (in-memory SQLite), `MockCeremony` (fixed `credID` → fixed `userID`)
- Pre-conditions: user + credential in authstore; `cfg.EmbeddedAuth.ManagementRedirectURIs = ["https://bases.test/auth/callback"]`; `cfg.OIDC` client credentials matching provider config
- Drives: `GET https://auth.bases.test/authorize` → `GET /login` → `POST /login` (with cookie) → `GET https://bases.test/auth/callback` → session cookie set
- Asserts: session cookie present; session record contains correct userID and groups

**Layer 2 — Unit (software authenticator):**
File: `internal/authui/ceremony_test.go`
- `RealCeremony` with real in-memory `CredentialStore`; software authenticator for real ECDSA assertions
- Tests: `BeginLogin` returns valid challenge; `FinishLogin` resolves correct `credID`; `FinishLogin` rejects replayed assertions; `FinishLogin` errors on unknown session key

---

## F-027 — Service OIDC Client Management

### Architecture

1. **Provider awareness:** A `ClientLookup` interface is defined in `oidcprovider` for injectable testability. Both `GetClientByClientID` and `AuthorizeClientIDSecret` are extended to use it.
2. **Redirect URI storage:** `OIDCClientStore.Insert` is extended to store the service's redirect URI (migration 6).
3. **Env var injection:** `install.run()` injects OIDC credentials as container env vars after `Insert`.

### ClientLookup Interface

Defined in `oidcprovider` for injectable testability (the `authstore` import already exists in `oidcprovider`, so this is not about avoiding an import):

```go
// oidcprovider/client_lookup.go
type ClientLookup interface {
    GetByClientID(ctx context.Context, clientID string) (ClientCredentials, error)
}

type ClientCredentials struct {
    ClientID     string
    ClientSecret string
    RedirectURIs []string
}

var ErrClientNotFound = errors.New("oidcprovider: client not found")
```

`*authstore.OIDCClientStore` satisfies this via a thin `GetByClientID` adaptor. `oidcprovider.Config` gains a `ClientLookup ClientLookup` field. `MockClientLookup` is provided in `oidcprovider` for isolation tests. `oidcprovider.New()` gains a `clientLookup ClientLookup` parameter; if nil, only the management client is recognised.

### OIDCClientStore Changes

**Migration 6:**
```sql
ALTER TABLE oidc_clients ADD COLUMN redirect_uri TEXT NOT NULL DEFAULT '';
```

Updated `Insert` signature:
```go
func (s *OIDCClientStore) Insert(ctx context.Context, serviceName, redirectURI string) (OIDCClient, error)
```

On duplicate `service_name` (PRIMARY KEY), returns `ErrOIDCClientAlreadyExists`. The `install.run()` caller treats this as an error — a service must be destroyed before re-installing.

New method:
```go
func (s *OIDCClientStore) GetByClientID(ctx context.Context, clientID string) (OIDCClient, error)
```

Returns `ErrOIDCClientNotFound` when absent. The `ClientLookup` adaptor wraps this, mapping `OIDCClient` → `ClientCredentials{..., RedirectURIs: []string{client.RedirectURI}}`.

### Provider Lookup Chain

```go
// GetClientByClientID
func (s *storage) GetClientByClientID(ctx context.Context, clientID string) (op.Client, error) {
    if clientID == s.client.id { return s.client, nil }
    if s.clientLookup == nil { return nil, errClientNotFound }
    creds, err := s.clientLookup.GetByClientID(ctx, clientID)
    if errors.Is(err, ErrClientNotFound) { return nil, errClientNotFound }
    if err != nil { return nil, err }
    return newServiceClient(creds), nil
}

// AuthorizeClientIDSecret
func (s *storage) AuthorizeClientIDSecret(ctx context.Context, clientID, secret string) error {
    if clientID == s.client.id {
        if secret != s.client.secret { return errInvalidClientCredentials }
        return nil
    }
    if s.clientLookup == nil { return errInvalidClientCredentials }
    creds, err := s.clientLookup.GetByClientID(ctx, clientID)
    if errors.Is(err, ErrClientNotFound) { return errInvalidClientCredentials }
    if err != nil { return err }
    if secret != creds.ClientSecret { return errInvalidClientCredentials }
    return nil
}
```

### serviceClient

`newServiceClient(creds ClientCredentials) op.Client` returns a `*serviceClient` mirroring `managementClient`. `LoginURL` returns `"/login?id="` — a relative path, resolved to `auth.<domain>/login?id=` by the browser, identical to the management client. All other `op.Client` methods mirror `managementClient`.

### Env Var Injection (install.go)

Non-OIDC services (`bf.Auth != "oidc"`) do not call `Insert`. For OIDC services:

```go
// install.run(), step 11
client, err := deps.OIDCClients.Insert(ctx, bf.Name, "https://"+subdomain+"/auth/callback")
if err != nil { return rollback(fmt.Errorf("registering OIDC client: %w", err)) }
// Inject into container env map before Incus launch
env["OIDC_CLIENT_ID"]     = client.ClientID
env["OIDC_CLIENT_SECRET"] = client.ClientSecret
env["OIDC_ISSUER"]        = "https://auth." + cfg.Domain
env["OIDC_CALLBACK_URL"]  = "https://" + subdomain + "/auth/callback"
```

**Rollback:** `install.run()`'s rollback function is extended to call `deps.OIDCClients.Delete(ctx, bf.Name)` (best-effort, error ignored) for any failure after step 11.

### Test Strategy

**Unit tests** (`authstore/oidc_clients_test.go`):
- All existing `Insert` calls updated to pass `redirectURI`
- New: `Insert_StoresRedirectURI`, `Insert_DuplicateReturnsAlreadyExists`
- New: `GetByClientID_Found`, `GetByClientID_NotFound`

**Provider unit tests** (`internal/oidcprovider/storage_test.go`):
- `MockClientLookup` with one pre-seeded per-service client
- Assert `GetClientByClientID` returns service client for known ID; returns `errClientNotFound` for unknown
- Assert `AuthorizeClientIDSecret` accepts correct per-service secret; rejects wrong secret
- Assert both functions work when `clientLookup == nil` (management-only mode)

**Install integration test** (`internal/install/install_oidc_test.go`):
- Install service with `auth: oidc`; assert `OIDCClientStore.GetByServiceName` returns client with correct `redirect_uri`
- Assert env vars in mock Incus launch call

---

## Out of Scope

- Browser-side JavaScript for WebAuthn
- Invite/registration flow redesign
- Multi-tenant OIDC client scoping
- Token refresh / silent re-auth
- Fix for `postRegister` calling `CompleteLogin` with empty authRequestID (pre-existing, separate feature)

---

## Dependencies and Sequencing

```
F-025 (complete) → F-026 → F-027
```

F-026 introduces the `ClientLookup` interface and `server.New` signature. F-027 implements `ClientLookup` in `authstore` and wires it through. F-027 can start once the `ClientLookup` interface definition is merged via F-026.
