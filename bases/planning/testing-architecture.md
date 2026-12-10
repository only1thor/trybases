# Testing Architecture

> Managed by the PM agent. Do not edit directly.
> Last updated: 2026-03-21 (thirteenth entry — full architecture verified working)

This document describes the live network topology used to test bases end-to-end. It is
the reference for understanding how traffic flows from the public internet to bases-dev
and into the managed containers.

---

## Network Topology

```
Public Internet
     │
     │  DNS: bases.fismen.no → 135.181.130.98
     │  DNS: *.bases.fismen.no → 135.181.130.98
     ▼
fismen.no (physical host, public IP: 135.181.130.98, Tailscale: fismen)
└── Caddy (TLS termination, Cloudflare DNS-01, HTTPS → HTTPS reverse proxy)
    └── bases.fismen.no + *.bases.fismen.no (combined block) → https://bases-dev.little-lenok.ts.net
        header_up Host {http.request.host}  ← CRITICAL: preserves original Host header

Tailscale network (HTTPS, internal — fismen verifies Tailscale cert for bases-dev.little-lenok.ts.net)
     │
     ▼
bases-dev (Incus VM on servo, Tailscale hostname: bases-dev, full: bases-dev.little-lenok.ts.net)
├── bases process (port :8090)
│   └── calls Caddy admin API at localhost:2019 on startup
├── Caddy (port :443, admin API :2019, JSON config at /etc/caddy/caddy.json)
│   ├── TLS cert: /etc/caddy/bases-dev.little-lenok.ts.net.crt / .key (from tailscale cert)
│   ├── bases.fismen.no → reverse_proxy localhost:8090  (@id "bases-mgmt")
│   └── <service>.bases.fismen.no → reverse_proxy <container-ip>:<port>  (@id "bases-route-<name>")
└── Incus (nested)
    ├── container: marki (<container-ip>:<port>)
    └── container: <service> (<container-ip>:<port>)
```

---

## Components

### fismen.no (external entry point)

- **Physical host:** server with public IP `135.181.130.98`, Tailscale name `fismen`
- **DNS:** `bases.fismen.no` and `*.bases.fismen.no` both point to this IP (Cloudflare DNS)
- **Caddy role:** TLS termination (Let's Encrypt via Cloudflare DNS-01) and HTTPS reverse
  proxy to bases-dev over Tailscale.
- fismen handles the public-facing TLS cert (for `bases.fismen.no` / `*.bases.fismen.no`).
  The fismen → bases-dev leg is HTTPS; fismen verifies bases-dev's Tailscale cert for
  `bases-dev.little-lenok.ts.net` (the full Tailscale hostname used as upstream).

**Caddyfile on fismen.no — FINAL, VERIFIED CORRECT:**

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

Key points:
- Both `bases.fismen.no` and `*.bases.fismen.no` are in a single combined block.
- Upstream is `https://bases-dev.little-lenok.ts.net` — full Tailscale hostname.
- `header_up Host {http.request.host}` is REQUIRED. Without it, Caddy rewrites the Host
  header to the upstream hostname (`bases-dev.little-lenok.ts.net`), which bases-dev's
  Caddy cannot route (it routes by `bases.fismen.no` / `*.bases.fismen.no`).
- fismen verifies the Tailscale cert (signed by Let's Encrypt via Tailscale's ACME proxy).
- The `tls { dns cloudflare ... }` block governs the public-facing cert only.

---

### bases-dev (test VM)

- **Type:** Incus VM running inside servo (a physical host)
- **Tailscale hostname (short):** `bases-dev`
- **Tailscale full hostname:** `bases-dev.little-lenok.ts.net`
- **Note:** After a rebuild, `tailscale set --hostname bases-dev` must be run to ensure
  the short hostname is `bases-dev` (not `bases-dev-1`). If the old device is still in
  the tailnet when the new VM joins, it gets a `-1` suffix.
- **OS:** Debian 13
- **Go:** `/usr/local/go/bin/go` (v1.24.1)
- **Caddy:**
  - Binary: `/usr/local/bin/caddy` (standard release binary — no xcaddy needed)
  - Config: `/etc/caddy/caddy.json` (JSON config, NOT a Caddyfile)
  - TLS cert: obtained via `tailscale cert bases-dev.little-lenok.ts.net`
    - Cert file: `/etc/caddy/bases-dev.little-lenok.ts.net.crt`
    - Key file: `/etc/caddy/bases-dev.little-lenok.ts.net.key`
    - Cert is loaded statically in the JSON config (no TLS automation policy needed)
  - Admin API: `localhost:2019`
  - Systemd unit: `caddy.service`
  - No `CLOUDFLARE_API_TOKEN` needed on bases-dev
- **bases:**
  - Source: live-mounted from servo at `/home/bases/src`
  - Config: `/etc/bases.yaml`
  - Listens: `0.0.0.0:8090` (management UI, accessed via Caddy routing)
  - No systemd unit; started manually for testing

---

### Caddy config on bases-dev

bases-dev's Caddy listens on `:443` and routes incoming HTTPS requests from fismen to the
correct backend (bases management UI or service container) based on the Host header.

**Config format:** JSON at `/etc/caddy/caddy.json` (not a Caddyfile). The JSON config
loads the Tailscale cert statically and enables the admin API on localhost:2019. No TLS
automation policy is needed because the cert is loaded from files.

**TLS cert:** obtained via `tailscale cert bases-dev.little-lenok.ts.net` after joining
the tailnet. The cert covers `bases-dev.little-lenok.ts.net` as the only SAN. Tailscale
certs are signed by Let's Encrypt (via Tailscale's ACME proxy), so fismen's Caddy trusts
them without any special configuration.

