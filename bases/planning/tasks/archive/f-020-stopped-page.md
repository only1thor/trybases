# F-020 — Service stopped page

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-020
**Spec ref:** §2 (Caddy integration), §7 (Lifecycle)
**Status:** Open
**Created:** 2026-03-18
**Package:** `internal/caddy`, `internal/lifecycle`, `internal/server`

---

## Scope decision

F-020 changes the Stop lifecycle to replace the Caddy route (pointing at the container) with a Caddy route pointing at a bases-served stopped page, rather than removing the route entirely. Start reverses this. The stopped page is served by bases itself, embedded in the binary.

This means the subdomain is always routed — operators and users see a clear "unavailable" page instead of a Caddy 502/404 when a service is stopped.

---

## Design decisions

### 1. Who serves the stopped page

bases's own HTTP server (same process as the management UI) serves the stopped page at `GET /stopped/<name>`. The handler uses the name from the URL; no DB lookup is required. The page is rendered from an embedded template.

This avoids any external dependency (no separate static file server, no additional process). The bases web server is already running when a service is stopped.

### 2. HTTP status code

The stopped page handler returns **HTTP 503 Service Unavailable**. This is semantically correct (the service exists but is temporarily unavailable) and ensures monitoring tools and uptime checkers report the service as down rather than up.

### 3. Caddy routing for stopped services

When a service is stopped, bases calls `caddy.AddRoute(subdomain, stoppedTarget)` where:

```
stoppedTarget = "localhost:<hostPort>/stopped/<name>"
```

`<hostPort>` is the port extracted from the bases `listen` config field (e.g. `0.0.0.0:8090` → `8090`).

Caddy proxies the request to `localhost:8090/stopped/<name>`. bases's stopped-page handler strips the `/stopped/` prefix and renders the page with the service name.

**Important:** Caddy's reverse_proxy to `localhost:8090/stopped/marki` means Caddy sends the request to `localhost:8090` with path `/stopped/marki`. bases's route `GET /stopped/{name}` matches this. No path stripping needed on the bases side — Caddy preserves the path as-is in a standard reverse_proxy.

### 4. `caddy.AddRoute` target format

The current `AddRoute` function accepts a `host:port` target string. For the stopped page, the target includes a path: `localhost:8090/stopped/marki`. If the current Caddy client passes the target directly to Caddy's `reverse_proxy` directive, a path in the target may not be supported by Caddy's admin API route format.

**Resolution:** Caddy's JSON config `reverse_proxy` handler accepts upstreams as `host:port` only; it does not support path prefixes in the upstream address. The stopped-page routing must use a **different Caddy route structure**: instead of `reverse_proxy`, use a `static_response` handler or a `rewrite` + `reverse_proxy` combination.

**Chosen approach:** The stopped-page Caddy route uses a `reverse_proxy` to `localhost:<hostPort>` with a `rewrite` handler that prepends `/stopped/<name>` to the request URI. This is fully expressible in Caddy's JSON config.

Alternatively — and simpler — the stopped-page Caddy route uses `reverse_proxy` with the `rewrite` expressed as a Caddy `handle` chain:

```json
{
  "match": [{"host": ["marki.bases.fismen.no"]}],
  "handle": [
    {
      "handler": "rewrite",
      "uri": "/stopped/marki"
    },
    {
      "handler": "reverse_proxy",
      "upstreams": [{"dial": "localhost:8090"}]
    }
  ]
}
```

This rewrites all requests to the stopped subdomain to `/stopped/<name>`, then proxies to bases. The stopped-page handler at `GET /stopped/{name}` receives the rewritten path and renders the page.

**Implementation impact:** `caddy.AddRoute` must be extended (or a new `caddy.AddStoppedRoute(subdomain, name, hostPort string)` function added) to generate this two-handler Caddy route JSON rather than the single-handler reverse_proxy JSON. The existing `AddRoute` (for running services) is unchanged.

**Decision:** Add `caddy.AddStoppedRoute(subdomain, name, hostPort string) error` as a new method on the Caddy client and interface. `lifecycle.Stop` calls `AddStoppedRoute` instead of `RemoveRoute`. `lifecycle.Start` still calls `AddRoute` (unchanged — container IP:port target).

