# f-019-admin-access-control

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-019
**Spec ref:** §6 (OIDC integration flow)
**Status:** Open
**Depends on:** F-018 (bases as OIDC relying party must be complete)
**Package:** `internal/pocketid/`, `internal/auth/`, `internal/server/`

---

## Design summary

bases creates a "bases-admins" group in Pocket ID at bootstrap. The first authenticated user
is automatically added to this group if it has no members (first-login bootstrapping). Admin
middleware gates write and destructive routes. Non-admin authenticated users see a welcome
page rather than a 403 or redirect.

**Pocket ID API operations used:**

| Operation            | Endpoint                                      | Purpose                                    |
|----------------------|-----------------------------------------------|--------------------------------------------|
| Create group         | `POST /api/groups`                            | Create "bases-admins" group at bootstrap   |
| List group members   | `GET /api/groups/:id/members`                 | Check if group has 0 members               |
| Add user to group    | `POST /api/groups/:id/members`                | Add first-login user to bases-admins       |
| Remove user from group | `DELETE /api/groups/:id/members/:userID`    | Called by F-020                            |
| Get groups           | `GET /api/groups`                             | Find the "bases-admins" group ID           |

All requests use `X-API-Key: <static_api_key>`.

**Group creation is idempotent:** at bootstrap, call `GET /api/groups` first; if a group
named "bases-admins" already exists, record its ID and skip creation. Store the group ID in
`bases.yaml` under `pocket_id.bases_admins_group_id`.

**bases.yaml additions:**

```yaml
pocket_id:
  # existing fields ...
  bases_admins_group_id: "<pocket id group id>"
```

**Admin check:** session `groups` field (JSON array) is parsed; if it contains `"bases-admins"`,
the user is an admin. The check is done against the session — Pocket ID is not queried on
every request.

**Admin-required routes** (POST/DELETE only; GET routes remain visible to authenticated
non-admins unless the route returns sensitive data):

| Route                             | Restriction  |
|-----------------------------------|--------------|
| `POST /install/run`               | admin only   |
| `POST /services/{name}/start`     | admin only   |
| `POST /services/{name}/stop`      | admin only   |
| `DELETE /services/{name}`         | admin only   |
| `GET /services/{name}/logs`       | admin only   |

**Non-admin authenticated users:** see a "Welcome to bases" page rendered by a new template
`welcome.html`. This page is served at `GET /welcome` and is the redirect target when an
authenticated non-admin tries to access an admin-only route. It shows the username and a
message explaining that they do not have admin access.

**First-login bootstrapping sequence (inside `handleAuthCallback`):**
1. After session is created (F-018 T-011), call
   `pocketid.GetGroupMemberCount(ctx, groupID)`.
2. If count == 0, call `pocketid.AddGroupMember(ctx, groupID, userInfo.Sub)`.
3. Add `"bases-admins"` to the session `groups` slice before inserting the session row.
4. On any Pocket ID API error in steps 1–2, log a warning and continue (non-fatal — operator
   can add themselves via Pocket ID UI during development).

**Sentinel errors (new, in `internal/pocketid/`):**

```go
var (
    ErrGroupNotFound      = errors.New("pocketid: group not found")
    ErrGroupCreateFailed  = errors.New("pocketid: group creation failed")
    ErrGroupMemberFailed  = errors.New("pocketid: group member operation failed")
)
```

**`internal/auth/` additions:**

```go
// IsAdmin returns true if the session's groups contain "bases-admins".
func IsAdmin(s db.Session) bool

// RequireAdmin wraps a handler; redirects authenticated non-admins to /welcome.
// Must be composed after RequireSession (session is already in context).
func RequireAdmin(next http.Handler) http.Handler
```

---

## Open

(none)

---

## Closed

