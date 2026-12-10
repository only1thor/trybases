# f-025-embedded-auth

> Managed by the PM agent. Do not edit directly.
>
> This feature is implemented in phases. Each phase is self-contained and can be merged independently.
> Phase order: A (storage) → B (OIDC provider) → C (auth UI + Caddy) → D (setup flow) → E (user management UI) → F (service OIDC + Pocket ID removal).
>
> Roles decision (2026-03-22): `is_admin` boolean flag only. Non-admins get read-only access to `GET /services`. Named groups and per-service ACL are deferred. See spec §9.3.

## Open

(none — all phases complete)

## Closed

### Phase D — Setup flow revision — CLOSED 2026-03-22

- [x] TEST: update `POST /setup` handler test — removing Pocket ID `CreateUser` call and `incus exec` step; assert that user is inserted directly into `users` table with admin flag; assert that session redirect goes to WebAuthn registration page
- [x] TEST: write test for setup completion page — verify it contains a "Register your passkey" link pointing to `https://auth.<domain>/register?token=<token>`
- [x] IMPL: update `POST /setup` handler — remove `pocketid.CreateUser` call; remove `incus exec pocket-id one-time-access-token` call; insert first user directly into `users` table with admin = true; generate invite token; render setup-complete page with passkey registration link
- [x] IMPL: remove `ExecFunc` interface and any incus exec wiring specific to setup (if no longer used elsewhere)
- [x] IMPL: update setup-complete HTML template — replace "Set up your passkey via Pocket ID" copy with "Register your passkey" link pointing to the embedded auth UI registration page

### Phase E — User management UI — CLOSED 2026-03-22

- [x] TEST: write handler test for `GET /users` — admin session renders user list from `users` table with username, email, admin badge, passkey count; non-admin → 302 to `/services`; no session → 302 to `/auth/login`
- [x] TEST: write handler test for `GET /services` with non-admin session — renders services list with no action buttons (no install, start, stop, destroy links); admin session renders full action set
- [x] TEST: write handler test for `POST /users/invite` — admin session generates invite token and returns invite URL; non-admin → 403
- [x] TEST: write handler test for `POST /users/:id/grant-admin` — sets `is_admin = true`; invalidates sessions for that user; returns updated row partial
- [x] TEST: write handler test for `POST /users/:id/revoke-admin` — sets `is_admin = false`; invalidates sessions for that user; returns updated row partial
- [x] TEST: write handler test for `DELETE /users/:id` — deletes user row; cascades to credentials and sessions; cannot delete own account; returns 200
- [x] IMPL: update `RequireAdmin` middleware — non-admin authenticated users redirect to `/services` instead of `/welcome`; remove the `/welcome` route if it is no longer reachable
- [x] IMPL: update `internal/server/templates/services.html` — action buttons (install, start, stop, destroy) are rendered only when the session user has `is_admin = true`; non-admin view is read-only
- [x] IMPL: update `internal/server/templates/users.html` — rewrite to use bases `users` table data (username, email, `is_admin` badge, passkey count); no group management UI; HTMX grant-admin/revoke-admin/invite/remove actions
- [x] IMPL: update user management handlers — `GET /users`, `POST /users/invite`, `POST /users/:id/grant-admin`, `POST /users/:id/revoke-admin`, `DELETE /users/:id` — backed by `UserStore` and `InviteStore` instead of Pocket ID API client

### Phase F — Service OIDC client management and Pocket ID removal — CLOSED 2026-03-22

- [x] TEST: write unit tests for `OIDCClientStore` — insert client, get by service name, delete by service name, cascade on service delete
- [x] TEST: update install flow test — service with `auth: oidc` creates a row in `oidc_clients` table with generated client ID and secret; no Pocket ID API call is made
- [x] TEST: update service removal test — `oidc_clients` row is deleted on service removal (cascade or explicit); no Pocket ID API call is made
- [x] TEST: write compilation test (build gate) — `internal/pocketid/` package does not exist; no import of it anywhere in the codebase
- [x] IMPL: implement `internal/authstore/oidc_clients.go` — `OIDCClientStore`; insert (generate client ID = UUID, client secret = 32-byte random URL-safe string), get by service name, delete
- [x] IMPL: update install flow — replace Pocket ID API calls with direct `OIDCClientStore.Insert`; update `oidc_clients` table FK if needed
- [x] IMPL: update service removal flow — replace Pocket ID API delete call with `OIDCClientStore.Delete`
- [x] IMPL: delete `internal/pocketid/` package entirely
- [x] IMPL: remove Pocket ID Incus container bootstrap from `run()` in `cmd/bases/main.go`
- [x] IMPL: remove `pocket_id` config block from config struct, YAML parsing, and all remaining references
- [x] IMPL: update spec §4 note about Pocket ID data directory — remove or annotate as superseded
- [x] IMPL: run full verification gate — `go build ./...`, `go vet ./...`, `golangci-lint run ./...`, `go test ./...` all clean; no references to `pocketid` package remain

## Closed

### Phase C — Auth UI and Caddy route — CLOSED 2026-03-22

