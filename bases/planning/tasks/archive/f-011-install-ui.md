# F-011 — Install via UI

> Managed by the PM agent. Do not edit directly.

**Status:** In Progress
**Spec ref:** §5 (Installation flow)
**Created:** 2026-03-18

---

## Design decisions

### Flow

Three HTTP interactions, all HTMX-driven:

1. `GET /install` — full-page render (base.html + install.html content block). Shows a form with a single `source` text input (local path to a directory containing a Basefile) and a "Preview" submit button.

2. `POST /install/preview` — HTMX partial. Reads the Basefile from the submitted path. On success: returns a confirmation fragment containing the proposed subdomain pre-filled in an editable text input, plus a "Install" submit button that POSTs to `/install/run`. On error (bad path, Basefile parse failure): returns an error fragment showing the message inline.

3. `POST /install/run` — HTMX partial. Runs `install.Run` synchronously in the handler. On success: returns an HTMX redirect (`HX-Redirect: /services`) so the browser navigates to the service list. On error: returns an error fragment showing the message inline.

The preview step is the confirmation step — it shows the operator the proposed subdomain and lets them edit it before committing. No separate "are you sure?" dialog.

### Progress during install

**Chosen: synchronous handler (simplest).**

`POST /install/run` calls `install.Run` directly in the HTTP handler and blocks until it returns. The browser (via HTMX) holds the request open. On success, HTMX redirects to `/services`. On error, the error is shown inline.

Why synchronous over fire-and-forget: (a) fire-and-forget requires goroutines, a status-polling endpoint, and a way to surface errors after the fact — significant complexity for v0.1; (b) in tests, the mock deps return instantly so the handler completes in milliseconds; (c) HTMX handles long requests fine — it shows a loading state automatically via `htmx-request` class; (d) in production the install takes 1-2 minutes in the browser, which is acceptable for an operator-only UI.

**Operator note:** The browser will appear to hang for 1-2 minutes while the install runs. This is by design in v0.1. Do not close the tab. A loading indicator is rendered automatically by HTMX during the request.

### Error display

Errors are rendered inline in the HTMX partial as a `<div class="error">` element. The partial replaces the current HTMX target with the error content. Both preview errors and install errors are handled this way.

### Subdomain input

The preview partial renders `<input type="text" name="subdomain" value="<name>.<domain>">`. The operator may edit the value before clicking Install. The edited value is submitted as a form field to `POST /install/run`. The server performs uniqueness validation inside `install.Run`.

### Source input

The source field accepts a local filesystem path only (matching the existing CLI behaviour). No URL / git clone support in this feature (consistent with "what it is not" in features.md).

### Server deps

The `Server` struct gains three fields: `incus install.IncusClient`, `caddy install.CaddyClient`, `installCfg install.Config`. The `server.New` function gains corresponding parameters. `main.go` constructs the real Incus and Caddy clients and passes them through. Tests pass mock implementations.

### Nav link

`base.html` Install nav link updated from `href="#todo"` to `href="/install"`.

### HTMX target

The install form and all preview/run partials share a single `<div id="install-region">` target. The form POSTs with `hx-post` and `hx-target="#install-region"`. The preview partial includes the run form with the same target. This means the form, preview, and error states all swap into the same region.

---

## Test discussion

All tests use `httptest.NewRecorder` in `internal/server/server_test.go`. No bases-dev required. Mocks for `install.IncusClient` and `install.CaddyClient` are defined in the test file. The in-memory SQLite DB (already used by existing tests) covers the DB dependency.

**Helper additions:**

- `mockIncus` struct implementing `install.IncusClient` — all methods succeed (return nil / empty strings / zero / nil). An `errOn` field allows a named method to return an error for error-case tests.
- `mockCaddy` struct implementing `install.CaddyClient` — same pattern.
- `newTestInstallServer(t)` — constructs a `Server` with in-memory DB, `mockIncus`, `mockCaddy`, and a test `install.Config` (`DataBase: t.TempDir()`, `Domain: "bases.test"`).
- `post(t, h, path, body)` — helper analogous to existing `get()`, sends a `POST` with `application/x-www-form-urlencoded` body.

**Test cases (10 new tests, 29 total):**