bases calls the Caddy admin API on startup to:
1. `ensureServer()` — creates the `bases` HTTPS server block listening on `:443` with
   a `tls_connection_policies` entry.
2. `RegisterMgmtRoute()` — registers the management UI route (`@id "bases-mgmt"`) that
   proxies `bases.fismen.no` to `localhost:8090`.

Per-service routes are added/removed by bases as services are installed and started/stopped.

---

## Request flow: bases.fismen.no (management UI)

```
Browser → fismen:443 (Caddy, TLS termination, public cert for bases.fismen.no)
       → https://bases-dev:443 (HTTPS over Tailscale; fismen verifies cert for "bases-dev")
       → Caddy on bases-dev (routes by Host header: bases.fismen.no → @id "bases-mgmt")
       → localhost:8090 (bases process)
```

## Request flow: marki.bases.fismen.no (service)

```
Browser → fismen:443 (Caddy, TLS termination, public cert for *.bases.fismen.no)
       → https://bases-dev:443 (HTTPS over Tailscale; fismen verifies cert for "bases-dev")
       → Caddy on bases-dev (routes by Host header: marki.bases.fismen.no → @id "bases-route-marki")
       → <marki-container-ip>:<port> (container)
```

---

## Resolved Decisions

### How does bases-dev get a TLS cert? — RESOLVED: Option A (tailscale cert)

**Decision (2026-03-21):** Option A — `tailscale cert bases-dev.little-lenok.ts.net`.

The cert covers `bases-dev.little-lenok.ts.net` as the only SAN. It is signed by
Let's Encrypt via Tailscale's ACME proxy. fismen's Caddy trusts it without any special
configuration. The upstream URL in fismen's Caddyfile uses the full Tailscale hostname
(`https://bases-dev.little-lenok.ts.net`), so the SNI matches the cert SAN exactly.

**Critical detail discovered during verification:** fismen's Caddyfile must include
`header_up Host {http.request.host}` in the reverse_proxy block. Without it, Caddy
rewrites the Host header to the upstream address (`bases-dev.little-lenok.ts.net`),
which bases-dev's Caddy cannot route (it routes by `bases.fismen.no` /
`*.bases.fismen.no`). This was the blocker — once added, the full chain worked.

**Tailscale HTTPS certificates note:** The HTTPS certificates feature must be enabled in
the Tailscale admin console (Settings → HTTPS certificates). It is free but opt-in.
Without it, `tailscale cert` fails.

No xcaddy, no Cloudflare module on bases-dev. No `CLOUDFLARE_API_TOKEN` on bases-dev.

---

