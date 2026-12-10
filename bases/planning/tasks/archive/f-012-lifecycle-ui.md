# F-012 — Lifecycle controls via UI

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-012
**Spec ref:** §7 (Upgrade flow), §3.3 (tasks: start/stop)
**Status:** In Progress
**Created:** 2026-03-18
**Package:** `internal/server`, `internal/lifecycle`

---

## Scope decision: Upgrade deferred from this feature

F-012 in features.md says "start, stop, and upgrade buttons in the web UI." However, there is no `lifecycle.Upgrade` function in the backend. F-008 implemented `Start`, `Stop`, and `Destroy` only — upgrade was not in F-008's scope.

Implementing upgrade requires: (a) a new `lifecycle.Upgrade` function (stop → re-read Basefile from updated path or current source_path → restart → update DB), (b) UI for the upgrade form ("prompt for new version/source if needed"). This is enough complexity to warrant its own feature task.

**Decision:** F-012 implements **Start and Stop controls only** in the web UI. Upgrade is deferred. The upgrade button will not appear in F-012. A follow-on feature entry for upgrade-via-UI will be written if/when it is prioritised.

This keeps F-012 focused, testable, and deliverable without a new backend function.

---

## Design decisions

### 1. Where controls live

Controls appear inline in the services list table (`GET /services`), as additional columns or as action buttons in each service row. No separate per-service detail page is created in F-012 (that would be a new route and template, significant scope).

**Decision:** Add a "Controls" column to the existing `<table>` in `services.html`. Each row shows buttons appropriate to the service's current status:

| Status | Buttons shown |
|--------|--------------|
| `running` | Stop |
| `stopped` | Start |
| `installed` | Start |
| `failed` | Start (attempt) |

No "Start" button if already running. No "Stop" button if already stopped. This matches the F-012 scope: "controls appropriate to its current state."

### 2. Endpoints

- `POST /services/<name>/start` — calls `lifecycle.Start`
- `POST /services/<name>/stop` — calls `lifecycle.Stop`

No upgrade endpoint in F-012.

### 3. HTMX wiring and swap target

Each row has a `<div id="service-row-<name>">` wrapper (or a `<tr id="service-row-<name>">`). HTMX `hx-target` points to the row's id so that only that row updates after the operation.

**Decision:** Wrap each `<tr>` content in an identifiable way. Since HTMX can swap `<tr>` elements using `hx-swap="outerHTML"` on the `<tr>` itself, each `<tr>` gets an `id="service-row-<name>"`. The POST response returns a new `<tr id="service-row-<name>">` partial with updated status and updated button set. This avoids a full page reload and updates exactly the affected row.

HTMX attributes on each button:
- `hx-post="/services/<name>/start"` (or `/stop`)
- `hx-target="#service-row-<name>"`
- `hx-swap="outerHTML"`
- `hx-disabled-elt="this"` — disables the button during the request (prevents double-click)

### 4. Progress feedback — UX checklist Q1 (While waiting)

Start takes up to 60 seconds (WaitForIP + container boot). The handler is synchronous, same pattern as F-011 install.

**Q1 — While waiting:** The button that was clicked has `hx-disabled-elt="this"`, which sets the HTML `disabled` attribute on it during the request. The `button.htmx-request` CSS rule (already in style.css from F-011: `opacity: 0.5; cursor: not-allowed`) applies to the button via HTMX adding the `htmx-request` class. Together these give: (a) button dims to 50% opacity, (b) cursor changes to not-allowed, (c) button cannot be clicked again. Additionally, a `<span class="status-working">Working…</span>` is injected into the row in place of the status cell using an HTMX out-of-band swap, OR the button text itself conveys state.

**Simpler approach chosen:** Keep it consistent with F-011. The `button.htmx-request + hx-disabled-elt` combination (already in the CSS and proven to work) is sufficient. No additional spinner or text change is needed for v0.1. The row appears locked (button dimmed, disabled) while the request is in flight.

