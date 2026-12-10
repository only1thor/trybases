# Rename bases → bases Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rename every occurrence of "bases" to "bases" across Go source, runtime strings, config, docs, and scripts.

**Architecture:** Four focused commits: (1) Go module path, (2) binary/cmd directory, (3) runtime identifiers and constants, (4) remaining Go occurrences and docs. Each commit is verified before proceeding to the next. No data migration — pifive gets a fresh setup.

**Tech Stack:** Go 1.25, SQLite, zitadel/oidc v3, Caddy admin API, Incus.

---

## File Structure

Files touched across the four tasks:

**Task 1 — Go module:**
- `go.mod` — module declaration
- All 68 `.go` files — import path prefix `"bases/` → `"bases/`

**Task 2 — Binary/cmd:**
- `cmd/bases/` directory → `cmd/bases/` (git mv)

**Task 3 — Runtime identifiers:**
- `cmd/bases/main.go` — `/var/lib/bases` paths, `usage: bases` error string
- `internal/auth/admin.go` — `"bases-admins"` constant
- `internal/auth/session.go` — `"hosty_session"`, `"hosty_oauth_state"` cookie names
- `internal/authui/authui.go` — `"bases-webauthn-session"` cookie name
- `internal/caddy/caddy.go` — `"bases-route-"`, `"bases-mgmt"`, `"bases-auth"` Caddy IDs
- `internal/db/db.go` — `hosty_config` table DDL
- `internal/db/config.go` — `hosty_config` SQL queries
- `internal/install/install.go` — `/var/log/bases-start.log`
- `internal/lifecycle/lifecycle.go` — `/var/log/bases-start.log`
- `internal/oidcprovider/provider.go` — `"bases-1"` signing key ID
- `internal/server/server.go` — `"/var/lib/bases/sources"` constant
- `internal/incus/integration_test.go` — `"bases-test-incus"` test container
- `scripts/rebuild-bases-dev.sh` — `bases-dev` VM, `bases-src` disk, all bases refs

**Task 4 — Remaining occurrences + docs:**
- All remaining `.go` files with `bases` in comments, test fixtures, usage strings
- `README.md`, `docs/`, `planning/`, HTML templates, `examples/Basefile`

---

### Task 1: Go module rename

**Files:**
- Modify: `go.mod`
- Modify: All `.go` files (68 files) — import path prefix only

**Background:** The Go module is declared as `module bases` in `go.mod`. Every internal import in the codebase starts with `"bases/internal/..."`. Changing the module name requires updating `go.mod` and every import in every `.go` file. Package names within files (e.g. `package install`) do NOT change.

- [ ] **Step 1: Update `go.mod`**

```bash
cd /home/arne/source/bases
go mod edit -module bases
```

Verify `go.mod` line 1 now reads `module bases`.

- [ ] **Step 2: Update all import paths**

```bash
find . -name "*.go" -not -path "./.git/*" | xargs sed -i 's|"bases/|"bases/|g'
```

This replaces every `"bases/internal/...` import with `"bases/internal/...`.

- [ ] **Step 3: Verify the build**

Run on bases-dev (source is live-mounted at `/home/bases/src`):

```bash
ssh root@bases-dev "cd /home/bases/src && /usr/local/go/bin/go build ./..."
```

Expected: no output (success). Any error means a missed import path — fix with another targeted `sed`.

- [ ] **Step 4: Run tests and linter**

```bash
ssh root@bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./... && golangci-lint run ./..."
```

Expected: all PASS, linter clean.

- [ ] **Step 5: Commit**

```bash
git add go.mod $(git diff --name-only)
git commit -m "refactor: rename Go module bases → bases"
```

---

### Task 2: Rename cmd/bases directory

**Files:**
- Rename: `cmd/bases/` → `cmd/bases/`

**Background:** The binary entry point lives at `cmd/bases/main.go`. After the module rename in Task 1 the directory name itself still says `bases`. This task renames the directory. The import paths inside the file were already updated in Task 1.

- [ ] **Step 1: Rename the directory**

```bash
git mv cmd/bases cmd/bases
```

- [ ] **Step 2: Build the binary to verify**

