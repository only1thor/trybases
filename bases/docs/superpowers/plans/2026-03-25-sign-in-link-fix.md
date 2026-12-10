# Sign-In Link Fix Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix the "Generate sign-in link" button so it produces a user-linked invite token, allowing an existing user to add a new passkey rather than creating a new account.

**Architecture:** Two independent changes: (1) `handleUserInvite` in `internal/server/server.go` calls `GenerateForUser` with the path user ID instead of `Generate`; (2) the `NewUser = false` branch in `internal/authui/templates/register.html` uses "new passkey" wording.

**Tech Stack:** Go, html/template

---

## Files

- Modify: `internal/server/server.go` — `handleUserInvite` function (~line 1058)
- Modify: `internal/authui/templates/register.html` — `NewUser = false` wording (title, eyebrow, button label)
- Modify: `internal/server/users_test.go` — add two tests near `TestUserInvite_ReturnsURL` (~line 800)

---

### Task 1: Fix handleUserInvite to generate a user-linked token

**Files:**
- Modify: `internal/server/server.go:1058-1071`
- Test: `internal/server/users_test.go`

**Background:**
`handleUserInvite` is called by `POST /users/{id}/invite`. It currently calls `s.inviteStore.Generate(r.Context(), inviteTTL)` which sets `UserID = ""` — the new-user flow. It must call `s.inviteStore.GenerateForUser(r.Context(), inviteTTL, userID)` instead, where `userID = r.PathValue("id")`.

`inviteTTL` is a package-level constant already in scope. `inviteStore.GenerateForUser` signature:
```go
func (s *InviteStore) GenerateForUser(ctx context.Context, ttl time.Duration, userID string) (InviteToken, error)
```

**Test helpers available** (all in `internal/server/` package `server_test`):
- `newUsersTestDB(t)` — fresh in-memory DB
- `newTestUsersServer(t, oidcSrv, database)` — OIDC-enabled server
- `oidcStub(t)` — fake OIDC server
- `insertUser(t, database, authstore.User{...})` — insert user row
- `insertSession(t, database, db.Session{...})` — insert session row
- `sessionCookie(id)` — returns `*http.Cookie` for the session

To check the token's UserID after the request, fetch it from the DB:
```go
var userID string
err := database.QueryRowContext(context.Background(),
    `SELECT user_id FROM invite_tokens ORDER BY created_at DESC LIMIT 1`,
).Scan(&userID)
```

- [ ] **Step 1: Write the failing tests**

Add to `internal/server/users_test.go`, after `TestUserInvite_ReturnsURL`:

```go
func TestUserInvite_TokenLinkedToUser(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "linked-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2/invite", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	var gotUserID string
	err := database.QueryRowContext(context.Background(),
		`SELECT user_id FROM invite_tokens ORDER BY created_at DESC LIMIT 1`,
	).Scan(&gotUserID)
	if err != nil {
		t.Fatalf("querying invite token: %v", err)
	}
	if gotUserID != "u2" {
		t.Errorf("invite token user_id: got %q, want %q", gotUserID, "u2")
	}
}

func TestUserInvite_URLContainsToken(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "url-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2/invite", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "/register?token=") {
		t.Errorf("expected register URL in response; got: %s", rr.Body.String())
	}
}
```

- [ ] **Step 2: Run the failing tests**

```bash
go test ./internal/server/... -run "TestUserInvite_TokenLinkedToUser|TestUserInvite_URLContainsToken" -v
```

Expected: `TestUserInvite_TokenLinkedToUser` FAILS (token has `user_id = ""`). `TestUserInvite_URLContainsToken` may pass already.

- [ ] **Step 3: Fix handleUserInvite**

In `internal/server/server.go`, find `handleUserInvite` (~line 1058). Replace:

```go
func (s *Server) handleUserInvite(w http.ResponseWriter, r *http.Request) {
	inv, err := s.inviteStore.Generate(r.Context(), inviteTTL)
```

With:

```go
func (s *Server) handleUserInvite(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("id")
	inv, err := s.inviteStore.GenerateForUser(r.Context(), inviteTTL, userID)
```

- [ ] **Step 4: Run the tests**

