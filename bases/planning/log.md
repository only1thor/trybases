# Development Log

> Managed by the PM agent. Do not edit directly.

## v0.1.0

### 2026-03-23 (forty-ninth entry)

- F-027 (WebAuthn browser UI) formally entered into the PM pipeline. Spec ref §9.7.
- Feature entry created in `planning/features.md`. Task file created at `planning/tasks/f-027-webauthn-ui.md` with 4 tasks (17 subtasks total, test-first ordering).
- Test discussion was embedded in the approved spec (`docs/superpowers/specs/2026-03-23-webauthn-browser-ui-design.md`) and plan (`docs/superpowers/plans/2026-03-23-webauthn-browser-ui.md`) — both reviewer-approved. No additional test discussion required.
- Implementation approved to proceed on branch `feature/f-025-embedded-auth`.

### 2026-03-23 (forty-eighth entry)

- PR #2 (feature/f-025-embedded-auth) merged to main on code.bas.es.
- Merged scope included: embedded OIDC provider (zitadel/oidc), WebAuthn passkey auth (go-webauthn RealCeremony), management UI auth wiring into server.Server (authMux host-header dispatch), Layer 1 integration test (mock ceremony, full HTTP flow), and code review fixes (hardcoded port, cookie Secure flag, ctx threading, duplicate sentinel removal).
- F-026 work (RealCeremony, authMux, server.Server wiring) was delivered on the same branch as F-025 and merged together. No separate F-026 feature entry was created in planning — the work was tracked informally via commit messages and docs/superpowers/plans/.
- Planning files updated to reflect merged state. Current branch is main (HEAD = e1cd363).
- F-027 (service OIDC client flow) has not been formally spec'd or approved in the PM pipeline. A docs/superpowers plan exists but no feature entry, test discussion, or task file.
- Next steps: decide whether to formalize F-027, or pick up F-015/F-016/F-017.

### 2026-03-22 (forty-seventh entry)

- F-025 Phase F (service OIDC client management + Pocket ID removal) closed. All 12 tasks complete.
- `internal/authstore/oidc_clients.go` implemented: `OIDCClientStore` with `Insert` (UUID client ID, 32-byte random URL-safe secret), `GetByServiceName`, `Delete`. Migration 5 adds `oidc_clients` table.
- `install.Deps.OIDCClients` wired: `auth: oidc` services insert directly into `oidc_clients` on install; no Pocket ID API call.
- `lifecycle.Deps.OIDCClients` wired: `Destroy()` calls `Delete` best-effort.
- `internal/pocketid/` package deleted entirely.
- `pocket_id` config block removed from `config.go` (struct, YAML parsing, `preservePocketIDKeys`).
- Pocket ID Incus container bootstrap removed from `cmd/bases/main.go`. PocketID key generation removed.
- `server.go`: `PocketIDGroupClient` interface and `pocketIDClient` field removed; `oidcClients` field added; `New()` signature updated.
- `auth.go`: `maybeBootstrapAdmin` and first-login PocketID auto-promote logic removed.
- `auth_first_login_test.go` and `config/pocketid_test.go` deleted.
- Build gate test `TestPocketIDPackageRemoved` passes: confirms zero pocketid imports in codebase.
- Verification gate fully clean: `go build ./...`, `go vet ./...`, `go test ./... -count=1` (all 13 packages pass), `golangci-lint run ./...` (0 issues).
- F-025 fully complete. All 66 tasks across phases A–F closed. Task file archived at `planning/tasks/archive/f-025-embedded-auth.md`. F-014 closed as superseded.
- Branch `feature/f-025-embedded-auth` is ready to merge to main.

### 2026-03-22 (forty-sixth entry)

- F-025 Phase E (user management UI) closed. All 10 tasks complete and verified.
- `GET /users` rewired to `UserStore.ListUsers`; renders username, email, admin badge, passkey count. Non-admin → 302 to `/services`. No session → 302 to `/auth/login`.
- `RequireAdmin` middleware updated: non-admin authenticated users redirect to `/services` (not `/welcome`). `/welcome` route removed.
- `services.html` updated: install/start/stop/destroy action buttons render only for admin sessions; non-admin view is read-only.
- `users.html` rewritten: data from `users` table, HTMX actions for grant-admin/revoke-admin/invite/delete. No group management UI.
- `POST /users/invite` uses `InviteStore`; returns registration URL. Non-admin → 403.
- `POST /users/:id/grant-admin` and `POST /users/:id/revoke-admin` use `UserStore.SetAdmin`.
- `authstore.UserStore.SetAdmin` updated to return `ErrUserNotFound` when `RowsAffected == 0`.
- `DELETE /users/:id` uses `UserStore.Delete`; self-deletion returns 403.
- All 10 Phase E tests written and passing.
- Verification gate clean: `go build ./...`, `go vet ./...`, `go test ./...`, `golangci-lint run ./...` all pass (0 issues). Pre-existing `TestBootstrap_HappyPath` failure unrelated.
- Total F-025 tasks closed: 61 of 66. Phase F (service OIDC + Pocket ID removal) is next.

### 2026-03-22 (forty-fifth entry)

- F-025 Phase D (setup flow revision) closed. All 5 tasks complete and verified.
- Removed `SetupClient`, `ExecFunc`, `errNoOATURL`, `extractOATURL`, and `errExecNonZero` from setup.go and main.go. `server.New` signature updated: replaced `(setupClient SetupClient, execFn ExecFunc)` with `(userStore *authstore.UserStore, inviteStore *authstore.InviteStore)`.
- `POST /setup` now inserts operator directly into `users` table with `is_admin=true` and generates a 24-hour invite token; renders setup-complete page with `https://auth.<domain>/register?token=<token>`.
- `setup.html` first_name/last_name fields removed. `setup-complete.html` updated: link text is "Register your passkey →", TTL text is "24 hours".
- Verification gate clean: `go build ./...`, `go vet ./...`, `go test ./...` (82/82 server tests pass), `golangci-lint run ./...` 0 issues. Pre-existing `TestBootstrap_HappyPath` failure unrelated (root access requirement).
- Total F-025 tasks closed: 51 of 56 (Phases A, B, C, D complete). Phase E (user management UI) is next.

### 2026-03-22 (forty-fourth entry)

- F-025 Phase C gate closed. Verification gate fully clean: `go build ./...`, `go vet ./...`, `go test ./...`, `golangci-lint run ./...` all pass. Phase B lint issues (12x err113, 1x forcetypeassert, 1x modernize, 1x staticcheck) fixed as part of Phase C. Pre-existing `TestBootstrap_HappyPath` failure confirmed unrelated (requires root at `/var/lib/bases`).
- Phase D (setup flow revision) is now open. All 5 Phase D tasks remain open in the task file.
- Total F-025 tasks closed: 46 of 56 (Phases A, B, C complete).

### 2026-03-22 (forty-third entry)

- Verification gate run locally (not bases-dev). Build clean, go vet clean, golangci-lint has 15 failures all in `internal/oidcprovider/` (introduced Phase B): 12x err113, 1x forcetypeassert, 1x modernize, 1x staticcheck (deprecated constructor). `internal/pocketid` test failure pre-existing on main (root permission, not a regression).
- PM ruling: Phase B lint issues must be fixed before Phase D begins. pocketid failure tracked separately; does not block this branch.
- Session state updated. Phase D is blocked until lint is clean.

### 2026-03-22 (forty-second entry)

- F-025 Phase C implementation complete. All 5 implementation tasks closed.
- Delivered: `internal/authui/authui.go` — `SessionCookieName`, `Ceremony` interface, `OIDCCompleter` interface, `New()` constructor returning an http.Handler serving GET/POST /login and GET/POST /register.
- GET /login validates ?id= param, calls `ceremony.BeginLogin`, sets session cookie. POST /login validates cookie, calls `ceremony.FinishLogin`, updates sign count, calls `CompleteLogin`, redirects to /authorize/callback.
- GET /register validates invite token (400 on expired/used/missing), calls `ceremony.BeginRegistration`, sets session cookie as `sessionKey|token`. POST /register splits cookie, calls `ceremony.FinishRegistration`, inserts user (409 on duplicate), inserts credential, marks invite used, calls `CompleteLogin`, redirects.
- `caddy.Client.RegisterAuthRoute(authDomain, listenPort string) error` added — creates bases-auth route; idempotent via DELETE + POST.
- `internal/auth/oidc.go` endpoint paths updated: ExchangeCode uses `/token`, FetchUserinfo uses `/userinfo`. `config.go` gains `EmbeddedAuth oidcprovider.Config` field + `preserveEmbeddedAuthKeys`. `main.go` bootstraps embedded auth keys on first run, registers auth route with Caddy, removes PocketID OIDC client registration.
- Verification gate NOT run — bases-dev VM unreachable (SSH timeout). Tests and linter must be confirmed green before Phase D begins.
- Total F-025 tasks closed: 36 of 56.

### 2026-03-22 (forty-first entry)

- F-025 Phase C test tasks complete (red phase). All 5 test tasks closed.
- Tests written: `internal/authui/login_test.go` (TestGetLogin_RendersChallenge, TestGetLogin_MissingID_Returns400, TestGetLogin_CeremonyError_Returns500, TestPostLogin_ValidAssertion_CompletesLoginAndRedirects, TestPostLogin_InvalidAssertion_Returns401, TestPostLogin_UnknownCredential_Returns401, TestPostLogin_MissingSessionCookie_Returns401); `internal/authui/register_test.go` (TestGetRegister_RendersForm, TestGetRegister_MissingToken_Returns400, TestGetRegister_ExpiredToken_Returns400, TestGetRegister_UsedToken_Returns400, TestPostRegister_ValidSubmission, TestPostRegister_DuplicateUsername_Returns409, TestPostRegister_InvalidAssertion_Returns400); two new functions in `internal/caddy/caddy_test.go` (TestRegisterAuthRoute_Create, TestRegisterAuthRoute_Idempotent).
- API surface defined by tests: `authui.SessionCookieName` constant; `authui.Ceremony` interface (BeginLogin, FinishLogin, BeginRegistration, FinishRegistration); `authui.OIDCCompleter` interface (CompleteLogin); `authui.New(ceremony, oidc, users, creds, invites) *Handler` constructor; `caddy.Client.RegisterAuthRoute(authDomain, listenPort string) error` method.
- All tests fail to compile as expected. 5 Phase C implementation tasks now open.
- Total F-025 tasks closed: 31 of 56.

### 2026-03-22 (fortieth entry)

- F-025 Phase B (OIDC provider wiring) complete. All 10 tasks closed and passing.
- Work delivered on branch `feature/f-025-embedded-auth`:
  - `github.com/zitadel/oidc/v3` selected and integrated as the OIDC server library; `go-jose/go-jose/v4` moved to direct dep; new transitive deps added (bmatcuk/doublestar, go-chi/chi, muhlemmer/httpforwarded, rs/cors).
  - `internal/oidcprovider/` package implemented: `provider.go` (Config, Provider, New, Handler, CompleteLogin), `signingkey.go` (GenerateSigningKey/ParseSigningKey, ECDSA P-256, PEM/PKCS8), `claims.go` (BuildClaims), `storage.go` (op.Storage impl), `client.go` (managementClient), `authrequest.go` (authRequest).
  - OIDC HTTP endpoints working: /authorize, /authorize/callback, /token, /userinfo, /.well-known/openid-configuration, /jwks.json.
  - Config struct extended: `auth.signing_key`, `auth.management_client_id`, `auth.management_client_secret`, `auth.management_redirect_uris`.
  - Full test suite (5 test files + helpers_test.go): signingkey_test.go, claims_test.go, provider_test.go (authorization code flow integration test), policy_test.go (client registration tests).
  - All 19 tests pass; linter clean.
- Total F-025 tasks closed: 26 of 56 (Phases A and B complete).
- Next phase: Phase C (auth UI and Caddy route) on the same branch.

### 2026-03-22 (thirty-ninth entry)

- Session start: F-025 Phase A confirmed complete (all 16 tasks closed and passing).
- Phase B (OIDC provider wiring) begins this session on branch `feature/f-025-embedded-auth`.
- No blockers. Task file and spec are complete for Phase B. Test tasks must be written first.

### 2026-03-22 (thirty-eighth entry)

- F-025 Phase A (storage layer) complete. All 16 tasks closed.
- Work delivered on branch `feature/f-025-embedded-auth`:
  - DB migration 4 added to `internal/db/db.go` creating all required tables: `users`, `webauthn_credentials`, `oidc_auth_codes`, `oidc_access_tokens`, `oidc_refresh_tokens`, `oidc_pkce`, `invite_tokens`.
  - `internal/authstore/` package implemented: `users.go`, `webauthn.go`, `oidc_codes.go`, `oidc_tokens.go`, `oidc_pkce.go`, `invites.go`, `pruner.go`.
  - Full test suite written first (migration_auth_test.go, users_test.go, webauthn_test.go, oidc_codes_test.go, oidc_tokens_test.go, oidc_pkce_test.go, invites_test.go).
  - All tests pass (`go test ./...`); linter clean (0 issues).
- Next phase: Phase B (OIDC provider wiring) on the same branch.

### 2026-03-22 (thirty-seventh entry)

- F-025 roles model resolved. Developer answered all open questions (A, B, C).
- Decisions recorded:
  - User model: `users.is_admin BOOLEAN NOT NULL DEFAULT FALSE`. No named groups in v0.1.
  - OIDC `groups` claim: `["bases-admins"]` when `is_admin = true`, `[]` otherwise. Provides service OIDC compatibility without a groups table.
  - Non-admin access: authenticated non-admins get read-only `GET /services` (no action buttons). They are redirected away from all other routes. The `/welcome` page concept from F-019 is superseded.
  - Named groups: deferred to F-026 or later.
  - Per-service access control: deferred. Any authenticated user can reach any managed service via OIDC in v0.1.
