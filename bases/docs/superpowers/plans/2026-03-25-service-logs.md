# Service Logs & Detail Page Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a service detail page with live SSE log streaming, environment variable display, and storage path display; redesign the services list to use clickable rows.

**Architecture:** Six components change: Basefile (add `logs` field), DB (add `started_at` column), Incus client (add `ReadFile`), server handlers (detail page + SSE endpoint + list redesign), templates (services list rewrite + new detail page), and CSS (styles from design sketch). Each task is independent and produces a working, testable state.

**Tech Stack:** Go, SQLite, html/template, Server-Sent Events, vanilla JS

---

## File Map

| File | Change |
|------|--------|
| `internal/basefile/parse.go` | Add `"logs"` to `validTopLevelFields` |
| `internal/basefile/basefile.go` | Add `Logs []string` to `Basefile` struct |
| `internal/basefile/basefile_test.go` | New tests for `logs` field |
| `internal/db/db.go` | Add migration 10: `started_at DATETIME` column |
| `internal/lifecycle/lifecycle.go` | Update Start/Stop SQL for `started_at` |
| `internal/install/install.go` | Add `ReadFile` to `IncusClient` interface; update INSERT for `started_at` |
| `internal/lifecycle/lifecycle_test.go` | Tests for `started_at` set/clear |
| `internal/install/install_test.go` | Test for `started_at` set on run |
| `internal/incus/incus.go` | Implement `ReadFile` method |
| `internal/server/server.go` | New handlers + data structs; retire row helpers; update start/stop/destroy |
| `internal/server/templates/services.html` | Rewrite: Name/Subdomain/Uptime/Status, clickable rows |
| `internal/server/templates/service-row.html` | **Delete** (retire) |
| `internal/server/templates/service-detail.html` | **New** full-height detail page |
| `internal/server/static/style.css` | Append service-detail + cell-uptime styles |

---

## Task 1: Basefile `logs` field

**Files:**
- Modify: `internal/basefile/parse.go`
- Modify: `internal/basefile/basefile.go`
- Modify: `internal/basefile/basefile_test.go`

- [ ] **Step 1: Write failing tests**

Add to `internal/basefile/basefile_test.go`:

```go
func TestParse_LogsField(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
logs:
  - /var/log/app.log
  - /var/log/messages
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"/var/log/app.log", "/var/log/messages"}
	if len(bf.Logs) != len(want) {
		t.Fatalf("Logs: got %v, want %v", bf.Logs, want)
	}
	for i, v := range want {
		if bf.Logs[i] != v {
			t.Errorf("Logs[%d]: got %q, want %q", i, bf.Logs[i], v)
		}
	}
}

func TestParse_LogsField_Empty(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(bf.Logs) != 0 {
		t.Errorf("Logs: got %v, want empty", bf.Logs)
	}
}

func TestParse_LogsField_UnknownRejected(t *testing.T) {
	t.Parallel()
	// "logz" is not a valid field — should still be rejected
	dir := makeBasefile(t, `
name: myapp
image: ubuntu:24.04
port: 8080
logz:
  - /var/log/app.log
`)
	_, err := Parse(dir)
	assertValidationError(t, err, "logz", "unrecognised")
}
```

- [ ] **Step 2: Run tests to verify they fail**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./internal/basefile/... -run TestParse_Logs -v"
```

Expected: `FAIL` — `bf.Logs` is nil / `validTopLevelFields` already rejects `logz` but `logs` isn't accepted yet.

- [ ] **Step 3: Add `"logs"` to `validTopLevelFields` in `parse.go`**

`internal/basefile/parse.go` — the `validTopLevelFields` map currently contains:
`"name"`, `"description"`, `"version"`, `"image"`, `"port"`, `"setup"`, `"env"`, `"tasks"`, `"auth"`, `"data"`.

Add `"logs": true` to the map.

- [ ] **Step 4: Add `Logs` field to `Basefile` struct in `basefile.go`**

```go
// In the Basefile struct, after the Data field:
Logs []string `yaml:"logs"`
```

- [ ] **Step 5: Run tests to verify they pass**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./internal/basefile/... -v"
```

Expected: all basefile tests PASS.

- [ ] **Step 6: Lint**

```bash
ssh bases-dev "cd /home/bases/src && golangci-lint run ./internal/basefile/..."
```

- [ ] **Step 7: Commit**

```bash
git add internal/basefile/parse.go internal/basefile/basefile.go internal/basefile/basefile_test.go
git commit -m "feat: add logs field to Basefile for log file paths"
```

---

## Task 2: DB migration + `started_at` in lifecycle and install

**Files:**
- Modify: `internal/db/db.go`
- Modify: `internal/lifecycle/lifecycle.go`
- Modify: `internal/install/install.go`
- Modify: `internal/lifecycle/lifecycle_test.go`
- Modify: `internal/install/install_test.go`

- [ ] **Step 1: Write failing tests in `lifecycle_test.go`**

The `testDeps` helper calls `db.Open(":memory:")` which applies all migrations. After adding migration 10, `started_at` will exist.

Add these tests:

```go
func TestStart_SetsStartedAt(t *testing.T) {
	t.Parallel()
	inc := &mockIncus{stateVal: "Stopped"}
	caddy := &mockCaddy{}
	dir := makeBasefile(t)
	deps, cleanup := testDeps(t, inc, caddy)
	defer cleanup()
	insertService(t, deps, dir, statusStopped)

	if err := lifecycle.Start(context.Background(), "marki", deps, func(string) {}); err != nil {
		t.Fatalf("Start: %v", err)
	}

	var startedAt *string
	err := deps.DB.QueryRow("SELECT started_at FROM services WHERE name='marki'").Scan(&startedAt)
	if err != nil {
		t.Fatalf("query started_at: %v", err)
	}
	if startedAt == nil {
		t.Error("started_at: got NULL, want non-null after Start")
	}
}

func TestStop_ClearsStartedAt(t *testing.T) {
	t.Parallel()
	inc := &mockIncus{stateVal: "Running"}
	caddy := &mockCaddy{}
	dir := makeBasefile(t)
	deps, cleanup := testDeps(t, inc, caddy)
	defer cleanup()
	// Insert with started_at set
	_, err := deps.DB.Exec(
		`INSERT INTO services (name, subdomain, source_path, image, status, started_at) VALUES (?,?,?,?,?,datetime('now'))`,
		"marki", "marki.bases.test", dir, "ubuntu:24.04", statusRunning,
	)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}

	if err := lifecycle.Stop(context.Background(), "marki", deps, func(string) {}); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	var startedAt *string
	err = deps.DB.QueryRow("SELECT started_at FROM services WHERE name='marki'").Scan(&startedAt)
	if err != nil {
		t.Fatalf("query started_at: %v", err)
	}
	if startedAt != nil {
		t.Errorf("started_at: got %q, want NULL after Stop", *startedAt)
	}
}
```