```bash
ssh root@bases-dev "cd /home/bases/src && /usr/local/go/bin/go build ./cmd/bases/"
```

Expected: success.

- [ ] **Step 3: Run linter**

```bash
ssh root@bases-dev "cd /home/bases/src && golangci-lint run ./..."
```

Expected: clean.

- [ ] **Step 4: Commit**

```bash
git add -A
git commit -m "refactor: rename cmd/bases → cmd/bases"
```

---

### Task 3: Runtime identifiers, constants, and build scripts

**Files:**
- Modify: `cmd/bases/main.go`
- Modify: `internal/auth/admin.go`
- Modify: `internal/auth/session.go`
- Modify: `internal/authui/authui.go`
- Modify: `internal/caddy/caddy.go`
- Modify: `internal/db/db.go`
- Modify: `internal/db/config.go`
- Modify: `internal/install/install.go`
- Modify: `internal/lifecycle/lifecycle.go`
- Modify: `internal/oidcprovider/provider.go`
- Modify: `internal/server/server.go`
- Modify: `internal/incus/integration_test.go`
- Modify: `scripts/rebuild-bases-dev.sh`

**Background:** These are runtime strings, SQL identifiers, HTTP cookie names, Caddy API route IDs, and log paths that must match between the Go code and any deployment scripts/config. Changing them is a functional change — mismatches between the code and a running Caddy instance will break routing.

Apply each change below, reading the file first to confirm the exact location.

- [ ] **Step 1: `cmd/bases/main.go` — paths and usage string**

Current (line 27):
```go
var errUsage = errors.New("usage: bases <config-file> <serve|install <path>|start <name>|stop <name>|destroy <name>>")
```
Change to:
```go
var errUsage = errors.New("usage: bases <config-file> <serve|install <path>|start <name>|stop <name>|destroy <name>>")
```

Current (lines 95, 98, 188):
```go
sourcesDir = "/var/lib/bases/sources"
DataBase:   "/var/lib/bases",
```
Change all three occurrences of `/var/lib/bases` to `/var/lib/bases`:
```bash
sed -i 's|/var/lib/bases|/var/lib/bases|g' cmd/bases/main.go
```

Also fix the usage error string:
```bash
sed -i 's|usage: bases |usage: bases |g' cmd/bases/main.go
```

- [ ] **Step 2: Admin group constant — `internal/auth/admin.go` and `internal/oidcprovider/claims.go`**

`internal/auth/admin.go` line 10:
```go
const adminsGroup = "bases-admins"
```
Change to:
```go
const adminsGroup = "bases-admins"
```

`internal/oidcprovider/claims.go` also hard-codes `"bases-admins"` (lines 12 and 16 — the group claim emitted in OIDC tokens). Apply the same replacement:
```bash
sed -i 's|bases-admins|bases-admins|g' internal/oidcprovider/claims.go
```

Also update all test files that assert on the `"bases-admins"` group string:
```bash
find . -name "*_test.go" | xargs sed -i 's|bases-admins|bases-admins|g'
```

- [ ] **Step 3: `internal/auth/session.go` — cookie names**

Current (lines 10, 13):
```go
const SessionCookieName = "hosty_session"
const StateCookieName   = "hosty_oauth_state"
```
Change to:
```go
const SessionCookieName = "bases_session"
const StateCookieName   = "bases_oauth_state"
```

- [ ] **Step 4: `internal/authui/authui.go` — WebAuthn cookie name**

Current (line 24):
```go
const SessionCookieName = "bases-webauthn-session"
```
Change to:
```go
const SessionCookieName = "bases-webauthn-session"
```

- [ ] **Step 5: `internal/caddy/caddy.go` — Caddy route identifiers**

Replace all `bases` identifiers in the Caddy API strings:
```bash
sed -i 's|"bases-route-|"bases-route-|g' internal/caddy/caddy.go
sed -i 's|"bases-mgmt"|"bases-mgmt"|g' internal/caddy/caddy.go
sed -i 's|"bases-auth"|"bases-auth"|g' internal/caddy/caddy.go
sed -i 's|/servers/bases|/servers/bases|g' internal/caddy/caddy.go
```

