# F-023 — Single-Caddy consolidation

> Task file managed by the PM agent. Do not edit directly.

**Type:** Feature
**Feature ref:** F-023 (features.md)
**Status:** CLOSED — all tasks complete.
**Created:** 2026-03-19
**Updated:** 2026-03-21 — T-008 final steps verified: marki install confirmed reachable
at `https://marki.bases.fismen.no/`; stopped page confirmed after `bases stop marki`.
All verification gates passed. Feature closed.

---

## What this delivers

bases moves from a two-Caddy architecture (servo edge Caddy + bases-dev inner Caddy) to a
single Caddy instance on bases-dev that owns TLS termination, per-service routing, and the
management UI route. servo's role becomes a dumb TCP port-forward of port 443 to
bases-dev's Tailscale IP.

The end state: a fresh bases-dev running with this change serves `https://bases.fismen.no`
and `https://*.bases.fismen.no` directly from its own Caddy. No servlet on servo. Certs
are issued via ACME DNS challenge using the Cloudflare plugin (wildcard + apex).

---

## Architecture decisions recorded

This feature supersedes AD-001 (two-layer Caddy routing). A new AD-016 entry must be
written in `planning/architecture.md` recording the single-Caddy decision and rationale.
The topology diagram must also be updated.

---

## Changes by component

### 1. `internal/config/config.go` — no new field needed

**Decision: `cfg.Domain` IS the management UI hostname.**

The domain field (e.g. `bases.fismen.no`) is the root domain. The management UI is served
at the domain root itself (`https://bases.fismen.no`). Services are at subdomains
(`https://<name>.bases.fismen.no`). No new config field is needed.

The previously-planned `admin_hostname` field is dropped. There is no `AdminHostname`
struct field, no `Hostname()` method, and no `admin_hostname` key in `bases.yaml`.

**bases.yaml is unchanged by this feature:**

```yaml
domain: bases.fismen.no
db: /var/lib/bases/bases.db
listen: 0.0.0.0:8090
sources_dir: /var/lib/bases/sources
```

---

### 2. `internal/caddy/caddy.go` — TLS bootstrap and management UI route

#### 2a. `ensureServer()` — port :443 and TLS automation

Change the bootstrap server config from plain HTTP on `:8080` to TLS on `:443`.

The bootstrap PUT body changes from:

```json
{
  "listen": [":8080"],
  "routes": []
}
```

to:

```json
{
  "listen": [":443"],
  "tls_connection_policies": [{}],
  "routes": []
}
```

TLS automation (cert issuance) is configured at the global Caddy level via the Caddyfile
(see §5 below), not per-route in the admin API. The `tls_connection_policies` key with an
empty policy object is sufficient to enable TLS on the listener and pick up the
globally-configured automation policy (DNS challenge via Cloudflare plugin).

**No other change to `ensureServer()`.**

#### 2b. New method `RegisterMgmtRoute(domain, listenPort string) error`

Add a new exported method to `*Client`:

```go
// RegisterMgmtRoute registers (or updates) the management UI Caddy route idempotently.
// domain is cfg.Domain (e.g. "bases.fismen.no") — the management UI is served at the
// domain root, not a subdomain.
// listenPort is the port bases itself listens on (e.g. "8090").
// Uses @id "bases-mgmt" so it is stable across restarts.
func (c *Client) RegisterMgmtRoute(domain, listenPort string) error
```

Implementation: call `ensureServer()`, then call the existing `upsertRoute` mechanism
with the following route body:

```json
{
  "@id": "bases-mgmt",
  "match": [{"host": ["bases.fismen.no"]}],
  "handle": [
    {
      "handler": "reverse_proxy",
      "upstreams": [{"dial": "localhost:8090"}]
    }
  ]
}
```

The `@id` is always `"bases-mgmt"` (stable, not derived from the service name pattern).
`upsertRoute` already handles the PUT-first / POST-fallback / purge-on-duplicate logic —
`RegisterMgmtRoute` constructs the body and delegates.