- [ ] **Step 2: Run lifecycle tests to verify they fail**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./internal/lifecycle/... -run TestStart_SetsStartedAt -v 2>&1 | head -30"
```

Expected: `FAIL` — column `started_at` does not exist yet.

- [ ] **Step 3: Add migration 10 to `internal/db/db.go`**

The `migrations` slice currently has 9 entries (indices 0–8). Append:

```go
// migration 10
`ALTER TABLE services ADD COLUMN started_at DATETIME`,
```

- [ ] **Step 4: Update `lifecycle.Start` SQL**

In `internal/lifecycle/lifecycle.go`, line 106:

Old:
```go
_, err = deps.DB.ExecContext(ctx, "UPDATE services SET status='running' WHERE name=?", name)
```

New:
```go
_, err = deps.DB.ExecContext(ctx, "UPDATE services SET status='running', started_at=datetime('now') WHERE name=?", name)
```

- [ ] **Step 5: Update `lifecycle.Stop` SQL**

In `internal/lifecycle/lifecycle.go`, line 148:

Old:
```go
_, err = deps.DB.ExecContext(ctx, "UPDATE services SET status='stopped' WHERE name=?", name)
```

New:
```go
_, err = deps.DB.ExecContext(ctx, "UPDATE services SET status='stopped', started_at=NULL WHERE name=?", name)
```

Note: `lifecycle.Destroy` uses `DELETE FROM services` so `started_at` is wiped automatically — no change needed there.

- [ ] **Step 6: Update `install.Run` INSERT**

In `internal/install/install.go`, the INSERT at the end of `Run()` is currently:

```go
_, err = deps.DB.ExecContext(ctx,
    `INSERT INTO services (name, subdomain, source_path, image, status) VALUES (?,?,?,?,?)`,
    bf.Name, subdomain, sourcePath, bf.Image, status)
```

Replace with a conditional that includes `started_at` when status is `"running"`:

```go
if status == "running" {
    _, err = deps.DB.ExecContext(ctx,
        `INSERT INTO services (name, subdomain, source_path, image, status, started_at) VALUES (?,?,?,?,?,datetime('now'))`,
        bf.Name, subdomain, sourcePath, bf.Image, status)
} else {
    _, err = deps.DB.ExecContext(ctx,
        `INSERT INTO services (name, subdomain, source_path, image, status) VALUES (?,?,?,?,?)`,
        bf.Name, subdomain, sourcePath, bf.Image, status)
}
```

- [ ] **Step 7: Run all lifecycle and install tests**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./internal/lifecycle/... ./internal/install/... ./internal/db/... -v 2>&1 | tail -30"
```

Expected: all PASS.

- [ ] **Step 8: Lint**

```bash
ssh bases-dev "cd /home/bases/src && golangci-lint run ./internal/lifecycle/... ./internal/install/... ./internal/db/..."
```

- [ ] **Step 9: Commit**

```bash
git add internal/db/db.go internal/lifecycle/lifecycle.go internal/install/install.go internal/lifecycle/lifecycle_test.go
git commit -m "feat: add started_at column to services; set/clear on start/stop/install"
```

---

## Task 3: Incus client extensions — `ReadFile` + `GetContainerEnv`

**Files:**
- Modify: `internal/install/install.go` (interface)
- Modify: `internal/incus/incus.go` (implementation)
- Modify: `internal/install/install_test.go` (mock)
- Modify: `internal/server/server_test.go` (mockIncus stub)

There are no unit tests for these methods (they wrap network calls to a real Incus daemon); they are exercised by integration. The interface changes will break the mocks — update them.

- [ ] **Step 1: Add `ReadFile` and `GetContainerEnv` to `install.IncusClient` interface**

In `internal/install/install.go`, the `IncusClient` interface (lines 32–42):

```go
type IncusClient interface {
    Create(name, image string) error
    SetEnv(name string, env map[string]string) error
    AddDisk(name, diskName, source, target string) error
    Start(name string) error
    WaitForIP(name string, timeout time.Duration) (string, error)
    Exec(name string, command []string) (stdout, stderr string, exitCode int, err error)
    Stop(name string, force bool) error
    Destroy(name string) error
    Exists(name string) (bool, error)
    ReadFile(name, path string) ([]byte, error)
    GetContainerEnv(name string) (map[string]string, error)
}
```

- [ ] **Step 2: Update the mock in `install_test.go`**

`internal/install/install_test.go` has a `mockIncus` struct implementing `IncusClient`. Add both stubs:

```go
func (m *mockIncus) ReadFile(name, path string) ([]byte, error) { return nil, nil }
func (m *mockIncus) GetContainerEnv(name string) (map[string]string, error) { return nil, nil }
```

- [ ] **Step 3: Update the mock in `server_test.go`**

`internal/server/server_test.go` has a `mockIncus` struct that also implements `install.IncusClient`. Add the same stubs there.

- [ ] **Step 4: Implement `ReadFile` in `internal/incus/incus.go`**

The `incus.Client` struct wraps `c incusclient.InstanceServer`. The Incus SDK's `GetInstanceFile(name, path)` returns `(io.ReadCloser, *api.InstanceFileResponse, error)`.

Add at the end of `incus.go`:

```go
// ReadFile reads the contents of a file from a running container.
// The underlying Incus API does not accept a context, so none is threaded through here.
func (c *Client) ReadFile(name, path string) ([]byte, error) {
    content, _, err := c.c.GetInstanceFile(name, path)
    if err != nil {
        return nil, err
    }
    defer func() { _ = content.Close() }()
    return io.ReadAll(content)
}
```

Add `"io"` to the import block if not already present.

- [ ] **Step 5: Implement `GetContainerEnv` in `internal/incus/incus.go`**

```go
// GetContainerEnv returns the environment variables configured on the container,
// read from Incus config keys prefixed with "environment.".
func (c *Client) GetContainerEnv(name string) (map[string]string, error) {
    inst, _, err := c.c.GetInstance(name)
    if err != nil {
        return nil, err
    }
    env := make(map[string]string)
    for k, v := range inst.Config {
        after, ok := strings.CutPrefix(k, "environment.")
        if !ok {
            continue
        }
        env[after] = v
    }
    return env, nil
}
```

`strings.CutPrefix` is in the standard library since Go 1.20. `inst` is `*api.Instance` from `github.com/lxc/incus/v6/shared/api`.

- [ ] **Step 6: Build to verify compilation**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go build ./..."
```

Expected: no errors.

- [ ] **Step 7: Run install and server tests**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./internal/install/... ./internal/server/... -v 2>&1 | tail -20"
```

Expected: all PASS (the mocks satisfy the interface).

- [ ] **Step 8: Lint**