- Spec §9.3 updated: OPEN QUESTION removed; authorization rules table added; `is_admin` column and `groups` claim documented; deferred items noted.
- Task file Phase E updated: non-admin `/services` read-only view task added; `RequireAdmin` redirect target changed from `/welcome` to `/services`; group management tasks removed; claims test updated to cover `groups` claim.
- Phase B claims function task updated to include `groups` claim.
- Feature entry updated: status changed to "spec complete, ready for implementation"; Q8 added; deferred items listed.
- Session state updated: blocker resolved; next step is to begin Phase A on `feature/f-025-embedded-auth`.

### 2026-03-22 (thirty-sixth entry)

- F-025 (embedded OIDC + WebAuthn) scoped and fully specified.
- Seven Q&A answers recorded and incorporated into spec and feature entry.
- Key decisions:
  - Issuer URL: `auth.<domain>` (new Caddy route; same URL previously used by Pocket ID).
  - Multiple users are assumed supported (user management UI required: list, invite, revoke). OPEN QUESTION flagged in spec §9.3 — developer must confirm before Phase E implementation.
  - Loopback OIDC: bases is simultaneously the OP and the RP for its own management UI.
  - Signing key stored in `bases.yaml` (consistent with AD-018 Pocket ID key storage pattern).
  - No migration path from Pocket ID — services not in production use.
  - User management UI rebuilt against bases's own `users` table (replaces F-020 Pocket ID-backed version).
  - Full Pocket ID replacement — embedded auth serves as OIDC provider for all managed services; `internal/pocketid/` deleted at end of Phase F.
- Spec §9 added (thirteen subsections covering storage, provider wiring, auth UI, setup flow revision, user management, service OIDC, Pocket ID removal, and config changes).
- Feature entry added to `planning/features.md` under Open.
- Task file created at `planning/tasks/f-025-embedded-auth.md` with 6 phases and 56 tasks (test tasks first in each phase).
- No implementation has begun. Test discussion is considered complete (embedded in the task file); implementation requires developer confirmation of the OPEN QUESTION before Phase E.

### 2026-03-22 (thirty-fifth entry)

- F-024 (operator setup flow) fully implemented and verified. All 18 tasks closed.
- Completed this session:
  - T-F024-01 through T-F024-09: all test tasks implemented and passing (migration, `CreateUser`, gate middleware, `GET /setup`, `POST /setup` happy path, validation, Pocket ID error, incus exec error).
  - IMPL-F024-01: migration 3 — `bases_config` key/value table; `setup_complete` seeded to `false`.
  - IMPL-F024-02: `CreateUser` method on `*pocketid.Client`; sentinel error `ErrCreateUserFailed`.
  - IMPL-F024-03: `ExecFunc` inline interface for `incus exec`, local to the setup handler package.
  - IMPL-F024-04: global gate middleware — redirects all non-`/setup` requests to `/setup` when `setup_complete = false`.
  - IMPL-F024-05: `GET /setup` handler — renders four-field form; redirects to `/` if already complete.
  - IMPL-F024-06: `POST /setup` handler — validates fields, calls `CreateUser`, execs one-time-access-token command, marks `setup_complete = true`, renders confirmation page.
  - IMPL-F024-07: confirmation page template — minimal standalone HTML, no base.html nav bar.
  - IMPL-F024-08: setup routes and gate middleware wired into `internal/server/server.go`.
  - IMPL-F024-09: verification gate passed — build, vet, lint, test all clean in bases-dev VM.
- Bug found and fixed during verification: `server.go Run()` was passing `s.mux` directly to `http.ListenAndServe` instead of `s` (the `*Server` itself, which has `ServeHTTP` with the gate). This caused the gate to be bypassed entirely in production. Fixed by changing the handler argument from `s.mux` to `s`.
- Manual walkthrough verified end-to-end at http://localhost:8090 on bases-dev VM:
  - Gate middleware: redirects to `/setup` when `setup_complete = false`; passes through after setup.
  - Setup form: renders correctly with all four fields.
  - `POST /setup`: creates user via Pocket ID API, generates one-time-access-token via incus exec, renders setup-complete page with passkey link.
  - `setup_complete` flag: set in DB after success; gate correctly reads it on subsequent requests.
- F-024 moved to Closed in `planning/features.md`. Task file all tasks set to Closed.
- Next: commit and merge F-024 work to `main` via rebase + fast-forward.

### 2026-03-22 (thirty-fourth entry)

- F-020 (user and group management UI) fully implemented and verified. All 9 tasks closed.
- Completed this session:
  - T-001: unit tests for `ListUsers`, `DeleteUser`, `CreateInvite` in `internal/pocketid/client_test.go` using `httptest.NewServer`. All edge cases covered including 404-as-success for delete and `ErrInviteNotSupported`.
  - T-002: handler tests for `GET /users` — admin session renders user list; no session → 302 to `/auth/login`; non-admin session → 302 to `/welcome`.
  - T-003: handler tests for `POST /users/:id/grant-admin` and `POST /users/:id/revoke-admin` — success path calls `DeleteSessionsByUserID`; API error returns inline error partial.
  - T-004: handler tests for `DELETE /users/:id` — success removes row; `ErrUserDeleteFailed` returns error partial without calling session delete; 404 treated as success.
  - T-005: handler tests for `POST /users/invite` — URL returned on success; `ErrInviteNotSupported` renders not-supported message; other error renders error partial.
  - T-006: `ListUsers`, `DeleteUser`, `CreateInvite` added to `internal/pocketid/client.go`. Sentinel errors `ErrUserNotFound`, `ErrUserDeleteFailed`, `ErrInviteNotSupported`, `ErrInviteFailed`.
  - T-007: `internal/server/templates/users.html` created with user table, admin badge, HTMX grant/revoke/remove/invite actions, and partial templates for in-place row replacement and invite result.
  - T-008: handlers `handleUsers`, `handleGrantAdmin`, `handleRevokeAdmin`, `handleRemoveUser`, `handleInviteUser` added to `internal/server/`. `ListGroupMembers` added to Pocket ID client and `PocketIDGroupClient` interface. "Users" nav link added to `base.html`. All routes registered under `RequireSession` + `RequireAdmin`.
  - T-009: verification gate passed in bases-dev VM — build, vet, lint, test all clean (0 issues). Manual scenarios verified: user table, grant/revoke admin with session invalidation, remove user, invite flow. Commit 27db4d2 on `feature/f-020-user-group-management-ui`.
- F-020 moved to Closed in `planning/features.md`. Task file all tasks set to Closed.
- Next: merge `feature/f-020-user-group-management-ui` to `main` (rebase + fast-forward).

### 2026-03-22 (thirty-third entry)

- F-019 (admin role and access control) fully implemented and verified. All 12 tasks closed.
- Completed this session:
  - T-001: unit tests for `internal/pocketid/client.go` group API methods (`EnsureGroup`, `GetGroupMemberCount`, `AddGroupMember`, `RemoveGroupMember`).
  - T-002: unit tests for `internal/auth/` admin helpers (`IsAdmin`, `RequireAdmin`).
  - T-003: handler tests for `GET /welcome` (admin session, non-admin session, no session).
  - T-004: handler tests verifying admin gate on all 5 admin-only routes.
  - T-005: unit tests for first-login bootstrapping logic in `handleAuthCallback` (0 members, 1+ members, API error).
  - T-006: `EnsureGroup`, `GetGroupMemberCount`, `AddGroupMember`, `RemoveGroupMember` added to `internal/pocketid/client.go`. Sentinel errors `ErrGroupNotFound`, `ErrGroupCreateFailed`, `ErrGroupMemberFailed`.
  - T-007: `EnsureGroup` wired into bootstrap; `BasesAdminsGroupID` persisted to `bases.yaml`.
  - T-008: `IsAdmin` and `RequireAdmin` implemented in `internal/auth/`.
  - T-009: first-login bootstrapping added to `handleAuthCallback`; `PocketIDGroupClient` interface on `Server`.
  - T-010: `welcome.html` template and `handleWelcome` handler added; registered at `GET /welcome`.
  - T-011: `RequireAdmin` applied to 5 admin-only routes; read-only routes remain `RequireSession`-only.
  - T-012: verification gate passed in bases-dev VM — build, vet, lint, test all clean (0 issues). Commit 93e8031 on `feature/f-019-admin-access-control`.
- F-019 moved to Closed in `planning/features.md`. Task file all tasks set to Closed.
- Next: merge `feature/f-019-admin-access-control` to `main` (rebase + fast-forward).

### 2026-03-21 (thirty-second entry)

- F-018 (bases as OIDC relying party) fully implemented and verified. All 14 tasks closed.
- Completed this session:
  - T-004: `internal/auth/oidc_test.go` — `BuildAuthURL`, `ExchangeCode`, `FetchUserinfo` with httptest stubs.
  - T-005: `internal/pocketid/client_test.go` extended with `RegisterBasesClient` tests.
  - T-006: `internal/server/auth_test.go` — login, callback (success + state mismatch), logout handler tests.
  - T-007: `internal/db/session.go` + `internal/db/session_test.go` — CRUD for `sessions` table.
  - T-008: `internal/db/db.go` migration 2 — `sessions` table with user_id and expires_at indexes.
  - T-009: `internal/auth/session.go` — `NewSessionID`, `NewStateToken`, cookie name constants.
  - T-010: `internal/auth/oidc.go` — `BuildAuthURL`, `ExchangeCode`, `FetchUserinfo`.
  - T-011: `internal/auth/middleware.go` — `RequireSession`, `SessionStore`, `SessionFromContext`.
  - T-012: `internal/pocketid/client.go` extended with `RegisterBasesClient`.
  - T-013: `internal/server/auth.go` — `handleAuthLogin`, `handleAuthCallback`, `handleAuthLogout`.
  - T-014: `cmd/bases/main.go` + `internal/server/server.go` — routes, `RequireSession` middleware, OIDC client auto-registration at boot. All automated gates (build, vet, lint, test) pass.
- Bootstrap fixes found and applied during end-to-end verification:
  - Stopped container: destroy and recreate rather than attempting to start partial setup.
  - Install curl in container (Ubuntu 24.04 minimal ships without curl or wget).
  - Write `/etc/pocket-id.env` for systemd (SetEnv only works for `incus exec`, not systemd service).
  - `chmod 777` data dir on host (UID remapping makes it unwritable inside the container).
  - Use `/healthz` endpoint (not `/api/health`, which returns 404 in the Pocket ID version used).
- Commits on `feature/f-018-bases-oidc-rp`:
  - `test(f-018): write all F-018 test tasks before implementation`
  - `feat(f-018): implement OIDC RP sessions, auth middleware, and handlers`
  - `feat(f-018): wire RequireSession on routes and register OIDC client at boot`
  - `fix(pocketid): fix bootstrap for Ubuntu 24.04 minimal containers`
- F-018 moved to Closed in `planning/features.md`. Task file status set to Closed.
- Next: push `feature/f-018-bases-oidc-rp` and open a PR against `main`.

### 2026-03-21 (thirty-first entry)

- F-018 implementation tasks T-011, T-012, T-013 confirmed complete.
  - T-011: `handleAuthLogin`, `handleAuthCallback`, `handleAuthLogout` added to `internal/server/`;
    auth routes registered as public; all management routes wrapped with `auth.RequireSession`
    (conditional on OIDC being configured); `Server` struct gains `authStore` and `oidcCfg` fields.
  - T-012: `RegisterBasesClient` was already fully implemented as part of earlier T-009 work;
    no further work required.
  - T-013: `BasesClientID`/`BasesClientSecret` added to `PocketIDConfig`; `registerOIDCClient()`
    called after bootstrap in `main.go`; `config.Save` preserves all fields.
- T-014 (verification gate): automated checks (go build, go vet, golangci-lint run, go test)
  all pass locally. Manual end-to-end checks (session redirect, full login flow, logout,
  bases.yaml client ID after bootstrap) are pending — bases-dev VM was unreachable (connection
  timeout) at time of verification. T-014 remains open until VM is available.
- Branch state: `feature/f-018-bases-oidc-rp`, 3 commits ahead of main, all clean.
- Next: bring bases-dev VM back up, complete T-014 manual checks, close F-018, then begin F-019.

### 2026-03-21 (thirtieth entry)

- F-018 test tasks T-004, T-005, T-006 confirmed complete (commit 172932b).
  - T-004: `internal/auth/oidc_test.go` — `BuildAuthURL`, `ExchangeCode`, `FetchUserinfo` covered with httptest stubs.
  - T-005: `internal/pocketid/client_test.go` additions — `RegisterBasesClient` success, 403 error, and callback URL body covered.
  - T-006: `internal/server/auth_test.go` — login redirect, state cookie, full callback flow, state mismatch, no state cookie, error param, and logout all covered.
- Key contracts established: `auth.OIDCConfig`, `auth.StateCookieName`, `auth.SessionCookieName`, `auth.ErrTokenExchange`, `auth.ErrUserinfoFetch`, `auth.BuildAuthURL`, `auth.ExchangeCode`, `auth.FetchUserinfo`, `auth.UserInfo`, `pocketid.ErrRegisterClient`, `pocketid.Client.RegisterBasesClient`, `config.Config.OIDC`.
- Task file updated: T-004, T-005, T-006 moved to Closed. All six test tasks T-001–T-006 are now complete.
- Next task: T-007 — DB migration for `sessions` table and helper functions.

### 2026-03-21 (twenty-ninth entry)

- F-018 session resumed on branch `feature/f-018-bases-oidc-rp`.
- Test tasks T-001, T-002, T-003 confirmed complete from code inspection:
  - T-001: `internal/db/session_test.go` — all five DB helper scenarios covered.
  - T-002: `internal/auth/session_test.go` — `NewSessionID` and `NewStateToken` covered.
  - T-003: `internal/auth/middleware_test.go` — four middleware cases covered with `fakeStore`.
- Task file `planning/tasks/f-018-bases-oidc-rp.md` updated: T-001–T-003 moved to Closed.
- Next task: T-004 — `internal/auth/oidc_test.go`.

### 2026-03-21 (twenty-eighth entry)

- F-013 (Pocket ID bootstrap) marked complete. All 10 tasks (T-001 through T-010) closed.
- Implementation is committed on branch `feature/f-013-pocket-id-bootstrap`, ready to merge.
- Key implementation note: `GenerateEncryptionKey()` returns 43 characters, not 44 — 32 bytes
  base64url-encoded without padding produces 43 characters. Task file updated to reflect this.
