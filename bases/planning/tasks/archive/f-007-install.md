# F-007 — Install Flow

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-007
**Spec ref:** §5 (Installation flow)
**Status:** Closed
**Closed:** 2026-03-18
**Package:** `internal/install`, `cmd/bases` (CLI dispatch)

---

## Implementation notes

1. **Install step order:** Create → SetEnv → datadir → Start → WaitForIP → Caddy AddRoute → install task → start task (nohup). Caddy route is added after `WaitForIP` returns an IP but before the install task runs, so the route is live only when the service is fully installed and not while the install task is still executing.
2. **Start task daemonisation:** The start task is wrapped as `nohup sh -c '<script>' > /var/log/bases-start.log 2>&1 &` — fire and forget. `Exec` returns immediately after the inner shell forks. The actual service process keeps running after the Exec connection closes.
3. **Rollback:** `caddy.RemoveRoute` is only called if the route was successfully added (tracked via a `caddyAdded` boolean flag in `Run`). Container `Stop` + `Destroy` are attempted if the container was created. Rollback is best-effort; all rollback errors are logged but do not change the exit code.
4. **Environment variable injection:** `incus.SetEnv` patches `environment.*` config keys onto the container's instance config via `UpdateInstance`, called after `Create` and before `Start`.
5. **Integration test isolation:** Uses a temp data dir (`/tmp/bases-integration-test`) and an in-memory SQLite DB (`:memory:`). Cleanup is deferred and always runs, leaving no container, no Caddy route, and no data directory behind.

---

## Design decisions

### 1. Start task daemonisation: nohup fire-and-forget

The `start` task is a long-running foreground process (e.g. `marki --docs /srv/docs --port 3000`). `incus.Exec` blocks until the process exits. bases must not block waiting for it.

**Decision: wrap the start task in `nohup` inside the container.**

bases runs the start task as:

```
sh -c 'nohup sh -c '<start-script>' > /var/log/bases-start.log 2>&1 &'
```

The log path `/var/log/bases-start.log` is the canonical location for the running service's output.

### 2. Subdomain convention

`<name>.<domain>` where `<domain>` comes from `config.Config.Domain`. The operator is prompted to confirm or override the default subdomain via a simple stdin readline. Uniqueness is checked against the `services` table before proceeding.

### 3. CLI subcommand dispatch

New CLI shape:

```
bases <config-file> serve
bases <config-file> install <path>
```

The config file remains the first argument. Dispatch lives in `main.go`; install logic lives in `internal/install` for testability. No flags library — `os.Args` slice dispatch is sufficient.

### 4. Environment variable injection

`environment.*` config keys set via `UpdateInstance` after `Create`, before `Start`. These are available to all processes started inside the container, including those started by `Exec`.

### 5. Services table (DB schema)

Migration 1 added to `internal/db/db.go`:

```sql
CREATE TABLE IF NOT EXISTS services (
    name        TEXT PRIMARY KEY,
    subdomain   TEXT NOT NULL UNIQUE,
    source_path TEXT NOT NULL,
    image       TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'installed'
);
```

Status values: `installed`, `running`, `stopped`, `failed`. F-007 sets status to `running` after the start task completes; `installed` if no start task is declared.

### 6. Rollback on failure

1. Stop the container (if running).
2. Destroy the container.
3. Remove the Caddy route (only if `caddyAdded` flag is set).
4. Remove the DB record (if inserted).
5. Data directories are left in place (operator cleans up manually in v0.1).

---

## Tasks

### Closed

- [x] **T-001: DB** — Add migration 1 to `internal/db/db.go`: the `services` table. Unit test in `internal/db/db_test.go` asserts the table exists with correct columns. ✓

- [x] **T-002: INCUS** — Add `SetEnv(name string, env map[string]string) error` to `internal/incus/incus.go`. Patches `environment.*` keys via `UpdateInstance`. Unit test (mock) + integration test step verifying env var is visible in the container. ✓

- [x] **T-003: TEST** — `internal/install/install_test.go` written. `IncusClient` and `CaddyClient` mock types defined. 10 unit tests (T-001 through T-010) implemented. In-memory SQLite DB. Temp directory for data dir verification. All pass without a running Incus daemon or Caddy. ✓

- [x] **T-004: IMPL** — `internal/install/install.go` implemented: `Config`, `Deps`, `IncusClient`, `CaddyClient` types and `Run` function. Install sequence matches test discussion assertion order. Rollback logic included. nohup start task wrapping included. Progress callback invocations at each step. ✓

- [x] **T-005: CLI** — `cmd/bases/main.go` refactored for subcommand dispatch. `bases <config-file> serve` (existing behaviour) and `bases <config-file> install <path>`. Subdomain prompt via `bufio.NewReader(os.Stdin)`. Real adapter clients constructed. `install.Run` called with `fmt.Println` progress. Exits 0 on success, 1 on failure. ✓

- [x] **T-006: INTEGRATION** — `internal/install/integration_test.go` written with `//go:build integration`. Full marki install on bases-dev. Cleanup always runs via `defer`. No artifacts left. ✓

- [x] **T-007: VERIFY** — Verification gate green inside bases-dev VM: `go build ./...` ✓, `go vet ./...` ✓, `go test ./...` ✓, `go test -tags integration ./internal/install/` ✓. No container named `marki` after integration test. No Caddy route `bases-route-marki` after integration test. Manual smoke test: marki reachable at `http://marki.bases.fismen.no`. `services` table has a row for `marki`. ✓

---

## Open questions carried forward

None. All questions raised in the PM brief were resolved.

- **Daemonisation**: nohup fire-and-forget. Documented in design decision §1.
- **Subdomain**: `<name>.<domain>` from config. Operator confirms at CLI. Documented in §2.
- **CLI entry point**: subcommand dispatch, config-file first. Documented in §3.
- **Exec stdout streaming**: buffered stdout from `Exec` is sufficient for F-007 (install task output is short). Flag for F-008 if streaming becomes important.