```bash
ssh bases-dev "cd /home/bases/src && golangci-lint run ./internal/incus/... ./internal/install/..."
```

- [ ] **Step 9: Commit**

```bash
git add internal/install/install.go internal/install/install_test.go internal/incus/incus.go internal/server/server_test.go
git commit -m "feat: add ReadFile and GetContainerEnv to IncusClient interface and incus.Client"
```

---

## Task 4: Services list redesign

Remove action buttons from the services list; make rows clickable; add Uptime column; update start/stop/destroy handlers to redirect instead of HTMX row-swap; retire `service-row.html`.

**Files:**
- Modify: `internal/server/server.go`
- Modify: `internal/server/templates/services.html`
- Delete: `internal/server/templates/service-row.html`

- [ ] **Step 1: Write failing test for uptime helper**

`formatUptime` is a package-level function in `internal/server`, so the test belongs in the `server_test` package. Add to `internal/server/server_test.go`:

```go
func TestFormatUptime(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()

	tests := []struct {
		name      string
		status    string
		startedAt *time.Time
		want      string
	}{
		{"running no started_at", "running", nil, "—"},
		{"stopped", "stopped", nil, "—"},
		{"starting", "starting", nil, "starting…"},
		{"running 0h", "running", ptrTime(now.Add(-30 * time.Second)), "0h"},
		{"running 3h", "running", ptrTime(now.Add(-3*time.Hour - 10*time.Minute)), "3h"},
		{"running 2d5h", "running", ptrTime(now.Add(-53 * time.Hour)), "2d 5h"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := server.FormatUptime(tc.status, tc.startedAt)
			if got != tc.want {
				t.Errorf("FormatUptime(%q, %v) = %q, want %q", tc.status, tc.startedAt, got, tc.want)
			}
		})
	}
}

func ptrTime(v time.Time) *time.Time { return &v }
```

Note: `formatUptime` is an unexported function. The test is in `package server_test` (external test package). Either:
- Export it as `FormatUptime` and call `server.FormatUptime`, or
- Move it to a separate file and add an exported wrapper for tests, or
- Put the test in `package server` (internal test) so it can access unexported functions.

**Approach**: `server_test.go` uses `package server_test`. Create `internal/server/uptime_test.go` with `package server` (internal test package) to access unexported `formatUptime` directly. This is the standard Go approach for testing unexported helpers.

- [ ] **Step 2: Run test to verify it fails**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/... -run TestFormatUptime -v"
```

Expected: `FAIL` — `formatUptime` does not exist yet.

- [ ] **Step 3: Add `formatUptime` helper and updated data structs to `server.go`**

Add the `Uptime string` field to `serviceRow`:

```go
type serviceRow struct {
    Name      string
    Subdomain string
    Image     string
    Status    string
    Uptime    string
    IsAdmin   bool
}
```

Add `formatUptime` as a package-level function:

```go
// formatUptime returns a human-readable uptime string.
// Returns "starting…" when status is "starting", "—" when not running or no start time,
// and "Xd Yh" / "Yh" when running.
func formatUptime(status string, startedAt *time.Time) string {
    if status == "starting" {
        return "starting…"
    }
    if status != "running" || startedAt == nil {
        return "—"
    }
    d := time.Since(*startedAt)
    days := int(d.Hours()) / 24
    hours := int(d.Hours()) % 24
    if days > 0 {
        return fmt.Sprintf("%dd %dh", days, hours)
    }
    return fmt.Sprintf("%dh", hours)
}
```

- [ ] **Step 4: Update `handleServices` to query `started_at` and compute `Uptime`**

Replace the DB query and scan in `handleServices`:

```go
rows, err := s.db.QueryContext(r.Context(),
    "SELECT name, subdomain, image, status, started_at FROM services ORDER BY name")
```

Update the scan to read `started_at` as a nullable string, parse it, and compute uptime:

```go
for rows.Next() {
    var svc serviceRow
    var startedAtStr *string
    if err := rows.Scan(&svc.Name, &svc.Subdomain, &svc.Image, &svc.Status, &startedAtStr); err != nil {
        http.Error(w, "internal error", http.StatusInternalServerError)
        return
    }
    var startedAt *time.Time
    if startedAtStr != nil {
        if t, err := time.Parse("2006-01-02 15:04:05", *startedAtStr); err == nil {
            startedAt = &t
        }
    }
    svc.Uptime = formatUptime(svc.Status, startedAt)
    svc.IsAdmin = isAdmin
    services = append(services, svc)
}
```

- [ ] **Step 5: Update `handleServiceStart` and `handleServiceStop` to redirect**

Replace both handlers with redirect-on-success behaviour:

```go
func (s *Server) handleServiceStart(w http.ResponseWriter, r *http.Request) {
    name := r.PathValue("name")
    if err := lifecycle.Start(r.Context(), name, s.lc, func(msg string) {
        log.Printf("start %s: %s", name, msg)
    }); err != nil {
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }
    http.Redirect(w, r, "/services/"+name, http.StatusSeeOther)
}

func (s *Server) handleServiceStop(w http.ResponseWriter, r *http.Request) {
    name := r.PathValue("name")
    if err := lifecycle.Stop(r.Context(), name, s.lc, func(msg string) {
        log.Printf("stop %s: %s", name, msg)
    }); err != nil {
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }
    http.Redirect(w, r, "/services/"+name, http.StatusSeeOther)
}
```

Update `handleServiceDestroy` to always redirect (remove the HTMX special case):

```go
func (s *Server) handleServiceDestroy(w http.ResponseWriter, r *http.Request) {
    name := r.PathValue("name")
    if err := lifecycle.Destroy(r.Context(), name, s.lc, func(msg string) {
        log.Printf("destroy %s: %s", name, msg)
    }); err != nil {
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }
    http.Redirect(w, r, "/services", http.StatusSeeOther)
}
```

- [ ] **Step 6: Remove `serveServiceRow`, `serveServiceRowError`, `lookupServiceRow`**

Delete the three helper functions (lines ~673–699 in the current file). They are no longer called.

- [ ] **Step 7: Update template loading in `New()`**

Change:
```go
"services": parsePage("services", "service-row"),
```
to:
```go
"services": parsePage("services"),
```

Remove `"templates/service-row.html"` from the `partials` template set.

- [ ] **Step 8: Rewrite `internal/server/templates/services.html`**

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
        <th scope="col">Uptime</th>
        <th scope="col">Status</th>
      </tr>
    </thead>
    <tbody>
      {{ range .Services }}
      <tr data-href="/services/{{ .Name }}">
        <td class="cell-name">{{ .Name }}</td>
        <td class="cell-url"><a href="https://{{ .Subdomain }}" target="_blank">{{ .Subdomain }}</a></td>
        <td class="cell-mono">{{ .Uptime }}</td>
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
      </tr>
      {{ end }}
    </tbody>
  </table>
</div>
{{ else }}
<p>No services installed yet.</p>
{{ end }}

<script>
  document.querySelectorAll('tr[data-href]').forEach(function(row) {
    row.addEventListener('click', function() {
      window.location.href = row.dataset.href;
    });
  });
</script>
{{ end }}
```