### 5. Stop lifecycle sequence (revised)

`lifecycle.Stop`:
1. Stop the container (unchanged).
2. Call `caddy.AddStoppedRoute(subdomain, name, hostPort)` (new — replaces `caddy.RemoveRoute`).
3. Update DB status to `stopped` (unchanged).

No rollback change: if `AddStoppedRoute` fails, the container is already stopped. Log the error and return it; DB status is not updated to `stopped` (same as current behaviour on Caddy error).

### 6. Start lifecycle sequence (unchanged in structure)

`lifecycle.Start`:
1. Start container, wait for IP (unchanged).
2. Call `caddy.AddRoute(subdomain, target)` where target is `<containerIP>:<port>` (unchanged).
3. Update DB status to `running` (unchanged).

No change needed: `AddRoute` on start already replaces whatever route exists for the subdomain.

### 7. Destroy lifecycle sequence (unchanged)

`lifecycle.Destroy` calls `caddy.RemoveRoute` (unchanged — destroy removes the route entirely, no stopped page needed).

### 8. `hostPort` availability in lifecycle.Deps

`lifecycle.Deps` currently contains `Incus`, `Caddy`, and `DB`. A new field `HostPort string` is added — the port portion of the bases listen address. This is extracted from the bases config in `main.go` and passed into `lifecycle.Deps` at server startup.

A helper `portFromAddr(addr string) (string, error)` extracts the port from `"0.0.0.0:8090"` → `"8090"`. This lives in a small utility (either in `internal/lifecycle` or `internal/config`).

### 9. Stopped page template

`internal/server/templates/stopped.html` defines `{{ define "stopped" }}`:

```html
<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <title>{{ .Name }} — Unavailable</title>
  <link rel="stylesheet" href="/static/style.css">
</head>
<body>
  <main>
    <h1>{{ .Name }}</h1>
    <p>This service is currently stopped.</p>
  </main>
</body>
</html>
```

The handler renders this with `data = struct{ Name string }{ Name: name }` and sets `Content-Type: text/html` and status 503.

Note: the stopped page references `/static/style.css` which is served by bases. When Caddy proxies a request for `marki.bases.fismen.no` to bases's stopped page, the browser's subsequent request for `/static/style.css` goes to `marki.bases.fismen.no/static/style.css` — which Caddy also proxies to bases (via the rewrite, which maps all paths to `/stopped/marki`). This means the stylesheet request gets rewritten to `/stopped/marki` too, which is wrong.

**Revised approach:** The stopped page uses **inline minimal CSS** (no external stylesheet reference). This avoids the path-rewrite problem entirely. The inline CSS is kept minimal: `body { font-family: system-ui; max-width: 600px; margin: 4rem auto; padding: 0 1rem; }`.

### 10. Route for `GET /stopped/{name}`

Added to bases's HTTP mux in `server.go`:

```go
mux.HandleFunc("GET /stopped/{name}", s.handleStoppedPage)
```

`handleStoppedPage` extracts `name := r.PathValue("name")`, sets status 503, renders the `stopped` template.

---

## UX Checklist

**Action: User navigates to a stopped service's subdomain**

- **Q1 — While waiting:** The Caddy route points to bases; bases renders the stopped page synchronously. No meaningful wait — page renders immediately.
- **Q2 — On error:** N/A — the stopped page handler has no meaningful error state. If template rendering fails, bases returns 500 (standard Go template error handling).
- **Q3 — On success:** User sees "This service is currently stopped" with the service name. HTTP 503.

**Action: Operator clicks Stop in the UI**

- **Q1 — While waiting:** Unchanged from F-012 — button dims, row appears locked.
- **Q2 — On error:** If `AddStoppedRoute` fails, the stop handler returns the error inline in the row (same error partial as F-012). Container is already stopped; Caddy route is in an unknown state. Error message makes this clear.
- **Q3 — On success:** Row updates with `stopped` status and Start button (same as F-012). Service subdomain now serves the stopped page.

---

## Test discussion

### Unit tests — `internal/caddy`

