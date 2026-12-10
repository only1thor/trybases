# F-022 — bases-dev VM rebuild script

> Task file managed by the PM agent. Do not edit directly.

**Type:** Tooling (Track B — operator tooling)
**Feature ref:** F-022 (features.md)
**Status:** Open — T-003 partially done (blocked on fresh TAILSCALE_AUTHKEY for clean rebuild run); T-005 DONE; T-006 DONE; T-007 DONE
**Created:** 2026-03-19
**Updated:** 2026-03-21 — T-005 (script rewrite) complete; T-006 (README update) complete; T-003 unblocked but requires fresh TAILSCALE_AUTHKEY to run

---

## What this delivers

A script at `scripts/rebuild-bases-dev.sh` that rebuilds the `bases-dev` Incus VM on
servo from scratch, producing an environment ready to build and run bases. A companion
`scripts/README.md` documents usage, required secrets, and remaining manual steps.

---

## Context: what bases.toml needs to contain

Before the script can write a template config file, the operator needs to understand what
fields are required. The config file is YAML (despite the `.toml` name the codebase
currently uses `.yaml`; the filename can be anything the operator chooses — bases reads
whatever path is passed as the first CLI argument).

**Required fields:**

| Field | Type | Description | Example value for bases-dev |
|-------|------|-------------|----------------------------|
| `domain` | string | The root domain under which all services are hosted. bases constructs subdomains as `<name>.<domain>`. | `bases.fismen.no` |
| `db` | string | Absolute path to the SQLite database file. bases creates this file if it does not exist. | `/var/lib/bases/bases.db` |
| `listen` | string | `host:port` the bases HTTP server binds to. This is the address the inner management UI listens on — not the Caddy port. | `0.0.0.0:8090` |

**Optional fields:**

| Field | Type | Description | Default |
|-------|------|-------------|---------|
| `sources_dir` | string | Base path where bases clones git repositories for URL-based installs. Each service gets `<sources_dir>/<name>/`. | `/var/lib/bases/sources` |

**Complete example for bases-dev:**

```yaml
domain: bases.fismen.no
db: /var/lib/bases/bases.db
listen: 0.0.0.0:8090
sources_dir: /var/lib/bases/sources
```

Notes:
- `listen: 0.0.0.0:8090` means bases binds on all interfaces on port 8090. servo's
  Caddy proxies `bases.fismen.no` to `100.74.180.27:8090`, which is this port.
- `domain: bases.fismen.no` is used to build subdomain suggestions at install time
  (e.g. `marki.bases.fismen.no`) and to construct Caddy route hostnames.
- The `db` path and `sources_dir` path should be under `/var/lib/bases/` which is
  bases's standard data root. The script creates this directory.
- There are no secret values in the config file. All sensitive material (Tailscale
  authkey, Cloudflare API token) is handled outside bases entirely.

---

## Script design: what rebuild-bases-dev.sh does, step by step

The script is written in bash and runs on **servo** (the Incus host). It assumes Incus
is installed and the operator has access to the Tailscale admin console.

### Prerequisites (checked at script start)

- `incus` CLI is available.
- `TAILSCALE_AUTHKEY` environment variable is set (or passed as `--authkey <key>`).
- Internet access from servo (to download Go and Caddy tarballs).

### Step 1 — Destroy existing VM (if present)

```bash
incus stop bases-dev --force 2>/dev/null || true
incus delete bases-dev 2>/dev/null || true
```

Idempotent: if the VM does not exist, the commands succeed silently.

### Step 2 — Create new VM from Debian 13 base image

```bash
incus launch images:debian/13 bases-dev --vm \
    --config limits.cpu=2 \
    --config limits.memory=2GiB \
    --device root,size=20GiB
```

Wait for the VM to be reachable via `incus exec bases-dev -- true` (poll up to 60s).

### Step 3 — Install Go 1.24.1

Download the official Go tarball from `https://go.dev/dl/go1.24.1.linux-amd64.tar.gz`
into the VM and extract to `/usr/local`:

```bash
incus exec bases-dev -- bash -c '
    curl -fsSL https://go.dev/dl/go1.24.1.linux-amd64.tar.gz -o /tmp/go.tar.gz
    tar -C /usr/local -xzf /tmp/go.tar.gz
    rm /tmp/go.tar.gz
    echo "export PATH=\$PATH:/usr/local/go/bin" >> /etc/profile.d/go.sh
'
```

Verify: `incus exec bases-dev -- /usr/local/go/bin/go version` prints `go1.24.1`.

### Step 4 — Install Caddy from official binary

Download the official Caddy binary release for linux/amd64 from
`https://github.com/caddyserver/caddy/releases/` (latest stable v2):

```bash
incus exec bases-dev -- bash -c '
    CADDY_VERSION=2.9.1
    curl -fsSL "https://github.com/caddyserver/caddy/releases/download/v${CADDY_VERSION}/caddy_${CADDY_VERSION}_linux_amd64.tar.gz" \
        -o /tmp/caddy.tar.gz
    tar -C /usr/local/bin -xzf /tmp/caddy.tar.gz caddy
    rm /tmp/caddy.tar.gz
    chmod +x /usr/local/bin/caddy
'
```

Set up Caddy as a systemd service with a minimal Caddyfile (empty config — bases manages
the routes via the admin API):

```bash
incus exec bases-dev -- bash -c '
    mkdir -p /etc/caddy /var/lib/caddy
    cat > /etc/caddy/Caddyfile <<EOF
{
    admin localhost:2019
}
EOF
    # Write a minimal systemd unit for Caddy
    cat > /etc/systemd/system/caddy.service <<EOF
[Unit]
Description=Caddy
After=network.target

[Service]
ExecStart=/usr/local/bin/caddy run --config /etc/caddy/Caddyfile
Restart=on-failure

[Install]
WantedBy=multi-user.target
EOF
    systemctl daemon-reload
    systemctl enable caddy
    systemctl start caddy
'
```

Verify: `incus exec bases-dev -- curl -s http://localhost:2019/config/` returns a JSON
response (empty config `{}`).

### Step 5 — Mount bases source tree

The bases source lives at `/home/arne/source/bases` on servo. Add a disk device to the
VM that live-mounts this directory at `/home/bases/src` inside the VM:

```bash
incus config device add bases-dev bases-src disk \
    source=/home/arne/source/bases \
    path=/home/bases/src
```

This is a live mount — changes on servo are immediately visible inside the VM. The
`bases` user inside the VM does not need to exist for the mount itself, but the build
commands run as root.

Verify: `incus exec bases-dev -- ls /home/bases/src/go.mod` prints the path.

### Step 6 — Create bases data directory and write template config

```bash
incus exec bases-dev -- bash -c '
    mkdir -p /var/lib/bases/sources
    cat > /etc/bases.yaml <<EOF
domain: bases.fismen.no
db: /var/lib/bases/bases.db
listen: 0.0.0.0:8090
sources_dir: /var/lib/bases/sources
EOF
'
```

The config file is written to `/etc/bases.yaml`. This path is passed to bases at startup:
`bases /etc/bases.yaml serve`.

### Step 7 — Install Tailscale and join the network

```bash
incus exec bases-dev -- bash -c '
    curl -fsSL https://tailscale.com/install.sh | sh
    tailscale up --authkey "${TAILSCALE_AUTHKEY}" --hostname bases-dev
'
```

The `--hostname bases-dev` flag requests the `bases-dev` hostname. Tailscale may append
a suffix if the name is already in use (see Tailscale hostname limitation below).

### Step 8 — Install git (needed for URL-based installs)

```bash
incus exec bases-dev -- apt-get install -y git
```

### Step 9 — Build bases to verify the environment

```bash
incus exec bases-dev -- bash -c '
    cd /home/bases/src
    /usr/local/go/bin/go build ./...
'
```

Exit 0 confirms Go, the source mount, and module dependencies are all working.