- [x] **T-001: TEST** — Write unit tests for `internal/pocketid/client.go` group API methods.
  Use `httptest.NewServer`. Cover:
  - `EnsureGroup(ctx, name string) (groupID string, err error)`:
    - Group exists: `GET /api/groups` returns list containing `"bases-admins"` → returns
      existing ID without creating.
    - Group absent: `GET /api/groups` returns empty list → `POST /api/groups` → returns new ID.
    - `POST /api/groups` non-2xx → `ErrGroupCreateFailed`.
  - `GetGroupMemberCount(ctx, groupID string) (int, error)`:
    - Returns count of members array length from `GET /api/groups/:id/members`.
    - Non-2xx → `ErrGroupNotFound`.
  - `AddGroupMember(ctx, groupID, userID string) error`:
    - 201 → nil.
    - Non-2xx → `ErrGroupMemberFailed`.
  - `RemoveGroupMember(ctx, groupID, userID string) error`:
    - 204 → nil.
    - 404 → nil (idempotent).
    - Other non-2xx → `ErrGroupMemberFailed`.
  - All tests use `t.Parallel()`. Use `http.MaxBytesReader` on response bodies.

- [x] **T-002: TEST** — Write unit tests for `internal/auth/` admin helpers.
  - `IsAdmin(s db.Session) bool`:
    - Session with `groups = ["bases-admins", "other"]` → true.
    - Session with `groups = ["other"]` → false.
    - Session with `groups = []` → false.
  - `RequireAdmin(next http.Handler) http.Handler`:
    - Admin session in context (via `SessionFromContext`) → calls next handler.
    - Non-admin session in context → redirects 302 to `/welcome`.
    - No session in context (middleware misconfiguration) → 500 or redirect to `/auth/login`
      (choose one, document it).
  - All tests use `t.Parallel()`, `httptest.NewRecorder`, `httptest.NewRequest`.

- [x] **T-003: TEST** — Write handler tests for the welcome page in
  `internal/server/server_test.go` (or `internal/server/auth_test.go`).
  - `GET /welcome` with admin session → renders `welcome.html` with username.
  - `GET /welcome` with non-admin session → renders `welcome.html` with username.
  - `GET /welcome` without session → 302 to `/auth/login` (session middleware fires first).
  - `t.Parallel()`.

- [x] **T-004: TEST** — Write handler tests verifying admin gate on protected routes. For each
  admin-only route (`POST /install/run`, `POST /services/{name}/start`,
  `POST /services/{name}/stop`, `DELETE /services/{name}`, `GET /services/{name}/logs`):
  - Admin session → handler proceeds (use mock Incus/Caddy/DB to avoid side effects; check
    response is not 302 to `/welcome`).
  - Non-admin session → 302 to `/welcome`.
  - No session → 302 to `/auth/login`.
  - `t.Parallel()`.

- [x] **T-005: TEST** — Write unit test for first-login bootstrapping logic (the code path in
  `handleAuthCallback` that checks group membership and adds the user). Use a stub Pocket ID
  client interface. Cover:
  - Group has 0 members → `AddGroupMember` called; session includes `"bases-admins"` in groups.
  - Group has 1+ members → `AddGroupMember` not called; session groups come only from userinfo.
  - `GetGroupMemberCount` returns error → warning logged; session created without adding to group.
  - `t.Parallel()`.

- [x] **T-006: IMPL** — Add group API methods to `internal/pocketid/client.go`:

  ```go
  // EnsureGroup looks up the group named "bases-admins"; creates it if absent.
  // Returns the group ID. Idempotent.
  func (c *Client) EnsureGroup(ctx context.Context, name string) (string, error)

  // GetGroupMemberCount returns the number of members in the group.
  func (c *Client) GetGroupMemberCount(ctx context.Context, groupID string) (int, error)

  // AddGroupMember adds userID to the group. Idempotent (409 treated as success).
  func (c *Client) AddGroupMember(ctx context.Context, groupID, userID string) error

  // RemoveGroupMember removes userID from the group. Idempotent (404 → nil).
  func (c *Client) RemoveGroupMember(ctx context.Context, groupID, userID string) error
  ```

  All methods accept `context.Context`. Use `http.MaxBytesReader` on response bodies.
  Sentinel errors: `ErrGroupNotFound`, `ErrGroupCreateFailed`, `ErrGroupMemberFailed`.

