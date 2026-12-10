# Services & Install Redesign — Design Spec

## Goal

Port `services.html`, `service-row.html`, `install.html`, and the install flow partials to use the bases design system. Remove Install from the nav, add a Settings placeholder. Implement a streaming install progress UI.

## Scope

- `hosty-design/bases.css` — add install-specific CSS classes
- `scripts/sync-design.sh` — sync updated CSS into bases
- `base.html` — update nav (Services · Users · Settings)
- `services.html` + `service-row.html` — apply design system classes
- `install.html`, `install-preview.html`, `install-stale.html`, `install-error.html` — apply design system classes
- New `install-progress.html` partial — in-progress streaming UI
- New `GET /install/progress/{id}` endpoint — polling endpoint for install log
- New `GET /settings` route + `settings.html` stub
- `server.go` — `servicesData` counts, async install, in-memory progress store

---

## Section 1: Nav

`base.html` nav changes from `Services · Install · Users` to `Services · Users · Settings`.

- `Services` → `/services`
- `Users` → `/users`
- `Settings` → `/settings`

`GET /settings` serves a stub page: page header with title "Settings" and subtitle "Coming soon."

---

## Section 2: Services Page

### `services.html`

```html
{{ define "content" }}
<div class="page-header">
  <div>
    <h1 class="page-title">Services</h1>
    <p class="page-subtitle">{{ .Total }} services · {{ .Running }} running</p>
  </div>
  <a href="/install" class="btn btn--primary">Install service</a>
</div>

{{ if .Services }}
<div class="table-wrap">
  <table>
    <thead>
      <tr>
        <th scope="col">Name</th>
        <th scope="col">Subdomain</th>
        <th scope="col">Image</th>
        <th scope="col">Status</th>
        <th scope="col">Controls</th>
      </tr>
    </thead>
    <tbody>
      {{ range .Services }}
      {{ template "service-row" . }}
      {{ end }}
    </tbody>
  </table>
</div>
{{ else }}
<p>No services installed yet.</p>
{{ end }}
{{ end }}
```

### `service-row.html`

The same `service-row.html` file is parsed into both `pages["services"]` (via `parsePage("services", "service-row")`) and `partials` (via `template.ParseFS`). No duplicate file is needed — Go's `html/template` allows the same file to be parsed into separate `*template.Template` instances.

Status badge mapping:
- `"running"` → `badge--running` / Stop button (`.btn--secondary`)
- `"stopped"` → `badge--stopped` / Start button (`.btn--primary`)
- `"error"` → `badge--error` / Start button (`.btn--primary`)
- `"starting"` → `badge--starting` / Stop button disabled

All rows render Logs (`.btn--ghost`, non-functional) and Destroy (`.btn--danger`, non-functional) for admins.

```html
{{ define "service-row" }}
<tr id="service-row-{{ .Name }}">
  <td class="cell-name">{{ .Name }}</td>
  <td class="cell-url"><a href="https://{{ .Subdomain }}" target="_blank">{{ .Subdomain }}</a></td>
  <td class="cell-mono">{{ .Image }}</td>
  <td>
    {{ if eq .Status "running" }}
    <span class="badge badge--running"><span class="badge-dot" aria-hidden="true"></span>Running</span>
    {{ else if eq .Status "starting" }}
    <span class="badge badge--starting"><span class="badge-dot" aria-hidden="true"></span>Starting</span>
    {{ else if eq .Status "error" }}
    <span class="badge badge--error"><span class="badge-dot" aria-hidden="true"></span>Error</span>
    {{ else }}
    <span class="badge badge--stopped"><span class="badge-dot" aria-hidden="true"></span>Stopped</span>
    {{ end }}
  </td>
  <td class="cell-actions">
    {{ if .IsAdmin }}
    {{ if eq .Status "running" }}
    <button class="btn btn--secondary btn--sm" hx-post="/services/{{ .Name }}/stop" hx-target="#service-row-{{ .Name }}" hx-swap="outerHTML" hx-disabled-elt="this">Stop</button>
    {{ else if eq .Status "starting" }}
    <button class="btn btn--secondary btn--sm" disabled>Stop</button>
    {{ else }}
    <button class="btn btn--primary btn--sm" hx-post="/services/{{ .Name }}/start" hx-target="#service-row-{{ .Name }}" hx-swap="outerHTML" hx-disabled-elt="this">Start</button>
    {{ end }}
    <button class="btn btn--ghost btn--sm">Logs</button>
    <button class="btn btn--danger btn--sm">Destroy</button>
    {{ end }}
  </td>
</tr>
{{ end }}
```

