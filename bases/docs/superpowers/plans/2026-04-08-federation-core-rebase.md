# Federation Core Rebase — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rebase PR #35 (`feature/federation-core`) onto current main, adapting integration points to the extracted-package architecture and dropping the owner model.

**Architecture:** Create a fresh branch from main, cherry-pick new federation packages as-is, then write a new integration commit that wires federation into the `web.Deps` / `Register(deps)` pattern. Owner model is excluded entirely; `/federation/remove` uses `WrapAdmin`.

**Tech Stack:** Go, SQLite, go-jose/v4

**Spec:** `docs/superpowers/specs/2026-04-08-federation-core-rebase-design.md`

---

### Task 1: Create fresh branch and cherry-pick docs

**Files:**
- Cherry-pick: `docs/the-base-federation.md` (new file)
- Cherry-pick: `docs/superpowers/specs/2026-03-31-federation-core-design.md` (new file)
- Cherry-pick: `docs/superpowers/plans/2026-03-31-federation-core.md` (new file)

- [ ] **Step 1: Create fresh branch from main**

```bash
git checkout main
git pull --rebase
git checkout -b feature/federation-core-rebased
```

- [ ] **Step 2: Cherry-pick the docs commit**

```bash
git cherry-pick 7b36d77
```

This is `docs: add the-base-federation overview document`. It creates `docs/the-base-federation.md` with no conflicts.

- [ ] **Step 3: Cherry-pick the spec and plan docs**

```bash
git cherry-pick 66c3b34
git cherry-pick 30f36ca
```

These create the original federation design spec and plan under `docs/superpowers/`. The spec clarification commits (fe9eaac, ba1a473, 16f5e34) are doc-only patches to files created in 66c3b34:

```bash
git cherry-pick fe9eaac
git cherry-pick ba1a473
git cherry-pick 16f5e34
```

- [ ] **Step 4: Verify docs cherry-picks are clean**

Run: `git log --oneline -6`
Expected: 6 new commits on top of main, all docs

---

### Task 2: Cherry-pick federationstore package

**Files:**
- Cherry-pick: `internal/federationstore/store.go` (new)
- Cherry-pick: `internal/federationstore/keys.go` (new)
- Cherry-pick: `internal/federationstore/invites.go` (new)
- Cherry-pick: `internal/federationstore/peers.go` (new)
- Cherry-pick: `internal/federationstore/store_test.go` (new)

- [ ] **Step 1: Cherry-pick the federationstore commit**

```bash
git cherry-pick 8475dbf
```

This is `feat: add federationstore package (keys, invites, peers)`. All new files, no conflicts.

- [ ] **Step 2: Verify it compiles**

Run: `go build ./internal/federationstore/...`
Expected: success (no dependencies on changed files)

- [ ] **Step 3: Run federationstore tests**

Run: `go test ./internal/federationstore/... -v`
Expected: all pass

---

### Task 3: Cherry-pick federation protocol handlers

Cherry-pick each federation handler commit individually. These are all new files under `internal/federation/` with no dependencies on the owner model or server.go.

**Files:**
- Cherry-pick: `internal/federation/keys.go`, `internal/federation/keys_test.go`
- Cherry-pick: `internal/federation/entity.go`, `internal/federation/entity_test.go`
- Cherry-pick: `internal/federation/invite.go`, `internal/federation/invite_test.go`
- Cherry-pick: `internal/federation/remove.go`, `internal/federation/remove_test.go`
- Cherry-pick: `internal/federation/complete.go`, `internal/federation/complete_test.go`

- [ ] **Step 1: Cherry-pick key lifecycle**

```bash
git cherry-pick cb1833b
```

`feat: add federation key lifecycle (load-or-generate)` — new files only.

- [ ] **Step 2: Cherry-pick entity config handler**

```bash
git cherry-pick 980c309
```

`feat: add entity configuration handler and FetchAndVerify` — new files only.

- [ ] **Step 3: Cherry-pick the FetchAndVerify fix**

```bash
git cherry-pick d3ece67
```

`fix: verify JWT before checking iss==sub in FetchAndVerify` — patch to `internal/federation/entity.go`.

- [ ] **Step 4: Cherry-pick invite handler**

```bash
git cherry-pick 8a665c3
```

`feat: add federation InviteHandler and SendInvite` — new files only.

- [ ] **Step 5: Cherry-pick invite handler fix**

```bash
git cherry-pick 1322578
```

`fix: check specific sentinels in InviteHandler, drain body in SendInvite` — patch to invite files.

- [ ] **Step 6: Cherry-pick remove handler**

```bash
git cherry-pick 2e58a7c
```

`feat: add federation RemoveHandler` — new files only. The comment says "Must be wrapped with RequireSession + RequireOwner middleware" — we'll update this in Task 5.

- [ ] **Step 7: Cherry-pick complete handler**

```bash
git cherry-pick c5e98b9
```

`feat: add federation CompleteHandler and SendComplete` — new files only.

- [ ] **Step 8: Cherry-pick complete handler fix**

