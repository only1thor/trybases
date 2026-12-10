# Robust Stale Install Detection Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Extend stale install detection to catch orphaned Incus containers (not just orphaned source directories), and harden `CleanupStale` so failed destroys are surfaced rather than silently ignored.

**Architecture:** Add `Exists` to the `IncusClient` interface (the real client already implements it), extend `StaleCheck` to check both the source directory and the Incus container, add a pre-flight stale check inside `run()` before the `Create` call, and rewrite `CleanupStale` to gate stop+destroy on an `Exists` check so dir-only orphans don't trigger a spurious "destroy failed" error.

**Tech Stack:** Go, SQLite, Incus, HTMX

---

## File Map

| File | Change |
|------|--------|
| `internal/install/install.go` | Add `Exists` to `IncusClient`; extend `StaleCheck` signature + logic; pre-flight in `run()`; harden `CleanupStale` |
| `internal/install/install_test.go` | Add `existsResult bool` field + `Exists` method to `mockIncus`; update existing `StaleCheck` call sites (new 5th arg); replace old `CleanupStale` tests with three new ones; add new stale-container test |
| `internal/server/server.go` | Pass `s.incus` to `StaleCheck` in `handleInstallRunError` |
| `internal/server/server_test.go` | Add `existsResult bool` field + `Exists` method to `mockIncus`; add test for container-orphan stale detection |

---

## Task 1: Add `Exists` to `IncusClient` interface and both mocks

This task makes the code compile with the new interface. No behavior changes yet — mocks return `false, nil` by default.

**Files:**
- Modify: `internal/install/install.go` (interface definition, ~line 28)
- Modify: `internal/install/install_test.go` (mockIncus struct + method, ~line 27)
- Modify: `internal/server/server_test.go` (mockIncus struct + method, ~line 31)

- [ ] **Step 1: Add `Exists` to the `IncusClient` interface in `internal/install/install.go`**

Add `Exists` as the last method in the interface:

```go
// IncusClient is the subset of incus.Client used by the install flow.
type IncusClient interface {
	Create(name, image string) error
	SetEnv(name string, env map[string]string) error
	Start(name string) error
	WaitForIP(name string, timeout time.Duration) (string, error)
	Exec(name string, command []string) (stdout, stderr string, exitCode int, err error)
	Stop(name string, force bool) error
	Destroy(name string) error
	Exists(name string) (bool, error)
}
```

- [ ] **Step 2: Add `existsResult bool` field and `Exists` method to `mockIncus` in `internal/install/install_test.go`**

Add the field to the struct (near `destroyErr`):
```go
type mockIncus struct {
	calls        []string
	createErr    error
	setEnvErr    error
	startErr     error
	waitIPErr    error
	waitIPAddr   string
	execErr      error
	execExit     int
	stopErr      error
	destroyErr   error
	existsResult bool  // add this
}
```

Add the method after `Destroy`:
```go
func (m *mockIncus) Exists(name string) (bool, error) {
	m.record(fmt.Sprintf("Exists(%s)", name))
	return m.existsResult, nil
}
```

- [ ] **Step 3: Add `existsResult bool` field and `Exists` method to `mockIncus` in `internal/server/server_test.go`**

The server test mock is simpler (no field-per-error). Add a field and method:
```go
type mockIncus struct {
	errOn        string
	existsResult bool  // add this
}
```

Add method after `Destroy`:
```go
func (m *mockIncus) Exists(name string) (bool, error) {
	return m.existsResult, nil
}
```

- [ ] **Step 4: Build to verify the interface is satisfied**

```bash
cd /home/bases/src && /usr/local/go/bin/go build ./...
```

Expected: no errors. If you see "does not implement IncusClient", a mock is missing `Exists`.

- [ ] **Step 5: Run tests to confirm nothing is broken**

```bash
/usr/local/go/bin/go test ./internal/install/... ./internal/server/...
```

Expected: all existing tests pass.

