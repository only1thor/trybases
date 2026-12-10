# bases — Product Specification v0.1

> Managed by the PM agent. Do not edit directly.

---

## 1. What bases is and what problem it solves

bases is a self-hosted service manager for a single Linux server. It gives an operator a unified, opinionated way to install, configure, expose, and authenticate services — without writing raw container configs, reverse-proxy rules, or OAuth client registrations by hand.

The target user runs a personal or small-team server and wants to deploy containerised applications quickly, have them reachable at clean subdomains, and protect them with single sign-on, all from one tool.

bases is not a general-purpose orchestration platform. It makes deliberate choices about every layer of the stack so that the operator interacts with a single, coherent abstraction rather than a collection of separate tools.

---

## 2. Core stack

| Layer | Technology | Notes |
|---|---|---|
| Container runtime | Incus | Each service runs in a dedicated Incus container (Linux image). |
| Reverse proxy | Caddy (on host) | Terminates TLS, routes subdomain traffic to containers. Managed by bases — operators do not write Caddyfiles. |
| Identity provider | Pocket ID | Installed and managed by bases as core infrastructure (not via a user-visible Basefile). Provides OIDC for all services that declare `auth: oidc`. |
| bases backend | Go | |
| bases frontend | HTMX | Web UI served by the bases backend. |
| bases database | SQLite | Stores service records, OIDC client registrations, and state. |

All three infrastructure components (Caddy, Pocket ID, Incus) are managed exclusively by bases. Operators do not configure them directly.

---

## 3. The Basefile

### 3.1 Filename

The file is always named `Basefile` (no extension) and lives at the root of the service repository or directory.

### 3.2 Purpose

A Basefile is the single source of truth for a service. It declares everything bases needs to install, expose, and optionally authenticate that service. bases reads the Basefile; the operator does not supply configuration elsewhere.

### 3.3 Structure (YAML)

```yaml
name: <string>              # Service identifier. Used as the Incus container name,
                            # the default subdomain suggestion, and the data directory name.
                            # Required.

description: <string>       # Human-readable description shown in the web UI. Optional.

version: <git-tag>          # The git tag to check out when installing or upgrading.
                            # Required for URL-based installs.

image: <incus-image-ref>    # Incus image to use for the container (e.g. "ubuntu:24.04").
                            # Required.

port: <int>                 # Single TCP port the service listens on inside the container.
                            # bases routes the assigned subdomain to this port.
                            # Required.

auth: oidc | none           # Authentication mode.
                            # "oidc"  — bases registers an OIDC client in Pocket ID and
                            #           injects credentials into the container.
                            # "none"  — no SSO. Default.

data:                       # Declares which standard data subdirectories the service uses.
  - data                    # General persistent data.
  - db                      # Database files.
  - config                  # Configuration files written by bases or the operator.
  - etc                     # Additional files (certificates, secrets, etc.).
                            # Only declared subdirectories are created.

env:                        # Static environment variables injected into the container at start.
  KEY: value                # OIDC variables are injected automatically; do not declare them here.

tasks:                      # Lifecycle commands run inside the container by bases.
  install: |                # Run once after the container is first started, to provision the service.
    apt-get install -y myapp
    myapp init

  start: |                  # Run to start the service inside the container.
    myapp server --port 8080

  backup:db: |              # Named backup sub-task. bases runs all backup:* tasks before
    myapp dump /data/db      # copying data directories during a backup operation.

  backup:files: |
    tar -czf /data/files.tar.gz /opt/myapp/uploads
```

Task names use colon namespacing for sub-tasks (e.g. `backup:db`, `backup:files`). Each task value is an inline shell script run as root inside the container. Tasks are not references to external scripts — the commands are declared directly in the Basefile, keeping the file self-contained.

The following task names are recognised in v0.1:

