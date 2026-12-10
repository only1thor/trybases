# Rename bases → bases Design

## Goal

Rename the project from "bases" to "bases" across all code, configuration, documentation, and tooling. pifive will be set up fresh after the rename — no data migration required.

## Scope

### In scope

| Category | From | To |
|---|---|---|
| Go module | `module bases` + 412 import paths in 68 Go files | `module bases` |
| Binary / cmd dir | `cmd/bases/main.go` | `cmd/bases/main.go` |
| Runtime path defaults | `/var/lib/bases/` | `/var/lib/bases/` |
| Log path | `/var/log/bases-start.log` | `/var/log/bases-start.log` |
| Admin group constant | `"bases-admins"` | `"bases-admins"` |
| Build scripts | `/usr/local/bin/bases` | `/usr/local/bin/bases` |
| Caddy identifiers | `"bases"` server block, `"bases-route-*"`, `"bases-mgmt"`, `"bases-auth"` | `"bases"`, `"bases-route-*"`, `"bases-mgmt"`, `"bases-auth"` |
| Session cookie names | `hosty_session`, `hosty_oauth_state`, `bases-webauthn-session` | `bases_session`, `bases_oauth_state`, `bases-webauthn-session` |
| OIDC signing key ID | `"bases-1"` | `"bases-1"` |
| DB table name | `hosty_config` | `bases_config` |
| Docs and examples | `bases.fismen.no`, `bases.example.com` | `bases.fismen.no`, `bases.example.com` |
| HTML templates | `bases-admins` in welcome page | `bases-admins` |
| Git remote | `ssh://git@code.bas.es:443/arne/bases.git` | `ssh://git@code.bas.es:443/arne/bases.git` (already done) |

### Out of scope

- DNS change (`bases.fismen.no` → `bases.fismen.no`) — manual ops
- Local directory move (`~/source/bases` → `~/source/bases`) — manual, after rename
- pifive setup — fresh install, no migration of `/var/lib/bases/` data

### Not changing

- Package names within files (e.g. `package install` stays `package install`)
- Per-service data paths inside containers (e.g. `/var/lib/bases/tub/` in Basefiles — those are service-defined)

## Implementation: Four Commits

### Commit 1 — Go module rename *(most critical)*

- Edit `go.mod`: `module bases` → `module bases`
- `sed -i` all 68 Go files: replace `"bases/` with `"bases/` in import blocks
- Verify: `go build ./...` + `go test ./...` + `golangci-lint run ./...` must be fully green before proceeding

### Commit 2 — Binary and cmd directory

- `git mv cmd/bases cmd/bases`
- Update any references to `cmd/bases` path in scripts and docs
- Verify: `go build ./cmd/bases/` + `golangci-lint run ./...` succeed

### Commit 3 — Runtime strings, admin group, and Caddy identifiers

- `/var/lib/bases/` → `/var/lib/bases/` in `cmd/bases/main.go`, `internal/server/server.go`, and `scripts/`
- `/var/log/bases-start.log` → `/var/log/bases-start.log` in `internal/install/install.go` and `internal/lifecycle/lifecycle.go`
- `"bases-admins"` → `"bases-admins"` in `internal/auth/admin.go`, `internal/oidcprovider/claims.go`, and all test files
- Caddy identifiers in `internal/caddy/caddy.go`: `"bases"` server block, `"bases-route-*"`, `"bases-mgmt"`, `"bases-auth"` → `"bases"` equivalents; update `scripts/rebuild-bases-dev.sh` to match
- Session cookie names in `internal/auth/session.go` and `internal/authui/authui.go`: `hosty_session`, `hosty_oauth_state`, `bases-webauthn-session` → `bases_` equivalents
- OIDC signing key ID in `internal/oidcprovider/provider.go`: `"bases-1"` → `"bases-1"`
- DB table name in `internal/db/db.go` and `internal/db/config.go`: `hosty_config` → `bases_config`
- Binary name `bases` → `bases` in build scripts
- Test container name in `internal/incus/integration_test.go`: `"bases-test-incus"` → `"bases-test-incus"`
- Verify: `go test ./...` + `golangci-lint run ./...` fully green

### Commit 4 — Remaining Go occurrences, docs, templates, examples

- All remaining `bases` occurrences in `.go` files — usage message strings, inline comments, doc-strings, test fixture domains (`*.bases.test`, `/tmp/bases.db`), intentionally-invalid image tags (e.g. `"ubuntu:nonexistent-tag-xyz-bases"`)
- `README.md`, `docs/`, `planning/`, HTML templates
- Domain examples: `bases.fismen.no` → `bases.fismen.no`, `bases.example.com` → `bases.example.com`
- Final check: `grep -r 'bases' --include="*.go" .` must return zero results

## Verification

| After commit | Check |
|---|---|
| 1 | `go build ./...` + `go test ./...` + `golangci-lint run ./...` green |
| 2 | `go build ./cmd/bases/` + `golangci-lint run ./...` succeed |
| 3 | `go test ./...` + `golangci-lint run ./...` green |
| 4 | `grep -r 'bases' --include="*.go" .` returns nothing |
