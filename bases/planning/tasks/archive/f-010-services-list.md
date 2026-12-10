# F-010 — Service list view

> Managed by the PM agent. Do not edit directly.

**Status:** In Progress
**Feature entry:** planning/features.md § F-010
**Spec ref:** §2, §5.4

---

## Scope recap

- `GET /services` renders a page listing all rows from the `services` table.
- Columns shown: name, subdomain (as a clickable `https://` link), image, status.
- Status is read from the DB field — no live Incus query in this feature.
- Empty state: a friendly message when no services are installed.
- The Services nav link in `base.html` is updated from `href="#todo"` to `href="/services"`.
- No install form, no lifecycle controls, no per-service detail page.

## DB schema reminder

```
services (
    name        TEXT PRIMARY KEY,
    subdomain   TEXT NOT NULL UNIQUE,   -- full hostname, e.g. "marki.bases.fismen.no"
    source_path TEXT NOT NULL,
    image       TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'installed'
)
```

---

## Design decisions (resolved in PM session 2026-03-18)

1. **Route:** `GET /services`. The home route (`GET /`) remains unchanged ("bases is running."). F-010 does not make `/services` the home view — that decision is deferred.
2. **Status source:** DB field only. No live Incus query. Status reflects the last known state written by install, start, stop, or destroy.
3. **Template:** New file `internal/server/templates/services.html`, defining `{{ define "content" }}`. Rendered into base.html via `ExecuteTemplate`.
4. **Data passed to template:** A `[]ServiceRow` slice (name, subdomain, image, status). Empty slice triggers the empty-state branch.
5. **Subdomain link:** Rendered as `<a href="https://{{.Subdomain}}">{{.Subdomain}}</a>`. The DB stores the full hostname; no domain concatenation needed.
6. **HTML structure:** `<table>` with `<thead>` / `<tbody>`. Semantic — no `<div>` grid for tabular data. CSS additions use existing CSS variables only; no new inline styles.
7. **Nav link update:** `base.html` line `<a href="#todo">Services</a>` → `<a href="/services">Services</a>`. The Install link stays `#todo` (wired in F-011).
8. **Existing tests:** The 11 existing `server_test.go` tests must continue to pass. `TestRoot_NavLinks` checks `count >= 2` — this remains satisfied regardless of href values.
9. **No HTMX polling in F-010.** Status is a static render. HTMX live-update of status is F-012 territory.
10. **Handler location:** Inline in `internal/server/server.go` `routes()`, consistent with the existing GET / handler pattern. No new file needed.

---

## Test discussion

All tests use `httptest.NewRecorder`. No bases-dev required.

**T-001: tests (write first)**

File: `internal/server/server_test.go` (add to existing file).

Cases:

| Test name | Setup | What it checks |
|---|---|---|
| `TestServices_Status200` | empty DB | `GET /services` returns 200 |
| `TestServices_ContentType` | empty DB | Content-Type contains `text/html` |
| `TestServices_EmptyState` | empty DB | Body contains the empty-state message (exact string TBD by developer, must be present in template) |
| `TestServices_WithService_NamePresent` | 1 row inserted | Body contains the service name |
| `TestServices_WithService_SubdomainLink` | 1 row inserted | Body contains `https://` + subdomain |
| `TestServices_WithService_ImagePresent` | 1 row inserted | Body contains the image string |
| `TestServices_WithService_StatusPresent` | 1 row inserted | Body contains the status string |
| `TestServices_NavLink_Services` | empty DB | `GET /` body contains `href="/services"` (nav link wired) |

**Notes on test setup:**
- The existing `newTestServer` helper opens an in-memory DB (migrations run). Tests that need a row use `db.Exec` to insert directly before calling the handler.
- The `newTestServer` helper returns an `http.Handler`. Tests that need direct DB access need to either: (a) inline a new helper that returns both `(*server.Server, *sql.DB)`, or (b) add a `DB()` accessor to `Server`. Decision for the implementer: option (a) is simpler — duplicate the two-liner in the tests that need it, extracting a `newTestServerWithDB` helper. Do not add a `DB()` method to Server just for tests.
- The empty-state string is whatever the developer writes in the template. The test just checks `strings.Contains`. The developer chooses the string and writes the test to match it.

