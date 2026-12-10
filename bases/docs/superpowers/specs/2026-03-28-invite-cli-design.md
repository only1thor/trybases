# Invite CLI Command — Design Spec

## Goal

Add a `bases <config> invite` CLI subcommand that generates a new-user invite token and prints the registration URL to stdout. Update `provision-bases.sh` to call it at the end of provisioning so the operator gets a direct link.

## Background

Fresh instances currently land on the sign-in page with no obvious path to registration. The HTTP `/setup` endpoint exists but requires knowing the URL and only works once. The provision script should hand off a ready-to-use registration link.

## Design

### CLI subcommand

**Invocation:**
```
bases <config-file> invite
```

**Behaviour:**
- Opens the SQLite database (same path as `serve`)
- Generates a new invite token via `InviteStore.Generate(ctx, 24*time.Hour)`
- Prints exactly one line to stdout: `https://<domain>/register?token=<token>`
- Exits 0 on success, non-zero on error (error message to stderr)
- No setup_complete check — works at any time, for any caller

**Implementation location:** `cmd/bases/main.go`, new `case "invite":` branch alongside the existing subcommands.

**Database access:** Read config file → open DB → create InviteStore → generate token → print URL → exit. No HTTP server, no Incus client, no Caddy client needed.

### Provision script update

After the verification gate passes, add:

```bash
echo "[provision] Generating registration link..."
REGISTER_URL=$(incus exec "${BASENAME}" -- /usr/local/bin/bases /etc/bases.yaml invite)
echo "  Register: ${REGISTER_URL}"
```

This becomes the last line of meaningful output before the success banner.

## Out of Scope

- Changes to `/setup` HTTP endpoint or setupGate middleware
- Invite expiry configuration (hardcoded 24 h, same as existing setup flow)
- Invite listing or revocation CLI commands
- Per-user invite generation via CLI (existing-user passkey flow stays web-only)