Named mechanism: `button.htmx-request { opacity: 0.5; cursor: not-allowed; }` in `static/style.css` (already present). `hx-disabled-elt="this"` on each lifecycle button (new, must be added explicitly in the template — this is a required task step, not implied by "HTMX handles it").

### 5. Error feedback — UX checklist Q2 (On error)

If the Start or Stop call fails (container error, Caddy error, service-not-found), the response partial replaces the `<tr>` with a version that:
- Shows the original service data unchanged.
- Adds an inline `<span class="error">Error: <message></span>` inside the row, in the Controls cell.
- Keeps the action button available so the operator can retry.

The error state is visible in the row, not as a full-page error. No modal. The operator can see the error and try again or navigate away.

### 6. Success feedback — UX checklist Q3 (On success)

On success, the response partial replaces the `<tr>` with a new row that reflects the updated status and updated button set. For example: after Stop, the row shows status `stopped` and a Start button; after Start, the row shows status `running` and a Stop button.

No redirect. No toast notification. The row updates in place — this is the natural HTMX pattern and the most useful feedback (the operator sees the new state immediately).

### 7. Handler architecture: lifecycle deps in Server

The `Server` struct already holds `incus install.IncusClient` and `caddy install.CaddyClient` (from F-011). However, `lifecycle.IncusClient` and `lifecycle.CaddyClient` are separate interfaces defined in `internal/lifecycle`. They have overlapping method sets but are not the same Go type.

**Decision:** The `Server` struct adds two new fields: `lifecycleIncus lifecycle.IncusClient` and `lifecycleCaddy lifecycle.CaddyClient`. `main.go` passes the same real clients (which satisfy both interface sets) to both. In tests, the mock `mockIncus` in `server_test.go` must also satisfy `lifecycle.IncusClient`. Since `lifecycle.IncusClient` requires a `State(name string) (string, error)` method that `install.IncusClient` does not, the mock must be extended.

**Alternative:** Define a combined interface in `server.go` that embeds both. But that couples the server package to lifecycle internals. Keeping them separate is cleaner. The test mock is extended to satisfy both.

**Decision: use a single combined client field.** Rather than two separate fields, define a `serverIncusClient` interface in `server.go` that includes the union of `install.IncusClient` and `lifecycle.IncusClient` methods. This avoids duplicating the field and keeps the `Server` struct clean. The mock in tests gains the `State` method. `main.go` passes the same `incusClient` (which satisfies everything). This is the simpler approach.

Wait — `install.IncusClient` and `lifecycle.IncusClient` overlap almost entirely. The only difference is `State` (lifecycle only). The simplest solution:

**Final decision:** Add `lifecycle lifecycle.Deps` as a field to `Server`. `lifecycle.Deps` contains its own `Incus` and `Caddy`. In `server.New`, construct a `lifecycle.Deps` from the passed incus/caddy clients — but the passed clients must satisfy `lifecycle.IncusClient`. This means `server.New` must accept a `lifecycle.IncusClient` (not just `install.IncusClient`) for the incus parameter, or the test mock must satisfy both.

**Cleanest approach:** In `server_test.go`, extend `mockIncus` to also implement `State(name string) (string, error)`. This is one additional method. Then `mockIncus` satisfies both `install.IncusClient` and `lifecycle.IncusClient`. `server.New` gains a `lifecycle.Deps` parameter (in addition to the existing install-related parameters), constructed in `main.go` from the same real clients.

**Final architecture:**

`server.New` signature gains one new parameter: `lifecycleDeps lifecycle.Deps`. The Server struct gains `lc lifecycle.Deps`. Handlers for start/stop call `lifecycle.Start` and `lifecycle.Stop` via `s.lc`. Tests construct `lifecycle.Deps` with the extended `mockIncus` and `mockCaddy`.

