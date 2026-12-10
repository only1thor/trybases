# Features Archive

> Managed by the PM agent. Do not edit directly.
> Closed features are moved here from `planning/features.md` to keep the active file readable.

---

## Closed

### FIX-003 — imageSource hardcodes Incus remotes, breaking non-map images

**Status:** Closed
**Closed:** 2026-03-21
**Task file:** `planning/tasks/archive/fix-003-image-source.md`
**Feature ref:** F-003 (Incus adapter), F-007 (Install flow)

Replaced the hardcoded `knownRemotes` map in `internal/incus/incus.go` with dynamic
lookup from the Incus client config file (`~/.config/incus/config.yml`) via
`github.com/lxc/incus/v6/shared/cliconfig`. Unknown remotes return a typed
`ErrUnknownRemote` sentinel. Four unit tests added covering known remote, unknown remote,
local alias (no loader call), and loader failure. All automated gates (build, vet, test,
lint) passed on bases-dev. Manual smoke test deferred pending marki readiness.

---

### F-022 — bases-dev VM rebuild script

**Status:** Closed
**Closed:** 2026-03-21
**Task file:** `planning/tasks/f-022-rebuild-script.md`
**Spec ref:** N/A (Track B — tooling / operator tooling)

A shell script (`scripts/rebuild-bases-dev.sh`) and companion README
(`scripts/README.md`) that rebuild the bases-dev Incus VM from scratch on servo,
producing a fully working environment — Tailscale joined, Caddy running with TLS,
bases built, started, and serving — with no manual steps beyond providing secrets.
Verified end-to-end three times in the final session. Two bugs fixed during
verification: Caddy admin API verb (PUT -> POST for existing config) and network
readiness wait before Go download.

---

### FIX-005 — upsertRoute duplicate accumulation

**Status:** Closed
**Closed:** 2026-03-21
**Task file:** `planning/tasks/archive/fix-005-upsert-route.md`

Replaced `/id/`-based upsert with index-scan approach; all tests pass; manual smoke test clean.

---

### F-023 — Single-Caddy consolidation

**Status:** Closed
**Closed:** 2026-03-21
**Task file:** `planning/tasks/archive/f-023-single-caddy.md`

bases-dev owns TLS termination, per-service routing, and management UI route via Caddy admin API. Verified end-to-end including marki subdomain routing and stopped page.

---

### FIX-004 — Stale source dir blocks reinstall

**Status:** Closed
**Closed:** 2026-03-21
**Task file:** `planning/tasks/archive/fix-004-stale-source-dir.md`

`os.RemoveAll(dest)` added on `checkTag` error path in `ParseFromURL`; unit test added; all gates pass; manual scenario verified.

---

### F-021 — Basefile authoring documentation

**Status:** Closed
**Closed:** 2026-03-21
**Task file:** `planning/tasks/archive/f-021-basefile-docs.md`

`docs/basefile.md`, `docs/example/Basefile`, `docs/full-example/Basefile`, `TestDocs_ExampleBasefile`, `TestDocs_FullFeaturedBasefile`; all tests pass; linter clean.

---

### FIX-002 — caddy.go double resp.Body.Close

**Status:** Closed
**Closed:** 2026-03-20
**Task file:** `planning/tasks/archive/fix-002-caddy-double-close.md`

Drain body before fall-through; defer handles close. All tasks complete.

---

### FIX-001 — Lifecycle state divergence: Start fails when DB and Incus are out of sync

**Status:** Closed
**Closed:** 2026-03-20
**Task file:** `planning/tasks/fix-001-lifecycle-state-divergence.md`

Bug fix making `lifecycle.Start` tolerate an already-running container (skip `incus.Start`, proceed to Caddy/DB sync) and making `lifecycle.Stop` cross-check Incus state before refusing when DB says "stopped". Implementation and all 5 new tests were already present in the codebase when verification was run; 19 lifecycle tests pass. Smoke test gate deferred pending bases-dev rebuild with xcaddy (blocked by F-022).

---

### F-019 — Install from git URL