- [ ] **Step 6: Commit**

```bash
git add internal/install/install.go internal/install/install_test.go internal/server/server_test.go
git commit -m "feat: add Exists to IncusClient interface and test mocks"
```

---

## Task 2: Extend `StaleCheck` to detect orphaned containers

Change `StaleCheck`'s signature to accept an `IncusClient`, add container-existence as a second orphan condition, update all call sites, and add a test for the new path.

**Files:**
- Modify: `internal/install/install.go` (`StaleCheck` function, ~line 260)
- Modify: `internal/install/install_test.go` (three existing `StaleCheck` call sites + one new test)
- Modify: `internal/server/server.go` (`handleInstallRunError`, ~line 306)

- [ ] **Step 1: Write the failing test for container-orphan detection**

Add to `internal/install/install_test.go` after `TestStaleCheck_NotStaleWhenDirAbsent`:

```go
func TestStaleCheck_StaleWhenContainerExistsNoDBRow(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	// No source directory — only an orphaned container.
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	incus := &mockIncus{existsResult: true}
	stale, err := install.StaleCheck(context.Background(), "svc", sourcesDir, database, incus)
	if err != nil {
		t.Fatalf("StaleCheck: %v", err)
	}
	if !stale {
		t.Error("expected stale=true when container exists and no DB row")
	}
}
```

- [ ] **Step 2: Run the new test to verify it fails (compilation error expected)**

```bash
/usr/local/go/bin/go test ./internal/install/... -run TestStaleCheck_StaleWhenContainerExistsNoDBRow -v
```

Expected: compilation error — `StaleCheck` does not accept 5 arguments yet. This is correct.

- [ ] **Step 3: Change `StaleCheck` signature and logic in `internal/install/install.go`**

Replace the current `StaleCheck` function:

```go
// StaleCheck reports whether name represents a stale install: no services row
// exists for name AND at least one orphan condition is true (source directory
// exists on disk, or the Incus container already exists).
//
// sourcesDir may be empty; StaleCheck applies the "/var/lib/bases/sources"
// default internally.
func StaleCheck(ctx context.Context, name, sourcesDir string, db *sql.DB, incus IncusClient) (bool, error) {
	if sourcesDir == "" {
		sourcesDir = "/var/lib/bases/sources"
	}

	// Check whether at least one orphan condition is present.
	dirExists := false
	dest := filepath.Join(sourcesDir, name)
	if _, err := os.Stat(dest); err == nil {
		dirExists = true
	}

	containerExists := false
	if exists, _ := incus.Exists(name); exists {
		containerExists = true
	}

	if !dirExists && !containerExists {
		return false, nil
	}

	// At least one orphan exists — check whether the service is in the DB.
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM services WHERE name=?", name).Scan(&count); err != nil {
		return false, fmt.Errorf("checking stale state for %q: %w", name, err)
	}
	return count == 0, nil
}
```

- [ ] **Step 4: Update the three existing `StaleCheck` call sites in `internal/install/install_test.go`**

Each of the three existing `StaleCheck` tests calls it with 4 args. Add `incus` (a new `&mockIncus{}`) as the 5th argument:

`TestStaleCheck_StaleWhenDirExistsNoDBRow` — change:
```go
stale, err := install.StaleCheck(context.Background(), "svc", sourcesDir, database)
```
to:
```go
stale, err := install.StaleCheck(context.Background(), "svc", sourcesDir, database, &mockIncus{})
```

`TestStaleCheck_NotStaleWhenDBRowExists` — same change.

`TestStaleCheck_NotStaleWhenDirAbsent` — same change.

- [ ] **Step 5: Update the `StaleCheck` call in `internal/server/server.go`**

In `handleInstallRunError`, change:
```go
stale, _ := install.StaleCheck(r.Context(), sErr.Name, sourcesDir, s.db)
```
to:
```go
stale, _ := install.StaleCheck(r.Context(), sErr.Name, sourcesDir, s.db, s.incus)
```

