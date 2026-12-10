# bases — Architecture

> Managed by the PM agent. Do not edit directly.

## Stack

- **Backend:** Go
- **Frontend:** HTMX
- **Database:** SQLite

---

## Runtime Topology

```
Internet
   │
   ▼
fismen.no (135.181.130.98)
└── Caddy: bases.fismen.no + *.bases.fismen.no
    TLS termination (Cloudflare DNS-01)
    reverse_proxy https://bases-dev.little-lenok.ts.net {
        header_up Host {http.request.host}  ← preserves original Host header
    }

Tailscale network
   │
   ▼
Incus VM: bases-dev (Tailscale: bases-dev.little-lenok.ts.net)
├── bases process (port :8090)
│   └── calls Caddy admin API at localhost:2019
├── Caddy (port :443, admin API :2019, TLS via Tailscale cert — static load)
│   ├── bases.fismen.no → reverse_proxy localhost:8090  (management UI; hostname = cfg.Domain)
│   ├── marki.bases.fismen.no → reverse_proxy <marki-ip>:3000
│   └── <service>.bases.fismen.no → reverse_proxy <container-ip>:<port>
└── Incus (nested)
    ├── container: marki (10.x.x.x:3000)
    └── container: <service> (<ip>:<port>)
```

**Key facts:**
- bases's Caddy client (`internal/caddy`) talks only to `localhost:2019` on bases-dev.
- bases bootstraps the Caddy `bases` server block via `ensureServer()` on startup (PUT to `/config/apps/http/servers/bases`). The bootstrap config sets listen port `:443` and a `tls_connection_policies: [{}]` entry.
- bases registers the management UI Caddy route on every startup via `RegisterMgmtRoute(cfg.Domain, listenPort)` using `@id "bases-mgmt"`. This is idempotent.
- The management UI hostname is `cfg.Domain` (e.g. `bases.fismen.no`). Services are at subdomains (`<name>.bases.fismen.no`).
- TLS is terminated on bases-dev. Caddy uses a statically-loaded Tailscale cert (from `tailscale cert bases-dev.little-lenok.ts.net`). No xcaddy, no Cloudflare DNS plugin on bases-dev.
- fismen.no's Caddy handles the public-facing TLS cert (`bases.fismen.no`, `*.bases.fismen.no`) via Cloudflare DNS-01. It proxies to `https://bases-dev.little-lenok.ts.net` with `header_up Host {http.request.host}` to preserve the original Host header.
- servo acts as a dumb TCP port-forward only (443 → bases-dev.little-lenok.ts.net:443 via Tailscale). No Caddyfile on servo. No Caddy process on servo for bases routing.

---

## Decisions

Each decision records what was decided, when (by log date), and the rationale where it was stated.

---

### AD-001 — Two-layer Caddy routing *(superseded by AD-016)*

**Decided:** 2026-03-18 (F-005 close-out, bug diagnosis)
**Superseded:** 2026-03-19 (F-023 — see AD-016)

**Decision (historical).**
All HTTP routing used two Caddy instances in series:

1. **servo (host)** ran the public-facing Caddy. It terminated TLS and had two site blocks:
   - `bases.example.com { reverse_proxy <bases-dev-ip>:8090 }` — management UI.
   - `*.bases.example.com { reverse_proxy <bases-dev-ip>:8080 }` — all service subdomains to bases-dev's Caddy.
2. **bases-dev** ran a second Caddy instance on `:8080`, managed by bases via the Caddy admin API at `localhost:2019`. bases wrote one route per installed service.

**Why it was superseded.**
The two-layer design required a static Caddyfile on servo that had to be maintained alongside bases's runtime config, and meant servo's Caddy was required for all traffic. F-023 consolidated to a single Caddy on bases-dev, moving TLS termination onto bases-dev and reducing servo to a dumb TCP port-forward. This eliminates the operational dependency on servo's Caddyfile entirely and makes bases self-contained. See AD-016 for the new design.