```bash
git cherry-pick ff674c5
```

`fix: treat DeleteInvite failure as non-fatal in SendComplete` — patch to complete.go.

- [ ] **Step 9: Verify federation package compiles**

Run: `go build ./internal/federation/...`
Expected: success

- [ ] **Step 10: Run federation tests**

Run: `go test ./internal/federation/... -v`
Expected: all pass

---

### Task 4: Cherry-pick trust CLI commands

**Files:**
- Cherry-pick: `cmd/bases/trust.go` (new)
- Modify: `cmd/bases/main.go` (add `trustCommands()` call)

- [ ] **Step 1: Cherry-pick trust CLI commit**

```bash
git cherry-pick e42aafc
```

`feat: add 'bases trust' CLI subcommands` — creates `cmd/bases/trust.go` (new file) and modifies `cmd/bases/main.go` to add `trustCommands()` to the commands list. The main.go change is a clean addition of one line to the Commands slice — no conflict with main since main hasn't changed this file since the merge base.

- [ ] **Step 2: Verify it compiles**

Run: `go build ./cmd/bases/...`
Expected: success

---

### Task 5: Write federation database migrations

**Files:**
- Modify: `internal/db/db.go:127` — add 3 migrations after migration 14 (CSRF token)

- [ ] **Step 1: Write the failing test**

Add to `internal/db/db_test.go`:

```go
func TestMigration_FederationTables(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test.db")
	database, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	// Verify federation_keys table exists and enforces singleton.
	_, err = database.ExecContext(context.Background(),
		`INSERT INTO federation_keys (id, pem, created_at) VALUES (1, 'test-pem', 0)`)
	if err != nil {
		t.Fatalf("insert into federation_keys: %v", err)
	}

	// Verify federation_invites table exists.
	_, err = database.ExecContext(context.Background(),
		`INSERT INTO federation_invites (entity_id, display_name, federation_jwks, oidc_issuer, oidc_metadata, created_at)
		 VALUES ('https://peer.example', 'Peer', '{}', 'https://peer.example', '{}', 0)`)
	if err != nil {
		t.Fatalf("insert into federation_invites: %v", err)
	}

	// Verify trusted_peers table exists.
	_, err = database.ExecContext(context.Background(),
		`INSERT INTO trusted_peers (entity_id, display_name, federation_jwks, oidc_issuer, oidc_metadata, client_id, client_secret, peer_client_id, created_at)
		 VALUES ('https://peer.example', 'Peer', '{}', 'https://peer.example', '{}', 'cid', 'sec', 'pcid', 0)`)
	if err != nil {
		t.Fatalf("insert into trusted_peers: %v", err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/db/... -run TestMigration_FederationTables -v`
Expected: FAIL — `no such table: federation_keys`

- [ ] **Step 3: Add the 3 federation migrations to `internal/db/db.go`**

After the existing migration 14 (CSRF token, line 127), add:

```go
	// Migration 15: singleton federation signing key (ECDSA P-256 PEM).
	`CREATE TABLE IF NOT EXISTS federation_keys (
		id         INTEGER PRIMARY KEY CHECK (id = 1),
		pem        TEXT    NOT NULL,
		created_at INTEGER NOT NULL
	)`,
	// Migration 16: incoming federation pairing requests awaiting approval.
	`CREATE TABLE IF NOT EXISTS federation_invites (
		entity_id       TEXT    PRIMARY KEY,
		display_name    TEXT    NOT NULL,
		federation_jwks TEXT    NOT NULL,
		oidc_issuer     TEXT    NOT NULL,
		oidc_metadata   TEXT    NOT NULL,
		created_at      INTEGER NOT NULL
	)`,
	// Migration 17: active trusted peers.
	`CREATE TABLE IF NOT EXISTS trusted_peers (
		entity_id       TEXT    PRIMARY KEY,
		display_name    TEXT    NOT NULL,
		federation_jwks TEXT    NOT NULL,
		oidc_issuer     TEXT    NOT NULL,
		oidc_metadata   TEXT    NOT NULL,
		client_id       TEXT    NOT NULL,
		client_secret   TEXT    NOT NULL,
		peer_client_id  TEXT    NOT NULL,
		created_at      INTEGER NOT NULL
	)`,
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/db/... -run TestMigration_FederationTables -v`
Expected: PASS

- [ ] **Step 5: Verify existing migration tests still pass**

Run: `go test ./internal/db/... -v`
Expected: all pass (TestOpen_Idempotent now expects `len(migrations)` which auto-adjusts)

- [ ] **Step 6: Commit**

```bash
git add internal/db/db.go internal/db/db_test.go
git commit -m "feat: add federation schema migrations (15-17)"
```

---

### Task 6: Wire federation into web.Deps and server

**Files:**
- Modify: `internal/web/web.go:4-17` — add import, add `FedStore` field to `Deps`
- Modify: `internal/server/server.go:7-13` — add federation import
- Modify: `internal/server/server.go:28-29` — add `federation.Register(deps)` call
- Modify: `cmd/bases/serve.go:8-27` — add federationstore import
- Modify: `cmd/bases/serve.go:154-168` — create fedStore, add to Deps

