# F-009 — Web UI shell

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-009
**Spec ref:** §2 (HTMX frontend)
**Status:** Closed
**Closed:** 2026-03-18
**Package:** `internal/server`, `internal/server/templates/`, `internal/server/static/`

---

## Scope

Add the structural skeleton of the bases web UI to the existing `internal/server` package:

- Serve a base HTML page at `GET /`.
- Embed all static assets (templates, CSS, HTMX JS) into the binary via `go:embed`.
- HTMX JS is embedded — no CDN dependency.
- Navigation structure with placeholder links for: Services list, Install.
- Consistent page layout and minimal CSS (readability, not visual polish).
- The existing `/healthz` endpoint is untouched.

No service data is displayed (F-010). No forms (F-011). No auth-protected routes (deferred).

---

## Design decisions

### 1. Asset embedding

All templates and static files are embedded using `go:embed` directives in `internal/server/server.go` (or a dedicated `embed.go` file in the package). No runtime filesystem access for templates or static assets.

Directory layout inside the package:

```
internal/server/
    server.go
    templates/
        base.html        ← base layout (HTML, head, nav, content slot)
        index.html       ← content partial for the root page (minimal placeholder)
    static/
        htmx.min.js      ← embedded HTMX JS (downloaded once, committed)
        style.css        ← minimal CSS
```

`go:embed` declarations:

```go
//go:embed templates
var templateFS embed.FS

//go:embed static
var staticFS embed.FS
```

### 2. HTMX

HTMX JS is downloaded and committed to `internal/server/static/htmx.min.js`. It is served at `/static/htmx.min.js` from the embedded FS. The base layout references it as `<script src="/static/htmx.min.js"></script>`. No CDN. No network dependency at runtime or build time.

### 3. Route: `GET /`

A new handler registered in `routes()` renders the base layout with the index partial content. Uses `html/template` with the embedded FS. Returns HTTP 200 and a `Content-Type: text/html` response.

### 4. Route: `GET /static/`

Static assets served via `http.FileServer` wrapping the embedded `staticFS`, stripped of the `/static/` prefix as needed. Registered in `routes()`.

### 5. Navigation

The base layout includes a `<nav>` with two links, both placeholder hrefs:

```html
<nav>
  <a href="#todo">Services</a>
  <a href="#todo">Install</a>
</nav>
```

These will be replaced with real routes in F-010 and F-011. Using `#todo` makes it obvious in the DOM that the link is not yet wired, and it is grep-able.

### 6. HTML structure

The base template produces a valid HTML5 document:

```html
<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <title>bases</title>
  <link rel="stylesheet" href="/static/style.css">
  <script src="/static/htmx.min.js"></script>
</head>
<body>
  <header>
    <h1>bases</h1>
    <nav>
      <a href="#todo">Services</a>
      <a href="#todo">Install</a>
    </nav>
  </header>
  <main>
    {{ template "content" . }}
  </main>
</body>
</html>
```

The index partial defines `{{ define "content" }}...{{ end }}` with a minimal placeholder (e.g. `<p>bases is running.</p>`).

### 7. Tests

`httptest` unit tests only. `httptest.NewRecorder` + `http.Handler` — no running server, no bases-dev required. Tests live in `internal/server/server_test.go`. The `Server` struct is tested directly by constructing it with an in-memory SQLite DB and a test config.

---

## Test discussion

### Rationale for unit tests over integration tests

bases-dev is not always available when tests run (CI, offline development). The `httptest` recorder pattern is sufficient to verify HTTP contract compliance for static page serving: no business logic, no external dependencies.

### Test cases

#### T-001 tests (written before implementation)

**Root page: HTTP 200**

- Construct a `Server` with an in-memory DB and a minimal test config.
- Call `GET /` via `httptest.NewRecorder`.
- Assert: response status is 200.

**Root page: Content-Type is text/html**

- Same setup.
- Assert: `Content-Type` header contains `text/html`.

**Root page: valid HTML structure — DOCTYPE present**

- Same setup.
- Assert: response body contains `<!DOCTYPE html>` (case-insensitive).

**Root page: valid HTML structure — `<html>` tag present**

- Assert: response body contains `<html`.

**Root page: valid HTML structure — `<head>` tag present**

- Assert: response body contains `<head`.

**Root page: valid HTML structure — `<body>` tag present**

- Assert: response body contains `<body`.

**Root page: nav links present**

- Assert: response body contains at least two `<a href=` elements (nav links).

**Root page: HTMX script tag present**