```bash
go test ./internal/server/... -run "TestUserInvite_TokenLinkedToUser|TestUserInvite_URLContainsToken" -v
```

Expected: both PASS.

- [ ] **Step 5: Run the full server test suite**

```bash
go test ./internal/server/...
```

Expected: all pass.

- [ ] **Step 6: Run the linter**

```bash
golangci-lint run ./internal/server/...
```

Expected: no new issues.

- [ ] **Step 7: Commit**

```bash
git add internal/server/server.go internal/server/users_test.go
git commit -m "fix: generate user-linked invite token for sign-in link"
```

---

### Task 2: Update register.html wording for the existing-user path

**Files:**
- Modify: `internal/authui/templates/register.html`

**Background:**
The `NewUser = false` branch is shown when an existing user follows a sign-in link. It currently says "set up passkey" / "Set up passkey for" / "Set up passkey". Change to "new passkey" / "New passkey for" / "Add new passkey". The `NewUser = true` branch is unchanged.

There are three occurrences to update:

1. **Page title** (line ~6) — `{{else}}set up passkey{{end}}` → `{{else}}new passkey{{end}}`
2. **Eyebrow** (line ~43) — `{{else}}Set up passkey for{{end}}` → `{{else}}New passkey for{{end}}`
3. **Button label** in the `{{else}}` block (line ~125 inside the second `btn-passkey` button) — `Set up passkey` → `Add new passkey`

No JavaScript changes needed — the JS already handles `newUser = false` by auto-triggering the ceremony.

- [ ] **Step 1: Update the page title**

Find in `internal/authui/templates/register.html`:
```html
<title>{{ .ServiceName }} — {{if .NewUser}}create account{{else}}set up passkey{{end}} · bases</title>
```
Change to:
```html
<title>{{ .ServiceName }} — {{if .NewUser}}create account{{else}}new passkey{{end}} · bases</title>
```

- [ ] **Step 2: Update the eyebrow**

Find:
```html
<p class="splash-eyebrow" aria-hidden="true">{{if .NewUser}}Create account for{{else}}Set up passkey for{{end}}</p>
```
Change to:
```html
<p class="splash-eyebrow" aria-hidden="true">{{if .NewUser}}Create account for{{else}}New passkey for{{end}}</p>
```

- [ ] **Step 3: Update the button label in the existing-user block**

In the `{{else}}` block (the `NewUser = false` section), find the `btn-passkey` button. It contains:
```html
            <span class="passkey-label" id="passkeyLabel">Set up passkey</span>
```
Change to:
```html
            <span class="passkey-label" id="passkeyLabel">Add new passkey</span>
```

Note: there are two `btn-passkey` buttons in the file — one inside `{{if .NewUser}}` and one inside `{{else}}`. Only change the one in the `{{else}}` block.

- [ ] **Step 4: Verify the build**

```bash
go build ./...
```

Expected: no errors.

- [ ] **Step 5: Commit**

```bash
git add internal/authui/templates/register.html
git commit -m "fix: update register page wording for existing-user (new passkey) flow"
```

---

### Task 3: Open PR

- [ ] **Step 1: Run full test suite and linter**

```bash
go test ./... 2>&1 | grep -v "^ok\|no test files\|oidcprovider"
golangci-lint run ./...
```

Expected: no failures (the pre-existing `oidcprovider` compile error is excluded).

- [ ] **Step 2: Push branch and open PR**

```bash
git push -u origin main
```

Per CLAUDE.md, all work lands via PR on a feature branch. If working on a worktree branch, push that branch and open a PR targeting `main`:

```bash
git push -u origin <branch-name>
gh pr create --title "fix: sign-in link generates user-linked token" --body "$(cat <<'EOF'
## Summary
- `handleUserInvite` now calls `GenerateForUser` with the target user's ID, so the sign-in link opens the add-passkey flow for the existing account rather than creating a new one
- Register page wording updated for the existing-user path: "New passkey for" / "Add new passkey"

## Test plan
- [ ] Generate a sign-in link for an existing user from the user edit page
- [ ] Follow the link — confirm you see "New passkey for {service}" (not a username/email form)
- [ ] Complete passkey setup — confirm the passkey is added to the existing account
EOF
)"
```