- [x] **T-007: IMPL** — Wire group creation into bootstrap. In `internal/pocketid/bootstrap.go`
  (or `cmd/bases/main.go`), after Pocket ID is up and bases client is registered (F-018 T-013):
  1. If `cfg.PocketID.BasesAdminsGroupID == ""`, call `client.EnsureGroup(ctx, "bases-admins")`.
  2. Persist the returned group ID into `bases.yaml` via `config.Save`.
  3. On failure, log and continue (non-fatal in v0.1).

  Extend `PocketIDConfig` in `internal/config/`:
  ```go
  BasesAdminsGroupID string `yaml:"bases_admins_group_id"`
  ```

- [x] **T-008: IMPL** — Implement `IsAdmin` and `RequireAdmin` in `internal/auth/`:

  ```go
  func IsAdmin(s db.Session) bool {
      for _, g := range s.Groups {
          if g == "bases-admins" {
              return true
          }
      }
      return false
  }

  func RequireAdmin(next http.Handler) http.Handler {
      return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
          s, ok := SessionFromContext(r.Context())
          if !ok {
              http.Redirect(w, r, "/auth/login", http.StatusFound)
              return
          }
          if !IsAdmin(s) {
              http.Redirect(w, r, "/welcome", http.StatusFound)
              return
          }
          next.ServeHTTP(w, r)
      })
  }
  ```

- [x] **T-009: IMPL** — Add first-login bootstrapping to `handleAuthCallback`
  (in `internal/server/`). After userinfo is fetched and before the session row is inserted:
  1. Read `groupID` from server config (`cfg.PocketID.BasesAdminsGroupID`).
  2. If `groupID != ""`: call `pocketidClient.GetGroupMemberCount(ctx, groupID)`.
  3. If count == 0: call `pocketidClient.AddGroupMember(ctx, groupID, userInfo.Sub)`;
     append `"bases-admins"` to `userInfo.Groups`.
  4. On any error in steps 2–3: `log.Printf("warning: first-login bootstrap failed: %v", err)`;
     continue without adding to group.

  `Server` struct gains `pocketIDClient PocketIDGroupClient` field where:
  ```go
  type PocketIDGroupClient interface {
      GetGroupMemberCount(ctx context.Context, groupID string) (int, error)
      AddGroupMember(ctx context.Context, groupID, userID string) error
  }
  ```

- [x] **T-010: IMPL** — Create `internal/server/templates/welcome.html`. Template defines
  `{{ define "content" }}`. Content:
  - Heading: "Welcome to bases"
  - Body: "You are logged in as <strong>{{ .Username }}</strong>. You do not currently have
    admin access. Contact your bases administrator to request access."
  - No navigation links to management sections.

  Add `handleWelcome(w, r)` handler to `internal/server/server.go`:
  - Reads session from context (RequireSession fires first).
  - Renders `welcome.html` with `struct { Username string }`.
  - Register at `GET /welcome` wrapped with `RequireSession`.

- [x] **T-011: IMPL** — Apply `RequireAdmin` middleware to admin-only routes in
  `internal/server/server.go`. Compose as:
  ```
  RequireSession(store, RequireAdmin(actualHandler))
  ```
  Admin-only routes to gate:
  - `POST /install/run`
  - `POST /services/{name}/start`
  - `POST /services/{name}/stop`
  - `DELETE /services/{name}`
  - `GET /services/{name}/logs`

  Read-only routes (`GET /`, `GET /services`, `GET /install`, `POST /install/preview`)
  require a session but NOT admin. They remain wrapped with `RequireSession` only.

- [x] **T-012: VERIFY** — Verification gate inside bases-dev VM:
  - `go build ./...` exits 0.
  - `go vet ./...` exits 0.
  - `golangci-lint run ./...` exits 0.
  - `go test ./...` exits 0.
  - Manual: first login → user is automatically added to "bases-admins" in Pocket ID; `GET /services` renders the services list.
  - Manual: second user logs in (create one in Pocket ID UI) → sees "Welcome to bases" page;
    `POST /services/marki/stop` redirects to `/welcome`.
  - Manual: `bases.yaml` has non-empty `pocket_id.bases_admins_group_id` after bootstrap.