| Task | When bases runs it |
|---|---|
| `install` | Once, after the container is first started during installation. |
| `start` | Each time the service is started or restarted. |
| `backup:*` | All tasks whose name begins with `backup:` are run in declaration order before bases copies the data directories during a backup. |

All fields not listed above are reserved for future versions and must be rejected with a clear error in v0.1.

### 3.4 Constraints

- `name` must be a lowercase alphanumeric string with hyphens allowed. No dots, slashes, or underscores.
- `port` must be a single integer. Multi-port services are out of scope for v0.1.
- The Basefile must be valid YAML. bases validates it on install and on upgrade.

---

## 4. Data directory convention

Every service gets an isolated directory on the host:

```
/var/lib/bases/<service-name>/
    data/       # General persistent data (bind-mounted into container).
    db/         # Database files.
    config/     # Configuration managed by bases or the operator.
    etc/        # Certificates, secrets, and other auxiliary files.
```

Only the subdirectories declared in the Basefile `data` list are created. bases owns this directory tree. Operators may read from it but should not write to it outside bases's managed paths.

When bases performs a backup of a service, it first runs all `backup:*` tasks declared in the Basefile (in declaration order) inside the container. This gives the service a chance to flush state, dump databases, or prepare archives before bases copies the data directories. If no `backup:*` tasks are declared, bases proceeds directly to copying the data directories.

Pocket ID's own data lives at `/var/lib/bases/pocket-id/` under the same convention.

---

## 5. Installation flow

### 5.1 Sources

A service can be installed from:

- **URL** — bases clones the repository at the given URL, checks out the `version` tag declared in the Basefile, and proceeds.
- **Local Basefile** — the operator provides a path to a directory containing a Basefile. No git checkout is performed; the Basefile is used as-is.

### 5.2 Service name

The service name is always read from the `name` field in the Basefile. The operator does not supply a name at install time.

### 5.3 Subdomain

After reading the Basefile, bases prompts the operator to confirm or override the subdomain. The default suggestion is `<name>.<root-domain>`. bases knows the root domain from its own configuration. The chosen subdomain must be unique among installed services.

All service subdomains are subdomains of the single root domain bases is configured with. Arbitrary domain mapping is out of scope for v0.1.

### 5.4 Steps performed by bases

1. Validate the Basefile.
2. Prompt for subdomain confirmation.
3. Create the Incus container from the declared image.
4. Create the declared data directories under `/var/lib/bases/<name>/`.
5. If `auth: oidc`, register an OIDC client in Pocket ID (see §6).
6. Inject environment variables (static `env` block, plus OIDC credentials if applicable).
7. Add a Caddy route: `<subdomain>` → container IP : `<port>`.
8. Start the container.
9. Record the service in the bases database.

---

## 6. OIDC integration flow

### 6.1 Trigger

A Basefile that declares `auth: oidc` causes bases to manage OIDC automatically. No manual client registration is required.

### 6.2 Client registration

During installation, bases registers a new OIDC client in Pocket ID via its API. bases stores the resulting client ID and client secret in its own database, associated with the service record.

### 6.3 Callback URL

bases owns the callback URL convention. The standard callback URL is:

```
https://<subdomain>/auth/callback
```

If a service's OIDC implementation requires a different callback path, bases handles the redirect at the Caddy level. The service itself does not need to be configured.

### 6.4 Credential injection

The following environment variables are injected into the container at start:

| Variable | Value |
|---|---|
| `OIDC_CLIENT_ID` | Client ID issued by Pocket ID |
| `OIDC_CLIENT_SECRET` | Client secret issued by Pocket ID |
| `OIDC_ISSUER` | Pocket ID issuer URL |
| `OIDC_CALLBACK_URL` | The canonical callback URL for this service |

The service is expected to consume these variables. bases does not configure the service's internal OIDC settings beyond injection.

### 6.5 Pocket ID as bases core infrastructure

