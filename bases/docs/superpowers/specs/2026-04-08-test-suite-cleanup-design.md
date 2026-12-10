# Test Suite Cleanup Design

**Issue:** #41 — Test suite maintenance: stale tests and structural cleanup
**Date:** 2026-04-08

## Overview

Clean up stale tests, fix a brittle migration count assertion, remove a skipped test, and fix all pre-existing lint issues in test files.

## Changes

### 1. Delete stale pocketid removal test

Delete `internal/server/pocketid_removal_test.go`. Phase F is complete — the `internal/pocketid/` directory no longer exists. The test passes unconditionally and serves no purpose.

### 2. Fix brittle migration count in TestOpen_Idempotent

In `internal/db/db_test.go`, `TestOpen_Idempotent` asserts `count != 14` — breaks every time a migration is added. Replace with a dynamic count derived from the migrations slice length.

### 3. Delete skipped TestParse_PortZero

In `internal/basefile/basefile_test.go`, remove `TestParse_PortZero`. Port validation is handled at the install layer, not the basefile parser. The skipped test won't be implemented.

### 4. Fix pre-existing lint issues

**err113 (2 issues) in `internal/services/store_test.go`:**
- Line 134: `err != ErrServiceNotFound` → `!errors.Is(err, ErrServiceNotFound)`
- Line 164: same fix

**unparam (2 issues):**
- `internal/installer/handler_test.go:147` — `get()` path param always receives `"/install"`. Inline the value, remove the parameter.
- `internal/server/server_test.go:204` — `post()` body param always receives `""`. Inline the value, remove the parameter.

**unused (3 issues):**
- `internal/installer/handler_test.go:70` — delete unused `newTestInstallerWith` function
- `internal/server/auth_helpers_test.go:69` — delete unused `insertUser` function
- `internal/server/server_test.go:389` — delete unused `servicesPath` constant

### 5. Create issue for passkey ceremony integration tests

Open an issue for future work: add integration tests that exercise actual WebAuthn ceremony mechanics rather than stubbing the entire ceremony.

## Success Criteria

- [ ] No stale or skipped tests
- [ ] Migration count test uses dynamic count
- [ ] `go test ./...` passes
- [ ] `golangci-lint run ./...` reports zero issues
- [ ] Passkey ceremony test issue created
