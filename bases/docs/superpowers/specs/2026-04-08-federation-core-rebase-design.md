# Federation Core Rebase — Design Spec

## Context

PR #35 (`feature/federation-core`) was written against a monolithic `server.go`. Since then, main has undergone a full server decomposition: handler logic was extracted into `internal/services`, `internal/settings`, `internal/users`, `internal/installer`, and `internal/authhandler`, all wired through a `web.Deps` dependency bag. The federation branch is 14 commits behind main and has 11 conflicting files.

This spec describes how to rebase the federation-core branch onto main, adapting its integration points to the new architecture.

## Scope

**In scope:**
- Rebase `feature/federation-core` onto current `main`
- Adapt federation wiring to the extracted-package architecture
- Drop the owner model (is_owner column, IsOwner/SetOwnerIfNone, RequireOwner, StoreSessionInContext, first-user-becomes-owner logic)
- Gate `/federation/remove` with `WrapAdmin` instead of `RequireOwner`

**Out of scope:**
- PRs #36 (federation-auth) and #37 (federation-catalog)
- Owner model rework

## What the federation branch adds (unchanged by rebase)

These packages are new and have no conflicts — they land as-is:

- `internal/federation/` — protocol handlers: `EntityConfigHandler`, `InviteHandler`, `CompleteHandler`, `RemoveHandler`, key management (`LoadOrGenerate`)
- `internal/federationstore/` — DB layer for federation state: keys, invites, trusted peers

## Architecture: federation route registration

Federation follows the same `Register(deps)` pattern as every other extracted package.

### New file: `internal/federation/register.go`

```go
func Register(deps web.Deps) {
    if deps.FedStore == nil {
        return
    }
    // Public — identity verified via entity config signature
    deps.Mux.Handle("GET /.well-known/openid-federation",
        EntityConfigHandler(deps.FedStore, deps.Config.Domain, oidcConfigFrom(deps)))
    deps.Mux.Handle("POST /federation/invite",
        InviteHandler(deps.FedStore))
    deps.Mux.Handle("POST /federation/complete",
        CompleteHandler(deps.FedStore, deps.OIDCClients))

    // Admin-only
    wrapAdmin := web.WrapAdmin(deps.Config, deps.DB)
    deps.Mux.Handle("POST /federation/remove",
        wrapAdmin(RemoveHandler(deps.FedStore, deps.OIDCClients)))
}
```

A helper `oidcConfigFrom(deps)` builds the `OIDCConfig` struct from `deps.Config` and `deps.Provider`.

### Changes to `web.Deps`

Add one field:

```go
FedStore *federationstore.Store
```

### Changes to `cmd/bases/serve.go`

Create and pass the federation store:

```go
fedStore := federationstore.New(database)
// ... later, in Deps construction:
FedStore: fedStore,
```

### Changes to `internal/server/server.go`

Add one line alongside the other `Register` calls:

```go
federation.Register(deps)
```

No new fields on Server, no conditional blocks, no new methods.

## Database migrations

The branch adds 4 migrations (14–17). Drop migration 14 (`ALTER TABLE users ADD COLUMN is_owner`), keep the rest renumbered:

- **Migration 14:** `CREATE TABLE federation_keys` (singleton signing key)
- **Migration 15:** `CREATE TABLE federation_invites` (pending pairing requests)
- **Migration 16:** `CREATE TABLE trusted_peers` (established federation peers)

The migration count in `db_test.go` auto-adjusts (it uses `len(migrations)`). Main already has 14 migrations (through CSRF token); federation adds 3 more for a total of 17.

## Owner model removal

The following changes from the federation branch are **dropped entirely**:

- `internal/db/db.go`: migration 14 (`ALTER TABLE users ADD COLUMN is_owner`)
- `internal/authstore/users.go`: `IsOwner()` and `SetOwnerIfNone()` methods
- `internal/authstore/users_test.go`: tests for the above
- `internal/auth/admin.go`: `OwnerChecker` interface, `RequireOwner` middleware
- `internal/auth/admin_test.go`: tests for the above
- `internal/auth/middleware.go`: `StoreSessionInContext()` helper
- `internal/authui/authui.go`: `createNewUser()` helper and `SetOwnerIfNone` call in registration flow
- `internal/authui/register_test.go`: any owner-related test changes
- `internal/federation/remove.go`: comment referencing RequireOwner (update to reference RequireAdmin)

## Test file changes

The federation branch originally updated every `server.New()` call to pass `fedStore`. Since `server.New` now takes `web.Deps` (not positional args), these changes are **all obsolete** — tests construct `web.Deps` and can simply omit `FedStore` (zero value is nil).

Specifically dropped:
- `internal/server/server_test.go`: signature changes (4 locations)
- `internal/server/auth_integration_test.go`: signature change (1 location)
- `internal/server/settings_test.go`: this file was deleted on main (moved to `internal/settings/`)
- `internal/server/welcome_test.go`: signature change (1 location)
- `internal/server/passkeys_test.go`: signature change (moved to `internal/settings/`)

No new test changes are needed for these files — `web.Deps{}` with `FedStore: nil` means federation routes simply don't register.

## Rebase strategy

Interactive rebase is not available. Instead:

1. Create a fresh branch from main
2. Cherry-pick the new-file commits (federation/, federationstore/) cleanly
3. Apply the integration changes (db migrations, serve.go, web.go, server.go) as a new commit adapted to the current architecture
4. Force-push to `feature/federation-core`

This avoids conflict-resolution across 22 commits and produces a clean, linear history.

## File change summary

| File | Action |
|---|---|
| `internal/federation/*.go` | Cherry-pick as-is (new files) |
| `internal/federationstore/*.go` | Cherry-pick as-is (new files) |
| `internal/federation/register.go` | **New** — route registration |
| `internal/federation/remove.go` | Update comment (RequireOwner → RequireAdmin) |
| `internal/web/web.go` | Add `FedStore` field to Deps |
| `internal/server/server.go` | Add `federation.Register(deps)` call |
| `cmd/bases/serve.go` | Create fedStore, add to Deps |
| `internal/db/db.go` | Add 3 migrations (keys, invites, peers) — no is_owner |
| `internal/db/db_test.go` | Update expected migration count to 16 |
| `docs/the-base-federation.md` | Cherry-pick as-is (new file) |
| `cmd/bases/trust.go` | Cherry-pick as-is (new file — CLI trust command) |
| `cmd/bases/main.go` | Cherry-pick trust command registration |
| Dropped: auth owner model files | Not included in rebase |
| Dropped: server test signature changes | Not included in rebase |