Pocket ID is installed and managed by bases as core infrastructure — not via `bases install` or a user-visible Basefile. It is a prerequisite for any service that uses `auth: oidc`. bases ensures Pocket ID is running before processing OIDC registrations.

All Pocket ID interaction is implemented in the isolated `internal/pocketid/` package (API client, bootstrap logic, OIDC client registration). bases does not use third-party Pocket ID client packages.

Pocket ID is always reachable at `auth.<domain>` (hardcoded, not configurable). At bootstrap time, bases generates a cryptographically random admin API key (minimum 16 characters), stores it in the bases database, and passes it to the Pocket ID Incus container as the `STATIC_API_KEY` environment variable. bases uses this key for all subsequent Pocket ID API calls via the `X-API-Key` header. The key is never exposed to the operator.

### 6.6 Operator setup flow (/setup)

#### Overview

Before bases is usable, the operator must complete a one-time setup that creates their Pocket ID account and configures their passkey. bases enforces this gate globally.

#### Gate behaviour

bases stores a `setup_complete` boolean key in a `bases_config` key/value table (added in migration 3). When `setup_complete = false`, all routes — including unauthenticated management requests — redirect to `/setup`. Once `setup_complete = true`, normal OIDC flow applies.

#### The /setup form

`GET /setup` renders an HTML form with four fields:

| Field | Notes |
|---|---|
| Username | Required. Used as the Pocket ID username. |
| Email | Required. |
| First name | Required. |
| Last name | Required. |

There is no password field. Pocket ID is passkey-only; the `POST /api/users` endpoint accepts a user without a password (HTTP 201).

#### Steps performed on submit

1. Validate form input (all four fields required, non-empty).
2. Call `POST /api/users` on Pocket ID with `{ username, email, firstName, lastName }`. A password field is not sent.
3. Run `pocket-id one-time-access-token <username>` inside the Pocket ID Incus container via `incus exec`. The command outputs a one-time login URL to stdout; the URL is valid for one hour. The URL format is `https://auth.<domain>/lc/<token>`.
4. Set `setup_complete = true` in the `bases_config` table.
5. Render a confirmation page with a prominent "Set up your passkey" link pointing to the one-time URL.

#### DB migration (migration 3)

```sql
CREATE TABLE bases_config (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
INSERT INTO bases_config (key, value) VALUES ('setup_complete', 'false');
```

#### Operator experience

The operator clicks the "Set up your passkey" link, lands in Pocket ID already authenticated (the one-time URL acts as a session token), and registers their passkey in the Pocket ID UI. They then return to bases and log in normally via OIDC. The operator visits Pocket ID directly only once.

#### Constraints

- If Pocket ID is unreachable at submit time, the form returns an error and does not advance.
- If `incus exec` fails, the form returns an error and does not advance (setup_complete is not set).
- `/setup` is not accessible once `setup_complete = true` (redirect to `/`).
- Pocket ID UI customisation is out of scope for v0.1 (compiled binary with embedded frontend).

---

## 7. Upgrade flow

### 7.1 Trigger

Upgrades are initiated explicitly by the operator via the CLI or web UI. bases does not perform automatic updates.

### 7.2 Steps

1. Stop the running container.
2. If installed from URL: fetch and check out the new git tag.
3. Validate the updated Basefile.
4. Apply any changes to data directories, environment variables, and Caddy routing declared by the new Basefile.
5. Restart the container.

There are no pre- or post-upgrade hooks in v0.1.

### 7.3 Versioning

Services are versioned using git tags. The `version` field in the Basefile declares the target tag. Other version mechanisms (commit SHAs, branches) may be supported in future versions.

---

## 9. Embedded OIDC provider and WebAuthn (F-025)

### 9.1 Overview

bases replaces its Pocket ID dependency with an embedded OIDC provider and WebAuthn credential store running inside the bases process. After F-025, Pocket ID is no longer installed or managed by bases. bases is simultaneously the OpenID Provider (OP) for all managed services and a Relying Party (RP) for its own management UI (loopback OIDC).

