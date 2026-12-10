# f-020-user-group-management

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-020
**Spec ref:** §6 (OIDC integration flow)
**Status:** Closed
**Depends on:** F-019 (admin access control must be complete)
**Package:** `internal/pocketid/`, `internal/server/`, `internal/db/`

---

## Design summary

An admin-only section at `/users` lists all Pocket ID users. Admins can remove users and
toggle their membership in the "bases-admins" group. All group changes invalidate the
affected user's bases sessions. An invite flow is provided if Pocket ID supports it;
otherwise a message directs the operator to create users directly in Pocket ID.

**Pocket ID API operations used:**

| Operation              | Endpoint                               | Purpose                                    |
|------------------------|----------------------------------------|--------------------------------------------|
| List users             | `GET /api/users`                       | Populate `/users` page                     |
| Delete user            | `DELETE /api/users/:id`                | Remove user from Pocket ID                 |
| List group members     | `GET /api/groups/:id/members`          | Determine who is in bases-admins           |
| Add group member       | `POST /api/groups/:id/members`         | Grant admin                                |
| Remove group member    | `DELETE /api/groups/:id/members/:id`   | Revoke admin                               |
| Create invite link     | `POST /api/users/invite` (if exists)   | Generate invite link for new user          |

All requests use `X-API-Key: <static_api_key>`.

**Pagination:** Pocket ID's `GET /api/users` may be paginated. For v0.1, fetch the first
page only (default page size). A note in the UI will indicate if results are truncated.
Revisit pagination in a later feature.

**User list page data model:**

```go
type UserRow struct {
    ID       string
    Username string
    Email    string
    IsAdmin  bool   // true if in bases-admins group
}
```

The page is built by fetching the user list and the bases-admins member list, then joining
them client-side (in Go, before rendering the template). No separate API call per user.

**Group change and session invalidation:**

When an admin adds or removes a user from "bases-admins":
1. Call the appropriate Pocket ID group API.
2. Call `db.DeleteSessionsByUserID(db, userID)` to invalidate all that user's bases sessions.
3. On Pocket ID API failure: return an error to the UI; do not proceed to session invalidation.
4. On `DeleteSessionsByUserID` failure: log a warning; return success to the UI (Pocket ID
   is the source of truth; stale sessions will expire within 8 hours anyway).

**User removal:**

1. Call `DELETE /api/users/:id` in Pocket ID.
2. Call `db.DeleteSessionsByUserID(db, userID)` to invalidate their bases sessions.
3. On Pocket ID 404: treat as success (idempotent).
4. On other Pocket ID failure: return an error to the UI.

**Invite flow:**

- Attempt `POST /api/users/invite` with Pocket ID API key. If the endpoint returns 2xx,
  display the invite link.
- If the endpoint returns 404 (not supported by this Pocket ID version), render a message:
  "User invites are not supported by this version of Pocket ID. Create users directly at
  `https://auth.<domain>`."
- Do not hard-code either branch — always probe the endpoint.

**HTMX approach:** all actions (grant admin, revoke admin, remove user, create invite) use
HTMX `hx-post` / `hx-delete` with inline partial responses. The user row updates in place
on success; an inline error message appears on failure.

**Sentinel errors (new, in `internal/pocketid/`):**

```go
var (
    ErrUserNotFound   = errors.New("pocketid: user not found")
    ErrUserDeleteFailed = errors.New("pocketid: user deletion failed")
    ErrInviteNotSupported = errors.New("pocketid: invite endpoint not supported")
    ErrInviteFailed   = errors.New("pocketid: invite creation failed")
)
```

**DB helpers used (from F-018):**

- `db.DeleteSessionsByUserID(db, userID string) error` — already defined in F-018 T-007.

**Interface additions to `internal/pocketid/client.go`:**

```go
type UserManagementClient interface {
    ListUsers(ctx context.Context) ([]PocketIDUser, error)
    DeleteUser(ctx context.Context, userID string) error
    CreateInvite(ctx context.Context) (inviteURL string, err error)
}

type PocketIDUser struct {
    ID       string
    Username string
    Email    string
}
```

The existing `PocketIDGroupClient` interface (from F-019) covers group member operations.
`Server` struct gains `userMgmtClient UserManagementClient` field.

---

## Open

(none)

---

## Closed

- [x] **T-001: TEST** — Write unit tests for `internal/pocketid/client.go` user management methods. Use `httptest.NewServer`. Cover `ListUsers`, `DeleteUser`, `CreateInvite` including error cases. All tests use `t.Parallel()`.

- [x] **T-002: TEST** — Write unit tests for the `/users` page handler. Cover: admin session renders user list; no session → 302 to `/auth/login`; non-admin session → 302 to `/welcome`. `t.Parallel()`.

- [x] **T-003: TEST** — Write unit tests for grant/revoke admin handlers. Cover success and error cases for `POST /users/:id/grant-admin` and `POST /users/:id/revoke-admin`. `t.Parallel()`.

- [x] **T-004: TEST** — Write unit tests for remove-user handler. Cover `DeleteUser` success, `ErrUserDeleteFailed`, and `ErrUserNotFound` (404 treated as success). `t.Parallel()`.

- [x] **T-005: TEST** — Write unit tests for invite handler. Cover invite URL returned, `ErrInviteNotSupported`, and other error. `t.Parallel()`.

- [x] **T-006: IMPL** — Add `ListUsers`, `DeleteUser`, `CreateInvite` to `internal/pocketid/client.go` with sentinel errors `ErrUserNotFound`, `ErrUserDeleteFailed`, `ErrInviteNotSupported`, `ErrInviteFailed`.

- [x] **T-007: IMPL** — Create `internal/server/templates/users.html` with full user table, admin badge, HTMX grant/revoke/remove/invite actions, and partial templates for row replacement and invite result.

- [x] **T-008: IMPL** — Add handlers `handleUsers`, `handleGrantAdmin`, `handleRevokeAdmin`, `handleRemoveUser`, `handleInviteUser` to `internal/server/server.go`. Register all routes under `RequireSession` + `RequireAdmin`. Add `ListGroupMembers` to Pocket ID client and `PocketIDGroupClient` interface. Add "Users" nav link to `base.html`.

- [x] **T-009: VERIFY** — Verification gate in bases-dev VM: `go build`, `go vet`, `golangci-lint run`, `go test` all exit 0. Manual: user table renders; grant/revoke admin updates row in place and invalidates sessions; remove user deletes row; invite button shows link or not-supported message. Commit 27db4d2 on `feature/f-020-user-group-management-ui`.