Verify the runtime identifiers are updated: `grep -n 'bases-route\|bases-mgmt\|bases-auth\|/servers/bases' internal/caddy/caddy.go` must return nothing. (Comments and doc-strings containing "bases" in this file are handled in Task 4.)

- [ ] **Step 6: `internal/db/db.go` — table name in DDL**

Find the migration that creates `hosty_config` (Migration 3, around line 32):
```sql
CREATE TABLE IF NOT EXISTS hosty_config (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
INSERT OR IGNORE INTO hosty_config (key, value) VALUES ('setup_complete', 'false')
```
Change both occurrences of `hosty_config` to `bases_config`:
```bash
sed -i 's|hosty_config|bases_config|g' internal/db/db.go
```

- [ ] **Step 7: `internal/db/config.go` — SQL queries**

Current (lines 12, 22):
```go
"SELECT value FROM hosty_config WHERE key = 'setup_complete'"
"UPDATE hosty_config SET value = 'true' WHERE key = 'setup_complete'"
```
```bash
sed -i 's|hosty_config|bases_config|g' internal/db/config.go
```

- [ ] **Step 8: `internal/install/install.go` — log path**

Current (line 302):
```go
wrapped := fmt.Sprintf("nohup sh -c %s > /var/log/bases-start.log 2>&1 &", shellQuote(startScript))
```
```bash
sed -i 's|/var/log/bases-start.log|/var/log/bases-start.log|g' internal/install/install.go
```

- [ ] **Step 9: `internal/lifecycle/lifecycle.go` — log path**

```bash
sed -i 's|/var/log/bases-start.log|/var/log/bases-start.log|g' internal/lifecycle/lifecycle.go
```

- [ ] **Step 10: `internal/oidcprovider/provider.go` — signing key ID**

Current (line 68):
```go
sk := &signingKeyImpl{id: "bases-1", key: signer}
```
Change to:
```go
sk := &signingKeyImpl{id: "bases-1", key: signer}
```

- [ ] **Step 11: `internal/server/server.go` — sources dir constant**

Current (line 27):
```go
const defaultSourcesDir = "/var/lib/bases/sources"
```
Change to:
```go
const defaultSourcesDir = "/var/lib/bases/sources"
```

- [ ] **Step 12: `internal/incus/integration_test.go` — test container name**

Current (line 11):
```go
const testContainer = "bases-test-incus"
```
Change to:
```go
const testContainer = "bases-test-incus"
```

- [ ] **Step 13: `scripts/rebuild-bases-dev.sh` — VM name, disk device, paths**

```bash
sed -i 's|bases-dev|bases-dev|g' scripts/rebuild-bases-dev.sh
sed -i 's|bases-src|bases-src|g' scripts/rebuild-bases-dev.sh
sed -i 's|bases-rebuild|bases-rebuild|g' scripts/rebuild-bases-dev.sh
sed -i 's|/home/arne/source/bases|/home/arne/source/bases|g' scripts/rebuild-bases-dev.sh
sed -i 's|/usr/local/bin/bases|/usr/local/bin/bases|g' scripts/rebuild-bases-dev.sh
sed -i 's|/etc/bases\.yaml|/etc/bases.yaml|g' scripts/rebuild-bases-dev.sh
sed -i 's|\bcmd/bases\b|cmd/bases|g' scripts/rebuild-bases-dev.sh
```

Read the script after to verify: `grep -n 'bases' scripts/rebuild-bases-dev.sh` should return nothing.

- [ ] **Step 14: Run tests and linter**

```bash
ssh root@bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./... && golangci-lint run ./..."
```

Expected: all PASS, linter clean. If `hosty_config` table rename causes DB migration test failures, check `internal/db/db_test.go` — any fixture SQL inserting into `hosty_config` must be updated to `bases_config`.

- [ ] **Step 15: Commit**

```bash
git add -A
git commit -m "refactor: rename runtime identifiers, constants, and scripts bases → bases"
```

---

### Task 4: Remaining Go occurrences and docs

**Files:**
- All remaining `.go` files with `bases` in comments, test fixtures, or strings
- `README.md`
- `docs/` directory
- `planning/` directory
- `internal/server/templates/` and `internal/authui/templates/` HTML
- `examples/Basefile`