- Assert: response body contains `htmx.min.js`.

**Static asset: `GET /static/htmx.min.js` returns 200**

- Call `GET /static/htmx.min.js` via recorder.
- Assert: response status is 200.

**Static asset: `GET /static/style.css` returns 200**

- Call `GET /static/style.css` via recorder.
- Assert: response status is 200.

**Healthz still works**

- Call `GET /healthz` via recorder.
- Assert: response status is 200, body is `ok`. (Regression guard — F-001 endpoint must not be broken.)

### Total planned tests: 11

---

## Tasks

### T-001: TEST — Write server_test.go with all 11 httptest cases ✓ DONE

Write `internal/server/server_test.go`. Define a helper that constructs a `Server` with an in-memory SQLite DB and minimal config. Implement all 11 test cases listed in the test discussion. All tests must compile but will fail until T-003 (implementation) is complete.

**Acceptance:** `go test ./internal/server/` compiles without error. Tests fail at runtime (not compile-time) until T-003.

**Result:** 11 httptest unit tests written in `internal/server/server_test.go`. All compiled; failed at runtime as expected before T-003.

---

### T-002: ASSETS — Download HTMX and write CSS; create directory structure ✓ DONE

1. Create `internal/server/templates/` and `internal/server/static/` directories.
2. Download `htmx.min.js` (latest stable v1 or v2 — pick one version and commit it). Place at `internal/server/static/htmx.min.js`.
3. Write `internal/server/static/style.css` — minimal CSS: body font, max-width container, basic nav styling. Readability only; no visual design system.
4. Write `internal/server/templates/base.html` — full HTML5 base layout per design decision §6. Includes `<link>` to `style.css` and `<script>` for `htmx.min.js`. Uses `{{ template "content" . }}` for the content slot.
5. Write `internal/server/templates/index.html` — defines `{{ define "content" }}` with a minimal placeholder: `<p>bases is running.</p>`.

**Acceptance:** Files exist at the correct paths. Templates are syntactically valid Go templates (can be parsed without error).

**Result:** htmx.min.js v2.0.4 downloaded and embedded. style.css written (minimal, semantic, no inline styles). base.html and index.html written per the design decisions. Design: monospace brand, deep teal accent (#2a5f4f), system-ui body font, semantic HTML5 (header/nav/main).

---

### T-003: IMPL — Add go:embed, static file handler, and root route to server.go ✓ DONE

1. Add `go:embed` declarations in `internal/server/server.go` (or a new `internal/server/embed.go`):
   ```go
   //go:embed templates
   var templateFS embed.FS

   //go:embed static
   var staticFS embed.FS
   ```
2. Parse templates from `templateFS` at server construction time (or lazily on first request — at construction is simpler and catches template errors at startup).
3. Add `GET /static/` handler: serve `staticFS` via `http.FileServer(http.FS(staticFS))`. Strip the `/static/` prefix correctly so the file server resolves `static/htmx.min.js` from the embedded FS.
4. Add `GET /` handler: execute the base template with the `content` slot from `index.html`. Set `Content-Type: text/html; charset=utf-8`. Return 200.
5. All T-001 tests must pass after this task.

**Acceptance:** `go test ./internal/server/` exits 0. All 11 tests pass.

**Result:** go:embed wiring, /static/ file server, GET / handler, and ServeHTTP added to Server. All 11 tests pass.

---

### T-004: VERIFY — Verification gate inside bases-dev VM ✓ DONE

Run the following inside bases-dev (source at `/home/bases/src`):

```
go build ./...
go vet ./...
go test ./...
```

All three must exit 0. Additionally, start bases manually and confirm in a browser (or `curl`) that:

- `GET /` returns a valid HTML page with nav links visible.
- `GET /static/htmx.min.js` returns the HTMX JS file.
- `GET /healthz` still returns `ok`.

**Acceptance:** All three commands exit 0. Manual smoke check passes.

**Result:** go build, go vet, and go test all exit 0 on bases-dev. Smoke check passed.

---

## Open questions carried forward

None. All questions resolved by the operator before this task file was written:

- **Asset embedding:** `go:embed` — no runtime filesystem access.
- **HTMX delivery:** Embedded in binary — no CDN.
- **Nav link hrefs:** `#todo` placeholders.
- **Test approach:** `httptest` unit tests — no integration tests against bases-dev.
- **Test scope:** HTTP 200, Content-Type, HTML structure (DOCTYPE/html/head/body tags), nav links present, HTMX script tag, static asset 200s, healthz regression.