The `service-row-error` template (`serviceRowError` data type — adds `Error string` field) uses the same badge/button logic. The error message appears as an inline `.notice.notice--error` above the action buttons, inside the actions cell:

```html
{{ define "service-row-error" }}
<tr id="service-row-{{ .Name }}">
  <td class="cell-name">{{ .Name }}</td>
  <td class="cell-url">{{ .Subdomain }}</td>
  <td class="cell-mono">{{ .Image }}</td>
  <td>
    {{ if eq .Status "running" }}
    <span class="badge badge--running"><span class="badge-dot" aria-hidden="true"></span>Running</span>
    {{ else if eq .Status "starting" }}
    <span class="badge badge--starting"><span class="badge-dot" aria-hidden="true"></span>Starting</span>
    {{ else if eq .Status "error" }}
    <span class="badge badge--error"><span class="badge-dot" aria-hidden="true"></span>Error</span>
    {{ else }}
    <span class="badge badge--stopped"><span class="badge-dot" aria-hidden="true"></span>Stopped</span>
    {{ end }}
  </td>
  <td class="cell-actions">
    <span class="notice notice--error" style="display:inline-block;margin-bottom:var(--sp-2)">{{ .Error }}</span>
    {{ if .IsAdmin }}
    {{ if eq .Status "running" }}
    <button class="btn btn--secondary btn--sm" hx-post="/services/{{ .Name }}/stop" hx-target="#service-row-{{ .Name }}" hx-swap="outerHTML" hx-disabled-elt="this">Stop</button>
    {{ else if eq .Status "starting" }}
    <button class="btn btn--secondary btn--sm" disabled>Stop</button>
    {{ else }}
    <button class="btn btn--primary btn--sm" hx-post="/services/{{ .Name }}/start" hx-target="#service-row-{{ .Name }}" hx-swap="outerHTML" hx-disabled-elt="this">Start</button>
    {{ end }}
    <button class="btn btn--ghost btn--sm">Logs</button>
    <button class="btn btn--danger btn--sm">Destroy</button>
    {{ end }}
  </td>
</tr>
{{ end }}
```

### Backend: `servicesData`

Add `Total int` and `Running int` to `servicesData`, computed while building the service list in `handleServices`:

```go
type servicesData struct {
    basePage
    Services []serviceRow
    Total    int
    Running  int
}
```

`Total = len(services)`. `Running` = count of services with `Status == "running"` after scanning rows.

---

## Section 3: Install Page + Flow

### CSS additions to `hosty-design/bases.css`

Move the install-specific styles from the `<style>` block in `install.html` into `bases.css`. Before adding each class, check whether it already exists in `bases.css`. In particular, **`@keyframes spin` already exists at line 1026** — do not add a duplicate.

Classes confirmed absent that must be added:

- `.install-wrap` — `max-width: 38rem`
- `.preview-card`, `.preview-card-header`, `.preview-card-title`, `.preview-detected`, `.preview-card-body`
- `.preview-service-name` — display font, large, light weight
- `.preview-kv` — definition list grid layout
- `.install-progress`, `.install-progress-header`, `.install-progress-title`, `.install-spinner`
- `.install-log`, `.log-line`, `.log-line--done`, `.log-line--active`, `.log-line--pending`, `.log-prefix`

The `.install-spinner` uses `animation: spin 0.8s linear infinite` referencing the existing `@keyframes spin`.