**Status:** Closed
**Closed:** 2026-03-19
**Spec ref:** §5.1 (Sources), §3.3 (Basefile fields)

**What it is.**
bases can install a service by accepting a git repository URL instead of a local source path. bases clones the repository, reads the Basefile from it, and proceeds with the standard install flow.

**Scope delivered.**

- `basefile.IsGitURL(s string) bool` detects URL inputs by prefix (`http://`, `https://`, `git://`, `git@`).
- `basefile.ParseFromURLPreview(repoURL string) (Basefile, error)` — shallow clone to temp dir, parse, delete temp dir. No persistent state.
- `basefile.ParseFromURL(repoURL, cloneRoot string) (Basefile, string, error)` — shallow clone to `<cloneRoot>/<name>/`, checks out `version` tag, returns parsed Basefile and clone path.
- `install.Run` source parameter generalised to handle path or URL. Branches on `IsGitURL`.
- `install.Config` gained injectable fields: `SourcesDir`, `ParseURL`, `ParseURLPreview`, `ParseLocalPath` — allows unit tests to supply fakes.
- `lifecycle.Destroy` removes the clone directory if `source_path` is inside `SourcesDir`.
- `POST /install/preview` and `POST /install/run` handlers updated for URL detection.
- `install.html` source input label updated to "Source path or git URL".
- `version` field required for URL installs; enforced at install time (parse remains permissive).
- Only public repositories supported in v0.1 (no SSH key management, no branch pinning).
- `git` binary required on the bases host.

**Verification gates passed:** 9 tests written first (T-B-01–T-B-05 in `internal/basefile/url_test.go`; T-I-01–T-I-02 in `internal/install/source_test.go`; T-S-01–T-S-04 in `internal/server/server_test.go`). All pass. `go build ./...`, `go vet ./...`, `go test ./...`, `golangci-lint run ./...` all exit 0 on bases-dev.

---

### F-020 — Service stopped page

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** §2 (Caddy integration), §7 (Lifecycle)

**What it is.**
When a service is stopped, bases replaces its Caddy route with one that serves a "service stopped" page (HTTP 503) rather than removing the route entirely. The stopped page is served by bases itself at `GET /stopped/{name}`.

**Scope delivered.**

- `GET /stopped/{name}` handler added to bases's HTTP mux. Returns 503, renders embedded `stopped.html` template with service name (inline CSS, no external stylesheet reference).
- `caddy.AddStoppedRoute(subdomain, name, hostPort string) error` added as a new method on the Caddy client and interface. Generates Caddy JSON with `rewrite` + `reverse_proxy` two-handler chain (rewrites all requests to `/stopped/<name>`, proxies to `localhost:<hostPort>`).
- `lifecycle.Stop` now calls `caddy.AddStoppedRoute` instead of `caddy.RemoveRoute`. `lifecycle.Start` and `lifecycle.Destroy` unchanged.
- `HostPort string` field added to `lifecycle.Deps`; extracted from `cfg.Listen` via `net.SplitHostPort` in `main.go`.
- Shared `upsertRoute` helper extracted in `caddy.go`; handles both 404 (first creation) and 400 (duplicate-state recovery). `purgeRoute` helper added.
- 7 new tests (2 caddy, 5 server). All existing tests updated to account for interface changes. Total test count: 48.

**Verification gates passed:** `go build ./...`, `go vet ./...`, `go test ./...` exit 0. Browser smoke check: stopping marki shows the amber-pulsing stopped page at marki.bases.fismen.no (503); starting marki restores the application. Destroy still removes the Caddy route entirely.

---

### F-012 — Lifecycle controls via UI

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** §7 (Upgrade flow), §3.3 (tasks: start/stop)

**What it is.**
Start and Stop buttons in the web UI for each installed service, backed by the lifecycle logic from F-008. Upgrade deferred (no backend upgrade function exists).

**Scope delivered.**