- [ ] **Step 9: Update `admin_gate_test.go`**

The `adminRoutes` slice in `internal/server/admin_gate_test.go` currently includes `GET /services/{name}/logs`. This route is removed; replace it with the new routes:

```go
var adminRoutes = []struct {
    method string
    path   string
}{
    {http.MethodPost, "/install/run"},
    {http.MethodPost, "/services/marki/start"},
    {http.MethodPost, "/services/marki/stop"},
    {http.MethodDelete, "/services/marki"},
    {http.MethodGet, "/services/marki"},           // new: detail page
    {http.MethodGet, "/services/marki/logs/stream"}, // new: SSE endpoint
}
```

- [ ] **Step 10: Delete `internal/server/templates/service-row.html`**

```bash
git rm internal/server/templates/service-row.html
```

- [ ] **Step 11: Run all server tests and build**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go build ./... && /usr/local/go/bin/go test ./internal/server/... -v 2>&1 | tail -40"
```

Expected: all PASS. Check that no test references `serveServiceRow` or `service-row` template.

- [ ] **Step 12: Lint**

```bash
ssh bases-dev "cd /home/bases/src && golangci-lint run ./internal/server/..."
```

- [ ] **Step 13: Commit**

```bash
git add internal/server/server.go internal/server/templates/services.html internal/server/templates/service-row.html internal/server/admin_gate_test.go internal/server/uptime_test.go
git commit -m "feat: redesign services list — clickable rows, uptime column, retire service-row partial"
```

---

## Task 5: Service detail handler + template (env, storage, static log viewer)

This task adds the full detail page with no-JS functionality. The SSE streaming JS is added in Task 6.

**Files:**
- Modify: `internal/server/server.go`
- Create: `internal/server/templates/service-detail.html`

- [ ] **Step 1: Write failing test for detail handler**

Add to `internal/server/server_test.go`:

```go
func TestHandleServiceDetail_NotFound(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	rr := get(t, srv, "/services/doesnotexist")
	if rr.Code != http.StatusNotFound {
		t.Errorf("code: got %d, want %d", rr.Code, http.StatusNotFound)
	}
}

func TestHandleServiceDetail_Found(t *testing.T) {
	t.Parallel()
	srv, database := newTestServerWithDB(t)
	insertTestServiceFull(t, database, "stopped", testSourcePath)
	rr := get(t, srv, "/services/marki")
	if rr.Code != http.StatusOK {
		t.Errorf("code: got %d, want %d", rr.Code, http.StatusOK)
	}
	if !strings.Contains(rr.Body.String(), "marki") {
		t.Error("response body does not contain service name")
	}
}
```

Note: `wrapAdmin` is a no-op when OIDC is not configured (which is the case in the test server built by `newTestInstallServer`). The admin routes are accessible in tests without session cookies. The `get` helper is defined in `server_test.go` and sends a plain GET request.

- [ ] **Step 2: Run tests to verify they fail**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/... -run TestHandleServiceDetail -v"
```

Expected: `FAIL` — route does not exist yet (404 for both).

- [ ] **Step 3: Add data structs to `server.go`**

```go
type serviceDetailData struct {
    basePage
    Name      string
    Subdomain string
    Image     string
    Status    string
    Uptime    string
    Logs      []logSource
    Env       []envVar
    Storage   []storageEntry
    IsAdmin   bool
    ActiveLog int // index of log shown in static render
}

type logSource struct {
    Index int
    Label string // filepath.Base(path)
    Path  string
}

type envVar struct {
    Key    string
    Value  string
    Secret bool
}

type storageEntry struct {
    Label    string
    HostPath string
    ContPath string
}
```

- [ ] **Step 4: Add `handleServiceDetail` to `server.go`**

Ensure these packages are in the import block: `"path/filepath"`, `"sort"`, `"strconv"`, `"strings"`, `"time"`, `"bases/internal/basefile"`. Most are likely already imported; add any that are missing.

```go
func (s *Server) handleServiceDetail(w http.ResponseWriter, r *http.Request) {
    name := r.PathValue("name")
    ctx := r.Context()

    // 1. Query DB
    var subdomain, image, status string
    var startedAtStr *string
    err := s.db.QueryRowContext(ctx,
        "SELECT subdomain, image, status, started_at FROM services WHERE name=?", name,
    ).Scan(&subdomain, &image, &status, &startedAtStr)
    if errors.Is(err, sql.ErrNoRows) {
        http.NotFound(w, r)
        return
    }
    if err != nil {
        http.Error(w, "internal error", http.StatusInternalServerError)
        return
    }

    // 2. Compute uptime
    var startedAt *time.Time
    if startedAtStr != nil {
        if t, parseErr := time.Parse("2006-01-02 15:04:05", *startedAtStr); parseErr == nil {
            startedAt = &t
        }
    }
    uptime := formatUptime(status, startedAt)

    // 3. Read Basefile (best-effort; empty if missing)
    var bf *basefile.Basefile
    sourcesDir := "/var/lib/bases/sources"
    bf, _ = basefile.Parse(filepath.Join(sourcesDir, name))

    // 4. Build log sources
    var logs []logSource
    if bf != nil {
        for i, p := range bf.Logs {
            logs = append(logs, logSource{
                Index: i,
                Label: filepath.Base(p),
                Path:  p,
            })
        }
    }

    // 5. Build env vars from Incus container config
    var envVars []envVar
    if status == "running" {
        if container, _, incusErr := s.incus.(interface {
            GetInstance(name string) (interface{}, string, error)
        }); incusErr == nil {
            _ = container // placeholder — see note below
        }
    }
    // Note: env vars require reading Incus container config. The incus.Client method
    // GetContainerConfig or similar must be used. See implementation note below.

    // 6. Build storage entries
    var storage []storageEntry
    dataDir := "/var/lib/bases"
    if bf != nil {
        storage = make([]storageEntry, 0, len(bf.Data))
        for _, d := range bf.Data {
            storage = append(storage, storageEntry{
                Label:    d.Name,
                HostPath: filepath.Join(dataDir, name, d.Name),
                ContPath: d.Path,
            })
        }
    }

    // 7. Parse ?log=N
    activeLog := 0
    if logParam := r.URL.Query().Get("log"); logParam != "" {
        if n, parseErr := strconv.Atoi(logParam); parseErr == nil && n >= 0 && n < len(logs) {
            activeLog = n
        }
    }

    // 8. Static log render: last 100 lines
    var staticLines []string
    if len(logs) > 0 && status == "running" {
        if content, readErr := s.incus.ReadFile(name, logs[activeLog].Path); readErr == nil {
            lines := strings.Split(strings.TrimRight(string(content), "\n"), "\n")
            if len(lines) > 100 {
                lines = lines[len(lines)-100:]
            }
            staticLines = lines
        }
    }

    sess, _ := auth.SessionFromContext(ctx)
    w.Header().Set("Content-Type", "text/html; charset=utf-8")
    if err := s.pages["service-detail"].ExecuteTemplate(w, "base.html", struct {
        serviceDetailData
        StaticLines []string
    }{
        serviceDetailData: serviceDetailData{
            basePage:  s.basePage(r),
            Name:      name,
            Subdomain: subdomain,
            Image:     image,
            Status:    status,
            Uptime:    uptime,
            Logs:      logs,
            Env:       envVars,
            Storage:   storage,
            IsAdmin:   auth.IsAdmin(sess),
            ActiveLog: activeLog,
        },
        StaticLines: staticLines,
    }); err != nil {
        log.Printf("service-detail template error: %v", err)
    }
}
```

