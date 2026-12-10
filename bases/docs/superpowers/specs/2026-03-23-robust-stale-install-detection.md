# Robust Stale Install Detection Design

## Problem

Two distinct stale conditions can block a service install, but only one is currently handled:

1. **Orphaned source directory** — `<sourcesDir>/<name>` exists but no bases DB row → already detected via `SourceExistsError` from `basefile.ParseFromURL`.
2. **Orphaned Incus container** — container named `<name>` already exists in Incus but no bases DB row → currently surfaces as a raw `UNIQUE constraint failed` error deep inside `install.Run`, never triggers the stale UI.

`CleanupStale` also silently ignores `Destroy` errors, so cleanup can appear to succeed while leaving a container alive — causing the next install attempt to fail again.

## Design

### 1. Add `Exists` to `IncusClient` interface

```go
type IncusClient interface {
    // existing methods ...
    Exists(name string) (bool, error)
}
```

The real `incus.Client` already implements `Exists`; it just wasn't in the interface. All test mocks that implement `IncusClient` need `func (m *mockIncus) Exists(name string) (bool, error) { return false, nil }` added.

**Files:** `internal/install/install.go`, `internal/install/install_test.go`, `internal/server/server_test.go`

### 2. Extend `StaleCheck` to cover both conditions

Change signature from:

```go
func StaleCheck(ctx context.Context, name, sourcesDir string, db *sql.DB) (bool, error)
```

to:

```go
func StaleCheck(ctx context.Context, name, sourcesDir string, db *sql.DB, incus IncusClient) (bool, error)
```

Logic: returns `true` when **no DB row exists for `name`** AND at least one of:
- `<sourcesDir>/<name>` directory exists on disk, **or**
- `incus.Exists(name)` returns `true`

This means either orphan condition triggers the stale UI without any new server-side code paths.

**Callers to update:**
- `handleInstallRunError` in `internal/server/server.go` — pass `s.incus`
- `run()` in `internal/install/install.go` — see §3 below

### 3. Pre-flight check in `run()` before `Create`

At the start of `run()`, before `deps.Incus.Create(...)`, add:

```go
stale, _ := StaleCheck(ctx, bf.Name, cfg.SourcesDir, deps.DB, deps.Incus)
if stale {
    return &basefile.SourceExistsError{Name: bf.Name}
}
```

The `stale, _ :=` pattern is intentional **fail-open** behavior: if `StaleCheck` returns an error (e.g., DB unreachable), we treat it as not-stale and let `Create` proceed — if there really is an orphan, `Create` will fail with an error and the user will see the stale UI via `handleInstallRunError`. This avoids a false-positive stale screen on transient errors.

Returning `SourceExistsError` reuses the existing `handleInstallRunError` path → stale UI, no new server code needed.

### 4. Harden `CleanupStale`

Gate the stop+destroy block on `incus.Exists(name)` so that dir-only orphans (container doesn't exist) succeed without calling `Destroy`, and container orphans (or both) are properly stopped and destroyed:

```go
func CleanupStale(name, sourcesDir string, incus IncusClient) error {
    if name == "" {
        return fmt.Errorf("CleanupStale: %w", ErrEmptyName)
    }
    dest := filepath.Join(sourcesDir, name)
    if err := os.RemoveAll(dest); err != nil {
        return fmt.Errorf("removing stale source dir %s: %w", dest, err)
    }
    exists, _ := incus.Exists(name)  // ignore error — treat as not-found
    if exists {
        _ = incus.Stop(name, true)  // force stop; ignore error — may not be running
        if err := incus.Destroy(name); err != nil {
            return fmt.Errorf("destroying stale container %q: %w", name, err)
        }
    }
    return nil
}
```

`Exists` error is ignored (treated as not-found) — if we can't determine whether the container exists, we skip stop/destroy rather than erroring; the next install attempt will surface the real error. `Stop` is always ignored (container may not be running). `Destroy` is only called when the container is confirmed to exist, and its error is now propagated so a failed destroy surfaces to the user rather than silently leaving the orphan alive.

`handleInstallCleanup` already renders `install-error` if `CleanupStale` returns an error, so no server changes needed.

**Test update:** `TestCleanupStale_IgnoresDestroyError` must be replaced with two new tests:
- `TestCleanupStale_ContainerExists_DestroysContainer` — container exists, Destroy succeeds → no error
- `TestCleanupStale_ContainerExists_DestroyFails_ReturnsError` — container exists, Destroy returns error → CleanupStale returns that error
- `TestCleanupStale_ContainerAbsent_Succeeds` — container does not exist (`Exists` returns false) → no Destroy call, no error

### 5. `SourcesDir` in `StaleCheck`

`StaleCheck` needs to resolve the `sourcesDir` fallback consistently. Pass the raw `cfg.SourcesDir` value and let `StaleCheck` apply the same `"/var/lib/bases/sources"` default that other callers use:

```go
func StaleCheck(ctx context.Context, name, sourcesDir string, db *sql.DB, incus IncusClient) (bool, error) {
    if sourcesDir == "" {
        sourcesDir = "/var/lib/bases/sources"
    }
    // ... check dir + container + db
}
```

**Note:** `handleInstallRunError` in `server.go` already resolves the sourcesDir fallback before calling `StaleCheck` (via the existing `cfg.SourcesDir` logic). This means `StaleCheck` will receive an already-resolved path from that caller and an empty string from `run()`. Both are harmless — the double-fallback in `StaleCheck` is idempotent — but implementers should be aware of this.

## Files Changed

| File | Change |
|------|--------|
| `internal/install/install.go` | Add `Exists` to `IncusClient`; extend `StaleCheck` signature; pre-flight in `run()`; harden `CleanupStale` |
| `internal/install/install_test.go` | Add `Exists` to `mockIncus`; update `StaleCheck` call sites; replace `TestCleanupStale_IgnoresDestroyError` with three tests: `ContainerExists_DestroysContainer`, `ContainerExists_DestroyFails_ReturnsError`, `ContainerAbsent_Succeeds`; new test for container-orphan stale detection |
| `internal/server/server.go` | Pass `s.incus` to `StaleCheck` call in `handleInstallRunError` |
| `internal/server/server_test.go` | Add `Exists` to `mockIncus`; new test for container-orphan stale detection |

## What Does Not Change

- `basefile.SourceExistsError` — reused as-is for both orphan conditions
- `handleInstallRunError` — logic unchanged, just passes `s.incus` to `StaleCheck`
- `handleInstallCleanup` — unchanged; already renders error if `CleanupStale` fails
- `install-stale.html` template — unchanged
- `lifecycle.IncusClient` — separate interface, not touched