- Merge is blocked by uncommitted code changes from F-023/fix-005 work currently sitting
  on `main` (modified: cmd/bases/main.go, internal/caddy, internal/install, internal/lifecycle,
  internal/server, scripts). A cleanup branch must be committed and merged to `main` first so
  the F-013 branch can rebase cleanly before merging.
- `planning/features.md`: F-013 moved from Open to Closed.
- `planning/tasks/f-013-pocket-id-bootstrap.md`: Status set to Closed; all tasks moved to Closed section.

### 2026-03-21 (twenty-seventh entry)

- OIDC authentication feature scoping completed across three new features: F-018, F-019, F-020.
- Key decisions:
  - F-018 (bases as OIDC RP): bases self-registers as OIDC client in Pocket ID at bootstrap;
    credentials stored in bases.yaml; sessions in new `sessions` DB table; 8-hour lifetime;
    cookie name `bases_session`; session invalidation by `user_id` (called when group changes).
  - F-019 (admin access control): "bases-admins" group created at bootstrap via Pocket ID API;
    first user to log in auto-added to the group if group is empty; admin check against session
    (not re-queried per request); non-admin authenticated users see welcome page, no 403.
  - F-020 (user/group management UI): admin-only `/users` page; grant/revoke bases-admins
    membership with session invalidation; remove user from Pocket ID; invite flow probes
    `/api/users/invite` endpoint and falls back gracefully if unsupported.
  - Implementation order: F-013 → F-018 → F-019 → F-014 → F-020.
- Task files written:
  - `planning/tasks/f-018-bases-oidc-rp.md` — 14 tasks (6 TEST, 7 IMPL, 1 VERIFY).
  - `planning/tasks/f-019-admin-access-control.md` — 12 tasks (5 TEST, 6 IMPL, 1 VERIFY).
  - `planning/tasks/f-020-user-group-management.md` — 9 tasks (5 TEST, 3 IMPL, 1 VERIFY).
- Housekeeping:
  - `planning/features.archive.md` updated: FIX-005, F-023, FIX-004, F-021, FIX-002 entries
    added (were missing despite being closed).
  - `planning/features.md` rewritten: open features in correct implementation order
    (F-013, F-018, F-019, F-014, F-020, then F-015, F-016, F-017); closed section
    trimmed to summary list with pointer to archive file.
- All five OIDC-related task files are ready; F-013, F-018, F-019, F-014, F-020 remain
  deferred until marki validation is complete.

### 2026-03-21 (twenty-sixth entry)

- F-013 (Pocket ID bootstrap) and F-014 (OIDC client registration) scoping completed.
  All six open questions answered by the developer; decisions recorded in AD-018 and AD-019.
- Key decisions:
  - `ENCRYPTION_KEY` and `STATIC_API_KEY` are generated at bootstrap (`crypto/rand`) and
    stored in `bases.yaml` under `pocket_id:` — NOT in the database.
  - Pocket ID v2.4.0 downloaded from GitHub releases; runs as a systemd service inside a
    plain Ubuntu Incus container named `pocket-id`.
  - OIDC client credentials stored in a new `oidc_clients` table with `ON DELETE CASCADE`
    on `services.name` — no nullable columns on the `services` table.
  - Bootstrap is idempotent and non-fatal in v0.1; OIDC registration failure aborts the
    install with full rollback.
- Task files written:
  - `planning/tasks/f-013-pocket-id-bootstrap.md` — 10 tasks (4 TEST, 5 IMPL, 1 VERIFY).
  - `planning/tasks/f-014-oidc-registration.md` — 11 tasks (5 TEST, 5 IMPL, 1 VERIFY).
- `planning/features.md` updated: F-013 and F-014 entries rewritten with finalised decisions.
- `planning/architecture.md` updated: AD-018 rewritten (keys in bases.yaml); AD-019 added
  (oidc_clients table design).
- F-013 and F-014 remain deferred until after marki validation.

### 2026-03-21 (twenty-fifth entry)

- Housekeeping: archived all task files for completed features and fixes.
  - `fix-001-lifecycle-state-divergence.md` → archive (Status: Closed; all 3 tasks done).
  - `fix-002-caddy-double-close.md` → archive (Status: Closed; all 2 tasks done).
  - `f-019-install-from-url.md` → archive (Status: Done; all 6 tasks done).
  - `f-020-stopped-page.md` (tasks/ root) → deleted (stale duplicate; authoritative copy already in archive/ from prior session close-out).
  - `f-022-rebuild-script.md` → archive (all tasks marked DONE; T-003 verified 2026-03-21).
- `planning/features.md` updated: F-022, F-020, F-019, FIX-002, FIX-001 added to Closed section (were missing despite tasks being complete).
- `planning/tasks/` root now contains only open/active task files. No pending housekeeping items.
- Next: developer to select F-015 (Backup task runner) or F-017 (CLI help and error UX).

### 2026-03-21 (twenty-fourth entry)

- F-021 closed. All five tasks confirmed complete on inspection: `TestDocs_ExampleBasefile`
  and `TestDocs_FullFeaturedBasefile` present in `internal/basefile/docs_test.go`; fixture
  files `docs/example/Basefile` and `docs/full-example/Basefile` exist and parse correctly;
  `docs/basefile.md` covers all spec fields with field reference, annotated examples, and
  getting-started walkthrough; all tests pass, linter clean. Task file archived to
  `planning/tasks/archive/f-021-basefile-docs.md`. Feature entry moved to Closed in
  `planning/features.md`.
- Next: awaiting developer to select next feature (candidates: F-015 Backup task runner,
  F-017 CLI help and error UX). Also several housekeeping items — F-019, F-020, FIX-001,
  FIX-002 task files may need archiving.

### 2026-03-21 (twenty-third entry)

- FIX-004 closed. All three tasks complete: T-001 `TestParseFromURL_CheckTagFailure_CleansUpDest`
  written using a real local git repo (makeTestRepo helper) with version v0.0.999 and no
  corresponding tag; test confirmed failing before fix. T-002 `_ = os.RemoveAll(dest)` added
  on the `checkTag` error path in `internal/basefile/url.go`; rollback block in `install.go`
  reviewed and confirmed correct (the `cloned == true` path only fires after `ParseFromURL`
  succeeds, so it does not interact with this fix). T-003 all gates pass (build, vet, test,
  lint); manual smoke: failed install with bad version tag leaves source dir absent; second
  attempt proceeds. Task file archived to `planning/tasks/archive/fix-004-stale-source-dir.md`.
  Feature entry moved to Closed in `planning/features.md`.
- Next: F-021 (Basefile authoring documentation).

### 2026-03-21 (twenty-second entry)

- FIX-005 closed. All three tasks complete: T-001 `TestAddRoute_IdempotentWhenIDRegistryCleared`
  written and passing; T-002 `upsertRouteByID` / `purgeRouteByID` replaced with `upsertRoute`
  (index-scan) and `serviceRouteIndex`; existing tests updated; T-003 all gates pass and
  manual smoke test confirms exactly 2 Caddy routes per stop/start cycle. Task file archived
  to `planning/tasks/archive/fix-005-upsert-route.md`. Feature moved to closed in
  `planning/features.md`.
- Next: FIX-004 (stale source directory blocks reinstall) — begin T-001.

### 2026-03-21 (twenty-first entry)

- FIX-005 created: `upsertRouteByID` accumulates duplicate Caddy routes after stop/start
  cycles because the Caddy `/id/` API registry is cleared by auto-HTTPS rebuilds. The same
  root cause was already fixed for `RegisterMgmtRoute` (index-scan approach). Fix is to
  replace `upsertRouteByID` and `purgeRouteByID` with the same index-scan pattern and
  update `AddRoute` / `AddStoppedRoute`. Feature entry added to `planning/features.md`.
  Task file created at `planning/tasks/fix-005-upsert-route.md` with T-001 (test), T-002
  (impl), T-003 (verify). Ready to begin T-001.

### 2026-03-21 (twentieth entry)

- FIX-004 created: stale source directory blocks reinstall after failed install.
  Root cause is `ParseFromURL` in `internal/basefile/url.go` leaving `dest` on disk when
  `checkTag` fails after the rename step. Fix is `os.RemoveAll(dest)` on the error path.
  Rollback path in `install.go` also flagged for verification.
  Feature entry added to `planning/features.md`. Task file created at
  `planning/tasks/fix-004-stale-source-dir.md` with T-001 (test), T-002 (impl), T-003
  (verify). Ready to begin T-001.

### 2026-03-21 (nineteenth entry)

- F-023 T-008 final steps verified by developer: marki install confirmed reachable at
  `https://marki.bases.fismen.no/` (200 OK); stopped page confirmed at same URL after
  `bases stop marki`. All verification gates (build, vet, test, lint, script syntax,
  management UI, TLS cert, service routing, stopped page) passed.
- F-023 closed. Task file archived to `planning/tasks/archive/f-023-single-caddy.md`.
  Feature entry moved to closed section of `planning/features.md`.
- Next focus: F-021 (Basefile authoring documentation).

### 2026-03-21 (eighteenth entry)

- FIX-003 T-002, T-003, T-004 marked complete. All four unit tests written and passing
  (TestImageSource_KnownRemote, TestImageSource_UnknownRemote, TestImageSource_LocalAlias,
  TestImageSource_LoaderFailure). Implementation in `internal/incus/incus.go`: hardcoded
  `knownRemotes` map removed, `ErrUnknownRemote` sentinel added, `imageSource` rewritten
  to use `cliconfig.LoadConfig`/`config.ParseRemote` with injected loader for testability.
  All automated gates (build, vet, test, lint) passed on bases-dev. Manual smoke test
  deferred pending marki readiness.
- FIX-003 closed. Task file archived to `planning/tasks/archive/fix-003-image-source.md`.
  Feature entry moved to `planning/features.archive.md`.
- Closed features section extracted from `planning/features.md` into new
  `planning/features.archive.md` to keep the active file readable.

### 2026-03-21 (seventeenth entry)

- FIX-003 T-001 (research) COMPLETE. Confirmed package:
  `github.com/lxc/incus/v6/shared/cliconfig`. Key API: `cliconfig.LoadConfig("")`
  returns `*Config` with `Remotes map[string]Remote` (including `DefaultRemotes` such as
  `"images"`); `config.ParseRemote(ref)` splits `"remote:alias"` into remote name and
  alias, returning `"local"` when no prefix is present.
- Confirmed `imageSource` signature change:
  `func imageSource(ref string, loadConfig func() (*cliconfig.Config, error)) (api.InstanceSource, error)`.
- Task file `planning/tasks/fix-003-image-source.md` updated: T-001 moved to Closed,
  research findings and confirmed implementation plan recorded inline, T-002 and T-003
  updated to reflect the confirmed API.

### 2026-03-21 (sixteenth entry)

- FIX-003 created: `imageSource` in `internal/incus/incus.go` hardcodes Incus remotes
  (`"ubuntu"` and `"images"` only). Any other remote causes "Image not provided for
  instance creation" at install time. Triggered by marki's Basefile using an alpine image
  on a non-map remote.
- Fix design: replace hardcoded map with dynamic lookup from `~/.config/incus/config.yml`
  via the `github.com/lxc/incus/v6` config package. Unknown remotes return typed
  `ErrUnknownRemote` with a clear operator message.
- Task file created at `planning/tasks/fix-003-image-source.md`. Four tasks defined:
  T-001 (research — config package API), T-002 (write unit tests), T-003 (implementation),
  T-004 (verification gate + manual smoke test). T-001 is a prerequisite for T-002/T-003.
- FIX-003 added to `planning/features.md` under Open.

### 2026-03-21 (fifteenth entry)

- F-022 T-003 COMPLETE. Clean rebuild verification gate passed. Script run three times
  from scratch; two bugs found and fixed during runs.
  Bug 1: Caddy admin API verb was PUT for live config update; Caddy returns 409 Conflict
  when config exists — corrected to POST.
  Bug 2: Go download (step 3) failed with "Could not resolve host: go.dev" on fresh VM
  boot — external network not fully ready. Fixed by adding a network readiness wait loop
  before the download.