- [ ] **Step 1: Add FedStore to web.Deps**

In `internal/web/web.go`, add the import:

```go
"bases/internal/federationstore"
```

Add the field to the `Deps` struct after `Provider`:

```go
FedStore *federationstore.Store
```

- [ ] **Step 2: Create `internal/federation/register.go`**

```go
package federation

import (
	"bases/internal/web"
)

// Register wires federation routes onto the shared mux.
// No-ops if deps.FedStore is nil (federation not configured).
func Register(deps web.Deps) {
	if deps.FedStore == nil {
		return
	}
	entityID := "https://" + deps.Config.Domain
	oidcCfg := OIDCConfig{
		Issuer:                entityID,
		AuthorizationEndpoint: entityID + "/authorize",
		TokenEndpoint:         entityID + "/token",
		UserinfoEndpoint:      entityID + "/userinfo",
		JWKSEndpoint:          entityID + "/jwks.json",
	}

	// Public — identity is verified via entity config signature, not session.
	deps.Mux.Handle("GET /.well-known/openid-federation",
		EntityConfigHandler(deps.FedStore, deps.Config.Domain, oidcCfg))
	deps.Mux.Handle("POST /federation/invite",
		InviteHandler(deps.FedStore))
	deps.Mux.Handle("POST /federation/complete",
		CompleteHandler(deps.FedStore, deps.OIDCClients))

	// Admin-only — requires session + CSRF + admin check.
	wrapAdmin := web.WrapAdmin(deps.Config, deps.DB)
	deps.Mux.Handle("POST /federation/remove",
		wrapAdmin(RemoveHandler(deps.FedStore, deps.OIDCClients)))
}
```

- [ ] **Step 3: Add federation.Register(deps) to server.go**

In `internal/server/server.go`, add to the imports:

```go
"bases/internal/federation"
```

Add the Register call after `inst := installer.Register(deps)` (line 30):

```go
federation.Register(deps)
```

- [ ] **Step 4: Wire fedStore in serve.go**

In `cmd/bases/serve.go`, add to imports:

```go
"bases/internal/federationstore"
```

After `oidcClients := authstore.NewOIDCClientStore(database)` (line 95), add:

```go
fedStore := federationstore.New(database)
```

In the `deps := web.Deps{` block (line 154), add after `Provider: provider,`:

```go
FedStore: fedStore,
```

- [ ] **Step 5: Update remove.go comment**

In `internal/federation/remove.go`, change the comment on `RemoveHandler` from:

```go
// Must be wrapped with RequireSession + RequireOwner middleware — the handler itself
// does not perform authentication.
```

to:

```go
// Must be wrapped with RequireSession + RequireAdmin middleware — the handler itself
// does not perform authentication.
```

- [ ] **Step 6: Verify it compiles**

Run: `go build ./...`
Expected: success

- [ ] **Step 7: Run full test suite**

Run: `go test ./... -count=1`
Expected: all pass

- [ ] **Step 8: Run linter**

Run: `golangci-lint run ./...`
Expected: no errors

- [ ] **Step 9: Commit**

```bash
git add internal/federation/register.go internal/web/web.go internal/server/server.go cmd/bases/serve.go internal/federation/remove.go
git commit -m "feat: wire federation routes into extracted-package architecture"
```

---

### Task 7: Skip owner model commits and verify

No code to write — this task is a verification that the owner model was correctly excluded.

- [ ] **Step 1: Verify owner model is absent**

Run these checks — all should return no results:

```bash
grep -r "is_owner" internal/
grep -r "IsOwner" internal/
grep -r "SetOwnerIfNone" internal/
grep -r "RequireOwner" internal/
grep -r "StoreSessionInContext" internal/
grep -r "OwnerChecker" internal/
```

Expected: no matches (or only the remove.go comment if not yet updated — should say RequireAdmin now)

- [ ] **Step 2: Verify branch compiles and all tests pass**

```bash
go build ./...
go test ./... -count=1
golangci-lint run ./...
```

Expected: all clean

- [ ] **Step 3: Verify commit history is clean**

Run: `git log --oneline main..HEAD`
Expected: docs commits + federationstore + federation handlers + trust CLI + migrations + wiring commit. No owner model commits (a798847, b99a725, 261c645, a7dbafc, 359e059 should NOT appear). The wiring commit (862ae67) is replaced by our new integration commit.

---

### Task 8: Replace the remote branch

- [ ] **Step 1: Rename and force-push**

```bash
git branch -m feature/federation-core-rebased feature/federation-core
git push origin feature/federation-core --force-with-lease
```

- [ ] **Step 2: Verify PR #35 now shows the rebased branch**

```bash
tea pr list
```

Expected: PR #35 still open, pointing at the updated `feature/federation-core` branch.

- [ ] **Step 3: Verify no merge conflicts with main**

```bash
git rebase main
```

Expected: "Current branch feature/federation-core is up to date." (already based on main)
