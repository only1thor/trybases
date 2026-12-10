# f-018-bases-oidc-rp

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-018
**Spec ref:** §6 (OIDC integration flow)
**Status:** Closed
**Depends on:** F-013 (Pocket ID bootstrap must be complete)
**Package:** `internal/pocketid/`, `internal/auth/`, `internal/db/`, `internal/server/`, `internal/config/`

---

## Design summary

bases registers itself as an OIDC client in Pocket ID during bootstrap and implements the
standard Authorization Code flow. Authenticated sessions are stored in a new `sessions` DB
table. All management routes require a valid session; missing or expired sessions redirect
to `/auth/login`.

**bases.yaml additions:**

```yaml
pocket_id:
  # existing fields from F-013 ...
  bases_client_id:     "<registered client ID>"
  bases_client_secret: "<registered client secret>"
```

**DB schema (new migration, added to `internal/db/db.go`):**

```sql
CREATE TABLE sessions (
    id         TEXT    PRIMARY KEY,   -- random 32-byte hex string
    user_id    TEXT    NOT NULL,      -- Pocket ID user sub/id claim
    username   TEXT    NOT NULL,      -- display name from userinfo
    groups     TEXT    NOT NULL,      -- JSON array, e.g. '["bases-admins"]'
    created_at INTEGER NOT NULL,      -- Unix timestamp (seconds)
    expires_at INTEGER NOT NULL       -- Unix timestamp (seconds); lifetime = 8 hours
);
CREATE INDEX sessions_user_id ON sessions(user_id);
CREATE INDEX sessions_expires_at ON sessions(expires_at);
```

**OIDC client registration (during bootstrap, after Pocket ID container is up):**

- Call `POST /api/oidc/clients` with name `"bases"` and `callbackURLs: ["https://<domain>/auth/callback"]`.
- Call `POST /api/oidc/clients/:id/secret` to generate and capture the client secret.
- Persist `client_id` and `client_secret` in `bases.yaml` under `pocket_id.bases_client_id` and `pocket_id.bases_client_secret`.
- Registration is idempotent: if `pocket_id.bases_client_id` is already set in `bases.yaml`, skip registration.

**OIDC flow:**

| Route                | Description |
|----------------------|-------------|
| `GET /auth/login`    | Build authorization URL and redirect to Pocket ID. State param = random 16-byte hex, stored in a short-lived `bases_oauth_state` cookie (5 min, SameSite=Lax). |
| `GET /auth/callback` | Validate state, exchange code for tokens, fetch userinfo (`GET /api/oidc/userinfo` with Bearer token), create session row, set `bases_session` cookie, redirect to `/`. |
| `GET /auth/logout`   | Delete session from DB, clear `bases_session` cookie, redirect to `/auth/login`. |

**Session cookie:** name `bases_session`, value = session ID, HttpOnly, SameSite=Lax, Secure, Expires = session `expires_at`.

**Session middleware:** applied to all management routes. Reads `bases_session` cookie, looks up session in DB, checks `expires_at`. If valid, attaches session to request context. If invalid or missing, redirects to `/auth/login`.

**Session invalidation:** `DeleteSessionsByUserID(db, userID string) error` — called by F-020 when group membership changes for a user.

**Pocket ID OIDC endpoints used:**

| Operation          | Endpoint                                                      |
|--------------------|---------------------------------------------------------------|
| Authorization URL  | `<pocket_id_base_url>/authorize` (standard OIDC)              |
| Token exchange     | `<pocket_id_base_url>/api/oidc/token`                         |
| Userinfo           | `<pocket_id_base_url>/api/oidc/userinfo` (Bearer token)       |
| Self-registration  | `POST /api/oidc/clients` + `POST /api/oidc/clients/:id/secret`|

**Userinfo claims used:** `sub` → `user_id`, `preferred_username` or `name` → `username`,
`groups` (array of group names) → `groups` (stored as JSON).

**Sentinel errors (package `internal/auth`):**

```go
var (
    ErrSessionNotFound    = errors.New("auth: session not found")
    ErrSessionExpired     = errors.New("auth: session expired")
    ErrStateMismatch      = errors.New("auth: oauth state mismatch")
    ErrTokenExchange      = errors.New("auth: token exchange failed")
    ErrUserinfoFetch      = errors.New("auth: userinfo fetch failed")
    ErrClientRegFailed    = errors.New("auth: bases OIDC client registration failed")
)
```

**Config struct additions (`internal/config/`):**

```go
type PocketIDConfig struct {
    EncryptionKey    string `yaml:"encryption_key"`
    StaticAPIKey     string `yaml:"static_api_key"`
    BasesClientID    string `yaml:"bases_client_id"`
    BasesClientSecret string `yaml:"bases_client_secret"`
}
```

---

## Open

(none)

---

## Closed

- [x] **T-014: VERIFY** — All automated gates passed (`go build ./...`, `go vet ./...`, `golangci-lint run ./...`, `go test ./...`). Manual end-to-end verified: session redirect to `/auth/login`, full login flow, logout clears cookie, `bases.yaml` has non-empty `pocket_id.bases_client_id` after bootstrap. Branch `feature/f-018-bases-oidc-rp` ready to merge.

- [x] **T-013: IMPL** — Wire bases self-registration into bootstrap sequence in
  `internal/pocketid/bootstrap.go` (or `cmd/bases/main.go`). After Pocket ID is up
  and health-checked (T-009 in F-013):
  1. If `cfg.PocketID.BasesClientID == ""`, call `RegisterBasesClient(ctx, callbackURL)`.
  2. Persist `client_id` and `client_secret` into `bases.yaml` via `config.Save`.
  3. On failure, log and continue (non-fatal in v0.1).

  `PocketIDConfig` extended with `BasesClientID` and `BasesClientSecret` in `internal/config/`.
  `registerOIDCClient()` called after bootstrap in `main.go`. `config.Save` preserves all fields.

