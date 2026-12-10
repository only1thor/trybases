# Invite CLI Command Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a `bases <config> invite` CLI subcommand that generates a new-user invite token and prints the registration URL, and update `provision-bases.sh` to print it at the end of provisioning.

**Architecture:** New `case "invite":` branch in `cmd/bases/main.go` — opens DB, calls `InviteStore.Generate`, prints URL to stdout. Provision script calls `bases /etc/bases.yaml invite` via `incus exec` after the verification gate and includes the URL in the success banner.

**Tech Stack:** Go, Bash

---

### Task 1: Add `invite` subcommand to the bases CLI

**Files:**
- Modify: `cmd/bases/main.go:29` (errUsage), `cmd/bases/main.go:259` (default case / new case)

- [ ] **Step 1: Update `errUsage` to include `invite`**

In `cmd/bases/main.go`, change line 29:

```go
var errUsage = errors.New("usage: bases <config-file> <serve|install <path>|start <name>|stop <name>|destroy <name>|invite>")
```

- [ ] **Step 2: Add the `invite` case before the `default` case**

In `cmd/bases/main.go`, insert before `default:` (currently line 259):

```go
case "invite":
	inviteStore := authstore.NewInviteStore(database)
	inv, err := inviteStore.Generate(context.Background(), 24*time.Hour)
	if err != nil {
		return fmt.Errorf("generating invite token: %w", err)
	}
	fmt.Printf("https://%s/register?token=%s\n", cfg.Domain, inv.Token)
```

- [ ] **Step 3: Build and verify it compiles**

Run from the repo root (not inside the VM):
```bash
go build ./cmd/bases
```
Expected: no errors, `./bases` binary created. Remove it after checking:
```bash
rm ./bases
```

- [ ] **Step 4: Smoke-test against the arne VM**

```bash
incus exec arne -- /usr/local/bin/bases /etc/bases.yaml invite
```

Expected output (one line):
```
https://arne.dev.bas.es/register?token=<43-char-base64-string>
```

Open the URL in a browser — should reach the passkey registration page.

- [ ] **Step 5: Commit**

```bash
git add cmd/bases/main.go
git commit -m "feat: add invite subcommand to bases CLI"
```

---

### Task 2: Update provision-bases.sh to print the registration URL

**Files:**
- Modify: `scripts/provision-bases.sh` (after verification gate, before success banner)

- [ ] **Step 1: Capture the invite URL after the verification gate**

In `scripts/provision-bases.sh`, after the verification gate loop (the `done` on line 287) and before the success banner (`echo ""`), insert:

```bash
echo "[provision] Generating registration link..."
REGISTER_URL=$(incus exec "${BASENAME}" -- /usr/local/bin/bases /etc/bases.yaml invite)
```

- [ ] **Step 2: Add the URL to the success banner**

The success banner currently reads:
```bash
echo "  URL:    https://${BASENAME}.dev.bas.es"
echo "  Tunnel: ${TUNNEL_ID}"
```

Add a `Register` line after `URL`:
```bash
echo "  URL:      https://${BASENAME}.dev.bas.es"
echo "  Register: ${REGISTER_URL}"
echo "  Tunnel:   ${TUNNEL_ID}"
```

- [ ] **Step 3: Verify the full script looks correct**

Read the bottom of the script to confirm placement:
```bash
tail -20 scripts/provision-bases.sh
```

Expected: `REGISTER_URL=...` capture appears before the banner, and `Register:` line appears inside the banner block.

- [ ] **Step 4: Commit**

```bash
git add scripts/provision-bases.sh
git commit -m "feat: provision-bases.sh — print registration URL at end"
```

- [ ] **Step 5: Push**

```bash
git push
```
