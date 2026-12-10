# f-014-oidc-registration

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-014
**Spec ref:** §6 (OIDC integration flow)
**Status:** Open
**Depends on:** F-013 (Pocket ID bootstrap must be complete)
**Package:** `internal/pocketid/`, `internal/install/`, `internal/db/`, `internal/lifecycle/`

---

## Design summary

When a service declares `auth: oidc` in its Basefile, bases:
1. At install time — registers an OIDC client in Pocket ID via its API and stores the
   resulting credentials in a new `oidc_clients` table.
2. At container start — injects four environment variables into the container.
3. At service removal — deregisters the OIDC client from Pocket ID.

All Pocket ID API interaction lives in `internal/pocketid/`. The API key for all calls is
read from `cfg.PocketID.StaticAPIKey` (set at bootstrap, persisted in bases.yaml).

**DB schema (migration N+1):**

```sql
CREATE TABLE oidc_clients (
    service_name  TEXT PRIMARY KEY REFERENCES services(name) ON DELETE CASCADE,
    client_id     TEXT NOT NULL,
    client_secret TEXT NOT NULL
);
```

**Pocket ID API operations used:**

| Operation       | Endpoint                              | Purpose                              |
|-----------------|---------------------------------------|--------------------------------------|
| Register client | `POST /api/oidc/clients`              | name + callbackURLs → returns client_id |
| Generate secret | `POST /api/oidc/clients/:id/secret`   | → returns secret string (capture once) |
| Deregister      | `DELETE /api/oidc/clients/:id`        | called at service removal            |

All requests include header `X-API-Key: <static_api_key>`.

**Injected environment variables (at container start):**

| Variable            | Value                                     |
|---------------------|-------------------------------------------|
| `OIDC_CLIENT_ID`    | `client_id` from `oidc_clients` table     |
| `OIDC_CLIENT_SECRET`| `client_secret` from `oidc_clients` table |
| `OIDC_ISSUER`       | `https://auth.<domain>`                   |
| `OIDC_CALLBACK_URL` | `https://<subdomain>/auth/callback`       |

**Error contract:** If Pocket ID is unreachable at registration time, the install fails with
a clear error. The install is not partial — if OIDC registration fails, rollback proceeds
as in F-007 (container stopped and destroyed, Caddy route removed, DB record deleted).

---

## Open

- [ ] **T-001: TEST** — Write unit tests for the three Pocket ID API client methods added to
  `internal/pocketid/client.go`. Use `httptest.NewServer` to stub Pocket ID API responses.
  - `RegisterOIDCClient(ctx, name, callbackURL string) (clientID string, err error)`: test
    success case (201 + JSON body with `id`); test non-2xx returns sentinel error.
  - `GenerateOIDCSecret(ctx, clientID string) (secret string, err error)`: test success
    (201 + JSON body with `secret`); test non-2xx returns sentinel error.
  - `DeregisterOIDCClient(ctx, clientID string) error`: test success (204); test 404 returns
    nil (idempotent — already deleted is not an error); test other non-2xx returns sentinel.
  - All tests use `t.Parallel()`. Use `http.MaxBytesReader` on response body reads.

- [ ] **T-002: TEST** — Write unit test for DB migration: assert `oidc_clients` table is
  created with correct columns and that the `ON DELETE CASCADE` foreign key fires correctly
  (insert a service + client, delete the service, assert client row is gone). `t.Parallel()`,
  in-memory SQLite.

- [ ] **T-003: TEST** — Write unit test for `install.Run` with `auth: oidc` Basefile. Mock
  Pocket ID client added to `install.Deps`. Verify: `RegisterOIDCClient` called with correct
  `name` and `callbackURL`; `GenerateOIDCSecret` called with the returned `clientID`;
  resulting `client_id` and `client_secret` stored in `oidc_clients` table. Verify: if
  `RegisterOIDCClient` returns an error, install returns an error and does not insert a DB
  row. `t.Parallel()`, in-memory SQLite.

- [ ] **T-004: TEST** — Write unit test for OIDC env var injection at container start. In
  the lifecycle `Start` path (or install `Run` path — wherever env injection happens), mock
  the DB read of `oidc_clients`. Verify that `SetEnv` is called with all four OIDC variables
  when `auth == "oidc"`. Verify that `SetEnv` is NOT called with OIDC vars when
  `auth == "none"`. `t.Parallel()`.

- [ ] **T-005: TEST** — Write unit test for deregistration at service removal. Mock Pocket ID
  client in the remove/destroy path. Verify: `DeregisterOIDCClient` called with the correct
  `clientID` when the service has an `oidc_clients` row; NOT called when no such row exists
  (i.e. `auth: none` service). `t.Parallel()`.