- [x] TEST: write handler test for `GET /login` — unauthenticated request renders login page with WebAuthn assertion challenge; already-authenticated request redirects to return URL
- [x] TEST: write handler test for `POST /login` — valid WebAuthn assertion updates sign count and creates session; invalid assertion returns 401; unknown credential ID returns 401
- [x] TEST: write handler test for `GET /register` — valid invite token renders registration form; expired or used token returns 400
- [x] TEST: write handler test for `POST /register` — valid submission inserts user + WebAuthn credential + marks invite used; duplicate username returns 400; invalid assertion returns 400
- [x] TEST: write integration test for Caddy auth route — `auth.<domain>` resolves to bases auth listener; management UI route is unaffected
- [x] IMPL: implement `internal/authui/` package — Go HTML templates for: login page (passkey prompt), registration page, error pages
- [x] IMPL: implement `GET /login` and `POST /login` handlers — initiate and verify WebAuthn assertion ceremony; on success, create session and redirect
- [x] IMPL: implement `GET /register` and `POST /register` handlers — validate invite token; initiate and verify WebAuthn registration ceremony; on success, insert user + credential + mark invite used
- [x] IMPL: add Caddy route for `auth.<domain>` — points to bases auth listener; wire into Caddy client and server startup
- [x] IMPL: repurpose or rewrite `internal/auth/` OIDC RP code — update issuer URL, client ID, and client secret to point at embedded provider instead of Pocket ID

### Phase B — OIDC provider wiring

- [x] TEST: write unit tests for signing key generation — key is generated when absent; same key is returned on repeated calls; key survives config round-trip (marshal/unmarshal)
- [x] TEST: write unit tests for OIDC provider claims — given a user record, claims function emits correct `sub`, `email`, `name`, `preferred_username`; `groups` claim is `["bases-admins"]` when `is_admin = true` and `[]` when `is_admin = false`
- [x] TEST: write integration test for OIDC authorization code flow — authorize endpoint issues code; token endpoint exchanges code for access + refresh tokens; userinfo endpoint returns correct claims; expired code is rejected
- [x] TEST: write test for management UI OIDC client registration — well-known client ID is accepted; unknown client ID is rejected
- [x] IMPL: select and integrate Go OIDC server library (`github.com/zitadel/oidc/v3`); wire into `internal/oidcprovider/` package
- [x] IMPL: implement signing key management — generate ECDSA P-256 key on first run; persist to `bases.yaml`; expose JWKS endpoint
- [x] IMPL: implement claims function — maps `UserStore` record to standard OIDC claims (`sub`, `email`, `name`, `preferred_username`); emits `groups: ["bases-admins"]` when `is_admin = true`, `groups: []` otherwise
- [x] IMPL: implement auth policy — validates client ID (well-known management client); enforces redirect URI allowlist; unregistered redirect URIs rejected
- [x] IMPL: add `auth.signing_key`, `auth.management_client_id`, `auth.management_client_secret`, `auth.management_redirect_uris` to config struct and YAML parsing; `pocket_id` block kept for backward compat until Phase F
- [x] IMPL: implement OIDC provider HTTP handlers — `/authorize`, `/authorize/callback`, `/token`, `/userinfo`, `/.well-known/openid-configuration`, `/jwks.json`; registered on auth listener

### Phase A — Storage layer

- [x] TEST: write migration test — verify `users`, `webauthn_credentials`, `oidc_auth_codes`, `oidc_access_tokens`, `oidc_refresh_tokens`, `oidc_pkce` tables are created with correct columns and constraints
- [x] TEST: write unit tests for `UserStore` — insert, get by ID, get by username, list all, delete, set admin flag
- [x] TEST: write unit tests for `WebAuthnCredentialStore` — insert credential, get by user ID, get by credential ID, update sign count, delete
- [x] TEST: write unit tests for OIDC auth code manager — store, retrieve, delete, expired-row pruning
- [x] TEST: write unit tests for OIDC access token manager — store, retrieve, delete, expired-row pruning
- [x] TEST: write unit tests for OIDC refresh token manager — store, retrieve, delete, expired-row pruning
- [x] TEST: write unit tests for OIDC PKCE/request object manager — store, retrieve, delete, expired-row pruning
- [x] TEST: write unit tests for invite token store — generate, retrieve by token, mark used, expired token rejected
- [x] IMPL: write DB migration (migration N) — create `users`, `webauthn_credentials`, `oidc_auth_codes`, `oidc_access_tokens`, `oidc_refresh_tokens`, `oidc_pkce`, `invite_tokens` tables; drop or leave `pocket_id` config references for Phase F
- [x] IMPL: implement `internal/authstore/users.go` — `UserStore` wrapping SQLite; CRUD; `ListUsers`, `GetByID`, `GetByUsername`, `SetAdmin`, `DeleteUser`
- [x] IMPL: implement `internal/authstore/webauthn.go` — `CredentialStore`; insert, get by user, get by credential ID, update sign count, delete
- [x] IMPL: implement `internal/authstore/oidc_codes.go` — authorization code manager satisfying the OIDC library storage interface
- [x] IMPL: implement `internal/authstore/oidc_tokens.go` — access and refresh token managers satisfying the OIDC library storage interface
- [x] IMPL: implement `internal/authstore/oidc_pkce.go` — PKCE/request object manager satisfying the OIDC library storage interface
- [x] IMPL: implement `internal/authstore/invites.go` — `InviteStore`; generate token (random, URL-safe), TTL (configurable, default 24 h), mark used
- [x] IMPL: implement background pruner goroutine — periodically deletes expired rows from all four OIDC tables; wired into server lifecycle (starts with server, stops on shutdown)
