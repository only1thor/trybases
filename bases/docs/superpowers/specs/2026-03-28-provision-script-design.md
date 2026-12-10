# Provision Script Design

**Date:** 2026-03-28
**Status:** Blocked — see dependency below

## Dependency: `dev.bas.es` DNS API

DNS record management (steps 11 and 15 in `provision-bases.sh`) will **not** call the Cloudflare API directly. Instead, it will call a restricted Go API hosted on `fismen.no` that manages only the `*.dev.bas.es` portion of the `bas.es` zone. This keeps Cloudflare credentials off developer machines.

This API must be built and deployed before the provisioning script can be implemented. The provisioning script spec will be updated with the API's endpoint and auth scheme once that design is complete.

---

## Overview

Two bash scripts for provisioning and iterating on bases instances. Each instance runs as an Incus VM, reachable at `<basename>.dev.bas.es` via a Cloudflare Tunnel. No Tailscale, no external reverse proxy, no Go inside the VM.

## Scripts

### `scripts/provision-bases.sh <basename>`

Full provisioning. Run once per instance.

**Usage:**
```
CF_API_TOKEN=xxx CF_ACCOUNT_ID=yyy CF_ZONE_ID=zzz bash scripts/provision-bases.sh myinstance
```

**Steps:**

1. **Pre-flight checks** — verify `incus`, `go`, and `curl` are on the host PATH. Exit with a clear error if any are missing.
2. **Build binary on host** — `go build -o /tmp/bases-<basename> ./cmd/bases` from the project root.
3. **Create Incus VM** — `incus launch images:debian/13 <basename> --vm` with 2 CPUs, 2 GiB RAM, 20 GiB root disk.
4. **Wait for VM** — poll `incus exec` until the VM is reachable (max 60s).
5. **Install base packages** — `apt-get install -y curl ca-certificates`.
6. **Install Caddy** — download release binary, write systemd unit, enable service. Pre-initialise with HTTP server on `:80` and empty routes (same pattern as existing setup).
7. **Install nested Incus** — `apt install incus` + `incus admin init --minimal`.
8. **Install cloudflared** — download release binary from `github.com/cloudflare/cloudflared`.
9. **Push binary** — `incus file push /tmp/bases-<basename> <basename>/usr/local/bin/bases`.
10. **Write bases config** — `/etc/bases.yaml` with `domain: <basename>.dev.bas.es`, `db: /var/lib/bases/bases.db`, `listen: 0.0.0.0:8090`, `sources_dir: /var/lib/bases/sources`.
11. **Create Cloudflare tunnel** — `POST /accounts/{CF_ACCOUNT_ID}/cfd_tunnel` with name `<basename>`. Store the returned `TunnelID` and `TunnelSecret`.
12. **Write tunnel credentials** — push `{AccountTag, TunnelID, TunnelSecret}` as `/etc/cloudflared/creds.json` into the VM.
13. **Write cloudflared config** — `/etc/cloudflared/config.yml`:
    ```yaml
    tunnel: <tunnel-id>
    credentials-file: /etc/cloudflared/creds.json
    ingress:
      - hostname: "*.basename.dev.bas.es"
        service: http://localhost:80
      - hostname: "basename.dev.bas.es"
        service: http://localhost:80
      - service: http_status:404
    ```
14. **Write cloudflared systemd unit** — enable and start `cloudflared.service`.
15. **Create DNS records** — call the `dev.bas.es` DNS API on `fismen.no` to create two proxied CNAME records pointing to `<tunnel-id>.cfargotunnel.com`:
    - `<basename>.dev.bas.es`
    - `*.<basename>.dev.bas.es`
    - Endpoint: `POST https://dev.bas.es/records`
    - Auth: `Authorization: Bearer $DNS_API_TOKEN`
    - Body: `{"basename": "<basename>", "tunnel_id": "<tunnel-id>"}`
16. **Write bases systemd unit** — `bases.service` running `/usr/local/bin/bases /etc/bases.yaml serve`, enable and start.
17. **Verification gate** — poll `https://<basename>.dev.bas.es/healthz` until HTTP 200 (max 60s). Exit with diagnostics if it times out.

**Traffic flow:**
```
Internet → Cloudflare Edge (TLS) → cloudflared (inside VM) → Caddy :80 → service containers
```

Cloudflare terminates TLS. Everything inside the VM is plain HTTP. Caddy routes by `Host` header to Incus container IPs, identical to the existing architecture.

---

### `scripts/deploy-bases.sh <basename>`

Fast dev iteration. Rebuilds the binary on the host and hot-swaps it in the running VM.

**Usage:**
```
bash scripts/deploy-bases.sh myinstance
```

**Steps:**

1. Build binary on host: `go build -o /tmp/bases-<basename> ./cmd/bases`
2. Push to VM: `incus file push /tmp/bases-<basename> <basename>/usr/local/bin/bases`
3. Restart service: `incus exec <basename> -- systemctl restart bases`
4. Poll `https://<basename>.dev.bas.es/healthz` until HTTP 200 (max 30s), print confirmation.

No tunnel changes, no DNS changes, no VM restart.

---

## Environment Variables

| Variable | Purpose |
|----------|---------|
| `CF_API_TOKEN` | Cloudflare API token with Tunnel Edit permissions (no DNS access needed) |
| `CF_ACCOUNT_ID` | Cloudflare account ID |
| `DNS_API_TOKEN` | Token for the `dev.bas.es` DNS API on `fismen.no` (TBD) |

## Constraints

- **No root on the host** — `incus` commands run as the invoking user (assumes user is in `incus-admin` group). No `sudo` required.
- **No Go inside the VM** — binary is built on the host and pushed in.
- **Portable** — works on any machine with `incus`, `go`, and `curl` in PATH, including macOS.
- **Idempotent-ish** — re-running provision will fail at the VM creation step if the VM already exists. It does not attempt to update a running instance; use `deploy-bases.sh` for that.

## Out of Scope

- Destroying / deprovisioning an instance (no `destroy-bases.sh`)
- Upgrading Caddy or cloudflared versions in a running VM
- Multi-arch builds (assumes amd64 host and VM)
