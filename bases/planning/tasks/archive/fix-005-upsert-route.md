# fix-005-upsert-route

## Open

## Closed

- [x] T-001 (TEST): Wrote `TestAddRoute_IdempotentWhenIDRegistryCleared` in
  `internal/caddy/caddy_test.go`. Verifies the index-scan sequence (GET routes, DELETE by
  index, POST) and fails against the old `/id/`-based code.

- [x] T-002 (IMPL): Replaced `upsertRouteByID` and `purgeRouteByID` with `upsertRoute`
  (index-scan, same pattern as `RegisterMgmtRoute`) and `serviceRouteIndex` in
  `internal/caddy/caddy.go`. Updated all existing tests to match the new behavior. Removed
  `TestAddRoute_DuplicateRecovery` (no longer applicable). Renamed
  `TestAddRoute_FirstCreation` to `TestAddRoute_ReplacesExistingRoute`.

- [x] T-003 (VERIFY): All tests pass. Linter clean. Manual smoke test: stop/start marki
  produces exactly 2 Caddy routes (bases-mgmt + bases-route-marki) each time. Stopped page
  returns 503 correctly. No duplicate accumulation.