Note: `upsertRoute` currently hardcodes the route ID in the URL as
`/id/bases-route-<name>` and the POST path as
`/config/apps/http/servers/bases/routes`. `RegisterMgmtRoute` must either:
- Use `upsertRoute` with a different `name` argument that produces `@id "bases-mgmt"` —
  but `upsertRoute` currently formats the ID as `"bases-route-" + name`, which conflicts.
- OR: extract a lower-level helper `upsertRouteByID(id string, body []byte) error` that
  takes the full `@id` string, and have both `upsertRoute` and `RegisterMgmtRoute` call
  it.

**Preferred approach: extract `upsertRouteByID(id string, body []byte) error`.**
`upsertRoute(name, body)` becomes a thin wrapper:
`return c.upsertRouteByID("bases-route-"+name, body)`.
`RegisterMgmtRoute` calls `c.upsertRouteByID("bases-mgmt", body)`.

#### 2c. CaddyClient interface update

The `CaddyClient` interface (defined in `internal/lifecycle/lifecycle.go` and
`internal/server/server.go`) must gain the `RegisterMgmtRoute` method:

```go
RegisterMgmtRoute(domain, listenPort string) error
```

All mock implementations in `*_test.go` files must be updated accordingly.

---

### 3. `main.go` — call `RegisterMgmtRoute` on startup

After Caddy is confirmed reachable (i.e. after any existing `caddy.New(...)` call is made
and before `http.ListenAndServe`), add:

```go
_, listenPort, err := net.SplitHostPort(cfg.Listen)
if err != nil {
    return fmt.Errorf("parsing listen address: %w", err)
}
if err := caddyClient.RegisterMgmtRoute(cfg.Domain, listenPort); err != nil {
    return fmt.Errorf("registering management UI Caddy route: %w", err)
}
```

This is idempotent: if bases restarts, `RegisterMgmtRoute` PUTs the route with the same
`@id "bases-mgmt"`, which is a no-op if the route is already correct.

**Failure behaviour:** If `RegisterMgmtRoute` fails, bases aborts startup with a clear
error. The management UI Caddy route is considered essential; operating without it would
make the UI unreachable, so failing fast is correct.

---

### 4. F-022 rebuild script — xcaddy and CLOUDFLARE_API_TOKEN

The F-022 task file (`planning/tasks/f-022-rebuild-script.md`) described installing a
standard Caddy binary. F-023 changes that to an `xcaddy`-built binary with the Cloudflare
DNS plugin. Update the F-022 task file and its corresponding `scripts/rebuild-bases-dev.sh`
and `scripts/README.md` as follows.

#### 4a. Install xcaddy and build Caddy with Cloudflare plugin (replaces F-022 Step 4)

```bash
incus exec bases-dev -- bash -c '
    # Install xcaddy
    XCADDY_VERSION=0.4.4
    curl -fsSL "https://github.com/caddyserver/xcaddy/releases/download/v${XCADDY_VERSION}/xcaddy_${XCADDY_VERSION}_linux_amd64.tar.gz" \
        -o /tmp/xcaddy.tar.gz
    tar -C /usr/local/bin -xzf /tmp/xcaddy.tar.gz xcaddy
    rm /tmp/xcaddy.tar.gz
    chmod +x /usr/local/bin/xcaddy

    # Build Caddy with the Cloudflare DNS plugin
    cd /tmp
    /usr/local/go/bin/xcaddy build \
        --with github.com/caddy-dns/cloudflare \
        --output /usr/local/bin/caddy
    chmod +x /usr/local/bin/caddy
'
```

xcaddy requires Go to be installed first (Step 3 of the rebuild script). Build happens
after Go install. The `xcaddy build` step takes ~1–2 minutes on first run (downloads
module dependencies, compiles Caddy).

#### 4b. Minimal Caddyfile with global TLS policy

The minimal Caddyfile written in the rebuild script changes from:

```
{
    admin localhost:2019
}
```

to:

```
{
    admin localhost:2019
    email admin@fismen.no
    acme_dns cloudflare {env.CLOUDFLARE_API_TOKEN}
}
```

This global `acme_dns` directive tells Caddy to use DNS challenge for all TLS certs,
including wildcard certs. The `email` directive is required by Let's Encrypt (ACME
contact address). Operator should update this to their own address.

