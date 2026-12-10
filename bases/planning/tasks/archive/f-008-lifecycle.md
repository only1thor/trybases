# F-008 — Lifecycle (start, stop, destroy)

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-008
**Spec ref:** §7 (Upgrade flow), §3.3 (tasks: start)
**Status:** Closed
**Closed:** 2026-03-18
**Package:** `internal/lifecycle`, `cmd/bases` (CLI dispatch)

---

## Scope

Three new CLI subcommands:

- `bases <config> start <name>` — start a stopped service.
- `bases <config> stop <name>` — stop a running service.
- `bases <config> destroy <name>` — permanently remove a service.

No upgrade subcommand in this feature. Upgrade (F-008 extension or separate feature) is out of scope here.

---

## Design decisions

### 1. Package location

Lifecycle logic lives in a new package `internal/lifecycle`, mirroring the pattern of `internal/install`. The `lifecycle` package exposes `Start`, `Stop`, and `Destroy` functions. Each function takes a `context.Context`, a `Deps` struct (same `IncusClient` and `CaddyClient` interfaces as `internal/install`), and a `*sql.DB`. No new interface types are needed — the interfaces defined in `internal/install` can be replicated verbatim in `internal/lifecycle` since Go interfaces are structural.

### 2. What `start` does

1. Look up the service record in the DB (name, subdomain, source_path, status). Error if not found.
2. Check container state: if Incus reports the container is already running, return a clear error — do not silently proceed.
3. Start the container (`incus.Start`).
4. Wait for IP (`incus.WaitForIP`, 60 s timeout).
5. Re-read the Basefile from `source_path` (stored in DB). `source_path` is the canonical Basefile location; it is the source of truth for the start script.
6. Add the Caddy route (`caddy.AddRoute` using subdomain and `ip:port`).
7. If the Basefile declares a `start` task, run it via nohup fire-and-forget (same wrapping as install).
8. Update DB `status` to `running`.

**Rationale for re-reading Basefile from source_path:** The Basefile is the single source of truth (§3.2). Storing a copy of the start script in the DB would create a secondary source of truth that could drift. Re-reading is one `basefile.Parse` call — trivially cheap.

**Rationale for checking container state before starting:** Silently starting a container that is already running risks running the nohup start task a second time, potentially launching a duplicate process. Returning a clear error is safer and gives the operator accurate feedback.

### 3. What `stop` does

1. Look up the service record in the DB. Error if not found.
2. Stop the container (`incus.Stop`, force=false — graceful).
3. Remove the Caddy route (`caddy.RemoveRoute`).
4. Update DB `status` to `stopped`.

No `stop` task is invoked (§8: "`stop` task" is explicitly out of scope for v0.1). The container stop terminates all processes inside it.

**Status check:** If DB status is already `stopped`, return a clear error rather than attempting to stop a container that is likely already stopped. Prevents confusing Incus errors surfacing to the operator.

### 4. What `destroy` does

1. Look up the service record in the DB. Error if not found.
2. Stop the container gracefully (`incus.Stop`, force=false); if already stopped, continue.
3. Destroy the container (`incus.Destroy`).
4. Remove the Caddy route (`caddy.RemoveRoute`; idempotent — no error if route absent).
5. Delete the DB record (`DELETE FROM services WHERE name=?`).
6. **Do not remove data directories.** Per the established rollback convention (F-007 §Rollback, design decision 5: "Data directories are left in place — operator cleans up manually in v0.1"), `destroy` leaves `/var/lib/bases/<name>/` intact for the operator to remove at their discretion.

**Rationale:** Data directories may contain irreplaceable state. Accidental invocation of `destroy` should not be immediately destructive to data. The operator is told in the command output that data dirs remain and must be removed manually.

### 5. Status transitions

| Current status | `start` | `stop` | `destroy` |
|---|---|---|---|
| `running` | error (already running) | → `stopped` | removes record |
| `stopped` | → `running` | error (already stopped) | removes record |
| `installed` | → `running` | error (already stopped) | removes record |
| `failed` | → `running` (attempt) | `stop` container + → `stopped` | removes record |

`destroy` is valid from any status — always removes container and record.

### 6. Container state check in `start`