**Implementation note on env vars**: Reading env vars requires a new method on the Incus client to read container config keys prefixed with `environment.`. This is separate from `ReadFile`. Add a `GetContainerEnv(name string) (map[string]string, error)` method to `install.IncusClient` and `incus.Client` that calls `c.c.GetInstance(name, "")` and extracts `Config` keys matching `environment.*`.

Since this requires more interface work, implement env var reading as follows:

In `install.IncusClient`, add:
```go
GetContainerEnv(name string) (map[string]string, error)
```

In `incus.Client`:
```go
func (c *Client) GetContainerEnv(name string) (map[string]string, error) {
    inst, _, err := c.c.GetInstance(name)
    if err != nil {
        return nil, err
    }
    env := make(map[string]string)
    for k, v := range inst.Config {
        after, ok := strings.CutPrefix(k, "environment.")
        if !ok {
            continue
        }
        env[after] = v
    }
    return env, nil
}
```

In `install_test.go` mock, add: `func (m *mockIncus) GetContainerEnv(name string) (map[string]string, error) { return nil, nil }`

Then in `handleServiceDetail`, replace the placeholder env var block:
```go
var envVars []envVar
rawEnv, _ := s.incus.GetContainerEnv(name)
secretWords := []string{"secret", "password", "key"}
keys := make([]string, 0, len(rawEnv))
for k := range rawEnv {
    keys = append(keys, k)
}
sort.Strings(keys)
for _, k := range keys {
    isSecret := false
    lower := strings.ToLower(k)
    for _, w := range secretWords {
        if strings.Contains(lower, w) {
            isSecret = true
            break
        }
    }
    v := rawEnv[k]
    if isSecret {
        v = "•••"
    }
    envVars = append(envVars, envVar{Key: k, Value: v, Secret: isSecret})
}
```

- [ ] **Step 5: Add routes and template loading**

In `New()`, add to `pages` map:
```go
"service-detail": parsePage("service-detail"),
```

In the route registration block, add:
```go
s.mux.Handle("GET /services/{name}", wrapAdmin(s.handleServiceDetail))
s.mux.Handle("GET /services/{name}/destroy/confirm", wrapAdmin(s.handleServiceDestroyConfirm))
```

Remove:
```go
s.mux.Handle("GET /services/{name}/logs", wrapAdmin(s.handleServiceLogs))
```

Add `handleServiceDestroyConfirm`:
```go
func (s *Server) handleServiceDestroyConfirm(w http.ResponseWriter, r *http.Request) {
    name := r.PathValue("name")
    var exists int
    _ = s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM services WHERE name=?", name).Scan(&exists)
    if exists == 0 {
        http.NotFound(w, r)
        return
    }
    w.Header().Set("Content-Type", "text/html; charset=utf-8")
    if err := s.pages["service-detail-confirm"].ExecuteTemplate(w, "base.html", struct {
        basePage
        Name string
    }{s.basePage(r), name}); err != nil {
        log.Printf("service-detail-confirm template error: %v", err)
    }
}
```

Alternatively, the confirm page can be inlined as a very small template. Since the confirm page is just one form, use a minimal standalone template `service-detail-confirm.html` or render it from `service-detail.html` with a flag. The simplest approach: add `"service-detail-confirm": parseStandalone("service-detail-confirm")` and create a minimal template file.

**Simplest approach**: skip the separate confirm page and embed the confirm view inside `service-detail.html` using a URL fragment `#destroy-confirm`. The no-JS flow uses a `<a href="/services/{name}#destroy-confirm">` link which shows the confirm section via CSS `:target`. The confirm form then POSTs to `/services/{name}/destroy`.

If `handleServiceDestroyConfirm` is not needed, remove it from the routes. Check the spec — the spec says:
> `GET /services/{name}/destroy/confirm` → renders the "Are you sure?" confirmation page for the no-JS destroy flow

Keep the separate route and template for clean no-JS support.

- [ ] **Step 6: Create `internal/server/templates/service-detail.html`**

Model the template on the design sketch at `~/bases/design-system/service-detail.html`. Key structure:

```html
{{ define "content" }}
{{/* This page overrides body layout for full-height — inject via a page-level class */}}
<div class="service-page">

  <nav class="service-breadcrumb">
    <a href="/services" class="breadcrumb-link">
      <svg ...><!-- left chevron --></svg>
      Services
    </a>
  </nav>

  <header class="service-header">
    <div class="service-identity">
      <div class="service-name">
        {{ .Name }}
        {{- if eq .Status "running" }}
        <span class="badge badge--running"><span class="badge-dot"></span>Running</span>
        {{- else if eq .Status "starting" }}
        <span class="badge badge--starting"><span class="badge-dot"></span>Starting</span>
        {{- else if eq .Status "error" }}
        <span class="badge badge--error"><span class="badge-dot"></span>Error</span>
        {{- else }}
        <span class="badge badge--stopped"><span class="badge-dot"></span>Stopped</span>
        {{- end }}
      </div>
      <div class="service-meta">
        <span class="service-meta-item">
          <a href="https://{{ .Subdomain }}" target="_blank">{{ .Subdomain }}</a>
        </span>
        <span class="service-meta-sep">·</span>
        <span class="service-meta-item">{{ .Uptime }}</span>
        <span class="service-meta-sep">·</span>
        <span class="service-meta-item">{{ .Image }}</span>
      </div>
    </div>

    {{ if .IsAdmin }}
    <div class="service-controls-wrap">
      <div class="service-controls">
        {{ if eq .Status "running" }}
        <form action="/services/{{ .Name }}/stop" method="post">
          <button class="btn btn--secondary">Stop service</button>
        </form>
        {{ else if eq .Status "stopped" }}
        <form action="/services/{{ .Name }}/start" method="post">
          <button class="btn btn--primary">Start service</button>
        </form>
        {{ end }}
        <a href="/services/{{ .Name }}/destroy/confirm" class="btn btn--danger" id="destroy-trigger">Destroy…</a>
      </div>
      <div class="destroy-confirm" id="destroy-confirm">
        <span class="destroy-confirm-msg">Permanently destroy {{ .Name }}?</span>
        <form action="/services/{{ .Name }}/destroy" method="post">
          <button class="btn btn--danger btn--sm">Yes, destroy</button>
        </form>
        <button class="btn btn--ghost btn--sm" id="destroy-cancel">Cancel</button>
      </div>
    </div>
    {{ end }}
  </header>

  <div class="tab-bar" role="tablist">
    {{ if .Logs }}
    <a href="#logs" class="tab-btn" role="tab">Logs</a>
    {{ end }}
    <a href="#env" class="tab-btn" role="tab">Environment</a>
    <a href="#storage" class="tab-btn" role="tab">Storage</a>
  </div>

  <div class="tab-content">

    {{ if .Logs }}
    <section class="tab-panel" id="logs">
      <div class="log-panel-header">
        <div class="log-live-indicator">
          <span class="log-live-dot" id="live-dot"></span>
          <span class="log-live-label" id="live-label">Paused</span>
        </div>
        <div class="log-header-actions">
          {{ if gt (len .Logs) 1 }}
          <div class="log-file-select-wrap">
            <form method="get" action="/services/{{ .Name }}#logs">
              <select name="log" class="log-file-select" onchange="this.form.submit()">
                {{ range .Logs }}
                <option value="{{ .Index }}" {{ if eq .Index $.ActiveLog }}selected{{ end }}>{{ .Label }}</option>
                {{ end }}
              </select>
            </form>
          </div>
          {{ end }}
          <button class="log-action-btn" id="log-clear">Clear</button>
        </div>
      </div>
      <div class="log-body" id="log-body">
        {{ range .StaticLines }}
        <div class="log-line">
          <span class="log-ts"></span>
          <span class="log-msg">{{ . }}</span>
        </div>
        {{ end }}
      </div>
      <button class="log-jump-btn" id="log-jump" hidden>↓ Latest</button>
    </section>
    {{ end }}

    <section class="tab-panel" id="env">
      <div class="env-panel">
        <h2 class="env-section-title">Environment Variables</h2>
        {{ if .Env }}
        <div class="env-rows">
          {{ range .Env }}
          <div class="env-row">
            <span class="env-key">{{ .Key }}</span>
            <span class="env-value{{ if .Secret }} env-value--secret{{ end }}">{{ .Value }}</span>
          </div>
          {{ end }}
        </div>
        {{ else }}
        <p class="env-empty">No environment variables configured.</p>
        {{ end }}
      </div>
    </section>

    <section class="tab-panel" id="storage">
      <div class="storage-panel">
        <h2 class="storage-section-title">Storage Mounts</h2>
        {{ if .Storage }}
        <div class="storage-rows">
          {{ range .Storage }}
          <div class="storage-row">
            <span class="storage-label">{{ .Label }}</span>
            <span class="storage-path">{{ .HostPath }}</span>
          </div>
          {{ end }}
        </div>
        {{ else }}
        <p class="storage-empty">No storage mounts configured.</p>
        {{ end }}
      </div>
    </section>

  </div><!-- .tab-content -->
</div><!-- .service-page -->
{{ end }}
```

Also create `internal/server/templates/service-detail-confirm.html` for the no-JS destroy confirmation:

```html
{{ define "content" }}
<div class="page-header">
  <h1 class="page-title">Destroy {{ .Name }}?</h1>
</div>
<p>This will permanently destroy the <strong>{{ .Name }}</strong> service and its container. Data directories are not removed.</p>
<div style="display:flex;gap:var(--sp-3);margin-top:var(--sp-6)">
  <form action="/services/{{ .Name }}/destroy" method="post">
    <button class="btn btn--danger">Yes, destroy {{ .Name }}</button>
  </form>
  <a href="/services/{{ .Name }}" class="btn btn--secondary">Cancel</a>
</div>
{{ end }}
```

- [ ] **Step 7: Run tests**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/... -run TestHandleServiceDetail -v"
```

Expected: PASS.

- [ ] **Step 8: Build and smoke-test in browser**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go build ./... && ./bases 2>&1 &"
```

Navigate to `http://bases-dev:8080/services/wiki` (or any installed service name) in a browser and verify the page renders with tabs, service header, and metadata.

- [ ] **Step 9: Lint**

```bash
ssh bases-dev "cd /home/bases/src && golangci-lint run ./internal/server/..."
```

- [ ] **Step 10: Commit**

```bash
git add internal/server/server.go \
        internal/server/templates/service-detail.html \
        internal/server/templates/service-detail-confirm.html \
        internal/install/install.go \
        internal/install/install_test.go \
        internal/incus/incus.go
git commit -m "feat: add service detail page with env, storage, and static log viewer"
```

---

## Task 6: SSE log stream handler + client-side JS

**Files:**
- Modify: `internal/server/server.go`
- Modify: `internal/server/templates/service-detail.html`

- [ ] **Step 1: Write a minimal failing test for the SSE route**

```go
func TestHandleServiceLogsStream_NotFound(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	rr := get(t, srv, "/services/doesnotexist/logs/stream?log=0")
	if rr.Code != http.StatusNotFound {
		t.Errorf("code: got %d, want %d", rr.Code, http.StatusNotFound)
	}
}

func TestHandleServiceLogsStream_NoLogs(t *testing.T) {
	t.Parallel()
	srv, database := newTestServerWithDB(t)
	insertTestServiceFull(t, database, "running", testSourcePath)
	// testSourcePath has no Basefile, so bf.Logs will be empty → 400
	rr := get(t, srv, "/services/marki/logs/stream?log=0")
	if rr.Code != http.StatusBadRequest {
		t.Errorf("code: got %d, want %d", rr.Code, http.StatusBadRequest)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/... -run TestHandleServiceLogsStream -v"
```

Expected: `FAIL` — route does not exist.

- [ ] **Step 3: Add route in `New()`**

```go
s.mux.Handle("GET /services/{name}/logs/stream", wrapAdmin(s.handleServiceLogsStream))
```

- [ ] **Step 4: Implement `handleServiceLogsStream`**

Ensure these packages are in the import block: `"encoding/json"`, `"fmt"`, `"time"`, `"strings"`, `"path/filepath"`, `"strconv"`, `"bases/internal/basefile"`.