**Total new tests: 8.** Combined with the 11 existing tests = 19 total. All must pass.

---

## Tasks

### T-001 — Write tests

**Before any implementation.**

Add 8 new test functions to `internal/server/server_test.go`:

1. `TestServices_Status200` — empty DB, expect 200.
2. `TestServices_ContentType` — empty DB, expect Content-Type with `text/html`.
3. `TestServices_EmptyState` — empty DB, expect the empty-state message string in the body. (Write a placeholder string first; the implementation must use the same string.)
4. `TestServices_WithService_NamePresent` — insert one row, expect name in body.
5. `TestServices_WithService_SubdomainLink` — insert one row, expect `https://` + subdomain in body.
6. `TestServices_WithService_ImagePresent` — insert one row, expect image in body.
7. `TestServices_WithService_StatusPresent` — insert one row, expect status in body.
8. `TestServices_NavLink_Services` — `GET /`, expect `href="/services"` in body.

Add a `newTestServerWithDB(t)` helper that returns `(http.Handler, *sql.DB)` for tests that need to insert rows. Tests that do not need DB access continue to use `newTestServer`.

Run `go test ./internal/server/` — T-001 through T-007 must fail (handler not yet implemented); T-008 (`TestServices_NavLink_Services`) must fail too (nav link still `#todo`). T-001 through T-007 may also fail with "no route" (404) which is acceptable at this stage. All 11 existing tests must continue to pass.

**Acceptance:** `go test ./internal/server/` output shows 8 new FAILs, 11 existing PASSes.

---

### T-002 — Template and nav link

**After T-001.**

1. Create `internal/server/templates/services.html`:
   - `{{ define "content" }}`
   - `<h1>Services</h1>`
   - If services slice is empty: render a friendly empty-state paragraph (e.g. "No services installed yet."). The exact wording must match whatever string T-001 tests for.
   - If services slice is non-empty: render a `<table>` with columns: Name, Subdomain, Image, Status. Each row renders the service fields. Subdomain is an `<a href="https://{{.Subdomain}}">{{.Subdomain}}</a>`.
   - Use `{{ if .Services }}` / `{{ else }}` / `{{ end }}` pattern over the slice. The template data struct field is named `Services`.
   - `{{ end }}` closes the content define.
   - CSS: add rules for `table`, `th`, `td` to `internal/server/static/style.css` using existing CSS variables (`--color-border`, `--color-text`, `--color-muted`). No inline styles. Keep it minimal — border-collapse, padding, alignment.

2. Update `internal/server/templates/base.html`:
   - Change `<a href="#todo">Services</a>` → `<a href="/services">Services</a>`.
   - Install link stays `<a href="#todo">Install</a>`.

**Acceptance:** Template and CSS files written. Nav link updated.

---

### T-003 — Handler and route

**After T-002.**

In `internal/server/server.go`:

1. Define a data struct (unexported) for the template:
   ```go
   type serviceRow struct {
       Name      string
       Subdomain string
       Image     string
       Status    string
   }

   type servicesData struct {
       Services []serviceRow
   }
   ```

2. Add `GET /services` to `routes()`:
   ```go
   s.mux.HandleFunc("GET /services", s.handleServices)
   ```

3. Implement `func (s *Server) handleServices(w http.ResponseWriter, r *http.Request)`:
   - Query: `SELECT name, subdomain, image, status FROM services ORDER BY name`.
   - Scan rows into `[]serviceRow`.
   - On query error: `http.Error(w, "internal error", http.StatusInternalServerError)`.
   - Set `Content-Type: text/html; charset=utf-8`.
   - Execute `s.tmpl.ExecuteTemplate(w, "base.html", servicesData{Services: rows})`.
   - On template error: log to stderr (template may have already written partial response — do not call `http.Error` after writing).

**Acceptance:** Handler implemented and wired.

---

### T-004 — Verification gate

**After T-003.**

Run on bases-dev:

```
go build ./...
go vet ./...
go test ./...
```

All must exit 0. All 19 tests (11 existing + 8 new) must pass.

Additionally, manually verify on bases-dev: start bases, navigate to `/services` in a browser — services list renders correctly (or empty state if no services are installed).

**Acceptance:** All three commands exit 0. No regressions. 19 tests pass.