After editing `bases.css`, run `scripts/sync-design.sh` to pull into bases.

### Install page data type

`install.html` uses a new `installPageData` struct:

```go
type installPageData struct {
    basePage
    Error       string       // non-empty when rendering after a synchronous install failure
    PreviewData *previewData // non-nil when rendering after a synchronous preview (no-JS path)
}
```

The `pages` map entry `"install": parsePage("install")` stays the same as today. The change is that `handleInstall` and `handleInstallPreview` (no-JS path) now pass `installPageData` instead of `s.basePage()`.

### `install.html`

```html
{{ define "content" }}
<div class="page-header">
  <div>
    <h1 class="page-title">Install service</h1>
    <p class="page-subtitle">Point bases at a Basefile to get started</p>
  </div>
</div>
<div class="install-wrap">
  {{ if .Error }}
  <div class="notice notice--error" style="margin-bottom:var(--sp-6)">{{ .Error }}</div>
  {{ end }}
  <form action="/install/preview" method="post"
        hx-post="/install/preview" hx-target="#install-region" hx-swap="innerHTML">
    <div class="form-group">
      <label for="source">Source path or git URL</label>
      <input type="text" id="source" name="source"
             placeholder="/home/arne/wiki  or  https://github.com/…" required>
      <span class="form-hint">bases will read the Basefile from this location</span>
    </div>
    <button type="submit" class="btn btn--primary">Preview</button>
  </form>
  <div id="install-region">
    {{ if .PreviewData }}
    {{ template "install-preview-content" .PreviewData }}
    {{ end }}
  </div>
</div>
{{ end }}
```

Note: the preview card inside `#install-region` uses `{{ template "install-preview-content" .PreviewData }}`. This requires extracting the preview card markup into a named sub-template `"install-preview-content"` that is called from both `install.html` (no-JS path) and `install-preview.html` (HTMX path). See `install-preview.html` below.

### `install-preview.html`

Define two templates: `"install-preview-content"` (the card markup, reusable) and `"install-preview"` (the HTMX partial wrapper that just delegates to it).

The service name from the preview is passed as a hidden form field so `POST /install/run` can use it without re-parsing the source. The `<form>` is a sibling of the `dl.preview-kv`, not nested inside it.

```html
{{ define "install-preview-content" }}
<div class="preview-card">
  <div class="preview-card-header">
    <span class="preview-card-title">Detected service</span>
    <span class="preview-detected">Basefile found</span>
  </div>
  <div class="preview-card-body">
    <p class="preview-service-name">{{ .Name }}</p>
    <dl class="preview-kv">
      <dt>Image</dt><dd><code>{{ .Image }}</code></dd>
    </dl>
    <form action="/install/run" method="post"
          hx-post="/install/run" hx-target="#install-region" hx-swap="innerHTML">
      <input type="hidden" name="source" value="{{ .SourcePath }}">
      <input type="hidden" name="name" value="{{ .Name }}">
      <div class="form-group">
        <label for="subdomain">Subdomain</label>
        <input type="text" id="subdomain" name="subdomain"
               value="{{ .Subdomain }}" required>
        <span class="form-hint">Where the service will be reachable</span>
      </div>
      <div style="display:flex;gap:var(--sp-3)">
        <button type="submit" class="btn btn--primary" hx-disabled-elt="this">Install</button>
        <a href="/install" class="btn btn--ghost">Cancel</a>
      </div>
    </form>
  </div>
</div>
{{ end }}

{{ define "install-preview" }}
{{ template "install-preview-content" . }}
{{ end }}
```

Both templates must be in `install-preview.html`. The `partials` template set parses `install-preview.html`, so both `"install-preview"` and `"install-preview-content"` become available in `s.partials`. The `pages["install"]` template set must also parse `install-preview.html` so `install.html` can call `{{ template "install-preview-content" . }}`. Update `parsePage("install")` to include `"install-preview"`:

```go
"install": parsePage("install", "install-preview"),
```