This keeps `server.go` clean: lifecycle logic stays in `internal/lifecycle`, the server just wires the deps and calls the functions.

### 8. Service row partial template

A new named template `service-row` is defined in a new file `internal/server/templates/service-row.html`. It renders a single `<tr>` given a `serviceRow` struct (same struct already used by the services list, extended to include the source path — not needed for display, but the controls need to know the name).

The `serviceRow` struct already has `Name`, `Subdomain`, `Image`, `Status`. No new fields needed — the button target is constructed from `Name` in the template.

A `service-row-error` template is also defined in the same file for the error state.

### 9. Synchronous handlers

`handleServiceStart` and `handleServiceStop` call `lifecycle.Start` / `lifecycle.Stop` synchronously in the HTTP handler, same pattern as `handleInstallRun`. This means Start can block for up to 60 seconds. HTMX holds the connection open. The `hx-disabled-elt` + `button.htmx-request` CSS handles the visual state during the wait.

This is consistent with F-011's established pattern and avoids goroutine/polling complexity.

---

## UX Checklist — Answers

**Action 1: Click "Stop" button on a running service**

- **Q1 — While waiting:** Button has `hx-disabled-elt="this"` → HTML `disabled` attribute set during request. HTMX adds `htmx-request` class to button → `button.htmx-request { opacity: 0.5; cursor: not-allowed; }` CSS rule applies. Button appears dimmed and unclickable. Stop takes ~2 seconds (container graceful stop + Caddy route removal).
- **Q2 — On error:** Response partial replaces the `<tr>` with the same row data plus an inline `<span class="error">Error: <message></span>` in the Controls cell. Stop button remains present (operator can retry). No full-page error.
- **Q3 — On success:** Response partial replaces the `<tr>` with a new row showing `status: stopped` and a Start button (no Stop button).

**Action 2: Click "Start" button on a stopped/installed service**

- **Q1 — While waiting:** Same mechanism: `hx-disabled-elt="this"` + `button.htmx-request` CSS. Start can take 60 seconds (container boot + WaitForIP). Button is dimmed and disabled for the full duration. No additional spinner (consistent with F-011 precedent).
- **Q2 — On error:** Response partial replaces `<tr>` with same row data plus inline error in Controls cell. Start button remains present (operator can retry).
- **Q3 — On success:** Response partial replaces `<tr>` with new row showing `status: running` and a Stop button.

---

## Test discussion

All tests use `httptest.NewRecorder` in `internal/server/server_test.go`. No bases-dev required.

**Mock extension:**

`mockIncus` in `server_test.go` gains one new method:
```go
func (m *mockIncus) State(name string) (string, error) { return "Stopped", nil }
```
This satisfies `lifecycle.IncusClient`. The `errOn` field pattern is extended: if `m.errOn == "State"`, return an error. An additional `stateReturn` string field allows tests to control what state is returned.

**New helper:**

`newTestLifecycleServer(t, stateReturn string, errOn string)` — constructs a `Server` with in-memory SQLite DB, extended `mockIncus`, `mockCaddy`, install config (same as existing), and a `lifecycle.Deps`. Inserts a service row into the DB with the appropriate status.

Actually: reuse `newTestInstallServerWith` but extend to also pass `lifecycle.Deps`. Or replace with a single `newTestServer` that always includes everything. Since the test file is already managing multiple constructors, add `newTestLifecycleServer` as a targeted helper for F-012 tests.

**Test cases (12 new tests, 41 total):**