- Scope expanded during verification (PM-noted): script now builds bases and installs it
  to /usr/local/bin/bases, starts it as a daemon with setsid, and runs an end-to-end
  curl verification gate (https://bases.fismen.no/ and /healthz must return 200). "Next
  steps" section replaced with "Notes".
- Final clean run output: both URLs returned 200 OK. bases-dev IP: 100.69.90.101.
- F-022 closed. Task file archived to planning/tasks/archive/ is pending — task file
  remains in place for now; all tasks are DONE.
- planning/features.md updated: F-022 moved to ## Closed.
- planning/session.md updated: F-022 removed from In Progress.

### 2026-03-21 (fourteenth entry)

- F-022 T-005 complete: `scripts/rebuild-bases-dev.sh` rewritten. xcaddy removed.
  `CLOUDFLARE_API_TOKEN` removed. Standard Caddy binary download. JSON config written
  to `/etc/caddy/caddy.json` with static `load_files` cert policy. `tailscale set
  --hostname bases-dev` runs after join. `tailscale cert` writes cert/key directly to
  `/etc/caddy/` via `--cert-file`/`--key-file` flags. Staged routing verification gate
  using Caddy `static_response` handler added before bases startup. `bash -n` syntax
  check passes.
- F-022 T-006 complete: `scripts/README.md` updated. `CLOUDFLARE_API_TOKEN` prerequisite
  removed. Tailscale HTTPS certificates prerequisite added. fismen.no Caddyfile section
  added with critical `header_up` note. Manual steps updated. TLS cert renewal section
  added. xcaddy references removed.
- F-022 T-003 remains open. Manual rebuild was previously verified working. Clean rebuild
  from updated script requires a fresh TAILSCALE_AUTHKEY. Blocked on operator.
- `planning/tasks/f-022-rebuild-script.md` updated: T-005 and T-006 marked DONE, T-003
  status updated.
- `planning/session.md` updated.

### 2026-03-21 (thirteenth entry)

- PM session: full architecture verified working. All blockers resolved.

**Architecture confirmed (Option A — tailscale cert):**

The cert provisioning decision is resolved. Option A (`tailscale cert`) was chosen and
verified. Key details:

- `tailscale cert bases-dev.little-lenok.ts.net` produces a cert signed by Let's Encrypt
  via Tailscale's ACME proxy. The cert covers `bases-dev.little-lenok.ts.net` as the SAN.
  fismen's Caddy trusts it without special configuration.
- bases-dev Caddy uses a JSON config at `/etc/caddy/caddy.json` with static cert file
  paths. No Caddyfile. No xcaddy. No `CLOUDFLARE_API_TOKEN` on bases-dev.
- `tailscale set --hostname bases-dev` must be run after join to avoid `-1` suffix when
  a previous registration exists.
- Tailscale HTTPS certificates feature must be enabled in the Tailscale admin console.

**Critical discovery:** fismen's Caddyfile requires `header_up Host {http.request.host}`
in the reverse_proxy block. Without it, Caddy rewrites the Host header to the upstream
address (`bases-dev.little-lenok.ts.net`), breaking bases-dev routing. This was the
blocker that prevented end-to-end verification.

**Final fismen Caddyfile (bases section):**

```caddyfile
bases.fismen.no *.bases.fismen.no {
    reverse_proxy https://bases-dev.little-lenok.ts.net {
        header_up Host {http.request.host}
    }
    tls {
        dns cloudflare {env.CLOUDFLARE_API_TOKEN}
    }
}
```

**Verification results:**
- `https://bases.fismen.no/` — 200, full HTML body. VERIFIED.
- `https://bases.fismen.no/healthz` — 200. VERIFIED.
- Tailscale cert presented correctly, verified by fismen. VERIFIED.

**Open work:**
- F-022 T-005: rewrite rebuild script for tailscale cert (remove xcaddy, Cloudflare
  token; add tailscale cert steps; write JSON Caddy config; add staged verification).
- F-022 T-006: update README with final fismen Caddyfile and tailscale cert steps.
- F-023 T-008: subdomain routing test — marki install/stop (wildcard `*.bases.fismen.no`).
- F-022 T-003: re-run clean rebuild verification gate after T-005 is complete.

**Planning files updated:**
- `planning/testing-architecture.md` — thirteenth entry. Architecture fully documented.
  Cert decision section rewritten from "open decision" to "resolved". Verification
  status table updated.
- `planning/tasks/f-022-rebuild-script.md` — T-005 rewritten with full spec. T-006
  updated. T-007 marked DONE. T-003 updated to partially done.
- `planning/tasks/f-023-single-caddy.md` — T-008 updated to partially done. Verification
  gates table updated with status column.
- `planning/session.md` — updated.
- `planning/log.md` — this entry.

### 2026-03-20 (twelfth entry)

- PM session: fismen.no Caddyfile clarified by operator. Prior conclusion (eleventh entry)
  that bases-dev needs no TLS was incorrect.

**Confirmed fismen.no Caddyfile:**

```caddyfile
bases.fismen.no *.bases.fismen.no {
    reverse_proxy https://bases-dev {
    }
    tls {
        dns cloudflare {env.CLOUDFLARE_API_TOKEN}
    }
}
```

Both site names in one combined block. Upstream is `https://bases-dev` with normal TLS
verification (no skip-verify, no tls_server_name override). fismen sends SNI `bases-dev`
to the upstream. bases-dev must present a cert valid for `bases-dev`.

**PORT decision resolved:** `:443` (implied by `https://bases-dev`). `ensureServer()`
in the Go code already uses `:443` — no code change needed for the port.

**New open decision:** How does bases-dev get a cert for `bases-dev`?
- Option A: `tailscale cert` (cleanest; needs CA trust verification on fismen)
- Option B: Caddy DNS-01 via Cloudflare for `bases-dev` (probably not viable)
- Option C: Self-signed + `tls_insecure_skip_verify` on fismen (requires fismen config change)

**Planning files updated:**
- `planning/testing-architecture.md` — twelfth entry. Three cert provisioning options
  documented. Architecture diagram and component descriptions updated.
- `planning/tasks/f-022-rebuild-script.md` — T-005 revised (cert method options); T-006
  revised (fismen config confirmed; partial unblock); T-007 revised (port correct, TLS
  policy TBD).
- `planning/session.md` — In Progress, Pending Decisions, Next Steps updated.
- `planning/log.md` — this entry.

---

### 2026-03-20 (eleventh entry)

- PM session: architecture corrected — bases-dev does NOT manage TLS. fismen.no handles
  all public TLS termination. The fismen → bases-dev leg is plain HTTP over Tailscale.

**Architecture correction:**

The prior architecture described in `planning/testing-architecture.md` (and reflected in
the rebuild script and in the F-023 Go implementation) had bases-dev managing TLS via
xcaddy, Cloudflare DNS plugin, and CLOUDFLARE_API_TOKEN. This was wrong. fismen.no
already terminates TLS for the public side. bases-dev's Caddy only needs to route plain
HTTP requests from fismen to the correct backend.

**Corrected architecture:**
- fismen.no: Caddy terminates TLS (Cloudflare DNS-01, Let's Encrypt cert for
  `bases.fismen.no` and `*.bases.fismen.no`). Forwards to `http://bases-dev:<PORT>`.
- bases-dev: standard Caddy binary (not xcaddy). No TLS. Plain HTTP routing by Host
  header. No CLOUDFLARE_API_TOKEN. No caddy.env.
- PORT is not yet decided (options: 80, 8080). Decision is blocking.

**Impact on existing work:**

1. `planning/testing-architecture.md` — full rewrite.
2. `scripts/rebuild-bases-dev.sh` — must remove xcaddy build, remove caddy.env, remove
   CLOUDFLARE_API_TOKEN requirement, remove TLS Caddyfile directives. (F-022 T-005, new)
3. `scripts/README.md` — must document fismen Caddyfile change, remove CLOUDFLARE_API_TOKEN
   from prerequisites. (F-022 T-006, new)
4. `internal/caddy/caddy.go` `ensureServer()` — must change port from `:443` to `:<PORT>`
   and remove TLS policy from bootstrap config. (F-022 T-007, new)
5. `internal/caddy/caddy_test.go` `TestEnsureServer_TLS` — must be updated. (F-022 T-007)

**All new tasks blocked on PORT decision.**

**Planning files updated:** `planning/testing-architecture.md` (rewritten),
`planning/tasks/f-022-rebuild-script.md` (T-005/T-006/T-007 added, T-003 updated),
`planning/session.md` (eleventh entry, In Progress, Pending Decisions, Next Steps),
`planning/log.md` (this entry).

---

### 2026-03-20 (tenth entry)

- PM session: FIX-002 confirmed already closed (fix applied during F-023 T-003); ACME
  email corrected in scripts/README.md and F-022 task file.

**FIX-002 closed.** `internal/caddy/caddy.go` inspected: `upsertRouteByID` already uses
`_, _ = io.Copy(io.Discard, resp.Body)` (drain, no close) on the 404/400 path, with a
`defer resp.Body.Close()` handling the close. The double-close is gone. Fix was applied
as part of F-023 T-003 (extraction of `upsertRouteByID`). Task file marked Closed.

**ACME email corrected.** `scripts/rebuild-bases-dev.sh` uses `arnefismen@gmail.com`.
`scripts/README.md` step 3 incorrectly referenced `admin@fismen.no` — corrected.
F-022 T-004 task note updated to record the correct email.

**Planning files updated:** `planning/tasks/fix-002-caddy-double-close.md` (Status:
Closed), `planning/tasks/f-022-rebuild-script.md` (T-004 email note corrected),
`scripts/README.md` (step 3 email), `planning/session.md` (tenth entry), `planning/log.md`.

---

### 2026-03-20 (ninth entry)

- PM session: F-023 T-001 through T-005 (all Go code tasks) verified implemented and
  passing. Task file, session.md, and log.md updated to reflect done status.

**Verified complete:**

All Go code for F-023 is implemented and passing:

- `go test ./...` — all pass. New tests: `TestEnsureServer_TLS`, `TestEnsureServer_TLS_400`,
  `TestRegisterMgmtRoute_Create`, `TestRegisterMgmtRoute_Idempotent`.
- `go build ./...` — clean.
- `golangci-lint run ./...` — 0 issues.

**Task status changes:**

- T-001 [DONE]: Unit tests written in `internal/caddy/caddy_test.go`, all passing.
- T-002 [DONE]: No-op confirmed; `cfg.Domain` serves as management UI hostname.
- T-003 [DONE]: `caddy.go` — `upsertRouteByID` extracted; `ensureServer` bootstraps `:443`
  with `tls_connection_policies`; `RegisterMgmtRoute` implemented.
- T-004 [DONE]: `RegisterMgmtRoute` added to both `CaddyClient` interfaces; all mocks updated.
- T-005 [DONE]: `main.go` calls `RegisterMgmtRoute` before `srv.Run()`.

**Still open:**

- T-008: Integration smoke test blocked on bases-dev rebuild. Current bases-dev has stock
  Caddy binary (no Cloudflare plugin). Cannot run until rebuild script is executed.

**Planning files updated:** `planning/tasks/f-023-single-caddy.md` (status header + T-001
through T-005 marked DONE), `planning/session.md` (ninth entry added, In Progress and
Next Steps updated), `planning/log.md` (this entry).

---

### 2026-03-20 (eighth entry)

- PM session: TLS bug root cause identified; Caddyfile fix applied; F-022 and F-023 task
  files updated to reflect actual implementation state; session.md updated with immediate
  fix path and next steps.

**Bug:** bases-dev's Caddy binary has no Cloudflare module (not provisioned by the
updated rebuild script). No `/etc/caddy/caddy.env`. No `acme_dns` Caddyfile directive.
Result: Caddy cannot obtain a wildcard TLS cert for `*.bases.fismen.no`. servo proxies
to bases-dev expecting HTTPS but gets an empty 200, breaking the marki stopped page.

**Root cause chain:**
1. Existing bases-dev was never rebuilt with the updated script (which has xcaddy).
2. Rebuild script's Caddyfile was missing `email` and `acme_dns cloudflare` directives.
3. F-023 Go code (TLS bootstrap, RegisterMgmtRoute) not yet implemented.

**Changes made:**

1. `scripts/rebuild-bases-dev.sh` — Caddyfile heredoc updated to include:
   `email admin@fismen.no` and `acme_dns cloudflare {env.CLOUDFLARE_API_TOKEN}`.
   Without these, Caddy will not use the Cloudflare DNS-01 challenge regardless of which
   binary is installed.

2. `scripts/README.md` — manual steps updated: added step 3 (update ACME email and
   restart caddy after rebuild).

3. `planning/tasks/f-022-rebuild-script.md` — T-001 and T-002 marked done (scripts
   already existed). T-004 added (Caddyfile fix) and marked done. Status updated.

4. `planning/tasks/f-023-single-caddy.md` — T-006 and T-007 marked done (rebuild script
   and architecture.md were already complete). Status updated; T-001–T-005 confirmed
   not yet implemented.

5. `planning/session.md` — eighth entry added; In Progress section updated; Next Steps
   section replaced with immediate fix path and prioritised code work.

**Immediate operator action:** Rebuild bases-dev using the updated script, then start
bases. The marki stopped page will be restored once Caddy obtains its wildcard cert (DNS-01
challenge via Cloudflare, ~30s after Caddy starts).

