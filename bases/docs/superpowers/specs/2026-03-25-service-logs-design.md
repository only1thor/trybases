# Service Logs & Detail Page Design

## Goal

Add a service detail page to bases with live log streaming, environment variable display, and storage path display. Update the services list to use clickable rows linking to the detail page.

## Architecture

Six components change:

1. **Basefile** — add `logs: []string` (absolute paths inside the container); add `logs` to `validTopLevelFields` in `parse.go` and to the `Basefile` struct in `basefile.go`
2. **Incus client** — add `ReadFile(name, path string) ([]byte, error)` wrapping `GetInstanceFile`
3. **DB schema** — add `started_at DATETIME` column to `services`, set when status → running, cleared on stop/destroy; used for uptime display
4. **Server** — two new handlers: `GET /services/{name}` (detail page) and `GET /services/{name}/logs/stream?log=0` (SSE endpoint); remove the existing `handleServiceLogs` stub and its route (`GET /services/{name}/logs`)
5. **Templates** — update `services.html` (clickable rows, uptime column, no inline action buttons); retire `service-row.html`; add new `service-detail.html`
6. **CSS** — add styles from design sketches into `style.css`

## Basefile Changes

Add an optional `logs` field — a list of absolute paths inside the container:

```yaml
logs:
  - /var/log/tub.log
  - /var/log/messages
```

- Zero entries: no log viewer shown on the detail page
- One entry: log viewer shown, no file selector
- Two or more entries: log viewer shown with a `<select>` dropdown to pick the active file

Labels in the UI are derived from the filename (basename of the path).

The `Basefile` struct gains:

```go
Logs []string `yaml:"logs"`
```

`validTopLevelFields` in `parse.go` must include `"logs"`.

## DB Migration

Add column to `services` table:

```sql
ALTER TABLE services ADD COLUMN started_at DATETIME;
```

`started_at` is set in two places:

1. **`lifecycle.Start()`** — set to `datetime('now')` when the DB update changes status to `running`
2. **`install.Run()`** — set to `datetime('now')` in the final `INSERT INTO services` when status is `running`

`started_at` is cleared (set to `NULL`) in:
- `lifecycle.Stop()`
- `lifecycle.Destroy()`

## Incus Client

New method:

```go
// ReadFile reads the contents of a file from a running container.
// The underlying Incus API (GetInstanceFile) does not accept a context,
// so none is threaded through here.
func (c *Client) ReadFile(name, path string) ([]byte, error)
```

Wraps `c.c.GetInstanceFile(name, path)` — reads the full file content and returns it as a byte slice. Returns an error if the container is not running or the file does not exist.

## Server

### Service Detail Handler — `GET /services/{name}`

Template data struct:

```go
type serviceDetailData struct {
    basePage
    Name      string
    Subdomain string
    Image     string
    Status    string
    Uptime    string        // "12d 4h", "starting…", or "—"
    Logs      []logSource   // from Basefile
    Env       []envVar      // from Incus container config
    Storage   []storageEntry
    IsAdmin   bool
}

type logSource struct {
    Index int    // position in Basefile logs list, used as ?log= param
    Label string // basename of path, e.g. "tub.log"
    Path  string
}

type envVar struct {
    Key    string
    Value  string
    Secret bool // true if key name contains "secret", "password", or "key" (case-insensitive)
}

type storageEntry struct {
    Label    string // Basefile data entry name
    HostPath string // /var/lib/bases/{name}/{entry.Name}
    ContPath string // path inside container from Basefile
}
```

Requires admin session (same as other service management routes).

Handler steps:
1. Query DB for name, subdomain, image, status, started_at
2. Read Basefile from `/var/lib/bases/sources/{name}/Basefile`
3. Read container env vars from Incus config (`environment.*` keys); redact values where the key name (case-insensitive) contains `secret`, `password`, or `key` (note: `key` is broad and will match `API_KEY`, `APIKEY`, etc. — this is intentional)
4. Compute uptime from `started_at` if status is `running`, otherwise `—`; show `starting…` if status is `starting`
5. Build storage entries from Basefile `data` entries
6. Parse `?log=N` query param for the no-JS static render; if `N` is out of range or absent, clamp to 0
7. Render `service-detail.html`

If the service is not found in the DB: 404.

### SSE Handler — `GET /services/{name}/logs/stream?log=0`

Requires admin session (same as other service management routes).