## Verification status (as of 2026-03-21 — thirteenth entry)

| Check | Status | Notes |
|-------|--------|-------|
| fismen.no Caddyfile | VERIFIED | Combined block, `https://bases-dev.little-lenok.ts.net`, `header_up Host {http.request.host}` |
| bases-dev Tailscale cert | VERIFIED | `tailscale cert bases-dev.little-lenok.ts.net`; cert at `/etc/caddy/` |
| bases-dev Caddy JSON config | VERIFIED | `/etc/caddy/caddy.json`; static cert load; admin :2019 |
| bases-dev Caddy on :443 | VERIFIED | Listening and routing |
| `ensureServer()` TLS policy | VERIFIED | `:443` with `tls_connection_policies: [{}]` — correct |
| `https://bases.fismen.no/healthz` | VERIFIED 200 | Full HTML body returned |
| `https://bases.fismen.no/` (management UI root) | VERIFIED 200 | Full HTML body returned |
| Tailscale cert presented correctly | VERIFIED | fismen's Caddy verified by browser |
| `https://marki.bases.fismen.no/` (stopped page) | PENDING | F-023 T-008 — needs marki install/stop test |
| `https://marki.bases.fismen.no/` (running) | PENDING | F-023 T-008 — needs marki install/start test |

---

## Manual steps to verify end-to-end (remaining steps)

Steps 1–8 are DONE. Remaining:

9. Install marki; start it; verify service is reachable:
   ```
   curl -v https://marki.bases.fismen.no/
   # expect: 200, marki HTML
   ```
10. Stop marki; verify stopped page:
    ```
    curl -v https://marki.bases.fismen.no/
    # expect: 503 or 200, stopped page HTML
    ```

Steps 9–10 are tracked as F-023 T-008.

---

## What changed from each prior architecture description

### Eleventh entry → twelfth entry (this entry)

The eleventh entry concluded that bases-dev does NOT need TLS. That was premature. The
actual fismen.no Caddyfile uses `reverse_proxy https://bases-dev` with no skip-verify,
meaning fismen does TLS verification against bases-dev. bases-dev therefore DOES need a
valid cert — but for the hostname `bases-dev` (its Tailscale name), not for
`bases.fismen.no`.

| Aspect | Twelfth entry (blocked) | Thirteenth entry (verified) |
|--------|-------------------------|------------------------------|
| fismen upstream | `https://bases-dev` (short hostname) | `https://bases-dev.little-lenok.ts.net` (full Tailscale hostname) |
| fismen header_up | Not known | `header_up Host {http.request.host}` REQUIRED |
| bases-dev cert method | TBD (3 options) | `tailscale cert bases-dev.little-lenok.ts.net` (Option A) |
| bases-dev Caddy config format | Caddyfile | JSON at `/etc/caddy/caddy.json` |
| bases-dev xcaddy | Unclear | Not needed — standard Caddy binary |
| `CLOUDFLARE_API_TOKEN` on bases-dev | Unclear | Not needed |
| Architecture working | No | Yes — verified 2026-03-21 |

### Prior to twelfth entry

See history below.

---

## History

- **2026-03-21 (thirteenth entry):** Full architecture verified working. Option A
  (tailscale cert) chosen. fismen Caddyfile updated with `header_up Host {http.request.host}`
  — this was the critical missing piece. bases-dev uses JSON Caddy config with static
  Tailscale cert. `https://bases.fismen.no/` and `/healthz` return 200. Subdomain
  routing (marki) still pending verification (F-023 T-008).
- **2026-03-20 (twelfth entry):** Architecture revised again. fismen uses `https://bases-dev`
  so bases-dev needs a cert. PORT resolved (:443). Three cert provisioning options
  documented. All blocked on cert decision.
- **2026-03-20 (eleventh entry):** Architecture corrected. bases-dev does NOT need TLS
  for the public domain. fismen.no handles public TLS. Fismen → bases-dev leg assumed
  plain HTTP (this turned out to be incorrect — see twelfth entry).
- **2026-03-20 (earlier):** testing-architecture.md created. Described two-cert setup
  (fismen cert + bases-dev cert for public domain) as the intended architecture. Incorrect.