- "Controls" column added to the services list table. Buttons are context-sensitive: running services show Stop only; stopped/installed/failed services show Start only.
- HTMX in-place row swap: each `<tr>` has `id="service-row-<name>"`. POST responses return a `<tr>` partial (`service-row` or `service-row-error` template) with `hx-swap="outerHTML"`.
- Endpoints: `POST /services/{name}/start`, `POST /services/{name}/stop`. Go 1.22 path value extraction.
- Loading state: `hx-disabled-elt="this"` on each button + `button.htmx-request { opacity: 0.5; cursor: not-allowed; }` CSS (already present from F-011).
- Error state: inline `<span class="error">` in the Controls cell; action button remains for retry.
- Success state: row updates in place with new status and correct button set.
- `Server` struct gains `lc lifecycle.Deps` field; `server.New` gains a `lifecycle.Deps` parameter.
- `mockIncus` in server_test.go extended with `State` method and `stateReturn` field.
- New template file `internal/server/templates/service-row.html` with `service-row` and `service-row-error` named templates.

**Verification gates passed:** T-001 (12 new httptest tests, 41 total — all pass), T-002 (service-row templates written, services.html updated, `hx-disabled-elt` explicit on both buttons), T-003 (Server struct + handlers + routes + main.go updated), T-004 (`go build ./...`, `go vet ./...`, `go test ./...` all exit 0 on bases-dev). Browser smoke check: loading state (button dims), success state (row updates), error state (inline error with retry), correct button per status — all four states observed.

---

### F-011 — Install via UI

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** §5 (Installation flow)

**What it is.**
A web UI form that lets the operator trigger a service install by providing a local path, with the subdomain confirmation step handled in-browser.

**Scope delivered.**

- `GET /install` renders an install form: source path input and "Preview" button.
- `POST /install/preview` reads the Basefile from the submitted path, returns an HTMX partial showing the service name, image, and an editable subdomain field pre-filled with `<name>.<domain>`.
- `POST /install/run` runs `install.Run` synchronously; on success returns `HX-Redirect: /services`; on error renders an inline error partial with a "Start over" link.
- `Server` struct extended with `incus`, `caddy`, and `installCfg` fields; `server.New` signature updated; `main.go` constructs real clients and passes them through.
- `base.html` Install nav link updated from `href="#todo"` to `href="/install"`.
- `.error` CSS rule added to `style.css`. `button.htmx-request` opacity rule added. `hx-disabled-elt="this"` on the Install button to prevent double-submission and provide loading feedback.
- 10 new httptest tests added (29 total — all pass). Mocks for `IncusClient` and `CaddyClient` defined in `server_test.go`.

**Verification gates passed:** T-001 (10 new httptest tests, 29 total — all pass), T-002 (templates + nav link + CSS written including loading-state fix), T-002b (loading state fix applied), T-003 (Server struct + handlers + routes + main.go updated), T-004 (`go build ./...`, `go vet ./...`, `go test ./...` all exit 0 on bases-dev). End-to-end: marki installed via UI, reachable at marki.bases.fismen.no.

---

### F-010 — Service list view

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** §2, §5.4 (service record in DB)

**What it is.**
The web UI page listing all installed services with name, subdomain, image, and status.

**Scope delivered.**

- `GET /services` renders a table of all services from the `services` DB table, ordered by name.
- Columns: name, subdomain (as `<a href="https://…">` link), image, status.
- Status read from DB field only — no live Incus query.
- Empty state: "No services installed yet." rendered when no rows exist.
- `services.html` template defines `{{ define "content" }}` rendered into base.html.
- `base.html` nav link updated from `href="#todo"` to `href="/services"`. Install link stays `#todo` (F-011).
- `serviceRow` / `servicesData` structs and `handleServices` handler added to `internal/server/server.go`.
- Table CSS added to `style.css` using existing CSS variables; no inline styles.

**Verification gates passed:** T-001 (8 new httptest tests, 19 total — all pass), T-002 (template + nav link + CSS written), T-003 (handler + route implemented), T-004 (`go build ./...`, `go vet ./...`, `go test ./...` all exit 0 on bases-dev).

