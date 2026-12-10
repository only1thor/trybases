# f-024-setup-flow

## Open

(none)

## Closed

- [x] TEST: migration — `bases_config` table exists after migration 3; `setup_complete` row is seeded to `false`
- [x] TEST: `CreateUser` on `*pocketid.Client` — happy path returns user ID; non-2xx returns sentinel error `ErrCreateUserFailed`
- [x] TEST: global gate middleware — request to any non-`/setup` route redirects to `/setup` when `setup_complete = false`; passes through when `setup_complete = true`
- [x] TEST: `GET /setup` when `setup_complete = false` — renders form with username, email, first name, last name fields
- [x] TEST: `GET /setup` when `setup_complete = true` — redirects to `/`
- [x] TEST: `POST /setup` happy path — `CreateUser` called with correct fields; `IncusExec` called for one-time-access-token command; `setup_complete` set to `true` in DB; confirmation page rendered containing the token URL
- [x] TEST: `POST /setup` validation — missing required field returns full-page error response
- [x] TEST: `POST /setup` Pocket ID error — `CreateUser` failure returns full-page error response
- [x] TEST: `POST /setup` incus exec error — `IncusExec` failure returns full-page error response
- [x] IMPL: migration 3 — `bases_config` key/value table; seed `setup_complete = false`
- [x] IMPL: `CreateUser` method on `*pocketid.Client`; sentinel error `ErrCreateUserFailed`
- [x] IMPL: `ExecFunc` / inline interface for `incus exec`, local to the setup handler package
- [x] IMPL: global gate middleware — redirect to `/setup` unless `setup_complete = true` or path is `/setup`
- [x] IMPL: `GET /setup` handler — render form; redirect to `/` if already complete
- [x] IMPL: `POST /setup` handler — validate, create user, exec token command, mark complete, render confirmation
- [x] IMPL: confirmation page template — minimal standalone HTML, no base.html nav bar
- [x] IMPL: wire setup routes and gate middleware into `internal/server/server.go`
- [x] IMPL: verification gate — build, vet, lint, test all pass in bases-dev VM; manual walkthrough of full setup flow