This supersedes §6.5 (Pocket ID as bases core infrastructure) and §6.6 (operator setup flow) in their entirety. It also supersedes the Pocket ID-backed implementations of F-013, F-014, F-018, F-019, F-020, and F-024.

### 9.2 Issuer URL

The embedded OIDC provider is reachable at `https://auth.<domain>` — the same URL previously used by Pocket ID. A dedicated Caddy route is added for the auth subdomain, pointing to bases's own auth listener (either a separate port or a path-based split on the existing management listener — implementation decision deferred to the task file). bases is the only process serving this subdomain.

### 9.3 User model

bases maintains its own `users` table in SQLite. Multiple users are supported. The operator who completes setup is the first user and is automatically granted admin status.

The `users` table has an `is_admin BOOLEAN NOT NULL DEFAULT FALSE` column. v0.1 uses a simple boolean admin flag — no named groups or roles. The OIDC token includes a `groups` claim: `["bases-admins"]` when `is_admin = true`, `[]` otherwise. This lets managed services that declare `auth: oidc` key off group membership without bases needing to understand service-specific role models.

**Authorization rules for the bases management UI:**

| Session state | Access |
|---|---|
| Unauthenticated | Redirect to login |
| Authenticated, `is_admin = false` | Read-only access to `GET /services`; redirected away from all other routes |
| Authenticated, `is_admin = true` | Full access to all routes |

Non-admin users see the services list with no action buttons (no install, start, stop, destroy, or user management). The `/welcome` page concept from F-019 is superseded — non-admins land on `/services` (read-only) rather than a welcome page.

**Deferred to future features:**

- Named groups (beyond `bases-admins`) — deferred to F-026 or later. The `is_admin` flag maps to the `bases-admins` group claim for service OIDC compatibility without requiring a groups table in v0.1.
- Per-service access control — deferred. In v0.1, any authenticated user can reach any managed service via OIDC. Restricting which users can access which services is a future feature.

### 9.4 WebAuthn

bases stores WebAuthn credentials in a `webauthn_credentials` table. Registration and authentication ceremonies are handled by the bases process directly. No password login is supported. The only authentication method is passkey (WebAuthn).

WebAuthn credential storage columns (per credential):
- `id` (credential ID, base64url, primary key)
- `user_id` (FK → users.id)
- `public_key` (CBOR-encoded, stored as blob)
- `sign_count` (integer, updated on each authentication)
- `aaguid` (text)
- `created_at` (timestamp)

### 9.5 OIDC storage managers

Four SQLite-backed storage managers are required by the OIDC server library:

| Manager | Table | TTL |
|---|---|---|
| Authorization codes | `oidc_auth_codes` | Short (configurable, default 5 min) |
| Access tokens | `oidc_access_tokens` | Medium (configurable, default 1 h) |
| Refresh tokens | `oidc_refresh_tokens` | Long (configurable, default 30 d) |
| Request objects / PKCE | `oidc_pkce` | Short (configurable, default 5 min) |

Expired rows are pruned by a background goroutine on a configurable interval.

### 9.6 Signing key

The OIDC provider signs tokens with an RSA or ECDSA key. The key is generated once at first startup and stored in `bases.yaml` (consistent with the Pocket ID key storage pattern, AD-018). The key is never exposed via the API or UI. If the key is missing at startup, bases generates a new one and writes it to the config file before serving any requests.

### 9.7 Auth UI

The auth UI is served by bases at `auth.<domain>`. It must provide:

- A login page (passkey prompt — triggers WebAuthn assertion ceremony)
- A passkey registration page (for new users or credential enrolment)
- An OIDC consent/authorisation endpoint (auto-approves for bases's own RP; explicit consent screen for external RPs if needed in future)
- Error pages for failed assertions, expired codes, etc.

Auth UI pages are rendered as Go HTML templates, consistent with the management UI.

### 9.8 Loopback OIDC (bases as its own RP)

The bases management UI authenticates via OIDC against bases's own embedded provider. The management UI OIDC client is registered as a well-known client ID in the bases config (not dynamically registered). The OIDC client secret is stored in `bases.yaml`. The callback URL is `https://<management-domain>/auth/callback` (or equivalent).

The `internal/auth/` package (OIDC RP code from F-018) is repurposed or rewritten to point at the embedded provider instead of Pocket ID.

### 9.9 Service OIDC client management

For services that declare `auth: oidc`, bases writes OIDC client records directly to its own `oidc_clients` table (no API calls to Pocket ID). Client IDs and secrets are generated by bases. At install time, bases inserts a row; at removal, it deletes it. Credential injection into the container environment (F-014 §6.4) is unchanged: `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, `OIDC_ISSUER` (`https://auth.<domain>`), `OIDC_CALLBACK_URL`.

### 9.10 Setup flow revision

The F-024 setup flow is revised:

- Remove: `CreateUser` call to Pocket ID API
- Remove: `incus exec pocket-id one-time-access-token` step
- Add: direct insert of first user into bases `users` table
- Add: WebAuthn credential registration ceremony for the first user (initiated from the setup completion page — operator registers their passkey immediately after submitting the setup form, in bases's own auth UI)

The `/setup` gate behaviour (`bases_config.setup_complete`) is unchanged.

### 9.11 User management UI

The `/users` page is rebuilt to work with bases's own `users` table:

- List all users (username, email, admin status, registered passkeys count)
- Invite a new user (generates a short-lived invite token; the invite URL is displayed in the UI for manual copy — no email delivery in v0.1)
- Revoke a user (deletes user, cascades to credentials and sessions)
- Grant / revoke admin status

This replaces the F-020 Pocket ID-backed implementation entirely.

### 9.12 Pocket ID removal

After F-025 is complete:
- `internal/pocketid/` package is deleted
- Pocket ID Incus container bootstrap is removed from `run()` in `cmd/bases/main.go`
- `pocket_id` section removed from `bases.yaml` config struct and all config parsing
- Any remaining references to Pocket ID in templates, error messages, and docs are updated

Data at `/var/lib/bases/pocket-id/` is not cleaned up automatically (operator responsibility). The spec note in §4 ("Pocket ID's own data lives at `/var/lib/bases/pocket-id/`") is superseded and removed.

### 9.13 Config changes

| Change | Detail |
|---|---|
| Remove | `pocket_id.static_api_key`, `pocket_id.data_dir`, `pocket_id.*` |
| Add | `auth.signing_key` — base64-encoded PEM of the signing key (written by bases on first run) |
| Add | `auth.management_client_id` — OIDC client ID for the bases management UI |
| Add | `auth.management_client_secret` — OIDC client secret for the bases management UI |
| Unchanged | `domain`, `port`, all service and DB config |

---

## 8. Out of scope for v0.1

The following are explicitly not implemented in v0.1:

| Item | Reason deferred |
|---|---|
| Monitoring / alerting | Requires separate stack decisions; not core to install/run UX. |
| Backup scheduling and storage | `backup:*` tasks and data-directory copying are supported, but scheduling policy and off-host storage are not defined for v0.1. |
| Multi-port services | `port` is a single integer; routing multiple ports adds significant complexity. |
| OCI image support (non-Incus) | Incus is the only container runtime in v0.1. |
| ISO / custom image boot | Incus image references only. |
| Automatic updates | Upgrades are operator-initiated only. |
| Multiple root domains | All subdomains are under a single configured root domain. |
| `stop` task | Service containers are stopped by terminating the container; no task is needed. |
| `upgrade` task | Upgrade is stop + start for v0.1; no separate task is needed. |
| Branch or SHA pinning | git tags only for versioning in v0.1. |