| # | Name | What it checks |
|---|------|----------------|
| T-I-01 | `TestInstall_Status200` | `GET /install` returns 200 |
| T-I-02 | `TestInstall_ContentType` | `GET /install` Content-Type contains `text/html` |
| T-I-03 | `TestInstall_FormPresent` | `GET /install` body contains `<form` and `name="source"` |
| T-I-04 | `TestInstall_NavLink` | `GET /` body contains `href="/install"` (nav link wired) |
| T-I-05 | `TestInstallPreview_BadPath` | `POST /install/preview` with a nonexistent path returns 200 with error text in body (not a 500) |
| T-I-06 | `TestInstallPreview_GoodPath` | `POST /install/preview` with a valid Basefile path returns 200 with `subdomain` input and the default subdomain value pre-filled |
| T-I-07 | `TestInstallPreview_GoodPath_SubdomainDefault` | Body contains `marki.bases.test` as the pre-filled subdomain |
| T-I-08 | `TestInstallRun_Success` | `POST /install/run` with valid source + subdomain returns HX-Redirect header pointing to `/services` |
| T-I-09 | `TestInstallRun_BadBasefile` | `POST /install/run` with nonexistent source returns 200 with error text (Basefile not found) |
| T-I-10 | `TestInstallRun_InstallError` | `POST /install/run` with a mock Incus that returns an error on Create returns 200 with error text |

**Test Basefile:** Tests T-I-06, T-I-07, T-I-08 need a valid Basefile on disk. Use `t.TempDir()` to create a temp directory, write a minimal `Basefile` into it, and pass that path in the POST body. This keeps tests self-contained with no external filesystem dependency.

**Mock Basefile content for tests:**
```yaml
name: marki
image: ubuntu:24.04
port: 3000
auth: none
tasks:
  install: echo installed
  start: echo started
```

No marki source path required — the minimal Basefile is written by the test itself.

---

## Tasks

### T-001 — Write tests (test-first)

Write the 10 new test cases listed above in `internal/server/server_test.go`.

Add `mockIncus`, `mockCaddy`, and `newTestInstallServer` helpers. Add `post` helper for POST requests.

All 10 tests must fail (or produce compile errors) before implementation begins — this is the expected state after T-001.

Do not implement any handlers, templates, or struct changes in this task. Test-first.

**Files to modify:** `internal/server/server_test.go`

**Verification:** `go test ./internal/server/` fails (compile error or test failures) due to missing `Server.New` signature or missing routes — this is correct and expected.

---

### T-002b — Fix missing htmx-request loading state (bug fix, authorized)

**Classification:** Omission within F-011's scope. Not a new feature.

**Background:** The F-011 design decision (§ Progress during install) stated "A loading indicator is rendered automatically by HTMX during the request." HTMX does add the `htmx-request` class to the triggering element during a request, but this is only visible if CSS styles it. T-002 added the `.error` CSS rule but did not add a `button.htmx-request` rule. The design assumption was therefore not fulfilled, leaving the Install button appearing completely unresponsive for 1-2 minutes.

**Authorized fix (no full PM session required — CSS/template tweak within F-011 scope):**

1. In `internal/server/static/style.css`, add after the `button:hover` rule:
   ```css
   button.htmx-request {
     opacity: 0.5;
     cursor: not-allowed;
   }
   ```

2. In `internal/server/templates/install-preview.html`, add `hx-disabled-elt="this"` to the Install submit button. This is a standard HTMX attribute (no new JS required) that sets `disabled` on the button during the request, preventing double-submission and providing a second visual cue alongside the CSS opacity change.
   ```html
   <button type="submit" hx-disabled-elt="this">Install</button>
   ```

**Button text change decision:** The question of changing button text to "Installing..." during the request is assessed as follows: CSS `content` replacement does not work on `<button>` elements reliably across browsers. A proper text swap would require an additional `<span>` inside the button or a JS snippet — both are out of scope for this CSS/template fix. The `opacity: 0.5` + `cursor: not-allowed` + `disabled` attribute combination is sufficient to communicate that the action is in progress. Text change is deferred; it can be revisited in F-012 (Lifecycle controls) where the same pattern applies and a shared approach makes more sense.

**No new tests required.** The existing T-I-08 test (`TestInstallRun_Success`) covers the happy path. The CSS change has no server-side observable effect in httptest tests. The `hx-disabled-elt` attribute is a static HTML attribute that HTMX handles client-side — no handler change needed.

**Verification:** `go build ./...`, `go vet ./...`, `go test ./...` must still exit 0 after this change. Visual check in browser: Install button visibly dims and becomes unclickable immediately after clicking.

---