- [ ] **T-006: IMPL** — Add DB migration to `internal/db/db.go`:
  ```sql
  CREATE TABLE oidc_clients (
      service_name  TEXT PRIMARY KEY REFERENCES services(name) ON DELETE CASCADE,
      client_id     TEXT NOT NULL,
      client_secret TEXT NOT NULL
  );
  ```
  Enable foreign key enforcement (`PRAGMA foreign_keys = ON`) if not already done. Add
  helper functions: `InsertOIDCClient(db, serviceName, clientID, secret string) error` and
  `GetOIDCClient(db, serviceName string) (clientID, secret string, err error)` and
  `DeleteOIDCClient(db, serviceName string) error`. Sentinel errors: `ErrOIDCClientNotFound`.

- [ ] **T-007: IMPL** — Add three methods to `internal/pocketid/client.go`:
  - `RegisterOIDCClient(ctx context.Context, name, callbackURL string) (string, error)`
    — POST `{"name": name, "callbackURLs": [callbackURL]}` to `/api/oidc/clients`; parse
    `id` from response JSON.
  - `GenerateOIDCSecret(ctx context.Context, clientID string) (string, error)`
    — POST (empty body) to `/api/oidc/clients/<clientID>/secret`; parse `secret` from
    response JSON.
  - `DeregisterOIDCClient(ctx context.Context, clientID string) error`
    — DELETE `/api/oidc/clients/<clientID>`; treat 404 as success (idempotent).
  All methods use `http.MaxBytesReader` on response bodies. All accept `context.Context`.
  Sentinel errors: `ErrOIDCRegistrationFailed`, `ErrOIDCSecretFailed`, `ErrOIDCDeregFailed`.

- [ ] **T-008: IMPL** — Extend `internal/install/install.go`:
  - Add `PocketID PocketIDClient` to `install.Deps`. `PocketIDClient` is a minimal interface:
    ```go
    type PocketIDClient interface {
        RegisterOIDCClient(ctx context.Context, name, callbackURL string) (string, error)
        GenerateOIDCSecret(ctx context.Context, clientID string) (string, error)
    }
    ```
  - In `install.Run`, after step 6 (Caddy AddRoute), if `basefile.Auth == "oidc"`:
    a. Compute `callbackURL = "https://<subdomain>/auth/callback"`.
    b. Call `deps.PocketID.RegisterOIDCClient(ctx, name, callbackURL)` → `clientID`.
    c. Call `deps.PocketID.GenerateOIDCSecret(ctx, clientID)` → `secret`.
    d. Call `db.InsertOIDCClient(db, name, clientID, secret)`.
    e. On any error: rollback (existing rollback logic applies; add OIDC deregistration step
       to rollback if `clientID` was obtained — call `DeregisterOIDCClient` best-effort).
  - `PocketID` field is nil-safe: if `basefile.Auth != "oidc"`, the client is never called.
  - If `deps.PocketID == nil` and `basefile.Auth == "oidc"`, return `ErrPocketIDRequired`.

- [ ] **T-009: IMPL** — Inject OIDC env vars at container start. In the lifecycle `Start`
  path (or wherever `SetEnv` is called before container start), read `oidc_clients` for the
  service. If a row exists, call `SetEnv` with the four OIDC variables before starting the
  container. If no row exists (auth: none), skip silently. `GetOIDCClient` returning
  `ErrOIDCClientNotFound` is not an error — it means `auth: none`.

- [ ] **T-010: IMPL** — Deregister at service removal. In the remove/destroy path, before
  destroying the container:
  1. Call `db.GetOIDCClient(db, name)` — if `ErrOIDCClientNotFound`, skip.
  2. If found, call `deps.PocketID.DeregisterOIDCClient(ctx, clientID)`. Log any error but
     do not abort removal (best-effort deregistration).
  3. The `oidc_clients` row is deleted automatically by `ON DELETE CASCADE` when the
     `services` row is deleted. No explicit `DeleteOIDCClient` call needed in the remove path.

- [ ] **T-011: VERIFY** — Verification gate inside bases-dev VM:
  - `go build ./...` exits 0.
  - `go vet ./...` exits 0.
  - `golangci-lint run ./...` exits 0.
  - `go test ./...` exits 0.
  - Manual check: install a service with `auth: oidc`; confirm OIDC client appears in Pocket
    ID (via `GET /api/oidc/clients` with the API key).
  - Manual check: service container starts with `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`,
    `OIDC_ISSUER`, `OIDC_CALLBACK_URL` set (check via `incus exec <name> -- env`).
  - Manual check: remove the service; confirm OIDC client is gone from Pocket ID.

---

## Closed

(none yet)