No site blocks are needed in the Caddyfile — all routing is managed via the admin API.

#### 4c. CLOUDFLARE_API_TOKEN in the Caddy systemd unit

The Caddy systemd unit written by the rebuild script gains an `Environment=` line:

```ini
[Unit]
Description=Caddy
After=network.target

[Service]
ExecStart=/usr/local/bin/caddy run --config /etc/caddy/Caddyfile
Restart=on-failure
Environment=CLOUDFLARE_API_TOKEN=${CLOUDFLARE_API_TOKEN}

[Install]
WantedBy=multi-user.target
```

The `${CLOUDFLARE_API_TOKEN}` is expanded from the environment at script run time (the
rebuild script receives the token as an env var). This writes the literal token value into
the systemd unit. This is acceptable for a single-operator prototype setup.

**Alternative approach (more secure, optional for v0.1):** write the token to a
`EnvironmentFile=/etc/caddy/caddy.env` (mode 600) and reference it from the unit with
`EnvironmentFile=`. The task file documents both approaches; the script implements the
`EnvironmentFile` approach to avoid writing secrets into a world-readable unit file.

**EnvironmentFile approach (preferred):**

```bash
cat > /etc/caddy/caddy.env <<EOF
CLOUDFLARE_API_TOKEN=${CLOUDFLARE_API_TOKEN}
EOF
chmod 600 /etc/caddy/caddy.env
```

Unit file:

```ini
[Service]
ExecStart=/usr/local/bin/caddy run --config /etc/caddy/Caddyfile
Restart=on-failure
EnvironmentFile=/etc/caddy/caddy.env
```

#### 4d. New env var prerequisite check in rebuild script

Add to the prerequisites check at the top of the script:

```bash
: "${TAILSCALE_AUTHKEY:?TAILSCALE_AUTHKEY must be set}"
: "${CLOUDFLARE_API_TOKEN:?CLOUDFLARE_API_TOKEN must be set}"
```

Update `scripts/README.md` to document `CLOUDFLARE_API_TOKEN` as a required env var.

---

### 5. servo — TCP port-forward to bases-dev:443

This is a one-time operator change on servo, not managed by bases. It is documented here
for completeness and must be in `scripts/README.md` as a manual step.

**What servo needs to do:** forward all TCP traffic arriving on servo's port 443 to
bases-dev's Tailscale IP (100.74.180.27) on port 443.

**Options:**
1. **Caddy stream proxy (simplest):** If servo still runs Caddy, replace the two site
   blocks (currently doing TLS termination and reverse proxy) with a single L4 stream
   block:
   ```
   {
       servers {
           listener_wrappers {}
       }
   }
   :443 {
       route {
           proxy 100.74.180.27:443
       }
   }
   ```
   This requires the Caddy L4 plugin on servo.

2. **nginx stream proxy:** If servo has nginx, add a `stream {}` block:
   ```nginx
   stream {
       server {
           listen 443;
           proxy_pass 100.74.180.27:443;
       }
   }
   ```

3. **iptables DNAT (simplest of all, no proxy process needed):**
   ```bash
   iptables -t nat -A PREROUTING -p tcp --dport 443 -j DNAT --to-destination 100.74.180.27:443
   iptables -t nat -A POSTROUTING -j MASQUERADE
   ```
   Persistent across reboots via `iptables-save` / `iptables-restore`.

**For the prototype (bases-dev):** the iptables DNAT approach is the lowest-friction
option since servo's Caddy config needs to change anyway. The operator chooses which
method to use; all three are documented in `scripts/README.md`.

The rebuild script does NOT touch servo. The next-steps printout at script end
includes a reminder to update servo's port-443 forwarding.

---

## Tasks

### T-001 — Tests first: unit tests for TLS bootstrap and `RegisterMgmtRoute` [DONE]

Write the following tests in `internal/caddy/caddy_test.go` before any implementation:

**T-001a: `TestEnsureServer_TLS`**
- Condition: mock Caddy server returns `null` body for GET
  `/config/apps/http/servers/bases`.
- Assert: PUT body to `/config/apps/http/servers/bases` includes `":443"` in `listen`
  and includes `"tls_connection_policies"` key.