| # | Name | What it checks |
|---|------|----------------|
| T-L-01 | `TestServiceStop_Status200` | `POST /services/marki/stop` (service running) returns 200 |
| T-L-02 | `TestServiceStop_RowUpdated` | Response body contains updated status `stopped` |
| T-L-03 | `TestServiceStop_StartButtonPresent` | Response body contains a Start button (for the now-stopped service) |
| T-L-04 | `TestServiceStop_HxDisabledElt` | Service list HTML (`GET /services`) contains `hx-disabled-elt="this"` on the Stop button |
| T-L-05 | `TestServiceStop_NotFound` | `POST /services/nonexistent/stop` returns 200 with error content (not 500) |
| T-L-06 | `TestServiceStop_AlreadyStopped` | `POST /services/marki/stop` when service is `stopped` returns 200 with error content |
| T-L-07 | `TestServiceStart_Status200` | `POST /services/marki/start` (service stopped) returns 200 |
| T-L-08 | `TestServiceStart_RowUpdated` | Response body contains updated status `running` |
| T-L-09 | `TestServiceStart_StopButtonPresent` | Response body contains a Stop button (for the now-running service) |
| T-L-10 | `TestServiceStart_HxDisabledElt` | Service list HTML (`GET /services`) contains `hx-disabled-elt="this"` on the Start button |
| T-L-11 | `TestServiceStart_NotFound` | `POST /services/nonexistent/start` returns 200 with error content |
| T-L-12 | `TestServiceStart_AlreadyRunning` | `POST /services/marki/start` when service is `running` (mock State returns "Running") returns 200 with error content |

**Test for visible state (UX checklist requirement):**

T-L-04 and T-L-10 verify that the HTML served by `GET /services` contains `hx-disabled-elt="this"` on the action buttons. These are string-presence assertions that catch the exact omission that caused the F-011 loading-state bug.

**Note on mock for Start tests:**

`lifecycle.Start` calls `incus.State`, `incus.Start`, `incus.WaitForIP`, `incus.Exec`. The test mock's `State` returns `"Stopped"` (so the already-running check passes), `Start` returns nil, `WaitForIP` returns `"10.0.0.5"`, `Exec` returns 0 exit code. The DB row has `source_path` pointing to a valid Basefile (use `writeTestBasefile(t)` from the existing test helpers). This means the start test also validates that the Basefile round-trip works inside the handler.

For T-L-12 (already running): mock `stateReturn = "Running"`. No Incus Start call made. Error partial returned.

---

## Tasks

### T-001 — Extend mock and write tests (test-first)

Extend `mockIncus` in `internal/server/server_test.go`:

1. Add `stateReturn string` field (default `"Stopped"` when empty, for backwards compatibility with existing tests).
2. Add method `State(name string) (string, error)` — returns `m.stateReturn` (defaulting to `"Stopped"` if empty) or error if `m.errOn == "State"`.
3. Verify all 29 existing tests still compile and pass with the extended mock.