### `handleInstallPreview` — no-JS path

`handleInstallPreview` must detect the `HX-Request` header:

- **HTMX path** (`HX-Request: true`): render `s.partials.ExecuteTemplate(w, "install-preview", previewData{...})` as today.
- **No-JS path** (header absent): render the full install page:
  ```go
  s.pages["install"].ExecuteTemplate(w, "base.html", installPageData{
      basePage:    s.basePage(),
      PreviewData: &previewData{Name: bf.Name, Image: bf.Image, Subdomain: subdomain, SourcePath: source},
  })
  ```
  This returns a full styled page with the preview card pre-rendered inside `#install-region`.

### `install-progress.html` (new partial)

Returned immediately by `POST /install/run` (HTMX path). Polls `GET /install/progress/{id}` every second.

Add `"templates/install-progress.html"` to the `template.ParseFS` call in `New()` alongside the other partials.

The progress div uses `hx-swap="outerHTML"`. Each poll response replaces the `install-progress-{id}` div with an updated version (while running) or with the error partial (on failure). The `#install-region` div remains in the DOM as the parent container throughout. On success, `HX-Redirect` navigates away before any swap happens. On error, the error partial replaces the `install-progress-{id}` div inside `#install-region`. The "Start over" link in the error partial navigates to `/install` as a full page load — `#install-region` is not used again.

```html
{{ define "install-progress" }}
<div class="install-progress" id="install-progress-{{ .ID }}"
     hx-get="/install/progress/{{ .ID }}"
     hx-trigger="every 1s"
     hx-swap="outerHTML">
  <div class="install-progress-header">
    <span class="install-progress-title">Installing {{ .Name }}</span>
    <span class="install-spinner" aria-hidden="true"></span>
  </div>
  <div class="install-log" role="log" aria-live="polite">
    {{ range .Lines }}
    <span class="log-line {{ .Class }}">
      <span class="log-prefix" aria-hidden="true">{{ .Prefix }}</span>{{ .Text }}
    </span>
    {{ end }}
  </div>
</div>
{{ end }}
```

On success: set `HX-Redirect: /services` header and return 200 with empty body. HTMX navigates the page; the spinner disappears — acceptable.

`GET /install/progress/{id}` always returns a partial fragment. It is only called by HTMX. Direct browser navigation without JS shows unstyled HTML — acceptable and intentional.

### Data types for the progress system

```go
// progressLine is a single line in the install log.
// All lines emitted by the progress callback during the run have Class "log-line--active"
// and Prefix "›". The doInstall function does not attempt to mark earlier lines as done
// (log-line--done) while the install is in progress — this keeps the callback interface
// simple (func(msg string)) without requiring install.Run to distinguish step boundaries.
type progressLine struct {
    Class  string // CSS modifier: always "log-line--active" while running
    Prefix string // Visual prefix: always "›" while running
    Text   string // Log message from the progress callback
}

// installProgress tracks the state of a running or completed install.
type installProgress struct {
    ID          string
    Name        string
    Lines       []progressLine
    Done        bool
    Error       string    // non-empty when Done && install failed
    CompletedAt time.Time // set when Done = true; used by the TTL sweeper
    mu          sync.Mutex
}

// progressData is the template data for install-progress.html.
type progressData struct {
    ID    string
    Name  string
    Lines []progressLine
}
```

The `Server` struct gains:

```go
progresses   map[string]*installProgress
progressesMu sync.RWMutex
```

Initialised as `progresses: make(map[string]*installProgress)` in `New()`.

### Async install backend

**`POST /install/run`:**

Check the `HX-Request` header:

**HTMX path** (`r.Header.Get("HX-Request") == "true"`):
1. Parse `source`, `subdomain`, and `name` from the form (`name` is the hidden field added in `install-preview.html`).
2. Generate a random install ID: 8 hex chars from `crypto/rand`.
3. Create an `installProgress{ID: id, Name: name}` entry in `s.progresses` under the write lock.
4. Capture: `ctx := context.WithoutCancel(r.Context())` before writing the response.
5. Launch `s.doInstall(ctx, id, source, subdomain)` in a goroutine.
6. Render: `s.partials.ExecuteTemplate(w, "install-progress", progressData{ID: id, Name: name})`.