### Step 10 — Print next steps

The script prints:

```
bases-dev rebuilt successfully.

Next steps:
1. Check the Tailscale admin console (https://login.tailscale.com/admin/machines)
   and verify the hostname is 'bases-dev' (not 'bases-dev-1' or similar).
   If a suffix was added, either:
   a. Delete the old 'bases-dev' registration from the console and re-run
      'tailscale up' inside the VM, OR
   b. Update servo's Caddyfile if the VM's Tailscale IP has changed.
      Current servo config uses IP 100.74.180.27 — check with 'tailscale ip -4'
      inside the VM.

2. The config file is at /etc/bases.yaml inside the VM. Review and adjust if needed.

3. To start bases:
   incus exec bases-dev -- /home/bases/src/bases /etc/bases.yaml serve

4. Nested Incus: if you need nested Incus for container management inside the VM,
   install it with 'apt-get install incus' inside the VM and initialise it.
```

---

## Tailscale hostname limitation (expanded)

When `tailscale up --authkey <key>` is run with `--hostname bases-dev`, Tailscale
registers the device under that name. If a previous `bases-dev` registration already
exists in the tailnet and has not been removed, Tailscale assigns `bases-dev-1` (or
`-2`, etc.) to avoid a collision.

**Consequences:**
- The Tailscale hostname is used for human navigation (e.g. `ping bases-dev`) but
  servo's Caddyfile uses the raw Tailscale IP (`100.74.180.27`), not the hostname.
  A hostname suffix does not break routing as long as the IP is unchanged.
- A new VM rebuild may receive a new Tailscale IP if the previous registration occupied
  the old one. In that case servo's Caddyfile must be updated manually.

**Mitigation options (for the operator to choose):**
- **Preferred:** Use an ephemeral auth key (in the Tailscale admin console, create a key
  with "Ephemeral" checked). Ephemeral devices are removed automatically when they go
  offline, so rebuilding always gets a clean registration.
- **Alternative:** Before rebuilding, manually delete the old `bases-dev` registration
  in the Tailscale admin console. Then the new VM gets the clean `bases-dev` name.
- The script prints a reminder regardless of which approach is used.

---

## Tasks

### T-001 — Write scripts/rebuild-bases-dev.sh [DONE]

**Status: Complete.** `scripts/rebuild-bases-dev.sh` exists and implements all steps.
The script was written incorporating the F-023 xcaddy requirement from the start, so
it is ahead of what the original F-022 spec described.

**Actual content (vs. original F-022 spec):**
- Steps 1–7 as spec'd; step 8 (git) folded into step 2b (base packages); golangci-lint
  added as step 8; nested Incus install added as step 9; build smoke test as step 11.
- xcaddy build with Cloudflare plugin (from F-023 scope) — already present.
- `CLOUDFLARE_API_TOKEN` prerequisite check — already present.
- `/etc/caddy/caddy.env` (mode 600) with token — already present.
- `EnvironmentFile=/etc/caddy/caddy.env` in systemd unit — already present.

**One gap found (2026-03-20, fixed in T-004):** The Caddyfile written by the script was
missing the `email` and `acme_dns cloudflare` global directives. Without these, Caddy
cannot obtain wildcard TLS certificates via DNS-01 challenge even though the binary has
the Cloudflare module. Fixed in T-004.

---

### T-002 — Write scripts/README.md [DONE]

**Status: Complete.** `scripts/README.md` exists and covers all required areas:
- What the script does (step list).
- Prerequisites (Incus, TAILSCALE_AUTHKEY, CLOUDFLARE_API_TOKEN, internet access).
- How to run (`TAILSCALE_AUTHKEY=... CLOUDFLARE_API_TOKEN=... bash scripts/rebuild-bases-dev.sh`).
- Tailscale auth key guidance (ephemeral, reusable).
- Tailscale hostname limitation and mitigation options.
- Manual steps after script completes.
- bases.yaml config field reference with bases-dev example values.