| # | Test | What it checks |
|---|------|----------------|
| T-C-01 | `TestAddStoppedRoute_CallsMadeCorrectly` | `AddStoppedRoute` sends correct JSON to Caddy (rewrite + reverse_proxy handlers) |
| T-C-02 | `TestAddStoppedRoute_ErrorPropagated` | Caddy returns 500 → `AddStoppedRoute` returns error |

These use `httptest.NewServer` as a mock Caddy admin API (same pattern as existing caddy tests).

### HTTP tests — `internal/server/server_test.go`

| # | Test | What it checks |
|---|------|----------------|
| T-S-01 | `TestStoppedPage_Status503` | `GET /stopped/marki` returns 503 |
| T-S-02 | `TestStoppedPage_BodyContainsName` | Response body contains "marki" |
| T-S-03 | `TestStoppedPage_NonexistentService` | `GET /stopped/nonexistent` returns 503 with "nonexistent" in body |
| T-S-04 | `TestServiceStop_CallsAddStoppedRoute` | After `POST /services/marki/stop`, mock Caddy's `AddStoppedRoute` was called (not `RemoveRoute`) |
| T-S-05 | `TestServiceStart_CallsAddRoute` | After `POST /services/marki/start`, mock Caddy's `AddRoute` was called (not `AddStoppedRoute`) |

**Mock extension:** `mockCaddy` in `server_test.go` gains:
- `AddStoppedRoute(subdomain, name, hostPort string) error` method
- `addStoppedRouteCalled bool` field (set to true when called)
- `removeRouteCalled bool` field (for verifying T-S-04: `RemoveRoute` should NOT be called on stop)

**lifecycle.Deps extension:** `HostPort string` field added. Tests pass `"8090"` as `HostPort`.

**`mockCaddy` interface extension:** `CaddyClient` interface in `internal/lifecycle` gains `AddStoppedRoute(subdomain, name, hostPort string) error`. `mockCaddy` in `internal/lifecycle/lifecycle_test.go` implements it.

**Total new tests:** 7 (2 caddy + 5 server). Existing tests: adjusted to account for interface changes (mock must implement new method).

---

## Tasks

### T-001 — Write tests (test-first)

Write all 7 new test cases.

**Files to modify/create:**
- `internal/caddy/caddy_test.go` — T-C-01, T-C-02 (extend existing file)
- `internal/server/server_test.go` — T-S-01 through T-S-05
- Extend `mockCaddy` in `server_test.go` with `AddStoppedRoute` method and tracking fields
- Extend `mockCaddy` in `lifecycle_test.go` with `AddStoppedRoute` method (stub, returns nil)

**Verification:** Tests fail due to missing implementations. Expected.

---

### T-002 — Implement `AddStoppedRoute` in `internal/caddy`

1. Add `AddStoppedRoute(subdomain, name, hostPort string) error` to the `CaddyClient` interface in `internal/caddy/caddy.go`.
2. Implement `AddStoppedRoute` on the `Client` struct. It constructs and PUT/POSTs the Caddy route JSON with `rewrite` + `reverse_proxy` handlers (see design decision §4).
3. The `@id` used for the stopped route is the same as the running route (`service-<name>`). When `AddRoute` is called on start, it overwrites the stopped route. When `AddStoppedRoute` is called on stop, it overwrites the running route. One route ID per service, always.

Route JSON for stopped state:
```json
{
  "@id": "service-<name>",
  "match": [{"host": ["<subdomain>"]}],
  "handle": [
    {"handler": "rewrite", "uri": "/stopped/<name>"},
    {"handler": "reverse_proxy", "upstreams": [{"dial": "localhost:<hostPort>"}]}
  ]
}
```

**Files to modify:**
- `internal/caddy/caddy.go`

---

### T-003 — Add `AddStoppedRoute` to `lifecycle.CaddyClient` interface; update `lifecycle.Stop`

1. Add `AddStoppedRoute(subdomain, name, hostPort string) error` to `lifecycle.CaddyClient` interface in `internal/lifecycle/lifecycle.go`.
2. Add `HostPort string` to `lifecycle.Deps`.
3. In `lifecycle.Stop`: replace `s.Caddy.RemoveRoute(subdomain)` with `s.Caddy.AddStoppedRoute(subdomain, name, s.HostPort)`.
4. Error handling: same as the current `RemoveRoute` call — if `AddStoppedRoute` fails, return the error (container is already stopped, Caddy route is not updated).