**Operational history note.**
The wildcard entry on servo's Caddy was mandatory; without it, unknown subdomains fell through to Caddy's default site (the management UI — a real production bug encountered during development). This fragility was one motivation for consolidation.

---

### AD-002 — Incus Go client (not CLI shelling)

**Decided:** 2026-03-18 (F-003 task file)

**Decision.**
bases uses the Incus Go client library (`github.com/lxc/incus/v6`) directly. No `exec.Command("incus", ...)` shelling.

**Rationale.**
The Go client provides typed responses, structured error values, and avoids shell-escaping hazards. It is the officially supported programmatic interface to the Incus daemon.

**Implementation notes.**
- The `ubuntu:` image remote routes through `images.linuxcontainers.org` with an `ubuntu/` alias prefix (the ubuntu simplestreams remote is not configured on this Incus install). `knownRemotes` handles this mapping.
- `ErrNameConflict` and `ErrImageNotFound` detection uses string matching as a fallback because Incus does not reliably return the expected HTTP status codes for these error cases.
- `Exec` returns `(exitCode int, err error)`. A non-zero exit code is returned with `err == nil` — infrastructure failures (not running, connection lost) return a non-nil `err`. Callers decide how to treat exit codes.

---

### AD-003 — SQLite as the state store

**Decided:** 2026-03-18 (project initialisation, F-001)

**Decision.**
bases uses a single SQLite file as its state store. The database is opened on startup; schema migrations are applied automatically.

**Schema (services table):**

```sql
CREATE TABLE IF NOT EXISTS services (
    name        TEXT PRIMARY KEY,
    subdomain   TEXT NOT NULL,
    image       TEXT NOT NULL,
    status      TEXT NOT NULL,
    source_path TEXT NOT NULL
);
```

**Rationale.**
bases manages a small number of services on a single host. SQLite is sufficient, zero-dependency, and fits the self-hosted constraint. No network database is needed.

**Status field values:** `installed`, `running`, `stopped`, `failed`.

**source_path semantics:**
- For local-path installs: the path submitted by the operator (e.g. `/home/arne/source/marki`).
- For URL installs: the managed clone directory (`/var/lib/bases/sources/<name>/`).
- Lifecycle operations re-read the Basefile from `source_path` on every `start`.

---

### AD-004 — go:embed for static assets and templates

**Decided:** 2026-03-18 (F-009 task file)

**Decision.**
All static files (HTMX JS, CSS) and HTML templates are embedded into the binary via `go:embed`. No runtime filesystem access for these assets.

**Rationale.**
A single binary with no runtime filesystem dependencies is simpler to deploy and test. The binary is self-contained; `go:embed` is the idiomatic Go mechanism for this.

**Implementation detail.**
Templates are parsed from the embedded FS at server construction time (not per-request). This catches template errors at startup rather than serving a broken response later.

---

### AD-005 — HTMX partials over full-page submits

**Decided:** 2026-03-18 (F-011 task file)

**Decision.**
All interactive UI actions use HTMX partial updates, not full-page form submits. The server returns HTML fragments; HTMX swaps them in place.

**Key patterns:**
- `POST /install/preview` → returns an HTML partial (preview block). Swaps into a designated `<div id="install-region">`.
- `POST /install/run` → returns `HX-Redirect: /services` on success; returns an error partial on failure.
- `POST /services/{name}/start` and `POST /services/{name}/stop` → return a `<tr>` partial that replaces the row in place (`hx-swap="outerHTML"`, `id="service-row-<name>"`).

**Loading state contract (mandatory per UX checklist).**
Every action with a waiting period must:
1. Use `hx-disabled-elt="this"` on the trigger element.
2. Have a CSS rule for `button.htmx-request { opacity: 0.5; cursor: not-allowed; }`.
3. Have at least one test asserting the `hx-disabled-elt` attribute is present in the rendered HTML.

