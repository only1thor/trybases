---
title: Remove /setup route and setupGate
date: 2026-03-28
status: approved
---

# Remove /setup Route and setupGate

## Problem

The `/setup` route and `setupGate` middleware exist to bootstrap the first admin user on a fresh instance. However, the `bases invite` CLI command already does this job — the provision script uses it exclusively. The setup flow is dead weight: redundant code, a DB table nobody queries after setup, and boilerplate in every server test.

## Goal

Delete the setup flow entirely. First-run bootstrapping is done via `bases <config> invite`, which prints a registration URL. The provision script already does this.

## Changes

### Files deleted

- `internal/server/setup.go` — `setupGate` middleware + `handleGetSetup` handler (~90 lines)
- `internal/server/setup_test.go` — all gate and handler tests (~162 lines)
- `internal/db/config.go` — `IsSetupComplete` + `SetSetupComplete` (~25 lines)

### `internal/server/server.go`

- Remove `s.mux.Handle("GET /setup", ...)` route registration
- Remove the `setupGate` wrap in `Run()` — serve `s.mux` directly instead of `s.setupGate(s.mux)`

### `internal/db/db.go`

- Add migration 13: `DROP TABLE IF EXISTS bases_config`
- Migration 3 is left intact to preserve migration numbering for existing instances

### Test cleanup

Remove `SetSetupComplete` call-site boilerplate (it was only needed to bypass the gate in tests):

- `internal/server/auth_test.go`
- `internal/server/auth_integration_test.go`
- `internal/server/welcome_test.go`
- `internal/server/settings_test.go`
- `internal/server/users_test.go`
- `internal/db/db_test.go` — remove the `bases_config` seed-row assertion

### No changes

- `cmd/bases/main.go` — `invite` subcommand is unchanged
- `scripts/provision-bases.sh` — already uses `bases invite`, no changes needed
- `/register` route and authui — unaffected

## First-run flow after this change

1. Operator provisions instance (runs `provision-bases.sh` or deploys manually)
2. Operator runs `bases <config> invite` → prints `https://<domain>/register?token=<token>`
3. Operator visits URL, registers passkey, becomes first admin

No gate, no `/setup` route, no DB state tracking required.