- Assert: PUT returns 200 → `ensureServer()` returns nil.

**T-001b: `TestRegisterMgmtRoute_Create`**
- Condition: mock returns 404 on PUT `/id/bases-mgmt` (route not yet created).
- Assert: POST to `/config/apps/http/servers/bases/routes` with body containing
  `"@id": "bases-mgmt"`, `"host": ["bases.fismen.no"]`, and `"dial": "localhost:8090"`.
- Assert: `RegisterMgmtRoute("bases.fismen.no", "8090")` returns nil.

**T-001c: `TestRegisterMgmtRoute_Idempotent`**
- Condition: mock returns 200 on PUT `/id/bases-mgmt` (route already exists).
- Assert: no POST is made.
- Assert: `RegisterMgmtRoute(...)` returns nil.

All tests must call `t.Parallel()`. Sentinel errors and comma-ok type assertions required
per linter rules.

**Files to touch:** `internal/caddy/caddy_test.go`

**Verification:** `go test ./internal/caddy/...` exits non-zero (tests fail) because
implementation does not yet exist. This is expected and correct.

---

### T-002 — Config: no changes needed [DONE]

~~Config: add `admin_hostname` field and `AdminHostname()` method~~

**Dropped.** The `domain` field already holds the management UI hostname. No new config
field, no new method, and no config test changes are required by this feature. T-002 is
a no-op; skip straight to T-003.

---

### T-003 — caddy.go: extract `upsertRouteByID` and add `RegisterMgmtRoute` [DONE]

#### Step 1: Extract `upsertRouteByID`

Rename the current `upsertRoute(name string, body []byte) error` internal logic into a
new unexported function `upsertRouteByID(id string, body []byte) error`. The `id`
parameter is the full `@id` value (e.g. `"bases-route-marki"` or `"bases-mgmt"`).

Update `upsertRoute` to be a thin wrapper:

```go
func (c *Client) upsertRoute(name string, body []byte) error {
    return c.upsertRouteByID("bases-route-"+name, body)
}
```

Update `purgeRoute` similarly to accept a full ID, or inline the ID construction.

#### Step 2: Change `ensureServer()` bootstrap listen port and TLS policy

Change bootstrap body in `ensureServer()`:

```go
bootstrap := map[string]any{
    "listen": []string{":443"},
    "tls_connection_policies": []any{
        map[string]any{},
    },
    "routes": []any{},
}
```

#### Step 3: Add `RegisterMgmtRoute`

```go
// RegisterMgmtRoute registers (or updates) the bases management UI route in Caddy.
// domain is cfg.Domain (e.g. "bases.fismen.no"); the management UI is served at the
// domain root, not a subdomain.
// listenPort is the port bases itself listens on (e.g. "8090").
// The route uses @id "bases-mgmt" and is idempotent.
func (c *Client) RegisterMgmtRoute(domain, listenPort string) error {
    if err := c.ensureServer(); err != nil {
        return fmt.Errorf("caddy: ensuring server config: %w", err)
    }
    route := map[string]any{
        "@id": "bases-mgmt",
        "match": []any{
            map[string]any{"host": []string{domain}},
        },
        "handle": []any{
            map[string]any{
                "handler": "reverse_proxy",
                "upstreams": []any{
                    map[string]any{"dial": "localhost:" + listenPort},
                },
            },
        },
    }
    body, err := json.Marshal(route)
    if err != nil {
        return fmt.Errorf("caddy: marshalling mgmt route: %w", err)
    }
    return c.upsertRouteByID("bases-mgmt", body)
}
```

**Files to touch:** `internal/caddy/caddy.go`

**Verification:** `go test ./internal/caddy/...` exits 0; T-001a, T-001b, T-001c pass.

---

### T-004 — Update CaddyClient interface and mocks [DONE]

The `CaddyClient` interface is currently defined in two places:
- `internal/lifecycle/lifecycle.go`
- `internal/server/server.go`

Add `RegisterMgmtRoute(domain, listenPort string) error` to both interface definitions.

