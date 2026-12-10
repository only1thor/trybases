# Remove /setup Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Delete the `/setup` route, `setupGate` middleware, and the `bases_config` DB table — first-run bootstrapping is done exclusively via `bases <config> invite`.

**Architecture:** Three independent layers of deletion: DB (`config.go` + migration), server handler/middleware (`setup.go` + route registration), and test boilerplate cleanup across five test helpers.

**Tech Stack:** Go, SQLite (modernc.org/sqlite), `go test`, `golangci-lint`

---

## File Map

| Action | File |
|--------|------|
| Delete | `internal/db/config.go` |
| Modify | `internal/db/db.go` — add migration 13 |
| Modify | `internal/db/db_test.go` — update migration count, delete `TestMigration_BasesConfig` |
| Delete | `internal/server/setup.go` |
| Delete | `internal/server/setup_test.go` |
| Modify | `internal/server/server.go` — remove route + setupGate wrap |
| Modify | `internal/server/auth_test.go` — remove `SetSetupComplete` boilerplate |
| Modify | `internal/server/welcome_test.go` — remove `SetSetupComplete` boilerplate |
| Modify | `internal/server/settings_test.go` — remove `SetSetupComplete` boilerplate |
| Modify | `internal/server/users_test.go` — remove `SetSetupComplete` boilerplate |
| Modify | `internal/server/auth_integration_test.go` — remove `SetSetupComplete` boilerplate |

---

### Task 1: Drop `bases_config` from DB layer

**Files:**
- Delete: `internal/db/config.go`
- Modify: `internal/db/db.go`
- Modify: `internal/db/db_test.go`

- [ ] **Step 1: Delete `internal/db/config.go`**

  ```bash
  rm internal/db/config.go
  ```

- [ ] **Step 2: Add migration 13 to `internal/db/db.go`**

  In `internal/db/db.go`, append a new entry to the `migrations` slice after the existing migration 12 entry:

  ```go
  	// Migration 12: track which credential was used to authenticate a session.
  	`ALTER TABLE sessions ADD COLUMN credential_id TEXT NOT NULL DEFAULT ''`,
  	// Migration 13: drop the setup_complete config table (setup flow removed).
  	`DROP TABLE IF EXISTS bases_config`,
  ```

- [ ] **Step 3: Update migration count assertion in `internal/db/db_test.go`**

  In `TestOpen_Idempotent`, change:
  ```go
  	if count != 12 {
  		t.Errorf("expected 12 applied migrations, got %d", count)
  	}
  ```
  to:
  ```go
  	if count != 13 {
  		t.Errorf("expected 13 applied migrations, got %d", count)
  	}
  ```

- [ ] **Step 4: Delete `TestMigration_BasesConfig` from `internal/db/db_test.go`**

  Remove the entire function (lines 64–82):
  ```go
  func TestMigration_BasesConfig(t *testing.T) {
  	t.Parallel()
  	path := filepath.Join(t.TempDir(), "test.db")
  	database, err := Open(path)
  	if err != nil {
  		t.Fatalf("Open: %v", err)
  	}
  	defer func() { _ = database.Close() }()

  	var value string
  	err = database.QueryRowContext(context.Background(),
  		"SELECT value FROM bases_config WHERE key = 'setup_complete'").Scan(&value)
  	if err != nil {
  		t.Fatalf("bases_config seed row: %v", err)
  	}
  	if value != "false" {
  		t.Errorf("setup_complete: got %q, want %q", value, "false")
  	}
  }
  ```

  After removing this function, check whether `context` is still imported in `db_test.go`. It is used in `TestOpen_Valid` (`context.Background()`), so the import stays.

- [ ] **Step 5: Run DB tests**

  ```bash
  cd /home/bases/src && go test ./internal/db/... -v
  ```

  Expected: all tests PASS, no reference to `config.go` or `SetSetupComplete`.

- [ ] **Step 6: Commit**

  ```bash
  git add internal/db/config.go internal/db/db.go internal/db/db_test.go
  git commit -m "feat: drop bases_config table via migration 13; delete db/config.go"
  ```

---

### Task 2: Remove `/setup` route and `setupGate` from server

**Files:**
- Delete: `internal/server/setup.go`
- Delete: `internal/server/setup_test.go`
- Modify: `internal/server/server.go`

- [ ] **Step 1: Delete `internal/server/setup.go` and `internal/server/setup_test.go`**

  ```bash
  rm internal/server/setup.go internal/server/setup_test.go
  ```

- [ ] **Step 2: Remove the `/setup` route from `internal/server/server.go`**

  In `routes()` (around line 441), remove:
  ```go
  s.mux.HandleFunc("GET /setup", s.handleGetSetup)
  ```
  (Leave the blank line after it, or remove it — either is fine.)