**Update (2026-03-20, T-004):** Added ACME email update as manual step 3.

---

### T-004 — Fix Caddyfile TLS directives in rebuild script [DONE]

**Context (2026-03-20):** The Caddyfile written by the rebuild script was missing the
global TLS directives. Without `email` and `acme_dns cloudflare {env.CLOUDFLARE_API_TOKEN}`,
Caddy will not use the Cloudflare DNS challenge for cert issuance, meaning wildcard TLS
certs will fail even with the correctly-built xcaddy binary.

**Fix applied:** Updated the Caddyfile heredoc in `scripts/rebuild-bases-dev.sh` to:

```
{
    admin localhost:2019
    email arnefismen@gmail.com
    acme_dns cloudflare {env.CLOUDFLARE_API_TOKEN}
}
```

Also updated `scripts/README.md` manual steps to include updating the ACME email address.

**Note (2026-03-20):** The email was subsequently updated from `admin@fismen.no` to
`arnefismen@gmail.com` in the script. The README manual step 3 must also reflect this.

This fix means a fresh rebuild from the script now produces a bases-dev with a Caddy that
can actually obtain wildcard TLS certs via DNS-01 challenge.

**Root cause of the immediate bug (2026-03-20 session):** The existing bases-dev VM was
NOT provisioned by the updated script. It has a stock Caddy binary (without Cloudflare
module) and no `caddy.env`. The broken HTTPS chain (`200 empty body` instead of the
stopped page) is caused by Caddy failing to obtain a TLS cert, which breaks the response
chain through servo's proxy. Fix: rebuild bases-dev using the updated script.

**Files modified:** `scripts/rebuild-bases-dev.sh`, `scripts/README.md`

**Verification:** `bash -n scripts/rebuild-bases-dev.sh` exits 0. Confirmed.

---

### T-005 — Rewrite rebuild script: correct Caddy setup for bases-dev cert [DONE]

**Context (2026-03-21, thirteenth entry):**