**Background:** After Tasks 1–3, some `bases` occurrences remain in `.go` files: inline comments (e.g. "bases management UI", "bases.yaml"), test fixture strings (domains like `*.bases.test`, paths like `/tmp/bases.db`), and an intentionally-invalid image tag (`"ubuntu:nonexistent-tag-xyz-bases"`). These must all be renamed to pass the final grep gate. Non-Go files (docs, templates) also need updating.

- [ ] **Step 1: Find all remaining occurrences in Go files**

```bash
grep -rn 'bases' --include="*.go" .
```

Review the output. You will see: inline comments, test fixture domains (`bases.fismen.no`, `bases.test`, `bases.example.com`), test DB paths (`/tmp/bases.db`), invalid image tag (`nonexistent-tag-xyz-bases`), and any remaining strings missed in Task 3.

- [ ] **Step 2: Fix remaining Go file occurrences**

For each file identified in Step 1, apply targeted replacements. Common patterns:

```bash
# Test fixture domains in _test.go files
find . -name "*_test.go" | xargs sed -i 's|bases\.fismen\.no|bases.fismen.no|g'
find . -name "*_test.go" | xargs sed -i 's|bases\.example\.com|bases.example.com|g'
find . -name "*_test.go" | xargs sed -i 's|\.bases\.test|.bases.test|g'
find . -name "*_test.go" | xargs sed -i 's|/tmp/bases\.db|/tmp/bases.db|g'

# Invalid image tag in integration test
sed -i 's|nonexistent-tag-xyz-bases|nonexistent-tag-xyz-bases|g' internal/incus/integration_test.go

# Inline comments across all Go files
find . -name "*.go" | xargs sed -i 's|bases management UI|bases management UI|g'
find . -name "*.go" | xargs sed -i 's|bases\.yaml|bases.yaml|g'
find . -name "*.go" | xargs sed -i 's|bases logs|bases logs|g'
find . -name "*.go" | xargs sed -i 's|bases-admins group|bases-admins group|g'
```

After each batch of replacements, re-run `grep -rn 'bases' --include="*.go" .` to track progress.

- [ ] **Step 3: Verify zero remaining Go occurrences**

```bash
grep -rn 'bases' --include="*.go" .
```

Expected: no output. If any remain, fix them before continuing.

- [ ] **Step 4: Update docs, templates, and examples**

```bash
# README
sed -i 's|bases\.fismen\.no|bases.fismen.no|g' README.md
sed -i 's|bases\.example\.com|bases.example.com|g' README.md
sed -i 's|\bhosty\b|bases|g' README.md

# Examples
sed -i 's|/var/lib/bases/|/var/lib/bases/|g' examples/Basefile

# HTML templates
find internal/server/templates internal/authui/templates -name "*.html" | \
  xargs sed -i 's|bases-admins|bases-admins|g'
find internal/server/templates internal/authui/templates -name "*.html" | \
  xargs sed -i 's|bases|bases|g'

# Planning and docs dirs
find docs/ planning/ -type f | xargs sed -i 's|bases\.fismen\.no|bases.fismen.no|g'
find docs/ planning/ -type f | xargs sed -i 's|bases\.example\.com|bases.example.com|g'
find docs/ planning/ -type f | xargs sed -i 's|\bhosty\b|bases|g'
```

Note: `\bhosty\b` is a word-boundary regex. Test that `sed` on your platform supports `\b` (GNU sed does; BSD sed does not). On BSD sed use `-E 's/[[:<:]]bases[[:>:]]/bases/g'` instead. On bases-dev (Debian/Linux) GNU sed is available.

- [ ] **Step 5: Final verification**

```bash
# No bases in Go files
grep -rn 'bases' --include="*.go" .
```
Expected: empty.

```bash
# Full test suite still passes
ssh root@bases-dev "cd /home/bases/src && /usr/local/go/bin/go test ./... && golangci-lint run ./..."
```
Expected: all PASS.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -m "refactor: rename remaining bases occurrences in Go files, docs, and templates"
```

- [ ] **Step 7: Push**

```bash
git push origin main
```