- [ ] **Step 6: Build to verify all call sites compile**

```bash
/usr/local/go/bin/go build ./...
```

Expected: no errors.

- [ ] **Step 7: Run all StaleCheck tests**

```bash
/usr/local/go/bin/go test ./internal/install/... -run TestStaleCheck -v
```

Expected: 4 tests pass (the 3 existing + the new container-orphan test).

- [ ] **Step 8: Run full test suite**

```bash
/usr/local/go/bin/go test ./...
```

Expected: all pass.

- [ ] **Step 9: Commit**

```bash
git add internal/install/install.go internal/install/install_test.go internal/server/server.go
git commit -m "feat: extend StaleCheck to detect orphaned Incus containers"
```

---

## Task 3: Add pre-flight stale check in `run()` before `Create`

Before calling `deps.Incus.Create`, check if the container is already stale and return `SourceExistsError` to reuse the existing stale UI path.

**Files:**
- Modify: `internal/install/install.go` (`run()` function, ~line 122)
- Modify: `internal/install/install_test.go` (new test)

- [ ] **Step 1: Write the failing test**

Add to `internal/install/install_test.go`:

```go
func TestInstall_PreflightDetectsOrphanedContainer(t *testing.T) {
	t.Parallel()
	// Container already exists in Incus (existsResult=true) but no DB row.
	incus := &mockIncus{existsResult: true}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t)
	err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop)
	if err == nil {
		t.Fatal("expected error for orphaned container, got nil")
	}
	var sErr *basefile.SourceExistsError
	if !errors.As(err, &sErr) {
		t.Errorf("expected *basefile.SourceExistsError, got %T: %v", err, err)
	}
	// Verify Create was never called — the pre-flight check fired first.
	if incus.called("Create") {
		t.Errorf("Create should not be called when pre-flight detects stale state; calls: %v", incus.calls)
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

```bash
/usr/local/go/bin/go test ./internal/install/... -run TestInstall_PreflightDetectsOrphanedContainer -v
```

Expected: FAIL — currently `run()` calls `Create` without any pre-flight check.

- [ ] **Step 3: Add pre-flight check at the top of `run()` in `internal/install/install.go`**

The `run()` function starts at ~line 123. Add the pre-flight block after the subdomain uniqueness check and before `deps.Incus.Create(...)` (currently at ~line 156). Insert after the closing `}` of the `if existing > 0` block (~line 132):

```go
	// Pre-flight: detect orphaned containers before Create so the stale UI
	// is triggered for the container-orphan case too. Fail-open: if StaleCheck
	// errors (e.g. DB unreachable), we proceed and let Create surface the error.
	if stale, _ := StaleCheck(ctx, bf.Name, cfg.SourcesDir, deps.DB, deps.Incus); stale {
		return &basefile.SourceExistsError{Name: bf.Name}
	}