Cert provisioning method is now resolved: **Option A — `tailscale cert`**. The full
Tailscale hostname `bases-dev.little-lenok.ts.net` is used as the upstream in fismen's
Caddyfile. The cert covers this hostname as the SAN (signed by Let's Encrypt via
Tailscale's ACME proxy). Architecture is verified working.

**Completed (2026-03-21, fourteenth entry):**

`scripts/rebuild-bases-dev.sh` rewritten:
- Removed xcaddy and `CLOUDFLARE_API_TOKEN` prerequisite and `/etc/caddy/caddy.env`.
- Uses standard Caddy binary download.
- Writes JSON config at `/etc/caddy/caddy.json` with static `load_files` cert policy.
- Runs `tailscale set --hostname bases-dev` after join to avoid `-1` suffix.
- Runs `tailscale cert bases-dev.little-lenok.ts.net`; writes cert/key to `/etc/caddy/`
  with `--cert-file`/`--key-file` flags directly.
- Staged routing verification gate using Caddy `static_response` handler before bases
  startup.

**Verification:** `bash -n scripts/rebuild-bases-dev.sh` exits 0. Confirmed.

**Files modified:** `scripts/rebuild-bases-dev.sh`

---

### T-006 — Document fismen.no Caddyfile and bases-dev cert setup in scripts/README.md [DONE]

**Context (2026-03-21, thirteenth entry):**

The final, verified fismen.no Caddyfile for the bases section is:

```caddyfile
bases.fismen.no *.bases.fismen.no {
    reverse_proxy https://bases-dev.little-lenok.ts.net {
        header_up Host {http.request.host}
    }
    tls {
        dns cloudflare {env.CLOUDFLARE_API_TOKEN}
    }
}
```

The `header_up Host {http.request.host}` line is critical and must be documented
prominently. Without it, routing breaks silently.

**Completed (2026-03-21, fourteenth entry):**

`scripts/README.md` updated:
- Removed `CLOUDFLARE_API_TOKEN` as a bases-dev prerequisite.
- Added Tailscale HTTPS certificates as a prerequisite (must be enabled in admin console).
- Added fismen.no Caddyfile section with the critical `header_up` note.
- Updated manual steps.
- Added TLS cert renewal section.
- Removed all xcaddy references.

**Files modified:** `scripts/README.md`

---

### T-007 — Verify/update ensureServer() in Go code for correct TLS config [DONE]

**Context (2026-03-21, thirteenth entry):**

Verified: the current `ensureServer()` implementation uses `:443` with
`tls_connection_policies: [{}]`. This is correct for the tailscale cert setup. Caddy
picks up the statically-loaded cert from the JSON config and applies it to the server
block. No code changes needed.

Port `:443` — correct.
TLS policy `[{}]` — correct (empty policy matches all connections, uses the loaded cert).
`TestEnsureServer_TLS` — passes, no changes needed.

**No files to modify.** This task is complete as a verification task.

---

### T-003 — Verification gate [DONE]

**Status (2026-03-21, fifteenth entry):** COMPLETE. Clean rebuild run succeeded end-to-end
with no manual intervention. Script run three times from scratch; two bugs found and fixed
during the runs (see below); final clean run passed all verification gates.

**Bugs fixed during verification (both in scripts/rebuild-bases-dev.sh):**

1. Step 7d used `PUT /config/` for Caddy admin API live config updates. Caddy returns
   409 Conflict when a config already exists; correct verb is `POST /config/`. Both PUT
   calls in step 7d changed to POST.

2. Step 3 (Go install) occasionally failed with "Could not resolve host: go.dev" on fresh
   VM boot — external network not fully ready before the download. Fixed by adding a
   network readiness wait loop before the Go download.

**Scope expansion applied during verification (PM-approved, noted here for record):**

The script originally left bases startup as a manual "Next steps" item. The requirement
was revised: the script must complete without any operator intervention. Changes made:

- Step 10 now builds bases and installs it to `/usr/local/bin/bases` (was `go build ./...` only).
- Step 10b starts bases as a daemon using `setsid`.
- Step 11 is a new end-to-end verification gate: curls `https://bases.fismen.no/` and
  `/healthz`; fails loudly if either returns non-200.
- "Next steps" section replaced with "Notes" (cert renewal reminder + Tailscale console
  link only).

**Final clean run output:**
```
[bases-rebuild] https://bases.fismen.no/ -> 200 OK
[bases-rebuild] https://bases.fismen.no/healthz -> 200 OK
==========================================
 bases-dev rebuilt successfully.
==========================================
Tailscale IP: 100.69.90.101
```

All verification gates passed. F-022 is complete.

---

## Verification gates summary

| Gate | Action | Expected |
|------|--------|----------|
| Syntax | `bash -n scripts/rebuild-bases-dev.sh` | exit 0 |
| Step 3 | Go version check inside VM | `go version go1.24.1 linux/amd64` |
| Step 4 | Caddy admin API inside VM | JSON response |
| Step 5 | Source mount check | `/home/bases/src/go.mod` visible |
| Step 6 | Build bases | exit 0 |
| Step 7 | Tailscale admin console | hostname `bases-dev`, IP matches servo Caddyfile |
| Step 8–9 | bases serve + healthz | HTTP 200 at `https://bases.fismen.no/healthz` |

---

## Notes

- The script does NOT install nested Incus inside bases-dev. The operator does this
  separately if needed. The step-10 reminder mentions it.
- Caddy version in the script should be pinned (not `latest`). Currently: `2.9.1`.
  Update the variable at the top when upgrading Caddy.
- Go version is pinned to `1.24.1`. Update the variable when upgrading Go.
- The `bases.yaml` config written by the script is a minimal working config. The operator
  does not need to add secrets to it — bases has no secret fields in its config file.
- `sources_dir` defaults to `/var/lib/bases/sources` even if omitted from the config
  (default is applied in `main.go`), but it is written explicitly to the template config
  for clarity.