Add helper `newTestLifecycleServer(t *testing.T, stateReturn, errOn string) (http.Handler, *sql.DB)`:
- Constructs `mockIncus{stateReturn: stateReturn, errOn: errOn}`.
- Creates in-memory DB and inserts a `marki` service row (status set according to the test's needs — pass `status string` as a parameter to the helper, or set it separately in each test via `insertTestService`).
- Constructs `lifecycle.Deps{Incus: mockIncus, Caddy: &mockCaddy{}, DB: database}`.
- Calls an updated `server.New` (which gains a `lifecycle.Deps` parameter).
- Returns the handler and the DB for further manipulation.

Write all 12 new test cases (T-L-01 through T-L-12) listed in the test discussion above. All must fail (compile error or test failure) before implementation begins.

For tests that need a service in `running` status: use `insertTestServiceWithStatus(t, database, "marki", "running")` (extend `insertTestService` or add a variant that accepts status).

For tests that need a Basefile on disk (Start tests): use `writeTestBasefile(t)` and insert the row with `source_path` pointing to that directory.

**Files to modify:** `internal/server/server_test.go`

**Verification:** `go test ./internal/server/` fails due to missing `server.New` signature change or missing routes. This is expected.

---

### T-002 — Write service-row templates and update services.html

Write `internal/server/templates/service-row.html` defining two named templates:

**`{{ define "service-row" }}`**

Renders a complete `<tr id="service-row-{{ .Name }}">` for a service row. Content:
- `<td>{{ .Name }}</td>`
- `<td><a href="https://{{ .Subdomain }}">{{ .Subdomain }}</a></td>`
- `<td>{{ .Image }}</td>`
- `<td>{{ .Status }}</td>`
- `<td>` — Controls cell. Conditionally render buttons:
  - If status is `running`: render Stop button with `hx-post="/services/{{ .Name }}/stop"`, `hx-target="#service-row-{{ .Name }}"`, `hx-swap="outerHTML"`, `hx-disabled-elt="this"`. Button text: "Stop".
  - If status is `stopped` or `installed` or `failed`: render Start button with `hx-post="/services/{{ .Name }}/start"`, `hx-target="#service-row-{{ .Name }}"`, `hx-swap="outerHTML"`, `hx-disabled-elt="this"`. Button text: "Start".
  - Use Go template `{{ if eq .Status "running" }}` / `{{ else }}` / `{{ end }}` conditionals.
- `</td>`

**`{{ define "service-row-error" }}`**

Renders a `<tr id="service-row-{{ .Name }}">` with the same service data as `service-row` but with an additional error in the Controls cell:
- Uses a `serviceRowError` struct: `Name`, `Subdomain`, `Image`, `Status`, `Error string`.
- Controls cell shows: the appropriate action button (same logic as above) PLUS `<span class="error">{{ .Error }}</span>` after the button.

Update `internal/server/templates/services.html`:
- Change the `{{ range .Services }}` block from a bare `<tr>` to `{{ template "service-row" . }}`.
- This requires that `services.html` and `service-row.html` are parsed together so the named template is available. The `parsePage` function currently parses `base.html` + the page template. It must be extended to also include `service-row.html` for the `services` page.

Update `parsePage` in `server.go` (or add a new `parsePageWithPartials` variant) so the services page includes `service-row.html`. This is an implementation detail noted here to ensure the developer does not miss it.

**CSS addition:** Add a `.controls` class or `td:last-child` rule if button spacing inside the table cell needs adjustment. At minimum the existing `button` styles apply (already in style.css). Ensure the Stop button is visually distinct from Start — use the existing accent colour for both in v0.1 (distinguishing by colour is a future polish task).

**`hx-disabled-elt` explicit requirement:** Both the Start and Stop buttons MUST include `hx-disabled-elt="this"`. This is a named, explicit task step — not implied by "add buttons." The developer cannot skip it.

**CSS loading state explicit requirement:** The `button.htmx-request { opacity: 0.5; cursor: not-allowed; }` rule is already in `style.css` from F-011. No CSS change needed. Verify it is present (do not remove or overwrite it).

**Files to create/modify:**
- `internal/server/templates/service-row.html` (new)
- `internal/server/templates/services.html` (update `{{ range }}` block to use `service-row` template)
- `internal/server/server.go` (update `parsePage` / `New` to include `service-row.html` in the services page template set, and add `service-row.html` to the partials set)

---

### T-003 — Update Server struct and New() signature; add routes and handlers

**Server struct change:**

Add to `Server` in `internal/server/server.go`:
```go
lc lifecycle.Deps
```

**`server.New` signature change:**

Add `lc lifecycle.Deps` as a new parameter. Store as `s.lc`. Update all call sites: `main.go` (one call), `server_test.go` (via helpers).

**Routes to add:**
- `POST /services/{name}/start` → `s.handleServiceStart`
- `POST /services/{name}/stop` → `s.handleServiceStop`

Use Go 1.22+ pattern matching: `r.PathValue("name")` to extract the service name.

**Handler: `handleServiceStart`**

1. Extract `name := r.PathValue("name")`.
2. Look up the service row in DB (SELECT name, subdomain, image, status, source_path FROM services WHERE name=?). If not found: render `service-row-error` partial with a constructed `serviceRowError` (Name: name, all other fields empty, Error: "service not found"). Return 200.
3. Call `lifecycle.Start(r.Context(), name, s.lc, func(msg string) { log.Printf("start: %s", msg) })`.
4. If error: query the DB again for current state, render `service-row-error` partial with the error message. Return 200.
5. If success: query DB for updated row (status should now be `running`). Render `service-row` partial. Return 200.

**Handler: `handleServiceStop`**

1. Extract `name := r.PathValue("name")`.
2. Look up the service row in DB. If not found: render `service-row-error` partial. Return 200.
3. Call `lifecycle.Stop(r.Context(), name, s.lc, func(msg string) { log.Printf("stop: %s", msg) })`.
4. If error: query DB, render `service-row-error` partial with the error message. Return 200.
5. If success: query DB for updated row (status should now be `stopped`). Render `service-row` partial. Return 200.

**Partials set extension:**

The `partials` template set (currently holds `install-preview` and `install-error`) must also include `service-row` and `service-row-error`. Update the `template.ParseFS` call in `New` to include `templates/service-row.html`.

**New struct:**

```go
type serviceRowError struct {
    Name      string
    Subdomain string
    Image     string
    Status    string
    Error     string
}
```

**Update `main.go`:**

Construct `lifecycle.Deps` in the `"serve"` case and pass it to `server.New`. The `incusClient` already satisfies `lifecycle.IncusClient` (it has a `State` method from F-008). The `caddyClient` already satisfies `lifecycle.CaddyClient`. No new client construction needed.

**Files to modify:**
- `internal/server/server.go`
- `cmd/bases/main.go`

---

### T-004 — Verification gate

Run on bases-dev:

```
go build ./...
go vet ./...
go test ./...
```

All three must exit 0. Total test count: 41 (29 existing + 12 new). No regressions.

**Manual browser smoke check (required — this gate does not pass on `go test` alone):**

1. Navigate to `https://bases.fismen.no/services`. marki should be listed.
2. If marki is running: click "Stop." Verify: button immediately dims (opacity 0.5, cursor not-allowed). After ~2 seconds, row updates to show `stopped` and a "Start" button.
3. Click "Start." Verify: button immediately dims. After ~60 seconds (container boot), row updates to show `running` and a "Stop" button.
4. Trigger an error state: if possible, stop the real Incus container manually before clicking "Start" via the UI — or stop then immediately click "Stop" on an already-stopped service. Verify: error message appears inline in the row; original button is still present for retry.

All four visible states must be observed before this gate passes: (a) loading state (button dimmed), (b) success state (row updated), (c) error state (inline error with retry button), (d) correct button shown for each service status.

---

## Verification gates summary

| Gate | Command / Action | Expected |
|------|-----------------|----------|
| Build | `go build ./...` | exit 0 |
| Vet | `go vet ./...` | exit 0 |
| Unit tests | `go test ./...` | exit 0, 41 tests pass |
| Browser: loading state | Click Start or Stop | Button dims immediately (opacity 0.5) |
| Browser: success state | After Start/Stop completes | Row updates with new status and correct button |
| Browser: error state | Trigger an error | Inline error in row; action button still present |
| Browser: correct buttons | View services list | Running service shows Stop only; stopped shows Start only |

---

## Open questions

None. All design decisions resolved above.

- **Upgrade:** Explicitly deferred from F-012. No upgrade button in this feature. A follow-on feature will be written when upgrade-via-UI is prioritised.
- **Start duration UX:** Synchronous handler, same as F-011. Browser appears to hang for up to 60s. By design in v0.1. Loading state (button dimmed) is the only feedback.
- **Error recovery:** Error partial keeps the action button visible. Operator can retry without refreshing.
- **Route pattern:** `POST /services/{name}/start` — uses Go 1.22 `http.ServeMux` path value extraction (`r.PathValue("name")`). Verify Go 1.22+ is in use (it is: Go 1.24.1 per CLAUDE.md).
