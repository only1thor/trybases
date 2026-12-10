# Remove Auth Subdomain — Design Spec

**Date:** 2026-03-27
**Status:** Approved

## Overview

Collapse `auth.<domain>` into the main domain so that all bases traffic — including login, registration, and OIDC endpoints — is served from a single domain. This unblocks the "Add passkey" flow on the settings page, which fails today because the WebAuthn RPID (`auth.<domain>`) does not match the settings page origin (`<domain>`).

This is a **hard breaking change**. Existing passkeys are invalid (RPID changes). Installed services break (their `OIDC_ISSUER` env var points to the old `auth.` URL). No migration is provided — affected deployments must be wiped and reinstalled.

---

## Routing

`Server.authMux` field and the host-check in `ServeHTTP` are removed. When a provider and ceremony are configured, authui and OIDC routes are registered directly on `s.mux` without any middleware wrapper (they are public by nature).

Routes registered at the top of `routes()`, marked as reserved:

```
GET  /login                          → auiHandler
POST /login                          → auiHandler
GET  /register                       → auiHandler
POST /register                       → auiHandler
POST /client-error                   → auiHandler
GET  /.well-known/                   → provider.Handler()
GET  /authorize                      → provider.Handler()
GET  /authorize/callback             → provider.Handler()
POST /token                          → provider.Handler()
GET  /userinfo                       → provider.Handler()
POST /userinfo                       → provider.Handler()
GET  /jwks.json                      → provider.Handler()
```

These are registered before all other routes. Go's `http.ServeMux` panics on duplicate patterns, so they cannot be accidentally shadowed by future additions.

`ServeHTTP` simplifies to:

```go
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
    s.setupGate(s.mux).ServeHTTP(w, r)
}
```

---

## Static Files

`internal/authui/static/style.css` moves to `internal/server/static/auth.css`.

`internal/authui/static/fonts/` is deleted — the font files are byte-for-byte identical to those already in `internal/server/static/fonts/`.

The `authui` package removes its `//go:embed static` directive, `staticSub` variable, and `GET /static/` route registration. It no longer embeds or serves any static files.

The authui templates update their stylesheet `<link>` from `/static/style.css` to `/static/auth.css`. The server's existing `/static/` handler serves it automatically.

---

## Caddy

`caddy.Client.RegisterAuthRoute` is deleted. The call to it in `main.go` is removed.

The `bases-auth` Caddy route it created (the `auth.<domain>` vhost) is no longer registered on startup. Existing Caddy configs with a `bases-auth` route will have it orphaned — acceptable given the hard breaking change policy.

No new Caddy work is needed. The main domain's existing route already proxies all traffic to bases.

The entire `if err = caddyClient.RegisterAuthRoute(...)` block in `main.go` (including the error check and log line) is removed.

---

## Config and URL Changes

All references to `"auth." + cfg.Domain` change to `cfg.Domain` (or `"https://" + cfg.Domain`):

| Location | Old value | New value |
|----------|-----------|-----------|
| `main.go` — OIDC issuer | `"https://auth." + cfg.Domain` | `"https://" + cfg.Domain` |
| `main.go` — WebAuthn rpID | `"auth." + cfg.Domain` | `cfg.Domain` |
| `main.go` — WebAuthn origin | `"https://auth." + cfg.Domain` | `"https://" + cfg.Domain` |
| `server.go` (×2) — invite URLs | `"https://auth." + cfg.Domain + "/register"` | `"https://" + cfg.Domain + "/register"` |
| `setup.go` — setup redirect | `"https://auth." + cfg.Domain + "/register"` | `"https://" + cfg.Domain + "/register"` |
| `authui.go` (×2) — login redirect | `"https://" + domain + "/auth/login"` | `"https://" + domain + "/login"` |

The `domain` parameter passed to `authui.New()` is already `cfg.Domain` — no change needed there.

---

## Testing

### Automated tests

- `internal/server`: tests that exercise auth routes no longer need to set `r.Host` — routes are on the main mux directly.
- `internal/caddy`: `RegisterAuthRoute` and its tests are deleted.
- `internal/authui`: no changes — the handler is self-contained and its tests don't go through the server dispatch.

### Pre-merge: wipe pifive

Before manual testing, wipe the pifive test instance to clear stale OIDC config, passkeys, and Caddy routes:

```bash
# On pifive
sudo systemctl stop bases
sudo rm -f /etc/bases.yaml
sudo rm -rf /var/lib/bases
sudo bases /etc/bases.yaml serve   # will reinitialise on first boot
```

### Pre-merge: manual test script

Work through this checklist on pifive before merging:

**Setup**
- [ ] Fresh boot: bases starts, setup page appears at `https://<domain>/setup`
- [ ] Setup flow completes: invite link generated pointing to `https://<domain>/register` (not `auth.`)
- [ ] Register page loads at `https://<domain>/register?token=...`
- [ ] Passkey registration succeeds (browser prompts for passkey, redirects to services)

**Login**
- [ ] Login page is at `https://<domain>/login`
- [ ] Passkey login succeeds, session created
- [ ] Logout works

**OIDC discovery**
- [ ] `https://<domain>/.well-known/openid-configuration` returns JSON
- [ ] `issuer` field in discovery doc is `https://<domain>` (not `auth.`)
- [ ] `https://<domain>/jwks.json` returns keys

**Settings — passkey management**
- [ ] Settings page shows passkey list
- [ ] "Add passkey" button works (this is the primary motivation for this change)
- [ ] Rename passkey works
- [ ] Delete passkey blocked when it's the current session's passkey
- [ ] Delete passkey blocked when it's the last passkey

**Service install (OIDC flow)**
- [ ] Install a service that uses OIDC
- [ ] Service receives `OIDC_ISSUER=https://<domain>` (not `auth.`)
- [ ] Service OIDC login flow completes successfully

---

## Consequences

- All existing passkeys invalid — users must re-register
- All installed services break — `OIDC_ISSUER` points to old `auth.` URL; must be reinstalled
- Existing `bases-auth` Caddy route becomes orphaned (harmless, can be manually removed)
- `auth.<domain>` DNS record becomes unused