```

- [ ] **Step 4: Run the test to verify it passes**

```bash
/usr/local/go/bin/go test ./internal/install/... -run TestInstall_PreflightDetectsOrphanedContainer -v
```

Expected: PASS.

- [ ] **Step 5: Run the full test suite**

```bash
/usr/local/go/bin/go test ./...
```

Expected: all pass.

- [ ] **Step 6: Commit**

```bash
git add internal/install/install.go internal/install/install_test.go
git commit -m "feat: add pre-flight stale check in run() before container Create"
```

---

## Task 4: Harden `CleanupStale` with `Exists` gate

Gate the stop+destroy block on `incus.Exists(name)` so dir-only orphans succeed without calling `Destroy`, and propagate `Destroy` errors when the container does exist.

**Files:**
- Modify: `internal/install/install.go` (`CleanupStale`, ~line 275)
- Modify: `internal/install/install_test.go` (replace 2 old tests with 3 new ones)

- [ ] **Step 1: Write the three new failing tests**

These replace `TestCleanupStale_RemovesDirAndDestroysContainer` and `TestCleanupStale_IgnoresDestroyError`. Add all three after the existing `TestCleanupStale_IgnoresDestroyError`:

```go
func TestCleanupStale_ContainerExists_DestroysContainer(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	svcDir := filepath.Join(sourcesDir, "svc")
	if err := os.Mkdir(svcDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	incus := &mockIncus{existsResult: true}
	if err := install.CleanupStale("svc", sourcesDir, incus); err != nil {
		t.Fatalf("CleanupStale: %v", err)
	}
	if _, statErr := os.Stat(svcDir); !os.IsNotExist(statErr) {
		t.Error("expected source dir to be removed")
	}
	if !incus.called("Destroy") {
		t.Errorf("expected Destroy to be called; calls: %v", incus.calls)
	}
}

func TestCleanupStale_ContainerExists_DestroyFails_ReturnsError(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(sourcesDir, "svc"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	incus := &mockIncus{existsResult: true, destroyErr: errDestroyFailed}
	err := install.CleanupStale("svc", sourcesDir, incus)
	if err == nil {
		t.Fatal("expected error when Destroy fails for existing container, got nil")
	}
	if !errors.Is(err, errDestroyFailed) {
		t.Errorf("expected errDestroyFailed in error chain, got: %v", err)
	}
}

func TestCleanupStale_ContainerAbsent_Succeeds(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	svcDir := filepath.Join(sourcesDir, "svc")
	if err := os.Mkdir(svcDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// existsResult=false (default) — container does not exist.
	incus := &mockIncus{}
	if err := install.CleanupStale("svc", sourcesDir, incus); err != nil {
		t.Fatalf("CleanupStale: %v", err)
	}
	if _, statErr := os.Stat(svcDir); !os.IsNotExist(statErr) {
		t.Error("expected source dir to be removed")
	}
	if incus.called("Destroy") {
		t.Errorf("Destroy should not be called when container does not exist; calls: %v", incus.calls)
	}
}
```

- [ ] **Step 2: Run the three new tests to verify they fail**

```bash
/usr/local/go/bin/go test ./internal/install/... -run "TestCleanupStale_ContainerExists|TestCleanupStale_ContainerAbsent" -v
```

Expected:
- `ContainerExists_DestroysContainer` — currently passes by accident (old code always calls Destroy), but will be re-checked after implementation
- `ContainerExists_DestroyFails_ReturnsError` — FAIL (old code ignores Destroy error)
- `ContainerAbsent_Succeeds` — FAIL (old code calls Destroy unconditionally)

At least two of the three should fail.

- [ ] **Step 3: Delete the two old `CleanupStale` tests from `internal/install/install_test.go`**

Remove `TestCleanupStale_RemovesDirAndDestroysContainer` (currently at ~line 572) and `TestCleanupStale_IgnoresDestroyError` (currently at ~line 591). They are replaced by the three new tests.

- [ ] **Step 4: Rewrite `CleanupStale` in `internal/install/install.go`**

Replace the current `CleanupStale` implementation:

```go
// CleanupStale removes the source directory for name inside sourcesDir, then
// stops and destroys the Incus container if it exists. If the container does
// not exist, the stop+destroy step is skipped. If the container exists but
// cannot be destroyed, an error is returned.
func CleanupStale(name, sourcesDir string, incus IncusClient) error {
	if name == "" {
		return fmt.Errorf("CleanupStale: %w", ErrEmptyName)
	}
	dest := filepath.Join(sourcesDir, name)
	if err := os.RemoveAll(dest); err != nil {
		return fmt.Errorf("removing stale source dir %s: %w", dest, err)
	}
	exists, _ := incus.Exists(name) // ignore error — treat as not-found
	if exists {
		_ = incus.Stop(name, true) // force stop; ignore error — may not be running
		if err := incus.Destroy(name); err != nil {
			return fmt.Errorf("destroying stale container %q: %w", name, err)
		}
	}
	return nil
}
```

- [ ] **Step 5: Run all CleanupStale tests**

```bash
/usr/local/go/bin/go test ./internal/install/... -run TestCleanupStale -v
```

Expected: 3 new tests pass. (The old two tests were deleted.)

- [ ] **Step 6: Run the full test suite + linter**

```bash
/usr/local/go/bin/go test ./... && golangci-lint run ./...
```

Expected: all tests pass, no lint errors.

- [ ] **Step 7: Commit**

```bash
git add internal/install/install.go internal/install/install_test.go
git commit -m "feat: harden CleanupStale - gate destroy on Exists, propagate errors"
```

---

## Task 5: Add server test for container-orphan stale detection

Add an integration test that exercises the full `handleInstallRun` → `handleInstallRunError` → `StaleCheck(incus)` path for the container-orphan case.

**Files:**
- Modify: `internal/server/server_test.go` (new helper + new test)

- [ ] **Step 1: Add `newTestInstallServerWithCfgAndIncus` helper to `internal/server/server_test.go`**

The existing `newTestInstallServerWithCfg` (at ~line 680) hard-codes `&mockIncus{}`. Add a new helper directly after it that accepts a custom `IncusClient`:

```go
func newTestInstallServerWithCfgAndIncus(t *testing.T, installCfg install.Config, incus install.IncusClient) (http.Handler, *sql.DB) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	config := &config.Config{Listen: ":8080", Domain: "bases.test"}
	lcDeps := lifecycle.Deps{Incus: &mockLifecycleIncus{}, Caddy: &mockCaddy{}, DB: database}
	return server.New(database, config, incus, &mockCaddy{}, installCfg, lcDeps, nil, nil, nil, nil, nil, nil), database
}
```

- [ ] **Step 2: Write the failing test**

Add after `TestInstallRun_RealConflict_RendersErrorPartial` (search for that function name):

```go
func TestInstallRun_OrphanedContainer_RendersStalePartial(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()

	installCfg := install.Config{
		DataBase:   t.TempDir(),
		Domain:     "bases.test",
		SourcesDir: sourcesDir,
		ParseURL: func(_ context.Context, _, _ string) (*basefile.Basefile, string, error) {
			return nil, "", &basefile.SourceExistsError{Name: "marki"}
		},
	}
	// existsResult=true: StaleCheck sees the container as an orphan (no DB row, container exists).
	h, _ := newTestInstallServerWithCfgAndIncus(t, installCfg, &mockIncus{existsResult: true})
	rr := post(t, h, "/install/run", "source=https://git.example.com/marki.git&subdomain=marki.bases.test")
	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Stale") {
		t.Errorf("expected stale partial in response body, got: %s", rr.Body.String())
	}
}
```

- [ ] **Step 3: Run the new test to verify it fails**

```bash
/usr/local/go/bin/go test ./internal/server/... -run TestInstallRun_OrphanedContainer_RendersStalePartial -v
```

Expected: FAIL — `StaleCheck` does not yet accept an `IncusClient` arg (Task 2 not done), so this will be a compile error or the stale detection won't fire.

- [ ] **Step 4: Run the test after Tasks 1–2 are in place**

Once Task 1 adds `Exists` to the interface+mocks, and Task 2 extends `StaleCheck` + updates `server.go` to pass `s.incus`, this test should pass:

```bash
/usr/local/go/bin/go test ./internal/server/... -run TestInstallRun_OrphanedContainer_RendersStalePartial -v
```

Expected: PASS.

- [ ] **Step 5: Run the full test suite + linter**

```bash
/usr/local/go/bin/go test ./... && golangci-lint run ./...
```

Expected: all tests pass, no lint errors.

- [ ] **Step 6: Commit**

```bash
git add internal/server/server_test.go
git commit -m "test: add server test for container-orphan stale detection path"
```