**Synchronous install handler.**
`POST /install/run` is synchronous — it calls `install.Run` and holds the connection until the install completes (typically 1–2 minutes). This was chosen over fire-and-forget + polling for simplicity in v0.1. The browser will appear to hang; HTMX's `htmx-request` class provides the only visual feedback during the wait. This is accepted as a v0.1 limitation.

---

### AD-006 — Basefile as self-contained service manifest

**Decided:** 2026-03-18 (spec/PM sessions, F-002)

**Decision.**
A `Basefile` is a YAML file at the root of a service's source directory. It is the sole manifest for the service — it declares everything bases needs to install and manage the service: container image, port, auth mode, data directories, environment variables, and lifecycle task commands.

**Key constraints:**
- Tasks are inline shell commands in YAML (Taskfile-style), not references to external scripts.
- `name` must be lowercase alphanumeric with hyphens only.
- `auth` must be `oidc` or `none` (default `none`).
- `data` entries must be from the recognised set: `data`, `db`, `config`, `etc`.
- Task keys must be from the recognised set for v0.1: `install`, `start`, `backup:*`.
- `version` is required for URL-based installs; local installs may omit it.
- Unknown top-level fields are rejected with a clear error.

**Rationale.**
Self-contained manifests allow a service to be installed from any source (local path or git URL) without the operator needing to configure bases beyond providing the source location.

---

### AD-007 — Install step order

**Decided:** 2026-03-18 (F-007 close-out)

**Decision.**
The install sequence is:

1. `Create` — create the Incus container.
2. `SetEnv` — patch `environment.*` config keys on the container (before start).
3. `EnsureDataDir` — create the data directories under `/var/lib/bases/<name>/` and bind-mount them into the container.
4. `Start` — start the container.
5. `WaitForIP` — poll until the container has a network address.
6. `Caddy AddRoute` — add the per-service route to bases-dev's Caddy (after IP is known).
7. Run `install` task — exec the Basefile's `install` task inside the container.
8. Run `start` task — fire-and-forget via `nohup sh -c '<script>' > /var/log/bases-start.log 2>&1 &`.

**Rollback.**
If any step fails:
- `caddy.RemoveRoute` is called only if step 6 succeeded (tracked via a `caddyAdded` bool).
- `incus.Stop` + `incus.Destroy` are called if the container was created.

---

### AD-008 — Start task as nohup fire-and-forget

**Decided:** 2026-03-18 (feature map session, F-007 close-out)

**Decision.**
The `start` task is wrapped as:

```sh
nohup sh -c '<task script>' > /var/log/bases-start.log 2>&1 &
```

The `Exec` call returns immediately. bases does not wait for the process.

**Rationale.**
marki's `start` task runs a foreground HTTP server — it never exits. bases must not block waiting for it. Redirecting stdout/stderr to a log file gives the operator a place to look if the service fails to start.

---

### AD-009 — Caddy @id per service, overwritten on state transition

**Decided:** 2026-03-18 (F-020 feature entry, F-005 implementation notes)

**Decision.**
Each service has one `@id` in Caddy: `bases-route-<name>`. This ID is used for all route operations (PUT to update, POST on first creation, DELETE to remove).