**Files to modify:**
- `internal/lifecycle/lifecycle.go`

---

### T-004 — Add stopped page handler and template to `internal/server`

1. Create `internal/server/templates/stopped.html` with the `stopped` named template (inline CSS, no external stylesheet reference — see design decision §9).
2. In `server.go`, add `GET /stopped/{name}` route → `s.handleStoppedPage`.
3. `handleStoppedPage`: extract name from path, set `Content-Type: text/html`, write status 503, render `stopped` template with `struct{ Name string }{ Name: name }`.
4. Parse `stopped.html` into the server's template set at startup (alongside base.html and other templates). Since the stopped page is a standalone HTML document (not a `{{ template "content" . }}` slot page), it is parsed separately from the base template set.
5. Update `server.New` to accept `HostPort string` (needed to pass into `lifecycle.Deps`). OR: keep `lifecycle.Deps` construction in `main.go` entirely — pass the fully-constructed `Deps` to `server.New` as today. `HostPort` is set in `main.go` when constructing `lifecycle.Deps`. Either approach is fine; no change to `server.New` signature required if `Deps` is constructed externally.

**Files to create/modify:**
- `internal/server/templates/stopped.html` (new)
- `internal/server/server.go`

---

### T-005 — Update `main.go` to pass `HostPort` into `lifecycle.Deps`

1. Extract port from `cfg.Listen` (e.g. `"0.0.0.0:8090"` → `"8090"`) using `net.SplitHostPort` from the standard library.
2. Set `lifecycle.Deps.HostPort = port` in the `lifecycle.Deps` construction in the `"serve"` case.
3. Clear error if `cfg.Listen` is malformed (bases already validates `listen` is present; add port extraction with a startup error if the format is not `host:port`).

**Files to modify:**
- `cmd/bases/main.go`

---

### T-006 — Verification gate

Run on bases-dev:

```
go build ./...
go vet ./...
go test ./...
```

All three must exit 0. No regressions.

**Manual smoke check:**

1. In the UI, stop marki. Verify: marki's row updates to "stopped" with a Start button.
2. Navigate to `https://marki.bases.fismen.no`. Verify: browser shows the stopped page with "marki" and "currently stopped" text. HTTP status is 503 (check in browser devtools or with `curl -I`).
3. In the UI, start marki. Verify: marki's row updates to "running" with a Stop button.
4. Navigate to `https://marki.bases.fismen.no`. Verify: marki application is served (not the stopped page).
5. Destroy marki (`bases destroy marki`). Verify: the Caddy route is fully removed (navigating to `https://marki.bases.fismen.no` returns a Caddy error, not the stopped page).

---

## Verification gates summary

| Gate | Command / Action | Expected |
|------|-----------------|----------|
| Build | `go build ./...` | exit 0 |
| Vet | `go vet ./...` | exit 0 |
| Unit tests | `go test ./...` | exit 0, all tests pass |
| Browser: stopped page served | Navigate to stopped subdomain | 503 page with service name |
| Browser: stopped page after stop UI | Click Stop in UI, navigate to subdomain | Stopped page shown |
| Browser: running after start UI | Click Start in UI, navigate to subdomain | Application served |
| Browser: destroy removes route | Destroy service | No stopped page; Caddy 502/404 |

---

## Open questions

None. All design decisions resolved above.

- **Path rewrite approach for Caddy:** Confirmed — rewrite + reverse_proxy two-handler JSON in Caddy config. `AddStoppedRoute` generates this; `AddRoute` (running state) generates the existing single-handler reverse_proxy JSON.
- **Same `@id` for running and stopped routes:** Confirmed — one route ID per service, overwritten on state transition.
- **503 status code:** Confirmed — semantically correct, monitoring-friendly.
- **Inline CSS on stopped page:** Confirmed — avoids path-rewrite issue with stylesheet references.
- **`HostPort` in `lifecycle.Deps`:** Confirmed — extracted from `cfg.Listen` via `net.SplitHostPort` in `main.go`.