Steps:
1. Look up service in DB; 404 if not found
2. Read Basefile; 400 if `log` index is out of range for the `logs` list
3. Set headers: `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `X-Accel-Buffering: no`
4. Read the full file via `ReadFile`; send last 100 lines as initial events, one SSE event per line
5. Record `offset = len(fileContents)`
6. Enter poll loop (1-second ticker):
   - Read file again
   - If new size > offset: send bytes from offset to end, split by newline, emit one event per line; update offset
   - If new size < offset (log rotation/truncation): reset offset to 0 and re-read from beginning
   - If container is stopped or file unreadable: send `event: error\ndata: container not running\n\n` and return
   - Break on `r.Context().Done()`

Each event format:
```
data: {"line":"raw log text here"}\n\n
```

### Route Changes

- **Remove** `GET /services/{name}/logs` (existing stub, `handleServiceLogs`) and its route registration
- **Add** `GET /services/{name}` → `handleServiceDetail`
- **Add** `GET /services/{name}/logs/stream` → `handleServiceLogsStream`
- **Add** `GET /services/{name}/destroy/confirm` → `handleServiceDestroyConfirm` (renders the "Are you sure?" confirmation page for the no-JS destroy flow; JS path skips this by using the inline confirmation UI)

### Services List Handler — `GET /services`

Updated to:
- Include `started_at` in the DB query
- Compute `Uptime` string per service in the handler
- No longer renders action buttons; rows link to `/services/{name}`
- No HTMX partial swapping (list is a static render on each page load)

## Templates

### `services.html`

Updated table columns: **Name**, **Subdomain**, **Uptime**, **Status**. The `Image` column is intentionally dropped — it is shown on the service detail page instead. Each `<tr>` has `data-href="/services/{name}"`. The existing row-level HTMX swap attributes are removed. The "Install service" button remains in the page header. JS makes rows clickable via `data-href` (same pattern as the design sketch).

### `service-row.html`

Retired. The existing inert "Logs" button stub in this template is removed along with the whole partial; the services list no longer uses per-row HTMX updates.

### `service-detail.html`

Full-height layout (body fills viewport, logs fill remaining space). Structure:

```
site-header
service-breadcrumb  (← Services)
service-header      (name, badge, subdomain link, uptime, image · controls)
tab-bar             (Logs | Environment | Storage)
tab-content
  tab-panel#logs
    log-panel-header  (live indicator · [log file selector if >1 log] · Clear)
    log-body          (scrollable, timestamped lines)
    log-jump-btn      (floats, visible when scrolled up)
  tab-panel#env
    env-rows          (key / value grid, secrets redacted as •••)
  tab-panel#storage
    storage-rows      (label + host path; no disk usage)
```

Controls in the service header:
- Running: "Stop service" (secondary) + "Destroy…" (danger)
- Stopped: "Start service" (primary) + "Destroy…" (danger)
- "Destroy…" shows an inline confirmation before submitting

No-JS fallback:
- Tab switching uses CSS `:target` so panels show/hide without JS. The Logs tab is shown by default when no `#hash` is present in the URL (it is visible without a `:target` selector via a `display: flex` default; other panels are `display: none` unless targeted)
- Log viewer renders last 100 lines as static HTML; a `<form method="GET">` reload button refreshes. With multiple log files, each file is an `<a>` link with `?log=N` that causes a full page reload; the handler uses `?log=N` to choose which file to read for the static render.
- Destroy confirmation: a two-step form — "Destroy…" POSTs to a confirmation page, which renders a "Are you sure?" form that POSTs the actual destroy action
- All forms have `action` and `method` attributes

### Client-side log rendering (JS)

When JS is available, the page connects to the SSE endpoint and appends lines in real time.

**Timestamp parsing** — tries patterns in order, stops at first match:
1. Go default: `2006/01/02 15:04:05` (e.g. `2026/03/25 10:34:49`)
2. Time only: `15:04:05`
3. RFC3339: `2006-01-02T15:04:05`
4. Syslog: `Jan  2 15:04:05`

If matched: timestamp goes in `.log-ts`, remainder in `.log-msg`. If no match: full line in `.log-msg`, `.log-ts` is empty.

**Level classification** — scans the message for keywords (case-insensitive):
- Contains `error` or `err:` → `log-line--error` (red)
- Contains `warn` → `log-line--warn` (amber)
- Contains `ok`, `success`, `started`, `listening` → `log-line--ok` (green)
- Otherwise: unstyled (default muted colour)

**Log file switching** — changing the `<select>` closes the current SSE connection, clears the log body, and opens a new SSE connection with the updated `?log=N` param.

**Live indicator** — green pulsing dot while SSE connection is open; grey "Paused" if connection drops or service is stopped.

**Jump to latest** — floating pill button appears when the user has scrolled up; click scrolls to bottom. Auto-scroll to bottom when new lines arrive only if already at bottom.

**Clear** — empties the log body without closing the SSE connection.

## CSS

Styles from `service-detail.html` design sketch are extracted and appended to `internal/server/static/style.css`. New class blocks:

- `.service-page`, `.service-breadcrumb`, `.service-header`, `.service-identity`, `.service-name`, `.service-meta`, `.service-controls-wrap`, `.service-controls`, `.destroy-confirm`
- `.tab-bar`, `.tab-btn`, `.tab-content`, `.tab-panel`
- `.log-panel-header`, `.log-live-indicator`, `.log-live-dot`, `.log-live-label`, `.log-header-actions`, `.log-action-btn`, `.log-body`, `.log-line`, `.log-ts`, `.log-msg`, `.log-line--ok`, `.log-line--warn`, `.log-line--error`, `.log-line--info`, `.log-jump-btn`
- `.log-file-select-wrap`, `.log-file-select`, `.log-file-select-chevron`
- `.env-panel`, `.env-section-title`, `.env-rows`, `.env-row`, `.env-key`, `.env-value`, `.env-value--secret`
- `.storage-panel`, `.storage-section-title`, `.storage-rows`, `.storage-row`, `.storage-label`, `.storage-path`

The services list gets a new `cell-uptime` column style (monospace, same width as `cell-mono`).

## Error Handling

- Service not found: 404 on both detail page and SSE endpoint
- `log` index out of range: 400 on SSE endpoint
- Container stopped mid-stream: SSE sends `event: error` event, client shows "Service stopped" message and switches live indicator to grey
- File not found in container: SSE sends `event: error` event

Note: there is no `lifecycle.Restart()` operation in the codebase, so no additional `started_at` handling is needed beyond Stop/Destroy/Start/Install.

## Out of Scope

- Disk usage on the Storage tab (requires `du` exec per mount — future work)
- Log search/filter
- Log persistence/download
- Uptime tracking across restarts (started_at only tracks most recent start)