**Process gaps remaining:** F-023 Go code not implemented (bases does not self-register
management route at startup; servo's Caddy still required for that). No bases systemd
unit (manual start required after rebuild). Both are tracked open work, not new gaps.

**Planning files updated this session:**
- scripts/rebuild-bases-dev.sh — Caddyfile TLS directives added.
- scripts/README.md — ACME email manual step added.
- planning/tasks/f-022-rebuild-script.md — status updated, T-001/T-002 marked done, T-004 added.
- planning/tasks/f-023-single-caddy.md — status updated, T-006/T-007 marked done.
- planning/session.md — eighth entry added, In Progress and Next Steps updated.
- planning/log.md — this entry.

---

### 2026-03-19 (seventh entry)

- PM session: `planning/architecture.md` updated to reflect the approved F-023 single-Caddy decision.

**Changes made:**

1. **Runtime Topology diagram replaced.** The old diagram showed servo running Caddy with TLS termination and two Caddy instances in series (servo `:443` → bases-dev `:8080`). The new diagram shows servo as a TCP port-forward only (`:443` → `100.74.180.27:443`) and a single Caddy on bases-dev at `:443` managing TLS, all service routes, and the management UI route via the admin API.

2. **AD-001 marked as superseded by AD-016.** The two-layer Caddy routing decision is preserved as a historical record. The update explains why it was superseded (F-023: operational dependency on servo's Caddyfile eliminated; bases becomes self-contained) and notes the wildcard-routing production bug that motivated the change.

3. **AD-016 added — Single-Caddy architecture.** Full decision record covering: Caddy on bases-dev at `:443` with `tls_connection_policies`, Cloudflare DNS challenge via xcaddy plugin, `RegisterMgmtRoute` registered on startup with `@id "bases-mgmt"`, `upsertRouteByID` refactor, management UI hostname = `cfg.Domain`, operational implications (servo TCP forward, `CLOUDFLARE_API_TOKEN` in `/etc/caddy/caddy.env`, ACME email directive, cert re-issuance on VM rebuild).

architecture.md now documents F-023 as the target architecture (specced and approved, not yet implemented).

**Planning files updated this session:**
- planning/architecture.md — topology diagram, AD-001 updated, AD-016 added.
- planning/session.md — seventh entry added.
- planning/log.md — this entry.

---

### 2026-03-19 (sixth entry)

- PM session: two corrections applied to the F-023 spec (f-023-single-caddy.md).

**Correction 1 — `admin_hostname` field dropped.**
The management UI hostname is `cfg.Domain` itself (e.g. `bases.fismen.no`). Services are
at subdomains (`<name>.bases.fismen.no`). The domain root IS the UI hostname. Therefore:
- No `admin_hostname` config field.
- No `Hostname()` or `AdminHostname()` method on Config.
- T-002 (config changes) is now a no-op — dropped.
- T-001d and T-001e (config hostname tests) dropped; total new tests reduced from 5 to 3.
- `RegisterMgmtRoute` parameter renamed from `adminHostname` to `domain`; takes `cfg.Domain`.
- T-005 `main.go` snippet updated to pass `cfg.Domain`.
- Topology diagram and smoke-test URL corrected to `bases.fismen.no`.

**Correction 2 — secrets in `settings.local.json`, not `settings.json`.**
`.claude/settings.local.json` is gitignored. `CLOUDFLARE_API_TOKEN` and `TAILSCALE_AUTHKEY`
are read from the environment at script run time (no change to the script). The spec
contained no reference to `settings.json` for secrets, so this is a clarification with
no text change in the task file.

**Planning files updated this session:**
- planning/tasks/f-023-single-caddy.md — spec corrections applied.
- planning/session.md — sixth entry added.
- planning/log.md — this entry.

---

### 2026-03-19 (fifth entry)

- PM session: operator confirmed decisions for F-023 (Single-Caddy consolidation). Feature
  entry and full task file written.

**Decisions confirmed:**

1. **Proceed with single-Caddy consolidation.** bases-dev's Caddy handles port 443, TLS
   (via Cloudflare DNS challenge, xcaddy build), per-service routing, and the management
   UI route. servo TCP-forwards port 443 to bases-dev's Tailscale IP — no application-layer
   proxy on servo.

2. **Config field:** optional `admin_hostname` in `bases.yaml`. If absent, derived as
   `bases.<domain>`. Standard bases-dev setup uses the derived value.

3. **Management UI route:** registered on bases startup via `caddy.RegisterMgmtRoute()`
   using `@id "bases-mgmt"` and the existing `upsertRoute` mechanism. Idempotent across
   restarts.

4. **F-022 scope updated:** rebuild script must use `xcaddy build` with the Cloudflare
   plugin (not standard Caddy binary), write `CLOUDFLARE_API_TOKEN` to
   `/etc/caddy/caddy.env` (mode 600), and reference it from the systemd unit via
   `EnvironmentFile=`.

5. **AD-001 superseded** by AD-016 (to be written in architecture.md as part of F-023 T-007).

**Planning files updated this session:**
- planning/features.md — F-023 entry added (Open).
- planning/tasks/f-023-single-caddy.md — created (8 tasks, T-001 through T-008).
- planning/session.md — updated with fifth entry and revised Next Steps.
- planning/log.md — this entry.

**Implementation order:** FIX-001 → FIX-002 → F-021 → F-022 + F-023 (together) → F-015
→ F-016 → F-017.

---

### 2026-03-19 (fourth entry)

- PM session: operator asked to discuss collapsing to a single Caddy instance. Full analysis below.

**Topic: Single-Caddy consolidation — can bases use one Caddy for everything?**

Operator question: why can't bases just use one Caddy instance that does TLS termination, management UI routing, and per-service routing — instead of the current two-layer setup?

**Short answer: it can. There are no hard blockers. The two-Caddy design was chosen for operational simplicity in the initial setup (TLS managed once on servo, bases-dev stays plain HTTP). Collapsing to one Caddy on bases-dev is architecturally sound and is arguably cleaner.**

Full analysis documented in session.md (2026-03-19 fourth entry). No implementation decision made this session — operator to confirm whether to pursue this as a new feature or maintain current design.

**Planning files updated this session:**
- planning/session.md — updated.
- planning/log.md — this entry.

---

### 2026-03-19 (third entry)

- PM session: operator confirmed answers to four pending questions from the previous session.

**Decision 1: servo Caddy scope confirmed permanently out of scope.**
- Operator confirmed: servo's Caddyfile is intentionally outside bases's scope. It is static operator config.
- Current servo config documented (two site blocks: `bases.fismen.no → 100.74.180.27:8090` for the management UI; `*.bases.fismen.no → 100.74.180.27:8080` for services).
- AD-001 in architecture.md updated with an explicit "servo Caddy is permanently out of scope" section, including the actual Caddyfile snippet as a reference.

**Decision 2: FIX-002 priority confirmed — address in same pass as FIX-001.**
- Task file written at planning/tasks/fix-002-caddy-double-close.md.
- Root cause confirmed as double `resp.Body.Close()` in `upsertRoute` (defer + explicit close). Not a nil receiver panic as initially suspected (nil Client is not a realistic code path since `New()` always returns non-nil).
- Fix: replace the explicit `resp.Body.Close()` at the fall-through point with `io.Copy(io.Discard, resp.Body)` — drains body so connection is returned to pool cleanly; defer handles the close.
- No new tests needed; existing caddy tests cover `upsertRoute`. Verification gate: four commands (`go build`, `go vet`, `go test`, `golangci-lint`) all exit 0.

**Decision 3: Rebuild script (F-022) recipe elicited from operator.**
- Base OS: Debian 13.
- Tailscale: operator has an authkey but is unsure about hostname reuse. Recommendation: use an ephemeral auth key to avoid hostname suffix collisions. Alternative: delete old device registration before rebuild. Both documented in the task file.
- Caddy: install from binary release (not system package).
- bases.toml: operator asked what fields are needed. PM explained all four fields (domain, db, listen, sources_dir) with example values for the bases-dev environment. Config fields have no secrets — all sensitive material is managed outside bases.
- F-022 feature entry written in features.md. Task file written at planning/tasks/f-022-rebuild-script.md. Includes full step-by-step script design (10 steps), bases.toml field documentation, and Tailscale hostname limitation section.

**Planning files updated this session:**
- planning/architecture.md — AD-001 extended with servo Caddy scope statement and current Caddyfile.
- planning/features.md — F-022 feature entry added (Open).
- planning/tasks/fix-002-caddy-double-close.md — new (FIX-002 task file).
- planning/tasks/f-022-rebuild-script.md — new (F-022 task file with full script design and bases.toml reference).
- planning/session.md — updated.
- planning/log.md — this entry.

---

### 2026-03-19 (second entry)

- PM session: operator raised four concerns — two-Caddy question, caddy.go nil-pointer panic, architecture.md accuracy, and dev-environment reproducibility.

**Concern 1: Two Caddy instances — "why are we running two?"**
- Reviewed caddy.go in full. The code is correct and working as designed. bases's Caddy client talks exclusively to `localhost:2019` (bases-dev's Caddy admin API). It does not touch servo's Caddy at all.
- The two-layer design (AD-001) is intentional: servo terminates TLS, bases-dev's inner Caddy does per-service routing. bases only manages the inner Caddy. There is no redundancy to eliminate.
- Operator question answered: the two instances have different roles and are not candidates for consolidation. No action required on architecture.
- No new AD. AD-001 already covers this decision. architecture.md will be updated to make the rationale clearer and explicitly state that bases never touches servo's Caddy.

**Concern 2: caddy.go:148 nil-pointer panic (purgeRoute)**
- Reviewed caddy.go carefully. `purgeRoute` at line 149 is: `func (c *Client) purgeRoute(name string)`. The receiver is `*Client`. If called via `c.purgeRoute(name)` where `c` is nil, this would panic.
- `purgeRoute` is called from `upsertRoute` (line 125): `c.purgeRoute(name)`. `upsertRoute` is called from `AddRoute` and `AddStoppedRoute`. None of these guard against a nil `c`.
- In practice, `New(baseURL)` always returns a non-nil `*Client`, so `c` should never be nil. The "panic at caddy.go:148" likely refers to the old line numbering before a refactor. The actual crash site needs to be confirmed against the running binary.
- However: `httpClient()` at line 32 accesses `c.HTTPClient` — if `c` itself is nil, that also panics. The guard `if c.HTTPClient != nil` on line 33 does NOT protect against a nil receiver.
- Classification: **BUG** — FIX-002. The panic needs to be confirmed (stack trace), root cause nailed down, and fixed. Classified as Track A (quality/stability). No spec change. Task file to be written when operator confirms they want this addressed now vs. after FIX-001.
- Separately: `upsertRoute` calls `resp.Body.Close()` twice on the first response (line 112 via defer, and again at line 121 explicitly). This is a minor resource-correctness bug that should be fixed in the same pass.

**Concern 3: architecture.md not reflecting reality**
- Reviewed architecture.md. It has 15 ADs covering routing, Incus client, SQLite, embedding, HTMX, Basefile, install order, start task, Caddy @id, stopped page, URL installs, testing, linting, main/run refactor, and domain convention.
- What is missing: the architecture.md does not describe the runtime topology (what runs where), the Caddy admin API bootstrap flow (`ensureServer`), the two-layer routing diagram in plain text, or the relationship between bases process → Caddy admin API → Caddy server → service containers.
- Planned: add a "Runtime Topology" section to architecture.md describing the physical layout: servo runs public Caddy (TLS termination), bases-dev runs bases process + inner Caddy, bases manages inner Caddy via admin API at localhost:2019, service containers run inside bases-dev's Incus. This is a documentation task, Track A.
- AD-001 rationale section also needs a short clarification that bases's Caddy client never contacts servo.

**Concern 4: Rebuild script for bases-dev**
- The operator wants a script or Makefile target to tear down and rebuild bases-dev from scratch with a documented recipe, so that accumulated hand-crafted state does not persist across test sessions.
- This is a process/tooling item. Classified as Track A (no spec, no feature entry needed).
- Proposed approach: a shell script (e.g. `scripts/rebuild-dev.sh`) that: (1) destroys the bases-dev Incus VM via `incus delete --force bases-dev` on servo, (2) re-creates it from a documented recipe (base image, resources, Tailscale setup, Go install, source mount, Caddy install, initial bases.yaml), (3) verifies the rebuild by running `go build ./...` inside the VM. The recipe itself needs to be captured — currently it lives only as operator knowledge.
- Prerequisite question for operator: is the full VM recipe documented anywhere, or does it need to be elicited first? If not documented, we need a Q&A session to capture it before writing the script.
- Planned: once recipe is confirmed, write a task file for the script. The script itself is implemented outside the planning/ directory by an implementation agent.

**Decisions made this session:**
- FIX-002 (caddy.go panic + double-close) to be tracked; operator to confirm priority relative to FIX-001.
- architecture.md "Runtime Topology" section: will be added as a Track A documentation update (no task file needed — PM agent owns architecture.md directly).
- Rebuild script: Track A tooling. Blocked on operator confirming the VM recipe is known/documented.
- AD-001 in architecture.md will be annotated with a clarifying note.

### 2026-03-19

- PM session: operator reported bug — clicking Start on marki in the UI fails with "service already started".
- Root cause identified: `lifecycle.Start` guards on real Incus container state (`incus.State`), while `lifecycle.Stop` guards on DB status only. When DB and Incus disagree (e.g. container is running but DB says stopped), Start refuses with ErrAlreadyRunning even though the UI shows a Start button.
- Classified as Track A (quality bug fix). No new feature, no spec change required.
- FIX-001 task file written at planning/tasks/fix-001-lifecycle-state-divergence.md. Covers: root cause analysis, revised logic for both Start and Stop, 5 new tests (including update to existing TestStart_AlreadyRunning), and a manual smoke check gate.
- session.md updated: FIX-001 added as active In Progress item; F-021 paused pending FIX-001.

### 2026-03-17

- Project initialized. PM agent, planning structure, and development process established.

### 2026-03-18

- PM session completed. Two rounds of structured questions answered by the operator.
- planning/spec.md written in full. Covers: problem statement, core stack (Incus, Caddy, Pocket ID), Basefile format and field semantics, /var/lib/bases data directory convention, installation flow (URL and local), OIDC integration flow (auto-registration, credential injection, callback URL convention), upgrade flow (explicit trigger, stop/update/restart, git tags), and v0.1 out-of-scope items.
- Key decisions recorded: single root domain, name from Basefile, no automatic updates, no hooks, Pocket ID managed by bases via its own Basefile, OIDC credentials injected as environment variables.
- Second PM session: operator decided on a Basefile `tasks` section for lifecycle commands.
- Tasks are inline shell commands in YAML (Taskfile-style), not references to external scripts; the Basefile remains fully self-contained.
- Task naming uses colon namespacing for sub-tasks (e.g. `backup:db`, `backup:files`).
- Tasks in scope for v0.1: `install`, `start`, `backup:*`. `stop` is container termination (no task). `upgrade` is stop/start (no task).
- spec.md updated: §3.3 extended with `tasks` field, example, and recognised-task table; §4 updated to note that bases runs `backup:*` tasks before copying data directories; §8 updated to reflect that backup automation is partially in scope and to document `stop`/`upgrade` task deferrals explicitly.
- Third PM session: test discussion for F-001 (scaffolding) resolved. Two clarifications made to developer: (1) "start server, hit /healthz, check DB schema" integration test pattern is not right for scaffolding stage — correct gate is go build + go vet + go test; (2) failure modes (missing config, non-writable DB path, port in use, idempotent migrations) explained in plain terms and deferred — none are scaffolding-stage tests, they belong with the code that handles them.
- Config format confirmed as YAML.
- F-001 feature entry written in planning/features.md. Task file written at planning/tasks/f-001-scaffolding.md (8 tasks: module init, directory structure, config test, config impl, DB open/migrate, HTTP server skeleton, main.go wiring, verification gate).

### 2026-03-18 (feature map)

- Developer feedback incorporated: ~/source/marki adopted as the primary real-world test project for v0.1 validation. marki uses `auth: none`, so the auth layer (Pocket ID bootstrap and OIDC registration) does not need to be in place to validate core flows.
- F-013 (Pocket ID bootstrap) and F-014 (OIDC client registration) deferred to after the web UI layer (F-009 through F-012). They remain in scope for v0.1 but are not on the critical path for marki validation.
- F-006 (marki Basefile) added as a practical prerequisite to F-007 (install flow). The Basefile must exist in ~/source/marki before the install flow can be exercised end-to-end with a real project.
- `start` task assumption recorded in F-007: bases starts the Incus container, then execs the `start` task inside it. If the task is a long-running foreground process bases runs it in the background (e.g. via nohup). This interpretation is consistent with the spec's recognised-task table ("run each time the service is started or restarted") and with marki's usage pattern (binary stays in the foreground serving HTTP).
- Full feature list written to planning/features.md: F-002 through F-017, 16 features covering Basefile parser, container management, data directories, Caddy integration, marki Basefile, install flow, lifecycle, web UI shell, service list, install UI, lifecycle UI, Pocket ID bootstrap (deferred), OIDC registration (deferred), backup task runner, backup data copy, CLI polish.

### 2026-03-18 (F-002 task file)

- PM session for F-002 (Basefile parser and validator).
- Test discussion conducted. Valid inputs: minimal (required fields only), fully populated, explicit `auth: none`, single-entry `data`, multiple `backup:*` tasks, empty file. Invalid inputs: missing required fields (`name`, `image`, `port`), all `name` format violations (uppercase, underscore, dot, slash, empty string), unrecognised `auth`/`data`/task keys, bare `backup:` key, file not found, invalid YAML. Edge cases resolved: empty `name` treated as required-field violation; `port: 0` rejected at parse time (decision deferred to implementation with a skip-able test); duplicate `data` entries accepted silently. Out of scope: `version` required-for-URL enforcement (F-007), image existence validation (F-003), shell syntax validation of task bodies.
- Task file written at planning/tasks/f-002-basefile-parser.md. 10 tasks: T-001 (struct), T-002 (error types), T-003 (valid input tests), T-004 (invalid input tests), T-005 (Parse: file read + YAML decode), T-006 (required fields), T-007 (name format), T-008 (auth/data/tasks validation), T-009 (unknown top-level field), T-010 (verification gate). Test tasks precede implementation tasks.
- Three open implementation decisions flagged in the task file: task order preservation (map vs. slice), port range scope, single vs. multiple error collection.

### 2026-03-18 (F-002 close-out)

- F-002 (Basefile parser and validator) closed. All 10 tasks complete.
- 21 tests pass, 1 skipped (port: 0, intentionally deferred — port range upper bound left to a follow-up).
- `go vet ./...` and `go test ./...` both exit 0. No regressions in other packages.
- Implementation decisions resolved: `Tasks` field is `map[string]string` (order not enforced by parser); parser returns on first validation error; port: 0 rejection deferred.
- planning/tasks/f-002-basefile-parser.md archived to planning/tasks/archive/.
- planning/features.md updated: F-002 moved to Closed.
- planning/session.md updated: no feature in progress; next up is F-003 (Incus container management).

### 2026-03-18 (F-003 task file)

- PM session for F-003 (Incus container management adapter).
- Test discussion conducted. Key decisions: use the Incus Go client library directly (`github.com/lxc/incus/v6`), not CLI shelling. Integration tests against the real Incus daemon in bases-dev — no mocking. Test image is `ubuntu:24.04` (matches production; avoids alpine musl/bash false-pass risks). Test container name `bases-test-incus` (deterministic, auditable). Cleanup is two-layer: pre-test destroy-if-exists, plus defer in each test.
- IP address timing addressed: `WaitForIP` is a first-class adapter method (polls `GetIP` every 250ms with a configurable deadline) because F-005 will also need it after starting a container.
- `Exec` contract: non-zero exit code is returned as `exitCode int` with `err == nil`. Infrastructure failures (not running, connection lost) return a non-nil `err`. This keeps the caller in control of how exit codes are treated.
- Three open questions flagged for the implementation team: exec stdout buffering vs. streaming (may need revisiting for F-007 progress display), `Stop` idempotency on already-stopped containers, and whether force-stop should be a parameter on `Stop` or a separate method.
- Task file written at planning/tasks/f-003-incus-adapter.md. 10 tasks: T-001 (add dependency), T-002 (interface and error types), T-003 (integration: happy path lifecycle), T-004 (integration: error paths — 4 sub-tests), T-005 (unit: WaitForIP timeout logic, injectable getter), T-006 (impl: New + Create), T-007 (impl: Exists + Start + Stop), T-008 (impl: Exec), T-009 (impl: Destroy + GetIP + WaitForIP), T-010 (verification gate).
- Package location: `internal/incus`.

### 2026-03-18 (F-003 close-out)

- F-003 (Incus container management adapter) closed. All 10 tasks complete.
- Verification gates passed: `go build ./...`, `go vet ./...`, `go test ./...`, and `go test -tags integration ./internal/incus/` all exit 0.
- `TestLifecycle` passed end-to-end. All T-004 error path tests pass. No test containers left behind.
- Implementation note 1: `ubuntu:` remote routes through images.linuxcontainers.org with `ubuntu/` alias prefix (ubuntu simplestreams remote not configured on this Incus install). `knownRemotes` updated accordingly.
- Implementation note 2: `ErrNameConflict` and `ErrImageNotFound` detection uses string matching as a fallback — Incus does not reliably return the expected HTTP status codes for these cases.
- `planning/tasks/f-003-incus-adapter.md` archived to `planning/tasks/archive/`.
- `planning/features.md` updated: F-003 moved to Closed.
- `planning/session.md` updated: no feature in progress; next up is F-004 (data directory management).

### 2026-03-18 (F-004 close-out)

- F-004 (data directory management) closed. All 3 tasks complete.
- Verification gates passed: `go build ./...`, `go vet ./...`, and `go test ./...` all exit 0 inside bases-dev VM.
- Implementation note: `os.Lchown` is guarded with `os.Getuid() == 0` so unit tests pass as non-root. Production always runs as root, so the chown is always applied in production. The "unconditional" intent from the task file is preserved in production behaviour.
- `planning/tasks/f-004-data-dirs.md` archived to `planning/tasks/archive/`.
- `planning/features.md` updated: F-004 moved to Closed; F-005 (Caddy integration) set to In Progress.
- `planning/session.md` updated: F-005 now the active feature.

### 2026-03-18 (F-005 close-out)

- F-005 (Caddy integration) closed. All 5 tasks complete.
- Verification gates passed: 8 unit tests (httptest.Server) + 1 integration test (T-008) against real Caddy on bases-dev. All exit 0. No test routes left in Caddy config after test run.
- Implementation note 1: The `@id` PUT endpoint only works for existing IDs — `AddRoute` tries PUT first, falls back to POST on 404 (first creation). Subsequent calls always PUT.
- Implementation note 2: Caddy returns HTTP 200 with body "null" for non-existent map entries (not 404) — `ensureServer` checks for null body to detect absent server.
- Implementation note 3: Bootstrap uses PUT (not POST) to `/config/apps/http/servers/bases` since the servers object is a map, not an array.
- Implementation note 4: Bootstrap configures the bases server to listen on `:8080` (TLS termination is upstream on servo).
- Implementation note 5: Caddy was installed on bases-dev for integration testing (it's not installed there by default — it runs on servo in production).
- `planning/tasks/f-005-caddy.md` archived to `planning/tasks/archive/`.
- `planning/features.md` updated: F-005 moved to Closed; F-006 (marki Basefile) set to In Progress.
- `planning/session.md` updated: F-006 now the active feature.

### 2026-03-18 (F-006 close-out)

- F-006 (marki Basefile) closed. All three tasks passed.
- T-001: `/home/arne/source/marki/Basefile` written with correct YAML (name, description, image, port, auth, data, env, tasks.install, tasks.start).
- T-002: `internal/basefile/marki_test.go` written in package `basefile_test`. `TestParse_Marki` passes on bases-dev (not skipped — marki source is live-mounted at `/home/arne/source/marki` inside the VM, same path as on servo).
- T-003: Verification gate green on bases-dev — `go build ./...`, `go vet ./...`, `go test ./...` all exit 0.
- `planning/tasks/f-006-marki-basefile.md` archived to `planning/tasks/archive/`.
- `planning/features.md` updated: F-006 moved to Closed; F-007 (Install flow) set to In Progress.
- `planning/session.md` updated: F-007 now the active feature; PM session required before implementation begins.

### 2026-03-18 (F-007 close-out)

- F-007 (Install flow) closed. All 7 tasks complete.
- Verification gates passed: `go build ./...`, `go vet ./...`, `go test ./...`, and `go test -tags integration ./internal/install/` all exit 0 inside bases-dev VM.
- Integration test (full marki install): marki reachable via HTTP at its container IP after `install.Run` returns. No artifacts left on bases-dev after test cleanup.
- Manual smoke test: `bases /path/to/bases.yaml install /home/arne/source/marki` succeeds. marki reachable at `http://marki.bases.fismen.no`. `services` table has a row for `marki`.
- Implementation note 1: Install step order: Create → SetEnv → datadir → Start → WaitForIP → Caddy AddRoute → install task → start task (nohup). Caddy route added after IP is known but before install task runs.
- Implementation note 2: Start task wrapped as `nohup sh -c '<script>' > /var/log/bases-start.log 2>&1 &` — fire and forget.
- Implementation note 3: Rollback uses a `caddyAdded` flag; `RemoveRoute` is only called if the route was successfully added. Container Stop+Destroy attempted if container was created.
- Implementation note 4: `incus.SetEnv` patches `environment.*` config keys via `UpdateInstance` before `Start`.
- Implementation note 5: Integration test uses temp data dir and in-memory DB, leaving no persistent artifacts.
- `planning/tasks/f-007-install.md` archived to `planning/tasks/archive/`.
- `planning/features.md` updated: F-007 moved to Closed; F-008 (Lifecycle management) set to In Progress.
- `planning/session.md` updated: F-008 now the active feature; PM session required before implementation begins.

### 2026-03-18 (F-009 task file)

- PM session for F-009 (Web UI shell).
- Operator answered all open questions before this session: (1) static assets embedded into the binary with `go:embed` — no runtime filesystem access; (2) HTMX JS embedded in the binary — no CDN; (3) nav links use `<a href="#todo">` as placeholders; (4) tests use `httptest` unit tests — no integration tests against bases-dev (bases-dev not always available when tests run).
- Test discussion completed. 11 `httptest` test cases defined: HTTP 200, Content-Type, HTML structure (DOCTYPE/html/head/body tags), nav links present, HTMX script tag present, static asset 200s for htmx.min.js and style.css, healthz regression guard.
- Directory layout agreed: `internal/server/templates/` for base.html and index.html; `internal/server/static/` for htmx.min.js and style.css. `go:embed` declarations in the server package.
- Nav links use `href="#todo"` — grep-able, visually obvious in DOM, replaced with real routes in F-010 and F-011.
- Template approach: `html/template` parsing embedded FS at server construction time; base.html uses `{{ template "content" . }}` slot; index.html defines `{{ define "content" }}`.
- Task file written at `planning/tasks/f-009-web-ui-shell.md`. 4 tasks: T-001 (11 httptest tests), T-002 (download HTMX, write CSS, write templates), T-003 (go:embed + static handler + root route impl), T-004 (verification gate). Test task precedes implementation tasks.
- `planning/features.md` updated: F-009 status changed to In Progress.

### 2026-03-18 (F-008 close-out)

- F-008 (Lifecycle: start, stop, destroy) closed. All 5 tasks complete.
- T-001: `State(name string) (string, error)` added to `internal/incus/incus.go`. Calls `GetInstanceState` and returns `state.Status`.
- T-002: `internal/lifecycle/lifecycle_test.go` written with 14 unit tests (12 planned + 2 additional for destroy/RemoveRoute error and destroy/already-stopped). All pass without a running Incus daemon or Caddy server (in-memory SQLite, mock clients).
- T-003: `internal/lifecycle/lifecycle.go` implemented with `Start`, `Stop`, and `Destroy` functions per the designed sequences. `taskScript`/`shellQuote` helpers copied from `internal/install`.
- T-004: `start`, `stop`, `destroy` subcommands added to `cmd/bases/main.go`.
- T-005: Verification gate passed — `go build ./...`, `go vet ./...`, `go test ./...` all exit 0 on bases-dev.
- Hooks also updated this session (`.claude/settings.json`): `UserPromptSubmit` hook uses a per-session flag file to inject PM agent invocation on first prompt; `PreToolUse` (Write|Edit|NotebookEdit) blocks writes to `planning/` unless `/tmp/bases-pm-active` exists; `Stop` hook cleans up `/tmp/bases-pm-active`. Replaces previous `SessionStart` hook approach.
- `planning/tasks/f-008-lifecycle.md` archived to `planning/tasks/archive/`.
- `planning/features.md` updated: F-008 moved to Closed; F-009 (Web UI shell) is next.
- `planning/session.md` updated: no feature in progress; next up is F-009.

### 2026-03-18 (F-010 task file)

- PM session for F-010 (Service list view).
- Test discussion completed. 8 new httptest test cases defined covering: 200 status, Content-Type, empty state message, service name in body, subdomain link (`https://`), image in body, status in body, and nav link wired to `/services`.
- Design decisions resolved: (1) Route is `GET /services`; `GET /` home page unchanged. (2) Status read from DB only — no live Incus query. (3) New template `services.html` defines `{{ define "content" }}`. (4) Template data is `servicesData{Services: []serviceRow{...}}`. (5) Subdomain stored as full hostname — rendered as `https://{{.Subdomain}}` directly. (6) Semantic `<table>` for the list, not a `<div>` grid. (7) Nav link `href="#todo"` → `href="/services"` in base.html; Install stays `#todo`. (8) `newTestServerWithDB` helper added in tests for rows-needed cases; no `DB()` accessor added to Server. (9) CSS additions use existing variables, minimal table rules. (10) No HTMX polling in F-010 — status is static.
- Task file written at planning/tasks/f-010-services-list.md. 4 tasks: T-001 (8 tests, write-first), T-002 (services.html template + nav link + CSS), T-003 (handler + route in server.go), T-004 (verification gate — 19 tests total).
- planning/features.md updated: F-010 status changed to In Progress.
- planning/session.md updated: F-010 now the active feature.

### 2026-03-18 (F-009 close-out)

- F-009 (Web UI shell) closed. All 4 tasks complete.
- T-001: 11 httptest unit tests written in `internal/server/server_test.go`. Helper constructs a `Server` with in-memory SQLite DB and minimal test config. All 11 cases cover: HTTP 200, Content-Type text/html, HTML structure (DOCTYPE/html/head/body), nav links present, HTMX script tag present, /static/htmx.min.js 200, /static/style.css 200, /healthz regression guard.
- T-002: htmx.min.js v2.0.4 downloaded and committed to `internal/server/static/htmx.min.js`. `internal/server/static/style.css` written (minimal, semantic, no inline styles). `internal/server/templates/base.html` and `internal/server/templates/index.html` written per the design decisions. Design: monospace brand, deep teal accent (#2a5f4f), system-ui body font, semantic HTML5 (header/nav/main).
- T-003: go:embed wiring, /static/ file server, GET / handler, and ServeHTTP added to Server in `internal/server/server.go`. Templates parsed from embedded FS at server construction time. All 11 tests pass.
- T-004: Verification gate passed on bases-dev — `go build ./...`, `go vet ./...`, `go test ./...` all exit 0.
- `planning/tasks/f-009-web-ui-shell.md` archived to `planning/tasks/archive/`.
- `planning/features.md` updated: F-009 moved to Closed; F-010 (Service list view) is next.
- `planning/session.md` updated: no feature in progress; next up is F-010.

### 2026-03-18 (backlog addition)

- F-018 (Repository README) added to planning/features.md with status Backlog.
- Scope: a repo-level README.md covering what bases is, prerequisites, installation, Basefile authoring, and the start/stop/destroy CLI commands. Friendly tone, emoji-moderate.
- No task file written. Stays in backlog until the operator schedules it.

### 2026-03-18 (close-out)

- F-001 (scaffolding) closed. All 8 tasks complete.
- Verification gates passed: `go build ./...`, `go vet ./...`, `go test ./...` all exit 0 inside bases-dev VM.
- Server confirmed reachable at https://bases.fismen.no/healthz.
- planning/tasks/f-001-scaffolding.md archived to planning/tasks/archive/.
- planning/features.md updated: F-001 moved to Closed.
- planning/session.md updated: no feature in progress.

### 2026-03-18 (F-018 task file)

- F-018 (Repository README) prioritized by operator — needed immediately.
- Test discussion: N/A for documentation. No automated tests required.
- Task file written at planning/tasks/f-018-readme.md. 2 tasks: T-001 (write README.md covering all nine content areas), T-002 (verification gate — check completeness, code fence correctness, emoji moderation, Markdown rendering).
- Content areas specified: what bases is, prerequisites, config file format (domain/db/listen YAML), building the binary on bases-dev, running bases serve, Basefile authoring with minimal example, install command, start/stop/destroy lifecycle commands, Caddy setup (host layer for bases UI + bases-dev layer for service routes).
- Tone: friendly, emoji-moderate (one per major section heading).
- planning/features.md updated: F-018 status changed from Backlog to In Progress; task file reference added.
- planning/session.md updated: F-018 is now the active work item; F-010 resumes after F-018 closes.

### 2026-03-18 (PM process improvement — UX checklist)

- Operator raised: F-011 loading-state omission (button appeared unresponsive for 1-2 minutes) is a symptom of a process gap, not just a missing CSS rule.
- Root cause: design decisions could state "HTMX handles loading state" without naming a specific CSS rule or attribute; the test discussion covered server-side behavior only; the verification gate was `go test` with no browser check.
- Four process changes adopted and recorded in `planning/ux-checklist.md`:
  1. Every HTMX feature's design discussion must explicitly answer: (Q1) what does the user see while waiting, (Q2) how are errors surfaced, (Q3) what happens on success — naming the specific CSS rule or HTMX attribute, not just the mechanism.
  2. The template/CSS task in any feature with a waiting period must include an explicit bullet listing the CSS rules and HTMX attributes that make the loading state visible.
  3. The test discussion must include at least one test for each client-visible state (loading attribute present, CSS hook present) — these are string-presence assertions in httptest tests, not browser tests.
  4. The verification gate for UI features must include a named browser smoke check covering loading, error, and success states — not just `go test`.
- F-012 (Lifecycle controls via UI) identified as the next feature with the same risk profile. All four changes apply to its PM session.

### 2026-03-18 (F-011 loading state bug fix)

- Operator reported: after clicking Install, there is no visual feedback while the 1-2 minute synchronous install runs.
- PM assessment: this is an **omission within F-011's scope**, not a new feature. The F-011 design decision explicitly stated "A loading indicator is rendered automatically by HTMX during the request" — but this relied on a `button.htmx-request` CSS rule that T-002 never added. The design assumption was documented but the implementation step was missing.
- Button text change to "Installing..." assessed and deferred: CSS `content` replacement does not work on `<button>` elements reliably; a proper text swap would require a `<span>` or JS, which is out of scope for this tweak. Revisit in F-012.
- Fix authorized without a full PM session (CSS/template tweak within F-011 scope). Task T-002b added to f-011-install-ui.md:
  1. Add `button.htmx-request { opacity: 0.5; cursor: not-allowed; }` to style.css.
  2. Add `hx-disabled-elt="this"` to the Install button in install-preview.html.
- No new tests required. Existing verification gates unchanged.

### 2026-03-18 (F-011 task file)

- PM session for F-011 (Install via UI).
- Operator answered two key questions before this session: (1) form interaction — always use HTMX partials, not full-page submits; (2) progress during install — pick simplest implementation.
- Three remaining design areas resolved in this session:
  - Flow: three-step HTMX interaction — GET /install (full page with source form), POST /install/preview (partial: shows parsed service info and editable subdomain input), POST /install/run (synchronous handler: runs install.Run, on success returns HX-Redirect to /services, on error renders error partial).
  - Progress choice: synchronous handler chosen over fire-and-forget. Rationale: no goroutine/polling complexity; mock deps in tests return instantly; HTMX handles long requests gracefully with htmx-request class loading state. Operator note documented in task file: browser will appear to hang for 1-2 minutes in production; this is by design in v0.1.
  - Subdomain input: preview partial pre-fills a text input with `<name>.<domain>`; operator edits before confirming. No separate confirmation dialog.
  - Error display: inline `<div class="error">` in the HTMX partial, with a "Start over" link. Covers both preview errors and run errors.
  - No confirmation step separate from subdomain editing — the preview partial serves as the confirmation.
- Server struct changes: `incus`, `caddy`, and `installCfg` fields added; `server.New` signature extended; `main.go` updated to construct and pass real clients.
- Test strategy: 10 new httptest tests (29 total). Mock `IncusClient` and `CaddyClient` in server_test.go. Tests write minimal Basefile to `t.TempDir()` — no bases-dev required.
- Template plan: install.html (source form + install-region div), install-preview.html (named block, rendered as partial), install-error.html (named block, rendered as partial). Base.html Install nav link updated from `href="#todo"` to `href="/install"`.
- Task file written at planning/tasks/f-011-install-ui.md. 4 tasks: T-001 (10 tests, write-first), T-002 (templates + base.html nav + CSS), T-003 (Server struct + handlers + routes + main.go), T-004 (verification gate — 29 tests).
- planning/features.md updated: F-011 status changed to In Progress.
- planning/session.md updated: F-011 now the active feature.

### 2026-03-18 (F-010 close-out)

- F-010 (Service list view) closed. All 4 tasks complete.
- T-001: 8 new httptest tests added to `internal/server/server_test.go` (19 total, all passing). `newTestServerWithDB` helper added for tests that need DB row insertion.
- T-002: `internal/server/templates/services.html` written with table view and empty-state message ("No services installed yet."). `base.html` nav link updated from `href="#todo"` to `href="/services"`. Table CSS added to `internal/server/static/style.css` using existing CSS variables.
- T-003: `GET /services` handler implemented in `internal/server/server.go`. Queries `SELECT name, subdomain, image, status FROM services ORDER BY name`. `serviceRow` and `servicesData` structs defined. Handler sets Content-Type and executes `base.html` template.
- T-004: Verification gate passed on bases-dev — `go build ./...`, `go vet ./...`, `go test ./...` all exit 0. 19 tests pass, no regressions.
- `planning/tasks/f-010-services-list.md` archived to `planning/tasks/archive/`.
- `planning/features.md` updated: F-010 moved to Closed.
- `planning/session.md` updated: F-011 (Install via UI) is next; PM session required before implementation begins.

### 2026-03-18 (bug: marki.bases.fismen.no shows bases UI)

**Reported:** Operator clicks the marki link in the services list (https://marki.bases.fismen.no) and the bases management UI is shown instead of the marki application.

**Diagnosis:**

The routing architecture has two layers:

1. servo (host) runs Caddy. Its Caddyfile currently has only one entry: `bases.fismen.no { reverse_proxy 10.111.90.122:8090 }` — this routes the bases UI.
2. bases-dev (Incus VM at 10.111.90.122) runs a second Caddy instance on port 8080, managed by bases via the admin API at localhost:2019. bases correctly adds a route to this Caddy for every installed service (e.g. `marki.bases.fismen.no → <marki-container-ip>:3000`).

The missing piece: servo's Caddy has no route matching `marki.bases.fismen.no` (or `*.bases.fismen.no`). When a browser requests `https://marki.bases.fismen.no`, DNS resolves to servo's public IP (correct), but servo's Caddy has no matching site block. Caddy's default fallback — when no site block matches — is to serve the first site block in the Caddyfile, which is `bases.fismen.no`. This causes the bases management UI to be displayed instead of the marki application.

**Root cause:** Infrastructure/setup gap. bases's install flow works correctly — it adds the per-service route to bases-dev's Caddy. The external routing layer (servo's Caddyfile) was never configured with a wildcard entry to forward service subdomain requests to bases-dev's Caddy.

**Fix:** Add a wildcard site block to servo's Caddyfile:

```
*.bases.fismen.no {
    reverse_proxy 10.111.90.122:8080
}
```

This routes all `*.bases.fismen.no` requests to bases-dev's Caddy (port 8080), which already has the correct per-service routes managed by bases. Reload Caddy on servo after adding this entry.

**README gap:** The F-018 README (now closed) documents the bases UI Caddy entry (`bases.example.com { reverse_proxy ... }`) but does not document the required wildcard entry for service subdomains (`*.bases.example.com { reverse_proxy ...:8080 }`). The README's Caddy setup section must be updated to include this. A targeted README update is authorized alongside the infrastructure fix.

**Authorization:** Developer is authorized to:
1. Update servo's Caddyfile to add the `*.bases.fismen.no` wildcard entry pointing to `10.111.90.122:8080`.
2. Reload Caddy on servo.
3. Update the README.md Caddy setup section to document the wildcard entry requirement.

No new feature entry, task file, or spec change is required — this is a one-time infrastructure fix and a README correction.

### 2026-03-18 (F-011 close-out)

- F-011 (Install via UI) closed. All 4 tasks complete (including T-002b loading-state fix).
- Operator confirmed end-to-end success: marki installed via the web UI and reachable at marki.bases.fismen.no.
- All verification gates passed: `go build ./...`, `go vet ./...`, `go test ./...` exit 0 on bases-dev (29 tests).
- planning/tasks/f-011-install-ui.md archived to planning/tasks/archive/.
- planning/features.md updated: F-011 moved to Closed.
- planning/session.md updated: no feature in progress; next up is F-012 (Lifecycle controls via UI).

### 2026-03-18 (F-018 close-out)

- F-018 (Repository README) closed. Both tasks complete.
- T-001: README.md written at repository root covering all nine content areas: what bases is, prerequisites, config file format, building the binary, running bases serve, Basefile format with realistic example, install command, start/stop/destroy lifecycle commands, and Caddy setup.
- T-002: Verification gate passed. All nine content areas present and accurate. Code fences and YAML examples clean. One emoji per section heading (9 total). Markdown structure correct.
- planning/tasks/f-018-readme.md archived to planning/tasks/archive/.
- planning/features.md updated: F-018 moved to Closed.
- planning/session.md updated: F-010 (Service list view) is now the active work item.

### 2026-03-18 (F-012 close-out)

- F-012 (Lifecycle controls via UI) closed. All 4 tasks complete. Browser smoke check passed — all four required states observed: loading state (button dims), success state (row updates in place), error state (inline error with retry button), correct button per service status.
- Verification gates passed: `go build ./...`, `go vet ./...`, `go test ./...` exit 0 on bases-dev (41 tests). Manual smoke check on marki: Stop and Start via UI both work; status reflects correctly.
- `planning/tasks/f-012-lifecycle-ui.md` archived to `planning/tasks/archive/`.
- `planning/features.md` updated: F-012 moved to Closed.

### 2026-03-18 (F-019 and F-020 feature entries)

- F-019 (Install from git URL) added to planning/features.md as Open. Task file written at planning/tasks/f-019-install-from-url.md (6 tasks).
- Scope: unified "source path or git URL" input in the install form. URL detection by prefix. `basefile.ParseFromURLPreview` (temp clone, delete after preview) and `basefile.ParseFromURL` (permanent clone to `/var/lib/bases/sources/<name>/`). `source_path` in DB set to clone path for URL installs. Destroy cleanup removes clone directory. `version` field required for URL installs (enforced at install time). git binary required on host.
- Key decisions: preview clones to a temp dir and deletes it (avoids orphaned state from cancelled previews); permanent clone done at run time; two clones per full URL install accepted in v0.1 for correctness.
- F-020 (Service stopped page) added to planning/features.md as Open. Task file written at planning/tasks/f-020-stopped-page.md (6 tasks).
- Scope: `GET /stopped/{name}` handler in bases returns 503 with "{name} is currently stopped" page (embedded template, inline CSS). `lifecycle.Stop` calls `caddy.AddStoppedRoute` (new method) instead of `caddy.RemoveRoute`. `lifecycle.Start` calls `caddy.AddRoute` (unchanged). `lifecycle.Destroy` calls `caddy.RemoveRoute` (unchanged). Stopped route uses Caddy `rewrite + reverse_proxy` JSON to proxy to `localhost:<hostPort>/stopped/<name>`.
- Key decisions: bases serves the stopped page itself (no external server); 503 status code; inline CSS on stopped page (avoids Caddy path-rewrite issue with stylesheet links); one `@id` per service in Caddy (overwritten on state transition); `HostPort` string added to `lifecycle.Deps`, extracted from `cfg.Listen` via `net.SplitHostPort` in `main.go`.
- `planning/session.md` updated: no feature in progress; F-019 and F-020 are next.

### 2026-03-18 (PROCESS VIOLATION — Caddy duplicate-route hotfix applied without PM involvement)

**Severity:** Process violation. Development Rule 1 states: no implementation without PM approval, a spec entry, a feature entry, a completed test discussion, and a task file. None of these existed for this fix before code was written.

**What was fixed.**
A production bug was found during F-020 implementation: when bases called `PUT /id/bases-route-<name>` and Caddy already had duplicate `@id` entries (caused by earlier manual config manipulation during debugging), Caddy returned 400 instead of 200, causing bases to fail silently on route operations.

**Changes made without PM approval.**
- Extracted a shared `upsertRoute` method in `internal/caddy/caddy.go` that handles both 404 (first creation, falls back to POST) and 400 (duplicate-state recovery: drains all copies via repeated DELETEs, then POSTs fresh).
- Added `purgeRoute` helper in `internal/caddy/caddy.go`.
- Added `TestAddRoute_DuplicateRecovery` in `internal/caddy/caddy_test.go`.
- Updated `TestAddRoute_FirstCreation` and `TestAddRoute_BootstrapsServer` in `internal/caddy/caddy_test.go` to include the DELETE call in the expected request sequence.

**Context.**
This was applied as a live production hotfix during F-020 implementation. The bug was a real blocker (PUT 400 caused F-020 to fail end-to-end). The fix is low-risk and purely defensive (recovers from a state that should never occur in normal operation). Tests were written alongside the fix.

**Ruling.**
The fix is accepted as-is. However, bypassing the PM process — even for a hotfix — is not acceptable. For future production blockers: stop, describe the bug and proposed fix to the PM, get authorization, then implement. A one-sentence PM authorization adds minimal overhead and maintains process integrity. This entry is the formal record of the violation.

---

### 2026-03-18 (F-020 close-out)

- F-020 (Service stopped page) closed. All 6 tasks complete. Browser smoke check passed.
- `GET /stopped/{name}` handler added in `internal/server/server.go`. Returns 503. Renders embedded `internal/server/templates/stopped.html` with service name (amber pulse animation, inline CSS, no external stylesheet reference).
- `caddy.AddStoppedRoute(subdomain, name, hostPort string) error` implemented in `internal/caddy/caddy.go`. Generates Caddy JSON with `rewrite` + `reverse_proxy` two-handler chain. Uses the same `@id` as the running route — overwritten on state transition.
- `lifecycle.Stop` updated to call `caddy.AddStoppedRoute` instead of `caddy.RemoveRoute`. `lifecycle.Start` and `lifecycle.Destroy` unchanged.
- `HostPort string` added to `lifecycle.Deps`. Extracted from `cfg.Listen` via `net.SplitHostPort` in `main.go`.
- 7 new tests (2 caddy, 5 server). Total test count: 48. All pass.
- Verification gates passed: `go build ./...`, `go vet ./...`, `go test ./...` exit 0 on bases-dev. Browser smoke check: stopping marki → amber-pulsing stopped page served at marki.bases.fismen.no with HTTP 503. Starting marki → application restored. Destroy → Caddy route removed entirely.
- `planning/tasks/f-020-stopped-page.md` archived to `planning/tasks/archive/`.
- `planning/features.md` updated: F-020 moved to Closed.
- `planning/session.md` updated: no feature in progress; next up is F-019 (Install from git URL).

---

### 2026-03-18 (end-of-day summary)

**Accomplished today (2026-03-18):**

- F-012 (Lifecycle controls via UI) — closed. Start/Stop buttons in the services list UI, HTMX in-place row swap, loading/error/success states. 41 tests passing.
- F-020 (Service stopped page) — closed. Stopped services now serve an amber-pulsing 503 page via Caddy instead of dropping the route. `AddStoppedRoute` added to Caddy client. Lifecycle wired. 48 tests passing.
- Caddy duplicate-route hotfix — applied without PM approval (process violation, recorded above). `upsertRoute` and `purgeRoute` helpers added to `internal/caddy/caddy.go`. Handles the edge case where manual Caddy config manipulation left duplicate `@id` entries.

**Current state of the deployed system (bases-dev):**

- bases is running on bases-dev, serving the management UI at https://bases.fismen.no.
- marki is installed and running; reachable at https://marki.bases.fismen.no.
- Stopping marki via the UI now serves an amber-pulsing "marki — This service is currently stopped" page at the marki subdomain (HTTP 503). Starting marki restores the live application.
- All 48 tests pass. `go build ./...` and `go vet ./...` exit 0.

**Next up:**

- F-019 (Install from git URL) — full task file exists at `planning/tasks/f-019-install-from-url.md`. PM session required before implementation begins.

---

---

### 2026-03-19 (F-019 close-out)

- F-019 (Install from git URL) closed. All 6 tasks complete.
- `basefile.IsGitURL(s string) bool` implemented; detects `http://`, `https://`, `git://`, `git@` prefixes.
- `basefile.ParseFromURLPreview(repoURL string) (Basefile, error)` implemented; clones to a temp dir via the `git` binary, parses the Basefile, and deletes the clone. Provides preview data without leaving any persistent state.
- `basefile.ParseFromURL(repoURL, cloneRoot string) (Basefile, string, error)` implemented; clones to `<cloneRoot>/<name>/`, checks out the `version` tag, returns the parsed Basefile and the final clone path.
- `install.Run` signature changed: the `source` parameter is now a `string` (path or URL) instead of a directory path. The function branches on `basefile.IsGitURL`.
- `install.Config` gained three injectable fields: `SourcesDir string`, `ParseURL func(...)`, `ParseURLPreview func(...)`, `ParseLocalPath func(...)`. These allow unit tests to supply fakes without a real git binary or network.
- `lifecycle.Destroy` updated: if `source_path` is inside `SourcesDir` (i.e. a managed URL-install clone), the directory is removed as part of destroy cleanup (data directories are still left for operator cleanup).
- `POST /install/preview` and `POST /install/run` handlers updated to detect URLs and route to the URL code paths.
- `install.html` source input label updated from "Source path" to "Source path or git URL".
- 9 tests written before any implementation (T-B-01 through T-B-05 in `internal/basefile/url_test.go`; T-I-01 and T-I-02 in `internal/install/source_test.go`; T-S-01 through T-S-04 in `internal/server/server_test.go`). All pass.
- Verification gates passed: `go build ./...`, `go vet ./...`, `go test ./...`, `golangci-lint run ./...` all exit 0 on bases-dev.
- `planning/tasks/f-019-install-from-url.md` archived to `planning/tasks/archive/`.
- `planning/features.md` updated: F-019 moved to Closed.

### 2026-03-19 (marki version tag)

- `version: 0.0.1` added to `/home/arne/source/marki/Basefile`.
- marki repository tagged `0.0.1` and pushed to code.bas.es/arne/marki.
- This satisfies F-019's requirement that URL-installed services must declare a `version` field corresponding to a git tag.

### 2026-03-19 (Git workflow regime introduced)

- `CLAUDE.md` updated with a new "Git Workflow" section establishing the following rules:
  - No merge commits. All integration via rebase. `git pull --rebase` always.
  - Feature branches: `feature/<name>` or `fix/<name>`, branched from `main`, targeting `main`.
  - All work lands via PR. No direct pushes to `main` except `CLAUDE.md` and planning updates.
  - Rebase and merge (fast-forward only): `git rebase main` then `git merge --ff-only`. No squash, no merge commits.
  - One feature per branch. Unrelated work gets a separate branch.
  - Linear history is law. Branches behind `main` must be rebased before merging.
- Linting section also added to `CLAUDE.md`: `golangci-lint run ./...` is required in every verification gate. Key linter rules documented for developers to follow proactively.

### 2026-03-19 (Marcus Ramberg's PR #1 merged — lint and quality improvements)

- PR #1 (branch `marcus/lint`, authored by Marcus Ramberg / @marcusramberg) reviewed, rebased onto main, and merged via fast-forward.
- Changes delivered by the PR:
  - `.golangci.yml` added — golangci-lint configuration with approximately 20 linters enabled.
  - `.gitignore` added.
  - `examples/Basefile` added — a documented Basefile example in the repository.
  - Sentinel errors introduced throughout the codebase: `ErrServiceNotFound`, `ErrAlreadyRunning`, and others.
  - `t.Parallel()` added to all tests.
  - `http.MaxBytesReader` added to install handlers.
  - `main()` refactored to `main() → run() error` pattern.
  - Context threading via `noctx` linter findings.
  - `forcetypeassert` comma-ok fixes throughout.
  - `parsePage` pre-allocation.
  - All `ExecuteTemplate` errors checked.
- Three rebase conflicts resolved during integration:
  1. `lifecycle.go` — `Destroy` SELECT query (`source_path` column vs. `COUNT(*)`).
  2. `lifecycle_test.go` — `insertService` helper signature mismatch.
  3. `server.go` — `handleInstallRun` referencing the old `basefile.Parse` call signature.
- Verification gates passed after merge: `go build ./...`, `go vet ./...`, `go test ./...`, `golangci-lint run ./...` all exit 0.

### 2026-03-19 (Hooks configured)

- `.claude/settings.json` updated with three hooks:
  - `UserPromptSubmit` — injects PM agent invocation on the first prompt of each session (using a per-session flag file `/tmp/bases-pm-active`).
  - `PreToolUse` (Write | Edit | NotebookEdit) — blocks writes to `planning/` unless `/tmp/bases-pm-active` exists, ensuring only the PM agent can modify planning files.
  - `Stop` — cleans up `/tmp/bases-pm-active` at session end.

### 2026-03-19 (F-021 planning — Basefile authoring documentation)

- F-021 (Basefile authoring documentation) added to planning/features.md as Open.
- Audience: third-party developers who want their application to be installable via bases.
- Scope decisions made:
  - Document lives at `docs/basefile.md` (new `docs/` directory in the repository). Not in the README (too brief for a full reference). Not in the web UI (out of scope for v0.1).
  - Two fixture Basefiles: `docs/example/Basefile` (minimal, all required fields plus one of each optional kind) and `docs/full-example/Basefile` (all fields, `auth: oidc`, multiple data entries, multiple backup tasks). Both are standalone parseable Basefiles, not embedded in Markdown — allows tests to call `basefile.Parse` directly.
  - Two new Go tests in `internal/basefile/docs_test.go`: `TestDocs_ExampleBasefile` (parses minimal fixture, asserts no error) and `TestDocs_FullFeaturedBasefile` (parses full-featured fixture, asserts no error). Both run with `go test ./...`, no build tag.
  - Document covers: What is a Basefile, field reference table (all 9 fields, required/optional, constraints, effect), tasks section semantics, data section semantics, OIDC env var injection, complete annotated example, getting started walkthrough.
  - One-line README addition authorized in T-003: "See `docs/basefile.md` for the full field reference." — pointer from the existing README stub.
- Test discussion: for documentation features, automated correctness means "the example Basefiles in the docs parse without error". Two fixture files + two parser tests achieve this. Content completeness is checked manually in the verification gate task (T-004).
- Task file written at planning/tasks/f-021-basefile-docs.md. 4 tasks: T-001 (write tests first), T-002 (create fixture Basefiles), T-003 (write docs/basefile.md), T-004 (verification gate — build/vet/test/lint + content checklist).
- No questions requiring operator input. All decisions resolved from spec and existing planning context.
- planning/session.md updated: F-021 is the active work item.

### 2026-03-19 (architecture.md and contributor policy written)

- `planning/architecture.md` filled in with all significant architectural decisions extracted from the development log.
- `planning/contributor-policy.md` written, establishing the external contributor PR process (lightweight review track, merge criteria, communication standards).
- Session state updated to reflect F-019 closed and no feature in progress.

---

### 2026-03-18 (F-012 task file)

- PM session for F-012 (Lifecycle controls via UI).
- UX checklist applied in full (mandatory per ux-checklist.md process change from F-011 post-mortem). All three questions answered for both Stop and Start actions. Named mechanisms documented (not just "HTMX handles it").
- Scope decision: Upgrade deferred from F-012. No `lifecycle.Upgrade` backend function exists (F-008 implemented only Start, Stop, Destroy). Upgrade-via-UI requires a new backend function and a new form flow — enough complexity to warrant its own feature. F-012 delivers Start and Stop controls only.
- Architecture: Controls appear inline in the services list table as a "Controls" column. Each `<tr>` gets an id (`service-row-<name>`) as the HTMX swap target. POST responses return a `<tr>` partial (`service-row` or `service-row-error` named template) that replaces the row in place.
- Endpoints: `POST /services/{name}/start`, `POST /services/{name}/stop`. Go 1.22 path value extraction (`r.PathValue("name")`).
- Loading state mechanism: `hx-disabled-elt="this"` on each button (explicit task step, not implied) + existing `button.htmx-request { opacity: 0.5; cursor: not-allowed; }` CSS (already in style.css from F-011). No additional spinner. Consistent with F-011 precedent.
- Error state: inline `<span class="error">` in the Controls cell. Action button remains visible for retry. No full-page error.
- Success state: row updates in place (HTMX outerHTML swap) with new status and correct button set.
- Server struct: gains `lc lifecycle.Deps` field. `server.New` gains a `lifecycle.Deps` parameter. `main.go` constructs and passes `lifecycle.Deps` in the `serve` case.
- `mockIncus` extended with `State(name string) (string, error)` method and `stateReturn string` field so it satisfies both `install.IncusClient` and `lifecycle.IncusClient`.
- Task file written at planning/tasks/f-012-lifecycle-ui.md. 4 tasks: T-001 (12 tests, test-first), T-002 (service-row templates + services.html update), T-003 (Server struct + handlers + routes + main.go), T-004 (verification gate — 41 tests + mandatory browser smoke check).
- Test count target: 41 total (29 existing + 12 new). Browser smoke check required before gate passes.
- planning/features.md updated: F-012 status changed to In Progress.
- planning/session.md updated: F-012 is the active feature.
