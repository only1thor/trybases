# F-005 — Caddy Integration

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-005
**Spec ref:** §2 (Core stack), §5.4 step 7
**Status:** Closed
**Closed:** 2026-03-18
**Package:** `internal/caddy`

---

## Design decisions

**Package: `internal/caddy`.**
A single-purpose package. No external dependencies beyond the Go standard library (`net/http`, `encoding/json`). The only symbols F-007 needs are `AddRoute` and `RemoveRoute`. The package also exports a `Client` type that holds the admin API base URL, allowing tests to substitute an `httptest.Server` address.

**Talk to the Caddy admin API over HTTP, not by writing config files.**
Caddy exposes a REST API at `localhost:2019` by default. bases POSTs or PUTs JSON to this API to modify the running config. No Caddyfile is written or read. No `caddy reload` subprocess is invoked — the API applies changes immediately.

**Use Caddy named routes (`@id`).**
Caddy supports an `@id` field in any config node. Once a node is tagged with an `@id`, it can be retrieved, replaced, or deleted at `/id/<name>` without touching the rest of the config. This is the correct approach:

- Adding a route: `POST /config/apps/http/servers/bases/routes` with the route JSON carrying `"@id": "bases-route-<name>"`. If the route already exists the `@id` endpoint allows a PUT to replace it — this is how idempotency is achieved.
- Removing a route: `DELETE /id/bases-route-<name>`.

The full config replacement approach (GET entire config, splice, PUT entire config) is fragile under concurrent writes and breaks any config elements bases did not create. Named routes avoid both problems.

**Route JSON shape.**
Each route has the form:

```json
{
  "@id": "bases-route-<name>",
  "match": [{"host": ["<subdomain>"]}],
  "handle": [
    {
      "handler": "reverse_proxy",
      "upstreams": [{"dial": "<container-ip>:<port>"}]
    }
  ]
}
```

`<name>` is the service name from the Basefile. `<subdomain>` is the full subdomain string (e.g. `marki.bases.fismen.no`). `<container-ip>` comes from `incus.WaitForIP` (already implemented in F-003). `<port>` comes from the Basefile `port` field.

**Initialisation: ensure the Caddy HTTP server config exists.**
Caddy may start with an empty config (no `apps.http` section). `AddRoute` must first ensure the path `/config/apps/http/servers/bases/routes` exists before posting to it, or handle a 404 by bootstrapping the minimal server config. The bootstrap JSON is:

```json
{
  "listen": [":80", ":443"],
  "routes": []
}
```

POSTed to `/config/apps/http/servers/bases`. This must be idempotent — if the server already exists, skip the bootstrap. Check with a GET first.

**Client type and function signatures.**

```go
type Client struct {
    BaseURL    string        // e.g. "http://localhost:2019"
    HTTPClient *http.Client  // injectable for tests
}

func New(baseURL string) *Client

func (c *Client) AddRoute(name, subdomain, target string) error
// name: service name (used as route ID suffix)
// subdomain: full hostname, e.g. "marki.bases.fismen.no"
// target: "host:port", e.g. "10.0.0.5:3000"

func (c *Client) RemoveRoute(name string) error
// name: service name — derives the route ID "bases-route-<name>"
```

Callers in F-007 will hold a validated Basefile struct and an IP from `WaitForIP`. They construct `target` as `ip + ":" + strconv.Itoa(port)` and pass it directly.

**Error handling.**
All non-2xx responses from the Caddy API are wrapped as errors containing the HTTP status and the response body (truncated to 512 bytes). `RemoveRoute` returns `nil` if the route does not exist (404 from `/id/` endpoint is treated as success — idempotent delete). All errors are returned unwrapped so callers can use `errors.Is` on sentinel values or inspect with `errors.As` on a typed `CaddyAPIError`.

**No TLS between bases and Caddy admin API.**
The admin API runs on localhost. Plain HTTP is correct and expected.

---

## Implementation notes