Update all mock implementations in test files:
- `internal/lifecycle/lifecycle_test.go` — add `RegisterMgmtRoute` to mock.
- `internal/server/server_test.go` — add `RegisterMgmtRoute` to mock.

The mock implementations return `nil` by default (success). Add a `registerMgmtReturn`
field to the mock struct if any test needs to exercise the error path.

**Files to touch:** `internal/lifecycle/lifecycle.go`, `internal/server/server.go`,
`internal/lifecycle/lifecycle_test.go`, `internal/server/server_test.go`

**Verification:** `go build ./...` exits 0; `go test ./...` exits 0.

---

### T-005 — `main.go`: call `RegisterMgmtRoute` on startup [DONE]

After the `caddy.New(...)` client is created, add a call to `RegisterMgmtRoute` before
the HTTP server starts:

```go
_, listenPort, err := net.SplitHostPort(cfg.Listen)
if err != nil {
    return fmt.Errorf("parsing listen address: %w", err)
}
if err := caddyClient.RegisterMgmtRoute(cfg.Domain, listenPort); err != nil {
    return fmt.Errorf("registering management UI Caddy route: %w", err)
}
```

`net` is already imported (used for `net.SplitHostPort` elsewhere). If not, add import.

Failure aborts startup. This is the correct behaviour: if Caddy is not reachable at
startup, the UI would be inaccessible anyway.

**Files to touch:** `cmd/bases/main.go`

**Verification:** `go build ./...` exits 0.

---

### T-006 — Update F-022 rebuild script for xcaddy and Cloudflare token [DONE]

Update `scripts/rebuild-bases-dev.sh`:

1. Add prerequisite check for `CLOUDFLARE_API_TOKEN`.
2. Replace Step 4 (standard Caddy binary install) with the xcaddy build approach (see
   §4a above). Pin xcaddy version as a variable at the top of the script.
3. Update the minimal Caddyfile (see §4b above). The `email` directive uses a placeholder
   that the operator must update (`admin@example.com`).
4. Write `CLOUDFLARE_API_TOKEN` to `/etc/caddy/caddy.env` (mode 600) and reference it
   from the systemd unit via `EnvironmentFile=` (see §4c above, preferred approach).
5. Update step-10 next-steps message to include a reminder about configuring servo's
   TCP port-forward for port 443 (see §5 above).

Update `scripts/README.md`:
1. Add `CLOUDFLARE_API_TOKEN` to the required env vars section.
2. Document the `EnvironmentFile` mechanism and the location `/etc/caddy/caddy.env`.
3. Add a "Configure servo" section documenting all three TCP port-forward options (Caddy
   L4, nginx stream, iptables DNAT) so the operator can choose.
4. Update the manual steps section to include the servo port-forward step.
5. Add a note about the ACME email directive: operator should update
   `admin@example.com` in the Caddyfile to their own address.

**Files to touch:** `scripts/rebuild-bases-dev.sh`, `scripts/README.md`

**Verification:** `bash -n scripts/rebuild-bases-dev.sh` exits 0.

---

### T-007 — Update architecture.md [DONE]

1. Update the topology diagram to show single Caddy on bases-dev at port :443.
   New diagram:

   ```
   Internet
      │
      ▼
   servo (physical host)
   └── TCP port-forward :443 → 100.74.180.27:443 (bases-dev Tailscale IP)

   Incus VM: bases-dev (100.74.180.27)
   ├── bases process (port :8090)
   │   └── calls Caddy admin API at localhost:2019
   ├── Caddy (port :443, admin API :2019, TLS via Cloudflare DNS challenge)
   │   ├── bases.fismen.no → reverse_proxy localhost:8090  (management UI)
   │   ├── marki.bases.fismen.no → reverse_proxy <marki-ip>:3000
   │   └── <service>.bases.fismen.no → reverse_proxy <container-ip>:<port>
   └── Incus (nested)
       ├── container: marki (10.x.x.x:3000)
       └── container: <service> (<ip>:<port>)
   ```

2. Mark AD-001 as superseded by AD-016.