```go
func (s *Server) handleServiceLogsStream(w http.ResponseWriter, r *http.Request) {
    name := r.PathValue("name")
    ctx := r.Context()

    // 1. Look up service
    var dummy string
    if err := s.db.QueryRowContext(ctx, "SELECT name FROM services WHERE name=?", name).Scan(&dummy); errors.Is(err, sql.ErrNoRows) {
        http.NotFound(w, r)
        return
    }

    // 2. Read Basefile and validate log index
    sourcesDir := "/var/lib/bases/sources"
    bf, bfErr := basefile.Parse(filepath.Join(sourcesDir, name))
    logIndexStr := r.URL.Query().Get("log")
    logIndex := 0
    if logIndexStr != "" {
        if n, err := strconv.Atoi(logIndexStr); err == nil {
            logIndex = n
        }
    }
    if bfErr != nil || bf == nil || logIndex < 0 || logIndex >= len(bf.Logs) {
        http.Error(w, "log index out of range", http.StatusBadRequest)
        return
    }
    logPath := bf.Logs[logIndex]

    // 3. Set SSE headers
    flusher, ok := w.(http.Flusher)
    if !ok {
        http.Error(w, "streaming unsupported", http.StatusInternalServerError)
        return
    }
    w.Header().Set("Content-Type", "text/event-stream")
    w.Header().Set("Cache-Control", "no-cache")
    w.Header().Set("X-Accel-Buffering", "no")

    sendLine := func(line string) {
        data, _ := json.Marshal(map[string]string{"line": line})
        fmt.Fprintf(w, "data: %s\n\n", data)
        flusher.Flush()
    }
    sendError := func(msg string) {
        fmt.Fprintf(w, "event: error\ndata: %s\n\n", msg)
        flusher.Flush()
    }

    // 4. Read initial content; send last 100 lines
    content, err := s.incus.ReadFile(name, logPath)
    if err != nil {
        sendError("container not running")
        return
    }
    lines := strings.Split(strings.TrimRight(string(content), "\n"), "\n")
    if len(lines) > 100 {
        lines = lines[len(lines)-100:]
    }
    for _, line := range lines {
        sendLine(line)
    }
    offset := len(content)

    // 5. Poll loop
    ticker := time.NewTicker(time.Second)
    defer ticker.Stop()
    for {
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
            newContent, readErr := s.incus.ReadFile(name, logPath)
            if readErr != nil {
                sendError("container not running")
                return
            }
            newSize := len(newContent)
            if newSize > offset {
                tail := newContent[offset:]
                for _, line := range strings.Split(strings.TrimRight(string(tail), "\n"), "\n") {
                    if line != "" {
                        sendLine(line)
                    }
                }
                offset = newSize
            } else if newSize < offset {
                // log rotation — re-read from beginning
                offset = 0
                for _, line := range strings.Split(strings.TrimRight(string(newContent), "\n"), "\n") {
                    sendLine(line)
                }
                offset = newSize
            }
        }
    }
}
```

Add `"encoding/json"` and `"time"` to the import block if not already present.

- [ ] **Step 5: Run SSE tests**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/... -run TestHandleServiceLogsStream -v"
```

Expected: PASS (the 404 and 400 cases are tested without hitting Incus).

- [ ] **Step 6: Add client-side JS to `service-detail.html`**

Append before `{{ end }}` in the template:

```html
<script>
(function() {
  'use strict';

  // ── Tab switching ──────────────────────────────────────────────
  const tabBtns = document.querySelectorAll('.tab-btn');
  const tabPanels = document.querySelectorAll('.tab-panel');

  function showTab(id) {
    tabPanels.forEach(p => p.classList.toggle('active', p.id === id));
    tabBtns.forEach(b => b.classList.toggle('active', b.getAttribute('href') === '#' + id));
  }

  // Activate tab based on hash, defaulting to first panel
  function activateFromHash() {
    const hash = location.hash.replace('#', '');
    const ids = Array.from(tabPanels).map(p => p.id);
    showTab(ids.includes(hash) ? hash : ids[0]);
  }
  activateFromHash();
  window.addEventListener('hashchange', activateFromHash);

  // ── Destroy inline confirm ─────────────────────────────────────
  const destroyTrigger = document.getElementById('destroy-trigger');
  const destroyConfirm = document.getElementById('destroy-confirm');
  const destroyCancel  = document.getElementById('destroy-cancel');
  if (destroyTrigger && destroyConfirm) {
    destroyTrigger.addEventListener('click', function(e) {
      e.preventDefault();
      destroyConfirm.classList.add('visible');
    });
    if (destroyCancel) {
      destroyCancel.addEventListener('click', function() {
        destroyConfirm.classList.remove('visible');
      });
    }
  }

  // ── Log streaming ──────────────────────────────────────────────
  const logBody  = document.getElementById('log-body');
  const liveDot  = document.getElementById('live-dot');
  const liveLabel = document.getElementById('live-label');
  const logClear = document.getElementById('log-clear');
  const logJump  = document.getElementById('log-jump');
  if (!logBody) return; // no log panel

  let es = null;
  let activeLog = {{ .ActiveLog }};
  let atBottom = true;

  const serviceName = {{ .Name | printf "%q" }};

  // Timestamp patterns
  const TS_PATTERNS = [
    { re: /^(\d{4}\/\d{2}\/\d{2} \d{2}:\d{2}:\d{2})\s+(.*)$/, ts: 1, msg: 2 },
    { re: /^(\d{2}:\d{2}:\d{2})\s+(.*)$/, ts: 1, msg: 2 },
    { re: /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})?)\s+(.*)$/, ts: 1, msg: 2 },
    { re: /^([A-Z][a-z]{2}\s+\d{1,2} \d{2}:\d{2}:\d{2})\s+(.*)$/, ts: 1, msg: 2 },
  ];

  function parseLevel(msg) {
    const l = msg.toLowerCase();
    if (/\berr(or|:)?\b/.test(l)) return 'error';
    if (/\bwarn\b/.test(l))       return 'warn';
    if (/\b(ok|success|started|listening)\b/.test(l)) return 'ok';
    return '';
  }

  function appendLine(rawLine) {
    if (!rawLine) return;
    const div = document.createElement('div');
    div.className = 'log-line new';
    setTimeout(() => div.classList.remove('new'), 300);

    let ts = '', msg = rawLine;
    for (const p of TS_PATTERNS) {
      const m = rawLine.match(p.re);
      if (m) { ts = m[p.ts]; msg = m[p.msg]; break; }
    }

    const level = parseLevel(msg);
    if (level) div.classList.add('log-line--' + level);

    const tsEl  = document.createElement('span');
    tsEl.className = 'log-ts';
    // Show only time portion (last 8 chars if "YYYY/MM/DD HH:MM:SS")
    tsEl.textContent = ts.length > 8 ? ts.slice(-8) : ts;

    const msgEl = document.createElement('span');
    msgEl.className = 'log-msg';
    msgEl.textContent = msg;

    div.appendChild(tsEl);
    div.appendChild(msgEl);
    logBody.appendChild(div);

    if (atBottom) logBody.scrollTop = logBody.scrollHeight;
  }

  function setLive(streaming) {
    liveDot.classList.toggle('streaming', streaming);
    liveLabel.classList.toggle('streaming', streaming);
    liveLabel.textContent = streaming ? 'Live' : 'Paused';
  }

  function startStream(logIndex) {
    if (es) { es.close(); es = null; }
    setLive(false);
    es = new EventSource('/services/' + serviceName + '/logs/stream?log=' + logIndex);
    es.onopen = () => setLive(true);
    es.onmessage = function(e) {
      const parsed = JSON.parse(e.data);
      appendLine(parsed.line);
    };
    // Protocol/network error — connection dropped
    es.onerror = function() { setLive(false); };
    // Server-sent named event: error — e.g. container stopped
    es.addEventListener('error', function(e) {
      if (e.data) {
        appendLine('— ' + e.data + ' —');
        setLive(false);
        es.close();
        es = null;
      }
    });
  }

  // ── Log file selector ──────────────────────────────────────────
  const logSelect = document.querySelector('.log-file-select');
  if (logSelect) {
    logSelect.addEventListener('change', function() {
      activeLog = parseInt(this.value, 10);
      logBody.innerHTML = '';
      startStream(activeLog);
    });
    // Suppress native form submit — we handle via JS
    logSelect.closest('form').addEventListener('submit', e => e.preventDefault());
  }

  // ── Clear button ───────────────────────────────────────────────
  if (logClear) {
    logClear.addEventListener('click', () => { logBody.innerHTML = ''; });
  }

  // ── Jump-to-latest button ──────────────────────────────────────
  logBody.addEventListener('scroll', function() {
    atBottom = logBody.scrollTop + logBody.clientHeight >= logBody.scrollHeight - 4;
    if (logJump) logJump.hidden = atBottom;
  });
  if (logJump) {
    logJump.addEventListener('click', function() {
      logBody.scrollTop = logBody.scrollHeight;
    });
  }

  // ── Start streaming when Logs tab is visible ───────────────────
  const logsPanel = document.getElementById('logs');
  if (logsPanel) {
    // Start stream immediately if logs tab is active
    if (logsPanel.classList.contains('active')) {
      logBody.innerHTML = ''; // clear static render
      startStream(activeLog);
    }
    // Start stream when user switches to logs tab
    tabBtns.forEach(btn => {
      if (btn.getAttribute('href') === '#logs') {
        btn.addEventListener('click', function() {
          if (!es) {
            logBody.innerHTML = '';
            startStream(activeLog);
          }
        });
      }
    });
    // Stop stream when leaving logs tab
    tabBtns.forEach(btn => {
      if (btn.getAttribute('href') !== '#logs') {
        btn.addEventListener('click', function() {
          if (es) { es.close(); es = null; setLive(false); }
        });
      }
    });
  }
})();
</script>
```

- [ ] **Step 7: Run all server tests**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/... -v 2>&1 | tail -30"
```