1. The `@id` PUT endpoint only works for existing IDs — `AddRoute` tries PUT first, falls back to POST on 404 (first creation). Subsequent calls always PUT.
2. Caddy returns HTTP 200 with body "null" for non-existent map entries (not 404) — `ensureServer` checks for null body to detect absent server.
3. Bootstrap uses PUT (not POST) to `/config/apps/http/servers/bases` since the servers object is a map, not an array.
4. Bootstrap configures the bases server to listen on `:8080` (TLS termination is upstream on servo).
5. Caddy was installed on bases-dev for integration testing (it's not installed there by default — it runs on servo in production).

---

## Test discussion

### Unit tests (httptest.Server, no real Caddy)

All meaningful logic in this package is exercisable with an `httptest.Server` that records incoming requests and returns canned responses. These are the primary tests.

**T-001 — AddRoute happy path.**
httptest.Server handles:
- GET `/config/apps/http/servers/bases` → 200 (server exists, no bootstrap needed)
- POST `/config/apps/http/servers/bases/routes` → 200

Assert: POST body is valid JSON with correct `@id`, `match[0].host`, and `handle[0].upstreams[0].dial`. Assert: `AddRoute` returns nil.

**T-002 — AddRoute bootstraps server when absent.**
httptest.Server handles:
- GET `/config/apps/http/servers/bases` → 404
- POST `/config/apps/http/servers/bases` → 200 (bootstrap accepted)
- POST `/config/apps/http/servers/bases/routes` → 200

Assert: bootstrap POST body contains `listen` and empty `routes`. Assert: `AddRoute` returns nil.

**T-003 — AddRoute idempotency (route already exists, replace via PUT).**
First AddRoute does a POST; if Caddy returns a conflict (or if bases does a GET-then-PUT), the second call should PUT to `/id/bases-route-<name>` and succeed. Decide implementation approach during T-001 implementation; update test accordingly. The invariant is: calling `AddRoute` twice with the same name does not return an error.

**T-004 — RemoveRoute happy path.**
httptest.Server handles:
- DELETE `/id/bases-route-<name>` → 200

Assert: `RemoveRoute` returns nil.

**T-005 — RemoveRoute idempotent (route not found).**
httptest.Server handles:
- DELETE `/id/bases-route-<name>` → 404

Assert: `RemoveRoute` returns nil (not an error).

**T-006 — Caddy unreachable.**
`Client.BaseURL` points to a closed port (use httptest.Server, then close it before calling).
Assert: both `AddRoute` and `RemoveRoute` return a non-nil error. The error message must mention the operation (connection refused or similar).

**T-007 — Caddy API error response.**
httptest.Server returns 500 with a JSON body for any request.
Assert: `AddRoute` returns a non-nil error; the error string or `CaddyAPIError` contains the status code.

### Integration tests (real Caddy, build tag `integration`)

Tagged `//go:build integration`. Run with `go test -tags integration ./internal/caddy/`. These require Caddy to be running on bases-dev at `localhost:2019` with an empty or test config.

**T-008 (integration) — Full round-trip.**
- Call `AddRoute("test-svc", "test-svc.bases.fismen.no", "127.0.0.1:9999")`.
- GET `/id/bases-route-test-svc` from the real Caddy API and verify the returned JSON matches.
- Call `RemoveRoute("test-svc")`.
- GET `/id/bases-route-test-svc` → expect 404.
- Assert no error at each step.

No HTTP traffic through Caddy is verified in this test — that is the province of the full install flow (F-007).

---

## Open

(none)

## Closed

- [x] T-001: TEST — Write `internal/caddy/caddy_test.go`. Implement unit tests for AddRoute happy path (T-001 above), bootstrap when server absent (T-002), RemoveRoute happy path (T-004), RemoveRoute idempotent on 404 (T-005), Caddy unreachable (T-006), Caddy 500 error response (T-007).

- [x] T-002: IMPL — Implement `internal/caddy/caddy.go`: `Client` type, `New`, `AddRoute`, `RemoveRoute`. AddRoute must check for existing server config and bootstrap if absent. Route `@id` format: `bases-route-<name>`. Use `encoding/json` for marshalling; use `net/http` for all HTTP calls.

- [x] T-003: TEST — Write `internal/caddy/integration_test.go` with `//go:build integration`. Implement T-008 (full round-trip against real Caddy). Cleanup: always call `RemoveRoute("test-svc")` in a `defer` so the test route does not persist.

- [x] T-004: TEST — AddRoute idempotency test (T-003 above): once T-002 implementation is in place, write the idempotency unit test to match the chosen implementation strategy. (Depends on whether bases does GET-then-PUT or relies on Caddy returning a conflict status.)

- [x] T-005: VERIFY — Verification gate: `go build ./...`, `go vet ./...`, and `go test ./...` all exit 0 inside bases-dev VM. `go test -tags integration ./internal/caddy/` exits 0 with Caddy running. No test routes left in Caddy config after test run.