Use `incus.Exists` (already implemented) plus a new `incus.State(name) (string, error)` method that returns the Incus status string (`"Running"`, `"Stopped"`, etc.). Alternatively, the lifecycle package can call `incus.WaitForIP` after `Start` and treat the Incus "already running" error from `Start` as a signal. However, the cleaner approach is to add `State` to the `IncusClient` interface so the check is explicit and mockable in tests.

**Decision:** Add `State(name string) (string, error)` to the `IncusClient` interface in `internal/lifecycle`. The real implementation in `internal/incus` calls `GetInstanceState` and returns `state.Status`. The mock in tests sets a fixed return value.

### 7. CLI dispatch

`main.go` gains three new `case` branches: `"start"`, `"stop"`, `"destroy"`. All follow the same pattern as `"install"`: load config, open DB, construct Incus + Caddy clients, call the lifecycle function, print progress, exit 0/1.

---

## Test discussion

### Approach

Unit tests only, in `internal/lifecycle/lifecycle_test.go`. The F-007 integration test already exercises the full container + Caddy + DB stack end-to-end. Duplicating that for lifecycle would add CI time without proportional value. The unit tests use:

- **Mock `IncusClient`:** struct with function fields for each method; each test sets only the fields it needs.
- **Mock `CaddyClient`:** same pattern as F-007 tests.
- **In-memory SQLite DB:** `db.Open(":memory:")` with the migration applied, pre-populated with a `services` row for the test service.

### Test cases

#### `Start` happy path

- DB has a row for `marki` with status `stopped`, source_path pointing to a valid Basefile directory.
- Mock `State` returns `"Stopped"`.
- Mock `Start` returns nil.
- Mock `WaitForIP` returns `"10.0.0.5"`.
- Mock `AddRoute` returns nil.
- Mock `Exec` returns exit code 0 (for the nohup start task).
- **Assert:** `AddRoute` was called with the correct subdomain and `"10.0.0.5:<port>"`. DB `status` for `marki` is `running`. No error returned.

#### `Start` — service not found

- DB has no row for `marki`.
- **Assert:** error returned, no Incus calls made.

#### `Start` — container already running

- DB has a row for `marki`.
- Mock `State` returns `"Running"`.
- **Assert:** error returned (message indicates already running). No `Start` call made.

#### `Start` — WaitForIP times out

- Mock `State` returns `"Stopped"`. Mock `Start` returns nil. Mock `WaitForIP` returns an error.
- **Assert:** error returned. `AddRoute` not called. DB status unchanged.

#### `Start` — Basefile unreadable (source_path does not exist)

- DB row has a `source_path` that does not exist on disk.
- Mock `State` returns `"Stopped"`. Mock `Start` returns nil. Mock `WaitForIP` returns an IP.
- **Assert:** error returned. `AddRoute` not called (or called and then rolled back — see note below).

  **Note:** Caddy route is added before the Basefile re-read in the start sequence. Deciding the order: if the Basefile read fails, the route must be rolled back. For simplicity — and to keep the start sequence parallel to install — the Caddy route should be added only after the Basefile is confirmed readable. Revised `start` sequence: **1→ DB lookup → 2→ State check → 3→ Incus Start → 4→ WaitForIP → 5→ Parse Basefile → 6→ AddRoute → 7→ nohup start task → 8→ DB update.** This avoids partial state (route added but no start task running) when the Basefile is missing.

#### `Stop` happy path

- DB has a row for `marki` with status `running`.
- Mock `Stop` returns nil. Mock `RemoveRoute` returns nil.
- **Assert:** `Stop` called with `force=false`. `RemoveRoute` called with `"marki"`. DB `status` is `stopped`. No error.

#### `Stop` — service not found

- DB has no row for `marki`.
- **Assert:** error returned, no Incus calls made.

#### `Stop` — already stopped

- DB has a row for `marki` with status `stopped`.
- **Assert:** error returned (message indicates already stopped). No Incus calls made.

#### `Stop` — Incus Stop returns error

- Mock `Stop` returns an error.
- **Assert:** error propagated. `RemoveRoute` not called. DB status unchanged.

#### `Destroy` happy path

- DB has a row for `marki` with status `running`.
- Mock `Stop` returns nil. Mock `Destroy` returns nil. Mock `RemoveRoute` returns nil.
- **Assert:** `Stop` called (force=false). `Destroy` called. `RemoveRoute` called. DB has no row for `marki`. No error.