3. Add AD-016:

   **AD-016 — Single-Caddy architecture (supersedes AD-001)**

   Decided: 2026-03-19 (F-023)

   Decision: All TLS termination, service routing, and management UI routing is handled by
   a single Caddy instance on bases-dev. servo acts as a dumb TCP port-forward only.
   Caddy is built with xcaddy and the Cloudflare DNS plugin to support wildcard ACME certs
   via DNS challenge. All routes (per-service and management UI) are managed via the Caddy
   admin API. No static Caddyfile entries are needed for services or the management UI.

   Rationale: eliminates the operational dependency on servo's Caddyfile for every new
   service, makes bases self-contained on its host, and is the correct end-state
   architecture for production (where bases will run on a physical host with no upstream
   Caddy proxy).

**Files to touch:** `planning/architecture.md`

**Verification:** reviewed for accuracy.

---

### T-008 — Verification gate [DONE]

**Status (2026-03-21):** All steps complete.

Done:
1. `go build ./...` — exits 0. DONE.
2. `go vet ./...` — exits 0. DONE.
3. `go test ./...` — exits 0 (all 3 new tests pass; existing tests unaffected). DONE.
4. `golangci-lint run ./...` — exits 0. DONE.
5. Integration smoke test on bases-dev (partial):
   a–e. bases-dev rebuilt; Caddy JSON config with Tailscale cert; bases started;
        `@id "bases-mgmt"` registered. DONE.
   f. `curl -v https://bases.fismen.no/healthz` → 200 OK, valid TLS cert. DONE.
   `curl -v https://bases.fismen.no/` → 200 OK, management UI HTML. DONE.

   g. Install marki; verify `https://marki.bases.fismen.no/` returns 200. DONE.
   h. Stop marki; verify stopped page at `https://marki.bases.fismen.no`. DONE.

---

## Verification gates summary

| Gate | Command / Action | Expected | Status |
|------|-----------------|----------|--------|
| Unit tests | `go test ./internal/caddy/...` | 3 new tests pass | DONE |
| Build | `go build ./...` | exit 0 | DONE |
| Vet | `go vet ./...` | exit 0 | DONE |
| All tests | `go test ./...` | exit 0, no regressions | DONE |
| Lint | `golangci-lint run ./...` | exit 0 | DONE |
| Script syntax | `bash -n scripts/rebuild-bases-dev.sh` | exit 0 | DONE |
| Mgmt route | `curl -s http://localhost:2019/id/bases-mgmt` | JSON response | DONE |
| TLS cert | `curl -v https://bases.fismen.no/healthz` | 200, valid cert | DONE |
| Management UI | `curl -v https://bases.fismen.no/` | 200, HTML body | DONE |
| Service routing | `curl -v https://marki.bases.fismen.no/` | 200, valid cert | DONE |
| Stopped page | `curl -v https://marki.bases.fismen.no/` (after stop) | stopped page HTML | DONE |

---

## Notes

- `xcaddy build` requires an internet connection and takes ~1–2 minutes on first run.
  The xcaddy version is pinned in the rebuild script; update it when xcaddy releases a
  new version.
- The Cloudflare DNS challenge requires the `CLOUDFLARE_API_TOKEN` to have the
  `Zone:DNS:Edit` permission on the relevant zone(s). This is an operator prerequisite.
- The ACME `email` directive in the Caddyfile must be updated to the operator's real email
  address. Let's Encrypt uses this for expiry notifications and account recovery.
- bases-dev must be reachable from the internet on port 443 (via servo's TCP forward) for
  TLS cert issuance. The DNS challenge itself does not require inbound internet access
  (it's an API call to Cloudflare), but the cert is only useful if port 443 is reachable.
- The management UI route (`@id "bases-mgmt"`) is registered on every bases startup.
  If Caddy has not been bootstrapped yet (`ensureServer()` creates the server block on
  first call), the route is added in the same startup sequence. No manual Caddy config
  is required beyond the global Caddyfile TLS policy.
- Existing per-service routes (`@id "bases-route-<name>"`) are unaffected by this change.
  They are re-registered on the next `bases start <name>` call or on install. No migration
  of existing Caddy config is needed.
- This feature does not add TLS cert management commands to bases (e.g. `bases cert
  renew`). Caddy manages cert renewal automatically via its ACME client.