- [x] **T-012: IMPL** — `RegisterBasesClient` already fully implemented as part of T-009 work
  in `internal/pocketid/client.go`. No further work required.

- [x] **T-011: IMPL** — Added handlers to `internal/server/`:
  - `handleAuthLogin`, `handleAuthCallback`, `handleAuthLogout` in `internal/server/`.
  - Auth routes (`GET /auth/login`, `GET /auth/callback`, `GET /auth/logout`) registered as public.
  - All management routes wrapped with `auth.RequireSession(store, next)` (conditional on OIDC being configured).
  - `Server` struct gains `authStore auth.SessionStore` and `oidcCfg auth.OIDCConfig` fields.

- [x] **T-010: IMPL** — Implement session middleware in `internal/auth/middleware.go`:
  `RequireSession(store SessionStore, next http.Handler) http.Handler`. Reads `bases_session`
  cookie; looks up session; checks expiry; attaches session to context via typed key.
  Provides `SessionFromContext(ctx context.Context) (db.Session, bool)`.

- [x] **T-009: IMPL** — Implement `internal/pocketid/client.go` `RegisterBasesClient`.
  POST to `/api/oidc/clients`, parse `id`, POST to `/api/oidc/clients/<id>/secret`, parse
  `secret`. Returns both on success; `ErrClientRegFailed` on any non-2xx.

- [x] **T-008: IMPL** — Create `internal/auth/` package with `SessionStore` interface,
  `OIDCConfig` struct, `NewSessionID()`, `NewStateToken()`, `BuildAuthURL`, `ExchangeCode`,
  `FetchUserinfo`, `UserInfo` type, and sentinel errors.

- [x] **T-007: IMPL** — Add `sessions` DB migration to `internal/db/db.go` and all CRUD
  helpers: `CreateSession`, `GetSession`, `DeleteSession`, `DeleteSessionsByUserID`,
  `PruneExpiredSessions`. Added `Session` struct with JSON-serialised `Groups` field.

- [x] **T-004: TEST** — Write unit tests for `internal/auth/oidc.go` OIDC helpers. Use
  `httptest.NewServer` to stub Pocket ID responses. Cover:
  - `BuildAuthURL(cfg, state string) string`: returns a URL containing `client_id`, `redirect_uri`,
    `state`, `response_type=code`, and `scope=openid profile groups`.
  - `ExchangeCode(ctx, cfg, code string) (accessToken string, err error)`: success case (200 +
    JSON with `access_token`); non-2xx returns `ErrTokenExchange`.
  - `FetchUserinfo(ctx, baseURL, accessToken string) (UserInfo, error)`: success case (200 +
    JSON with `sub`, `preferred_username`, `groups`); non-2xx returns `ErrUserinfoFetch`.
    Use `http.MaxBytesReader` on response body.
  - All tests use `t.Parallel()`.

- [x] **T-005: TEST** — Write unit tests for `internal/pocketid/client.go` bases self-
  registration. Use `httptest.NewServer`. Cover:
  - `RegisterBasesClient(ctx, callbackURL string) (clientID, secret string, err error)`:
    success path (POST clients → 201 + `{"id": "..."}`, then POST secret → 201 + `{"secret": "..."}`).
  - Non-2xx on clients call returns `ErrClientRegFailed`.
  - Non-2xx on secret call returns `ErrClientRegFailed`.
  - All tests use `t.Parallel()`.

- [x] **T-006: TEST** — Write handler tests for login/callback/logout in
  `internal/server/server_test.go` (or a dedicated `internal/server/auth_test.go`). Use
  `httptest` infrastructure and a stub `SessionStore`. Cover:
  - `GET /auth/login`: response is 302 to a URL starting with Pocket ID base URL; sets
    `bases_oauth_state` cookie.
  - `GET /auth/callback` with valid state cookie and stub exchange/userinfo: response is 302
    to `/`; sets `bases_session` cookie; session row is written.
  - `GET /auth/callback` with mismatched state: response is 400 or 302 to `/auth/login`.
  - `GET /auth/logout` with valid session cookie: response is 302 to `/auth/login`; session
    row is deleted; `bases_session` cookie is cleared (MaxAge=-1).
  - All tests use `t.Parallel()`.

- [x] **T-001: TEST** — Write unit tests for DB helpers in `internal/db/` for the `sessions`
  table. Use in-memory SQLite. Covers `CreateSession`, `GetSession`, `DeleteSession`,
  `DeleteSessionsByUserID`, `PruneExpiredSessions`. All tests use `t.Parallel()`.
  File: `internal/db/session_test.go`.

- [x] **T-002: TEST** — Write unit tests for `internal/auth/session.go` session generation.
  Covers `NewSessionID()` (64-char lowercase hex, two calls differ) and `NewStateToken()`
  (32-char lowercase hex). All tests use `t.Parallel()`.
  File: `internal/auth/session_test.go`.

- [x] **T-003: TEST** — Write unit tests for `internal/auth/middleware.go` session middleware.
  Uses `fakeStore` implementing `SessionStore`. Covers valid session, missing cookie,
  `ErrSessionNotFound`, and expired session cases. All tests use `t.Parallel()`.
  File: `internal/auth/middleware_test.go`.