#### `Destroy` — service not found

- DB has no row for `marki`.
- **Assert:** error returned, no Incus calls made.

#### `Destroy` — container already stopped (Stop returns "already stopped" style error)

The real `incus.Stop` returns nil when the container is already stopped (it eats the already-stopped error). The mock can do the same. **Assert:** `Destroy` still called. DB record removed. No error.

#### `Destroy` — Destroy returns error

- Mock `Stop` returns nil. Mock `Destroy` returns an error.
- **Assert:** error propagated. DB record not deleted (destroy is aborted; leaving the DB record intact avoids orphaning the record).

  **Note:** If Incus `Destroy` fails (e.g. container could not be fully stopped), the DB record must remain so the operator can retry. `RemoveRoute` should also not be called if `Destroy` fails.

#### `Destroy` — RemoveRoute returns error

- Mock `Stop` nil. Mock `Destroy` nil. Mock `RemoveRoute` returns an error.
- **Assert:** error propagated. DB record remains (same principle: if cleanup is incomplete, leave the record so the operator can investigate). Or DB record is deleted and the Caddy error is reported as a warning. **Decision:** Delete the DB record and report the Caddy error as a non-fatal warning in the progress output. The container is gone; keeping the DB record would make bases think the service still exists. The operator can manually clean up the stale Caddy route. This is consistent with the best-effort cleanup philosophy from F-007 rollback.

  **Revised destroy sequence:** Stop → Destroy → (if Destroy fails: return error, record intact) → RemoveRoute (best-effort, log error but continue) → DELETE DB record.

---

## Tasks

### Done

- [x] **T-001: INCUS-STATE** — Add `State(name string) (string, error)` to `internal/incus/incus.go`. Calls `c.c.GetInstanceState(name)` and returns `state.Status` (e.g. `"Running"`, `"Stopped"`). Unit test: mock `GetInstanceState` or use table-driven test against the real daemon with `//go:build integration`. Since adding a method to the real client requires no change to existing tests, this is low-risk. Add a corresponding `State` entry to the `IncusClient` interface in `internal/lifecycle/lifecycle.go`.

- [x] **T-002: TEST** — Write `internal/lifecycle/lifecycle_test.go`. Define mock `IncusClient` and `CaddyClient` types. Implement all unit tests listed in the test discussion above (12 cases). All tests must pass without a running Incus daemon or Caddy server. In-memory SQLite DB. (14 unit tests implemented.)

- [x] **T-003: IMPL** — Write `internal/lifecycle/lifecycle.go`. Implement `Start`, `Stop`, and `Destroy` functions matching the sequences in design decisions §2, §3, §4. Reuse `taskScript` and `shellQuote` helpers (either copy from `internal/install` or extract to a shared `internal/scriptutil` package — copy is simpler for now; extraction is a future refactor). All T-002 tests must pass after this task.

- [x] **T-004: CLI** — Add `"start"`, `"stop"`, and `"destroy"` cases to `cmd/bases/main.go`. Each case: require `<name>` argument, construct Incus + Caddy clients, call the appropriate lifecycle function, print progress lines, exit 0 on success / 1 on error. Update the usage string in the `if len(os.Args) < 3` guard.

- [x] **T-005: VERIFY** — Verification gate inside bases-dev VM: `go build ./...` ✓, `go vet ./...` ✓, `go test ./...` ✓. Manual smoke test: install marki, then `bases stop marki` (status → stopped, Caddy route gone), then `bases start marki` (status → running, marki reachable), then `bases destroy marki` (container gone, DB record gone, data dir still present).

---

## Open questions carried forward

None. All questions raised in the PM brief resolved above.

- **Data dirs on destroy:** Left in place. Operator cleans up manually. Consistent with F-007 rollback convention.
- **Basefile re-read vs. storing start script:** Re-read from `source_path`. Basefile is the source of truth.
- **Start on already-running service:** Return a clear error. Check via `State()` before calling `Start`.
- **Status transitions:** Documented in design decision §5.
- **Start sequence order (Caddy before or after Basefile parse):** Parse Basefile first (step 5), then AddRoute (step 6). Avoids orphaned routes when Basefile is missing.
- **Destroy with Caddy error:** Best-effort — delete DB record, log Caddy error as warning. Container is gone; keeping the record would create a phantom service entry.