### T-002 — Write install.html template and update base.html

Write `internal/server/templates/install.html` defining `{{ define "content" }}` for the install page.

Content:
- `<h1>Install service</h1>`
- A `<form>` with:
  - `<label>` + `<input type="text" name="source" placeholder="e.g. /home/arne/source/myapp">` for the local path
  - `hx-post="/install/preview"`, `hx-target="#install-region"`, `hx-swap="innerHTML"`
  - Submit button: "Preview"
- A `<div id="install-region"></div>` — the HTMX swap target for preview and run partials

Write `internal/server/templates/install-preview.html` defining `{{ define "install-preview" }}`.

Content: rendered when `POST /install/preview` succeeds.
- Shows: "Service: `{{ .Name }}`" and "Image: `{{ .Image }}`"
- Editable subdomain input: `<input type="text" name="subdomain" value="{{ .Subdomain }}">`
- A `<form>` with a hidden `<input type="hidden" name="source" value="{{ .SourcePath }}">` and the subdomain input, posting to `/install/run` via `hx-post`, targeting `#install-region`
- Submit button: "Install"

Write `internal/server/templates/install-error.html` defining `{{ define "install-error" }}`.

Content:
- `<div class="error">{{ .Error }}</div>`
- A link or button to try again: `<a href="/install">Start over</a>`

Update `internal/server/templates/base.html`: change `href="#todo"` on the Install nav link to `href="/install"`.

Add `.error` CSS rule to `internal/server/static/style.css` (red or warning-tone text, no inline styles).

**Files to modify/create:**
- `internal/server/templates/install.html` (new)
- `internal/server/templates/install-preview.html` (new)
- `internal/server/templates/install-error.html` (new)
- `internal/server/templates/base.html` (update nav link)
- `internal/server/static/style.css` (add `.error` rule)

---

### T-003 — Update Server struct and New() signature; add routes and handlers

**Server struct changes:**

Add to `Server` struct in `internal/server/server.go`:
```go
incus      install.IncusClient
caddy      install.CaddyClient
installCfg install.Config
```

Update `server.New(db *sql.DB, cfg *config.Config)` to `server.New(db *sql.DB, cfg *config.Config, incus install.IncusClient, caddy install.CaddyClient, installCfg install.Config)`. Store the new fields.

**Routes to add** (in `routes()`):
- `GET /install` → `s.handleInstall`
- `POST /install/preview` → `s.handleInstallPreview`
- `POST /install/run` → `s.handleInstallRun`

**Handler: `handleInstall`**

Renders `base.html` with the `install.html` content block. No data needed. Sets Content-Type.

**Handler: `handleInstallPreview`**

1. Read `source` from the form POST body (`r.FormValue("source")`).
2. Call `basefile.Parse(source)`.
3. On error: render `install-error` partial with the error message.
4. On success: compute default subdomain `bf.Name + "." + s.cfg.Domain`. Render `install-preview` partial with `Name`, `Image`, `Subdomain`, `SourcePath`.

This handler renders a **partial** (not the full page via `base.html`). It executes the named template `install-preview` or `install-error` directly (no wrapping in base.html), because HTMX swaps only the target region.

**Handler: `handleInstallRun`**

1. Read `source` and `subdomain` from the form POST body.
2. Call `basefile.Parse(source)`. On error: render `install-error`.
3. Build `install.Deps{Incus: s.incus, Caddy: s.caddy, DB: s.db}`.
4. Call `install.Run(r.Context(), bf, source, subdomain, s.installCfg, deps, func(msg string) { log.Printf("install: %s", msg) })`.
5. On error: render `install-error` with the error message.
6. On success: set `HX-Redirect: /services` header and return 200 with empty body.

**Update `main.go`:**

In the `"serve"` case, construct `incusClient` and `caddyClient` before calling `server.New`, and pass them along with `install.Config`. Update the `server.New` call to pass all five arguments.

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

All three must exit 0. Total test count: 29 (19 existing + 10 new). No regressions.

Manual smoke check (optional, not a gate): navigate to `https://bases.fismen.no/install` in a browser, submit the marki path, confirm the subdomain, observe the redirect to `/services` with marki listed.

---

## Verification gates summary

| Gate | Command | Expected |
|------|---------|----------|
| Build | `go build ./...` | exit 0 |
| Vet | `go vet ./...` | exit 0 |
| Unit tests | `go test ./...` | exit 0, 29 tests pass |