On state transition:
- **Running:** `AddRoute` PUTs a `reverse_proxy` route to `<container-ip>:<port>`.
- **Stopped:** `AddStoppedRoute` PUTs a `rewrite + reverse_proxy` chain that proxies all requests to `localhost:<hostPort>/stopped/<name>` (bases's own stopped-page handler).
- **Destroyed:** `RemoveRoute` DELETEs the entry.

There is exactly one Caddy entry per service name at any time. The entry is overwritten (not added alongside) on each state transition.

**Duplicate recovery.**
If Caddy has duplicate `@id` entries (caused by manual config manipulation), `upsertRoute` detects the 400 response, drains all copies via repeated DELETEs, then POSTs a fresh entry. This is defensive — it should not occur in normal operation.

---

### AD-010 — Stopped page served by bases, proxied via Caddy

**Decided:** 2026-03-18 (F-020 feature entry)

**Decision.**
When a service is stopped, its subdomain shows a "service stopped" page (HTTP 503) rather than dropping the route. The stopped page is:
- Served by bases itself at `GET /stopped/{name}`.
- Proxied to via a Caddy `rewrite + reverse_proxy` chain (the `AddStoppedRoute` route pattern).
- Rendered from an embedded template with inline CSS (no external stylesheet reference — avoiding Caddy path-rewrite issues with relative stylesheet links).

**Rationale.**
Removing the Caddy route entirely on stop gives a generic "site not found" error, which is confusing for end users. The stopped page gives a clear message and preserves the subdomain (making Start easier to observe).

---

### AD-011 — URL installs: two clones, managed source directory

**Decided:** 2026-03-18 (F-019 feature entry, F-019 close-out)

**Decision.**
A URL-based install performs two separate git operations:

1. **Preview clone** (`ParseFromURLPreview`): a shallow `git clone --depth 1` to a temp directory. Used to extract the Basefile for the install preview. The temp directory is deleted immediately after parsing.
2. **Permanent clone** (`ParseFromURL`): a second `git clone --depth 1` to `/var/lib/bases/sources/<name>/`. The `version` tag is checked out. This becomes the service's `source_path` in the DB.

Two clones per install is accepted in v0.1 for correctness (preview state is independent of committed state).

**Managed source directory:**
- Clone root: `/var/lib/bases/sources/` (configurable via `sources_dir` in the bases config, defaulting to this path).
- Per-service: `/var/lib/bases/sources/<name>/`.
- On destroy: the clone directory is removed (unlike data directories, which are left for operator cleanup).
- Conflict detection: if a clone directory already exists at install time, bases returns a clear error: "source directory already exists for service '<name>'; destroy the existing service before reinstalling".

**Requirements:**
- `git` binary must be present on the bases host.
- `version` field is required in the Basefile for URL installs (enforced at install time, not at parse time).
- Only public repositories are supported in v0.1 (no SSH key management).

---

### AD-012 — Testing strategy

**Decided:** 2026-03-18 (F-002, F-003, F-009 PM sessions)

**Decision.**
bases uses a two-tier testing strategy:

**Unit tests** (`go test ./...`):
- Use in-memory SQLite (`:memory:` DSN).
- Use mock clients for Incus and Caddy (interface-typed, defined in `*_test.go` files).
- Write minimal Basefiles to `t.TempDir()` where needed.
- Do not require bases-dev, a running Incus daemon, or a running Caddy instance.
- Run in CI and on any developer machine.

**Integration tests** (`go test -tags integration ./internal/...`):
- Run against real Incus and Caddy on bases-dev.
- Use a deterministic test container name (`bases-test-incus`).
- Two-layer cleanup: pre-test destroy-if-exists, plus `t.Cleanup` defer.
- Not run by default; require the `integration` build tag.

**Server/HTTP tests:**
- Use `httptest.NewRecorder` + the `Server` struct directly.
- `newTestServerWithDB` helper constructs a server with in-memory SQLite for tests that need DB rows.
- No `DB()` accessor on `Server` — tests insert rows via a helper that takes a `*sql.DB`.

---

### AD-013 — golangci-lint as a mandatory verification gate

**Decided:** 2026-03-19 (Git workflow / linting regime introduction, Marcus Ramberg PR #1)

**Decision.**
`golangci-lint run ./...` is a required step in every feature's verification gate, alongside `go build ./...`, `go vet ./...`, and `go test ./...`. A feature task is not complete until all four commands exit 0.

**Configuration:** `.golangci.yml` at repository root (added in PR #1).

**Key linter rules developers must follow proactively:**
- No type assertions without comma-ok (`forcetypeassert`).
- Context threading — functions that make I/O calls should accept and pass `context.Context` (`noctx`).
- Sentinel errors for all domain errors (not `errors.New` inline at call sites).
- `http.MaxBytesReader` on all handlers that accept request bodies.
- All `ExecuteTemplate` errors must be checked.
- Pre-allocate slices where capacity is known (`prealloc`).

---

### AD-014 — main() → run() error refactor

**Decided:** 2026-03-19 (Marcus Ramberg PR #1)

**Decision.**
`main()` is a thin wrapper that calls `run() error` and exits non-zero if `run` returns an error. All application logic (flag parsing, config loading, server startup) lives in `run`.

**Rationale.**
Enables `defer` to work correctly for cleanup before process exit, and makes the startup path testable without `os.Exit`.

---

### AD-015 — Single root domain; service names from Basefile

**Decided:** 2026-03-18 (spec PM sessions)

**Decision.**
bases manages services under a single root domain (configured as `domain` in `bases.yaml`). Subdomains are derived from the service name declared in the Basefile: `<name>.<domain>`. The operator may edit the subdomain at install time (in the install UI preview step).

**Rationale.**
Simplifies routing (one wildcard entry at the edge) and keeps the service manifest portable — the service does not embed domain-specific configuration.

---

### AD-016 — Single-Caddy architecture with Tailscale cert (supersedes AD-001)

**Decided:** 2026-03-19 (F-023); cert method resolved 2026-03-21 (verified working)

**Decision.**
All per-service routing and management UI routing are handled by a single Caddy instance
on bases-dev. fismen.no's Caddy handles public TLS for the operator's domain
(`bases.fismen.no`, `*.bases.fismen.no`). servo is reduced to a dumb TCP port-forward
of port 443 to bases-dev's Tailscale IP.

Key elements of the design:

1. **Caddy on bases-dev listens on `:443`** with TLS enabled via `tls_connection_policies: [{}]`. Caddy uses a statically-loaded Tailscale cert (`tailscale cert bases-dev.little-lenok.ts.net`). No xcaddy. No Cloudflare plugin on bases-dev.
2. **JSON config (no Caddyfile).** The Caddy config on bases-dev is a JSON file at `/etc/caddy/caddy.json` that loads the Tailscale cert and enables the admin API. No site blocks. All routing is managed via the admin API.
3. **fismen.no Caddyfile proxies to full Tailscale hostname.** The upstream is `https://bases-dev.little-lenok.ts.net` with `header_up Host {http.request.host}`. The `header_up` directive is required — without it, Caddy overwrites the Host header with the upstream address, breaking bases-dev's host-based routing.
4. **Management UI route registered on startup.** bases calls `RegisterMgmtRoute(cfg.Domain, listenPort)` during `run()` before the HTTP server starts. This PUTs a route with `@id "bases-mgmt"` that matches `cfg.Domain` (e.g. `bases.fismen.no`) and proxies to `localhost:<listenPort>`. Idempotent across restarts.
5. **Per-service routes unchanged.** `AddRoute` and `AddStoppedRoute` continue to use `@id "bases-route-<name>"` as before. No migration of existing Caddy config is required.
6. **`ensureServer()` bootstrap targets `:443` with TLS.** The bootstrap PUT body sets `"listen": [":443"]` and `"tls_connection_policies": [{}]`. Previously it targeted `:8080` with no TLS.
7. **`upsertRoute` refactored.** A lower-level `upsertRouteByID(id string, body []byte) error` is extracted. `upsertRoute(name, body)` becomes a thin wrapper forming `"bases-route-"+name`. `RegisterMgmtRoute` calls `upsertRouteByID("bases-mgmt", body)`.

**Rationale.**
The two-layer design (AD-001) required maintaining a static Caddyfile on servo that duplicated routing intent already managed by bases. Every new feature that changed routing required a manual servo change outside bases's control. The single-Caddy design makes bases self-contained on its host: one process manages all routes. The Tailscale cert approach avoids the need for a Cloudflare API token on bases-dev and eliminates xcaddy complexity; certs are issued by Let's Encrypt via Tailscale's ACME proxy and trusted by standard TLS clients.

**Operational implications.**
- Tailscale HTTPS certificates feature must be enabled in the Tailscale admin console (free, opt-in).
- After a rebuild, `tailscale cert bases-dev.little-lenok.ts.net` must be run to obtain the cert. The cert is placed in `/etc/caddy/`.
- `tailscale set --hostname bases-dev` must be run after joining the tailnet to prevent hostname collision suffix (`-1`, `-2`, etc.) if a previous registration exists.
- If bases-dev is destroyed and rebuilt, the Tailscale cert must be re-issued via `tailscale cert`. Tailscale HTTPS certs have a 90-day validity and must be renewed (manually or via a cron job) before they expire.
- No `CLOUDFLARE_API_TOKEN` on bases-dev. The fismen.no Cloudflare token stays on fismen.no only.

---

### AD-017 — Pocket ID is core infrastructure, not a Basefile service *(superseded by AD-020)*

**Decided:** 2026-03-21 (F-013/F-014 scope session)
**Superseded:** 2026-03-22 (F-025 Phase F — see AD-020)

**Decision.**
Pocket ID is installed and managed by bases Go code as core infrastructure. It is not installed via `bases install` or a user-visible Basefile. All Pocket ID interaction lives in `internal/pocketid/` (API client, bootstrap logic, OIDC client registration).

**Key elements:**
- Pocket ID is always reachable at `auth.<domain>` — hardcoded, not configurable.
- Bootstrap is part of initial bases setup; it is not deferred to the first `auth: oidc` service install.
- bases does not use the `within.website/x/web/pocketid` third-party package. bases maintains its own thin client in `internal/pocketid/` with `context.Context` on all methods (required by the `noctx` lint rule).
- Pocket ID's data lives at `/var/lib/bases/pocket-id/` per the standard data directory convention.

**Rationale.**
Pocket ID is a system dependency, not a user service. Treating it as a Basefile-installed service would expose it in the service list, allow accidental removal, and couple bootstrap to the user-facing install flow. Keeping it in a dedicated internal package isolates all OIDC infrastructure from service management logic.

---

### AD-018 — Pocket ID secrets stored in bases.yaml, not the database *(superseded by AD-020)*

**Decided:** 2026-03-21 (F-013/F-014 scope session; finalised 2026-03-21)

**Decision.**
bases generates two secrets at bootstrap for Pocket ID:
- `ENCRYPTION_KEY` — 32 bytes from `crypto/rand`, base64url-encoded (no padding). Used by Pocket ID for at-rest encryption.
- `STATIC_API_KEY` — 32 alphanumeric characters from `crypto/rand`. Acts as a permanent admin API key; bases uses it as `X-API-Key` on all Pocket ID API calls.

Both secrets are stored in `bases.yaml` under a `pocket_id:` section:
```yaml
pocket_id:
  encryption_key: "<base64-32-bytes>"
  static_api_key: "<random-32-chars>"
```

They are NOT stored in the SQLite database. No generic config/KV table is introduced.

**Key elements:**
- If `pocket_id.encryption_key` is already set in the config file, bases does not regenerate it (read-before-write check prevents key rotation on restart).
- The secrets are passed to the Pocket ID Incus container as environment variables at container creation.
- All subsequent Pocket ID API calls include `X-API-Key: <static_api_key>` as a request header.
- The secrets are never exposed to the operator via the UI or CLI.

**Rationale.**
Pocket ID's `STATIC_API_KEY` mechanism allows headless bootstrap without any UI session, token exchange, or user account. Storing the keys in `bases.yaml` (rather than the DB) keeps secrets co-located with the config that generated them, avoids a generic KV table, and follows the principle that secrets should not live in a general-purpose database table readable by any code path.

---

### AD-019 — OIDC client credentials in a dedicated oidc_clients table (updated by F-025)

**Decided:** 2026-03-21 (F-014 scope session)

**Decision.**
OIDC client credentials for services with `auth: oidc` are stored in a separate `oidc_clients` table — not as nullable columns on the `services` table.

**Schema:**
```sql
CREATE TABLE oidc_clients (
    service_name  TEXT PRIMARY KEY REFERENCES services(name) ON DELETE CASCADE,
    client_id     TEXT NOT NULL,
    client_secret TEXT NOT NULL
);
```

**Key elements:**
- `ON DELETE CASCADE` means the OIDC credentials are removed automatically when a service is deleted. No explicit delete call is needed in the remove path.
- `GetOIDCClient` returning `ErrOIDCClientNotFound` is the signal that a service has `auth: none` — it is not an error condition.
- Foreign key enforcement (`PRAGMA foreign_keys = ON`) must be enabled for CASCADE to fire.

**Rationale.**
A separate table with a NOT NULL constraint is the correct relational pattern for an optional 1:1 relationship. Nullable columns on `services` would require every service-row read to handle nulls and would couple auth concerns to the core service schema. A separate table also makes it easier to audit which services have active OIDC registrations.

**Deregistration at service removal (updated F-025 Phase F):**
Pocket ID API calls are no longer used. `lifecycle.Destroy()` calls `OIDCClientStore.Delete` (best-effort). The `oidc_clients` row is also removed by `ON DELETE CASCADE` when the `services` row is deleted.

---

### AD-020 — Embedded OIDC provider replaces Pocket ID

**Decided:** 2026-03-22 (F-025 close-out; supersedes AD-017, AD-018)

**Decision.**
Pocket ID is removed entirely. bases runs an embedded OIDC provider (`github.com/zitadel/oidc/v3`) inside the bases process. bases is simultaneously the OpenID Provider (OP) and its own Relying Party (RP).

**Key elements:**
- OIDC issuer URL: `https://auth.<domain>`. Caddy route for `auth.<domain>` registered on startup via `@id "bases-auth"`, pointing to the bases auth listener.
- WebAuthn is the sole authentication mechanism. No passwords. No external IdP.
- Users are stored in the `users` table (`internal/authstore`). `is_admin BOOLEAN` is the sole role mechanism in v0.1.
- OIDC token storage (auth codes, access tokens, refresh tokens, PKCE) is backed by four SQLite tables in the same database as services.
- Signing key (ECDSA P-256) is stored in `bases.yaml` under `auth.signing_key`. Generated on first run; never regenerated on restart.
- Management UI client credentials (`auth.management_client_id`, `auth.management_client_secret`, `auth.management_redirect_uris`) are stored in `bases.yaml`.
- Service OIDC credentials are stored in `oidc_clients` table (AD-019). Generated at install time via `OIDCClientStore.Insert`; no API call to any external service.
- `internal/pocketid/` package deleted. `pocket_id` config block removed. No Pocket ID container bootstrap.
- `groups` claim in OIDC tokens: `["bases-admins"]` when `is_admin = true`, `[]` otherwise.

**Auth UI (`internal/authui/`):**
- `GET /login` — renders passkey assertion challenge.
- `POST /login` — verifies WebAuthn assertion; creates session.
- `GET /register` — validates invite token; renders registration form.
- `POST /register` — verifies WebAuthn registration ceremony; inserts user + credential; marks invite used.

**Rationale.**
Pocket ID was an external process dependency with its own lifecycle, API, and key management. Embedding the OIDC provider eliminates the container dependency, simplifies deployment, removes the two-phase bootstrap sequence, and gives bases full control over user lifecycle without any API round-trips.