- [ ] **Step 8: Build and smoke-test SSE in browser**

Start the server, navigate to a running service's detail page, and verify the live indicator turns green and log lines appear.

- [ ] **Step 9: Lint**

```bash
ssh bases-dev "cd /home/bases/src && golangci-lint run ./internal/server/..."
```

- [ ] **Step 10: Commit**

```bash
git add internal/server/server.go internal/server/templates/service-detail.html
git commit -m "feat: add SSE log stream handler and client-side log viewer JS"
```

---

## Task 7: CSS

**Files:**
- Modify: `internal/server/static/style.css`

- [ ] **Step 1: Extract CSS from design sketch**

Read `~/bases/design-system/service-detail.html` and locate the `<style>` block. Copy all class definitions into `internal/server/static/style.css`, appended after the existing rules.

Classes to add (from the design sketch's inline `<style>` block):
- `.service-page`, `.service-breadcrumb`, `.breadcrumb-link`
- `.service-header`, `.service-identity`, `.service-name`, `.service-meta`, `.service-meta-sep`, `.service-meta-item`
- `.service-controls-wrap`, `.service-controls`, `.destroy-confirm`, `.destroy-confirm-msg`
- `.tab-bar`, `.tab-btn`, `.tab-content`, `.tab-panel`
- `.log-panel-header`, `.log-live-indicator`, `.log-live-dot`, `.log-live-label`
- `.log-header-actions`, `.log-action-btn`, `.log-body`, `.log-line`, `.log-ts`, `.log-msg`
- `.log-line--ok`, `.log-line--warn`, `.log-line--error`, `.log-line--info`
- `.log-jump-btn`, `.log-file-select-wrap`, `.log-file-select`
- `.env-panel`, `.env-section-title`, `.env-rows`, `.env-row`, `.env-key`, `.env-value`, `.env-value--secret`
- `.storage-panel`, `.storage-section-title`, `.storage-rows`, `.storage-row`, `.storage-label`, `.storage-path`
- `@keyframes pulse` (for live dot animation)

Also add `cell-uptime` for the services list uptime column (same width styling as `cell-mono`):

```css
.cell-uptime {
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  white-space: nowrap;
  width: 8ch;
}
```

Also add styles for the full-height body layout required by the service detail page. These must only apply on the detail page — use a `.service-page` parent class to scope them, or add a `<style>` block in the template itself (preferred to avoid affecting other pages):

```css
/* service-detail full-height layout — scoped to .service-page wrapper */
body:has(.service-page) {
  height: 100dvh;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
```

If `body:has()` is a concern for browser support, add the inline `<style>` block directly in `service-detail.html` instead (matching the design sketch approach).

- [ ] **Step 2: Build (CSS is static, no compilation needed)**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go build ./..."
```

- [ ] **Step 3: Visual smoke-test**

Load the service detail page in a browser with dark and light themes. Verify:
- Full-height layout fills the viewport
- Tabs switch panels
- Log body scrolls independently
- Badges have correct colors
- Env vars with `Secret: true` show `•••`
- Storage entries are listed

- [ ] **Step 4: Commit**

```bash
git add internal/server/static/style.css
git commit -m "feat: add service-detail CSS from design sketch"
```

---

## Final verification

- [ ] **Run full test suite**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./... 2>&1 | tail -30"
```

Expected: all PASS.

- [ ] **Run linter**

```bash
ssh bases-dev "cd /home/bases/src && golangci-lint run ./..."
```

Expected: no issues.

- [ ] **Build**

```bash
ssh bases-dev "cd /home/bases/src && /usr/local/go/bin/go build ./..."
```