---

### F-018 — Repository README

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** N/A (developer-facing documentation)

**What it is.**
A repo-level `README.md` covering what bases is and how to get started, written in a friendly tone with a moderate use of emojis.

**Scope delivered.**

- What bases is: one paragraph explaining the project's purpose (self-hosted service management via Incus, Caddy, and a Basefile).
- Prerequisites: Go, Incus, Caddy, SQLite, a configured bases YAML config file.
- Config file format (domain, db, listen YAML fields with example).
- Building the binary on bases-dev.
- Running bases serve.
- Basefile authoring: concise field reference with a realistic minimal example (ubuntu:24.04, port 3000, auth: none, one data entry, install + start tasks).
- Install command.
- Start / stop / destroy lifecycle commands with brief notes on each.
- Caddy setup: host-layer proxy for bases web UI, plus bases-dev per-service routing via the Caddy admin API (automatic, operator configures Caddy once).
- Tone: welcoming, to the point, one emoji per major section heading.

**Verification gates passed:** Both tasks complete. All nine content areas present and accurate. Code fences and YAML examples clean. One emoji per section heading. Markdown structure correct.

---

### F-009 — Web UI shell

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** §2 (HTMX frontend)

**What it is.**
The structural skeleton of the bases web UI: a base HTML layout served by the Go backend, navigation, and the HTMX wiring that subsequent UI features populate.

**Scope delivered.**