**No-JS path** (`HX-Request` header absent):
1. Parse `source` and `subdomain` from the form. `name` is not needed — `install.Run` derives it internally from the Basefile.
2. Run `install.Run(context.WithoutCancel(r.Context()), source, subdomain, s.installCfg, deps, func(msg string) { log.Printf("install: %s", msg) })` synchronously.
3. **On success:** `http.Redirect(w, r, "/services", http.StatusSeeOther)`.
4. **On any error** (stale, parse, or runtime): render the full install page:
   ```go
   s.pages["install"].ExecuteTemplate(w, "base.html", installPageData{basePage: s.basePage(), Error: err.Error()})
   ```
   All error cases (stale detection included) return the install page with the error message. The stale-specific partial path is HTMX-only.

**`doInstall(ctx context.Context, id, source, subdomain string)`:**
- Calls `install.Run(ctx, source, subdomain, s.installCfg, deps, progressCallback)` where:
  ```go
  progressCallback := func(msg string) {
      p.mu.Lock()
      p.Lines = append(p.Lines, progressLine{Class: "log-line--active", Prefix: "›", Text: msg})
      p.mu.Unlock()
  }
  ```
- On completion, under `p.mu`: sets `Done = true`, `CompletedAt = time.Now()`, and `Error = err.Error()` if failed.

**`GET /install/progress/{id}`** (requires `wrapAdmin`):

All responses that are not a redirect use `s.partials.ExecuteTemplate`. Exact calls:

- **ID not found:** `w.WriteHeader(http.StatusNotFound)`, then `s.partials.ExecuteTemplate(w, "install-error", errorData{Error: "Install not found. It may have expired — please start over."})`. No `hx-trigger` in the response, polling stops.
- **Still running (`!p.Done`):** `s.partials.ExecuteTemplate(w, "install-progress", progressData{ID: id, Name: p.Name, Lines: snapshot})` where `snapshot` is a copy of `p.Lines` taken under `p.mu`. The `hx-trigger` in the rendered partial keeps polling alive.
- **Done with error:** `s.partials.ExecuteTemplate(w, "install-error", errorData{Error: p.Error})`. No `hx-trigger`, polling stops. Delete entry from map under write lock.
- **Done successfully:** `w.Header().Set("HX-Redirect", "/services")`, return 200 with empty body. Delete entry from map under write lock.

**TTL sweep:**

A goroutine started in `New()` with `go s.sweepProgresses()`. It uses a `time.Ticker` (1 minute interval) and a `sweepDone chan struct{}` field on `Server` (closed in a new `Close()` method). This is the shutdown mechanism — `Close()` closes `sweepDone`, the goroutine's `select` on `sweepDone` exits.

```go
func (s *Server) sweepProgresses() {
    t := time.NewTicker(time.Minute)
    defer t.Stop()
    for {
        select {
        case <-t.C:
            s.progressesMu.Lock()
            for id, p := range s.progresses {
                p.mu.Lock()
                expired := p.Done && time.Since(p.CompletedAt) > 10*time.Minute
                p.mu.Unlock()
                if expired {
                    delete(s.progresses, id)
                }
            }
            s.progressesMu.Unlock()
        case <-s.sweepDone:
            return
        }
    }
}
```

Add `sweepDone chan struct{}` to the `Server` struct, initialised as `make(chan struct{})` in `New()`.

### `handleInstallCleanup` — no-JS path

`handleInstallCleanup` returns partials today. Add `HX-Request` detection:

- **HTMX path** (`HX-Request: true`): existing behaviour — render `install-preview` on success, `install-error` on failure.
- **No-JS path** (header absent):
  - **On cleanup error:** render full install page with error: `s.pages["install"].ExecuteTemplate(w, "base.html", installPageData{basePage: s.basePage(), Error: fmt.Sprintf("Cleanup failed: %v", err)})`.
  - **On cleanup success:** render full install page with the preview card pre-populated (same as the no-JS preview path): `s.pages["install"].ExecuteTemplate(w, "base.html", installPageData{basePage: s.basePage(), PreviewData: &previewData{...}})`.

### `install-stale.html`

The sentence "This is usually left over from a failed install attempt." is intentionally removed for a cleaner UI. `action` and `method` attributes are added (they were absent in the original — this is a no-JS compliance fix).

```html
{{ define "install-stale" }}
<div class="notice notice--warning">
  <p>Stale installation data found for <strong>{{ .Name }}</strong>.</p>
  <p>The source directory exists but this service is not installed.</p>
  <form action="/install/cleanup" method="post"
        hx-post="/install/cleanup" hx-target="#install-region" hx-swap="innerHTML">
    <input type="hidden" name="source" value="{{ .Source }}">
    <input type="hidden" name="name" value="{{ .Name }}">
    <button type="submit" class="btn btn--secondary btn--sm" hx-disabled-elt="this">Clean up and retry</button>
  </form>
</div>
{{ end }}
```

### `install-error.html`

```html
{{ define "install-error" }}
<div class="notice notice--error">{{ .Error }}</div>
<a href="/install" class="btn btn--ghost btn--sm">Start over</a>
{{ end }}
```

---

## Section 4: Settings Stub

New route: `GET /settings` (requires `wrap`) → renders `settings.html` via `s.pages["settings"]`.

Add `"settings": parsePage("settings")` to the `pages` map in `New()`.

```html
{{ define "content" }}
<div class="page-header">
  <div>
    <h1 class="page-title">Settings</h1>
    <p class="page-subtitle">Coming soon.</p>
  </div>
</div>
{{ end }}
```

---

## No-JS Compliance

All forms include `action` and `method` attributes. HTMX is a progressive enhancement layer only.

- `GET /install` → full page ✓
- `POST /install/preview` → no-JS path renders full install page with preview ✓
- `POST /install/run` → no-JS path runs synchronously, redirects or re-renders install page with error ✓
- `POST /install/cleanup` → no-JS path renders full install page with preview or error ✓
- `GET /install/progress/{id}` → only called by HTMX; no no-JS path needed ✓ (intentional)

---

## Testing

- `T-SVC-01` — `GET /services` renders `.page-header` with "Services" title and "Install service" link to `/install`
- `T-SVC-02` — `GET /services` subtitle shows correct total and running counts
- `T-SVC-03` — running service row renders `badge--running` and Stop button
- `T-SVC-04` — stopped service row renders `badge--stopped` and Start button
- `T-SVC-05` — error service row renders `badge--error` and Start button
- `T-SVC-06` — admin sees Logs and Destroy buttons; non-admin sees none
- `T-INS-01` — `GET /install` renders `.install-wrap` with form, label, and hint text
- `T-INS-02` — `POST /install/preview` with `HX-Request: true` returns `.preview-card` partial
- `T-INS-03` — `POST /install/preview` without `HX-Request` returns full page with preview card
- `T-INS-04` — `POST /install/run` with `HX-Request: true` returns install-progress partial with polling trigger
- `T-INS-05` — `POST /install/run` without `HX-Request` runs synchronously and redirects to `/services` on success
- `T-INS-06` — `POST /install/run` without `HX-Request` re-renders install page with error notice on failure
- `T-INS-07` — `GET /install/progress/{id}` returns updated log lines while running
- `T-INS-08` — `GET /install/progress/{id}` sets `HX-Redirect: /services` on success
- `T-INS-09` — `GET /install/progress/{id}` returns error partial on failure
- `T-INS-10` — `GET /install/progress/{unknown-id}` returns 404 with error partial
- `T-SET-01` — `GET /settings` renders "Settings" page header
- `T-NAV-01` — base.html nav contains Services, Users, Settings links; does not contain Install link