- [ ] **Step 3: Remove `setupGate` wrap from `ServeHTTP` in `internal/server/server.go`**

  Change `ServeHTTP` (lines 1655–1657) from:
  ```go
  func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
  	s.setupGate(s.mux).ServeHTTP(w, r)
  }
  ```
  to:
  ```go
  func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
  	s.mux.ServeHTTP(w, r)
  }
  ```

- [ ] **Step 4: Run server package build check**

  ```bash
  cd /home/bases/src && go build ./internal/server/...
  ```

  Expected: compiles cleanly — no references to `setupGate`, `handleGetSetup`, or `dbpkg.IsSetupComplete`/`dbpkg.SetSetupComplete` remain in `server.go`.

- [ ] **Step 5: Commit**

  ```bash
  git add internal/server/setup.go internal/server/setup_test.go internal/server/server.go
  git commit -m "feat: remove /setup route and setupGate middleware"
  ```

---

### Task 3: Clean up `SetSetupComplete` boilerplate from test helpers

**Files:**
- Modify: `internal/server/auth_test.go`
- Modify: `internal/server/welcome_test.go`
- Modify: `internal/server/settings_test.go`
- Modify: `internal/server/users_test.go`
- Modify: `internal/server/auth_integration_test.go`

Each of these files calls `db.SetSetupComplete(context.Background(), database)` in a test helper. Remove those calls. In each case, also remove the `"context"` import if it is no longer used elsewhere in the file (the compiler will tell you).

- [ ] **Step 1: Clean `internal/server/auth_test.go`**

  In `newTestAuthServer`, remove:
  ```go
  	if err := db.SetSetupComplete(context.Background(), database); err != nil {
  		t.Fatalf("SetSetupComplete: %v", err)
  	}
  ```

  Check remaining uses of `context` in this file — `context.Background()` also appears in `httptest.NewRequestWithContext` calls in the test functions, so the `"context"` import stays.

- [ ] **Step 2: Clean `internal/server/welcome_test.go`**

  In `newTestOIDCServerFull`, remove:
  ```go
  	if err := db.SetSetupComplete(context.Background(), database); err != nil {
  		t.Fatalf("SetSetupComplete: %v", err)
  	}
  ```

  Check remaining uses of `context` — if `context.Background()` appears elsewhere in the file, keep the import; otherwise remove it.

- [ ] **Step 3: Clean `internal/server/settings_test.go`**

  In `newSettingsTestDB`, remove:
  ```go
  	if err := db.SetSetupComplete(context.Background(), database); err != nil {
  		t.Fatalf("SetSetupComplete: %v", err)
  	}
  ```

  Check remaining uses of `context`.

- [ ] **Step 4: Clean `internal/server/users_test.go`**

  In `newUsersTestDB`, remove:
  ```go
  	if err := db.SetSetupComplete(context.Background(), database); err != nil {
  		t.Fatalf("SetSetupComplete: %v", err)
  	}
  ```

  Check remaining uses of `context`.

- [ ] **Step 5: Clean `internal/server/auth_integration_test.go`**

  In `setupIntegrationEnv`, remove:
  ```go
  	if err := dbpkg.SetSetupComplete(context.Background(), database); err != nil {
  		t.Fatalf("SetSetupComplete: %v", err)
  	}
  ```

  `context.Background()` is used elsewhere in `setupIntegrationEnv` (e.g. in `userStore.Insert`), so the `"context"` import stays. The `dbpkg` alias import stays too (`dbpkg.Open` is still called).

- [ ] **Step 6: Run full server test suite**

  ```bash
  cd /home/bases/src && go test ./internal/server/... -v 2>&1 | tail -30
  ```

  Expected: all tests PASS.

- [ ] **Step 7: Commit**

  ```bash
  git add internal/server/auth_test.go internal/server/welcome_test.go \
    internal/server/settings_test.go internal/server/users_test.go \
    internal/server/auth_integration_test.go
  git commit -m "chore: remove SetSetupComplete boilerplate from test helpers"
  ```

---

### Task 4: Final verification

- [ ] **Step 1: Full build**

  ```bash
  cd /home/bases/src && go build ./...
  ```

  Expected: no errors.

- [ ] **Step 2: Full test suite**

  ```bash
  cd /home/bases/src && go test ./...
  ```

  Expected: all tests PASS.

- [ ] **Step 3: Lint**

  ```bash
  cd /home/bases/src && golangci-lint run ./...
  ```

  Expected: no issues.

- [ ] **Step 4: Verify no dead references remain**

  ```bash
  cd /home/bases/src && grep -r "SetSetupComplete\|IsSetupComplete\|setupGate\|handleGetSetup\|bases_config\|setup_complete" --include="*.go" .
  ```

  Expected: no output.