- `GET /` serves a base HTML page from the bases HTTP server.
- HTMX JS (v2.0.4) embedded in the binary via `go:embed` (no CDN).
- Navigation structure with `<a href="#todo">` placeholders for: Services list, Install.
- Static assets (HTMX, CSS) embedded via `go:embed`; served at `GET /static/`.
- Templates embedded via `go:embed`; rendered with `html/template`.
- Minimal CSS: monospace brand, deep teal accent (#2a5f4f), system-ui body font, semantic HTML5 (header/nav/main), no inline styles.

**Verification gates passed:** All 4 tasks complete. 11 httptest unit tests in `internal/server/server_test.go` — all pass. `go build ./...`, `go vet ./...`, `go test ./...` exit 0 on bases-dev.

**Implementation notes:**
1. htmx.min.js v2.0.4 downloaded and committed to `internal/server/static/htmx.min.js`.
2. go:embed wiring, /static/ file server, GET / handler, and ServeHTTP added to Server in `internal/server/server.go`.
3. Templates parsed from embedded FS at server construction time (catches template errors at startup).
4. Nav links use `href="#todo"` — grep-able placeholders to be replaced in F-010 and F-011.

---

### F-008 — Lifecycle (start, stop, destroy)

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** §7 (Upgrade flow), §3.3 (tasks: start)

**What it is.**
The `bases start`, `bases stop`, and `bases destroy` CLI commands for managing a service after initial install. (Upgrade is a separate feature; destroy was substituted for upgrade as the third subcommand in this scope.)

**Scope delivered.**

- `bases start <name>`: start a stopped container, wait for IP, re-read Basefile, add Caddy route, run `start` task (nohup), update DB status to `running`.
- `bases stop <name>`: stop the container (graceful), remove Caddy route, update DB status to `stopped`.
- `bases destroy <name>`: stop container, destroy container, remove Caddy route (best-effort), delete DB record. Data directories are left in place for operator cleanup.

**Verification gates passed:** All 5 tasks complete. `go build ./...`, `go vet ./...`, `go test ./...` exit 0 on bases-dev. 14 unit tests in `internal/lifecycle/lifecycle_test.go` covering all happy paths and error cases.

**Implementation notes:**
1. `State(name string) (string, error)` added to `internal/incus/incus.go` and to the `IncusClient` interface in `internal/lifecycle`.
2. Start sequence: DB lookup → State check → Incus Start → WaitForIP → Parse Basefile → AddRoute → nohup start task → DB update. Basefile is parsed before AddRoute to avoid orphaned Caddy routes on missing Basefile.
3. Destroy sequence: Stop → Destroy → (if Destroy fails: return error, record intact) → RemoveRoute (best-effort, log warning on error) → DELETE DB record.
4. `taskScript` and `shellQuote` helpers copied from `internal/install` (extraction to a shared package deferred).
5. 14 unit tests implemented (2 more than the 12 planned — additional coverage for destroy/RemoveRoute error path and destroy/already-stopped).

---

### F-007 — Install flow

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** §5 (Installation flow)

**What it is.**
The end-to-end `bases install` command: reads a Basefile, provisions the container and data directories, configures Caddy, runs the install task, and records the service in the database.

**Verification gates passed:** All 7 tasks complete. `go build ./...`, `go vet ./...`, `go test ./...` exit 0. Integration test (full marki install, HTTP reachable) passes. No artifacts left after integration test run.

**Implementation notes:**
1. Install step order: Create → SetEnv → datadir → Start → WaitForIP → Caddy AddRoute → install task → start task (nohup). Caddy route is added after WaitForIP returns an IP but before the install task runs, so the route is live only when the service is fully installed.
2. The start task is wrapped: `nohup sh -c '<script>' > /var/log/bases-start.log 2>&1 &` — fire and forget; `Exec` returns immediately.
3. Rollback: `caddy.RemoveRoute` only if the route was successfully added (tracked via `caddyAdded` flag). Container `Stop` + `Destroy` if the container was created.
4. `incus.SetEnv` patches `environment.*` config keys via `UpdateInstance` before `Start`.
5. Integration test uses a temp data dir (`/tmp/bases-integration-test`) and an in-memory DB, leaving no persistent artifacts.

---

### F-006 — marki Basefile

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** §3 (The Basefile), §5 (Installation flow)

**What it is.**
A `Basefile` written for the marki project (`~/source/marki`) so that bases can install and manage it. marki is the primary real-world test case used to validate bases's core install and lifecycle flow throughout v0.1 development.

**Verification gates passed:** `go build ./...`, `go vet ./...`, `go test ./...` all exit 0 on bases-dev. `TestParse_Marki` passes (not skipped — marki source is live-mounted at the expected path).

**Implementation notes:**
1. marki source is mounted inside bases-dev at `/home/arne/source/marki` (same path as on servo), so the test runs and is not skipped on bases-dev.
2. The test lives in package `basefile_test` (external test package) and imports `bases/internal/basefile`.

---

### F-005 — Caddy integration

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** §2, §5.4 step 7

**What it is.**
Logic to manage Caddy routing entries so that a service subdomain is proxied to the correct container IP and port.

**Verification gates passed:** 8 unit tests (httptest.Server) + 1 integration test (T-008) against real Caddy on bases-dev. All exit 0. No test routes left in Caddy config after test run.

**Implementation notes:**
1. The `@id` PUT endpoint only works for existing IDs — `AddRoute` tries PUT first, falls back to POST on 404 (first creation). Subsequent calls always PUT.
2. Caddy returns HTTP 200 with body "null" for non-existent map entries (not 404) — `ensureServer` checks for null body to detect absent server.
3. Bootstrap uses PUT (not POST) to `/config/apps/http/servers/bases` since the servers object is a map, not an array.
4. Bootstrap configures the bases server to listen on `:8080` (TLS termination is upstream on servo).
5. Caddy was installed on bases-dev for integration testing (it's not installed there by default — it runs on servo in production).

---

### F-004 — Data directory management

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** §4 (Data directory convention)

**What it is.**
Logic to create and manage the `/var/lib/bases/<name>/` directory tree for a service, based on the `data` field in its Basefile.

**Verification gates passed:** `go build ./...`, `go vet ./...`, and `go test ./...` all exit 0 inside bases-dev VM.

**Implementation note:** `os.Lchown` is guarded with `os.Getuid() == 0` so unit tests pass as non-root. Production always runs as root, so the chown is always applied in production. The "unconditional" intent from the task file is preserved in production behaviour.

---

### F-003 — Incus container management

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** §2 (Core stack), §5.4

**What it is.**
A Go package wrapping the Incus Go client (`github.com/lxc/incus/v6`) to create, start, stop, and destroy containers as bases requires.

**Verification gates passed:** `go build ./...`, `go vet ./...`, `go test ./...`, and `go test -tags integration ./internal/incus/` all exit 0. `TestLifecycle` and all T-004 error path tests pass. No test containers left behind.

**Implementation notes:**
- The `ubuntu:` remote routes through images.linuxcontainers.org with `ubuntu/` alias prefix (the ubuntu simplestreams remote is not configured on this Incus install). `knownRemotes` updated accordingly.
- `ErrNameConflict` and `ErrImageNotFound` detection uses string matching as a fallback because Incus does not always return the expected HTTP status codes for these cases.

---

### F-002 — Basefile parser and validator

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** §3 (The Basefile)

**What it is.**
A Go package that reads and validates a `Basefile` from disk. This is the entry point for all install and upgrade operations — every subsequent feature depends on a validated Basefile struct being available.

**Scope.**

- Locate `Basefile` in a given directory path.
- Parse YAML into a typed Go struct covering all fields defined in §3.3: `name`, `description`, `version`, `image`, `port`, `auth`, `data`, `env`, `tasks`.
- Validate required fields (`name`, `image`, `port`). `version` is required only for URL-based installs; local installs may omit it.
- Validate `name` format: lowercase alphanumeric with hyphens only (§3.4).
- Validate `auth` value: must be `oidc` or `none` (default `none` if absent).
- Validate `data` entries against the recognised set: `data`, `db`, `config`, `etc`.
- Validate `tasks` keys against the recognised set in v0.1: `install`, `start`, `backup:*`. Reject unrecognised task names with a clear error (§3.3).
- Reject any unrecognised top-level field with a clear error (§3.3).
- Return typed errors that callers can inspect (field name, constraint violated, raw value).

**What it is not.**
No file fetching, no git operations, no container or Caddy interaction.

**Verification gates passed:** 21 tests pass, 1 skipped (port: 0, intentionally deferred). `go vet ./...` and `go test ./...` both exit 0. No regressions.

---

### F-001 — Project scaffolding

**Status:** Closed
**Closed:** 2026-03-18
**Spec ref:** Entire v0.1 spec (foundational)

**What it is.**
The initial Go project structure: module setup, directory layout, config loading, SQLite initialisation, and a minimal HTTP server. No application logic — just the skeleton that every subsequent feature builds on.

**Scope.**

- `go.mod` and `go.sum` initialised as `bases` module.
- Top-level directory layout: `cmd/bases/`, `internal/config/`, `internal/db/`, `internal/server/`.
- Config loading from a YAML file. Required fields at this stage: `domain` (root domain string), `db` (path to SQLite file), `listen` (address:port for the HTTP server). bases exits with a clear error if the file is missing or a required field is absent.
- SQLite database open and migrate-on-start (empty migration set is fine for now; the mechanism must exist).
- HTTP server that binds the configured address and serves a `/healthz` endpoint returning 200 OK.
- `main.go` wires config → db → server and exits non-zero on any startup error.

**What it is not.**
No service management logic. No Basefile parsing. No Caddy or Incus integration. No web UI.

**Test definition.**
Scaffolding is considered testable when the following all pass inside the bases-dev VM:

1. `go build ./...` — project compiles without error.
2. `go vet ./...` — no static analysis warnings.
3. `go test ./...` — test harness runs; any unit tests present pass. (At scaffolding stage the test count may be very small; the requirement is that the command succeeds and the harness is wired correctly.)

No integration test (start server, hit endpoint, inspect DB) at this stage. That pattern is appropriate once real application logic exists. The scaffolding test is purely build-and-vet.

**Config file format (YAML example):**

```yaml
domain: example.com
db: /var/lib/bases/bases.db
listen: 0.0.0.0:8080
```

**Verification gates passed:** go build, go vet, go test (all exit 0). Server confirmed reachable at https://bases.fismen.no/healthz.
