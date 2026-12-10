# Users Page Redesign Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Port the Users section to the design system — redesigned list page (passkey pips, clickable rows, admin count, invite section) and a new per-user edit page (details, role toggle, passkey management, sign-in link, danger zone).

**Architecture:** The users list drops inline action buttons; clicking a row navigates to `/users/{id}`. The edit page consolidates all user actions into named sections. New CSS classes are first added to `hosty-design/bases.css`, then synced into `internal/server/static/style.css` via `scripts/sync-design.sh`. Credential IDs (raw `[]byte`) are base64url-encoded for use in URL path segments.

**Tech Stack:** Go `html/template`, HTMX, design system CSS, SQLite via `internal/authstore`

---

## Reference Files — Read Before Implementing

| File | Why |
|------|-----|
| `internal/server/templates/services.html` | page-header, table-wrap, empty-state pattern |
| `internal/server/templates/service-row.html` | btn classes, form wrappers, cell-actions |
| `internal/server/templates/install.html` | HX-Request branching pattern |
| `internal/server/server.go` around `handleUsers` (line 674) | existing Users handlers |
| `internal/server/users_test.go` | test helper signatures: `newUsersTestDB(t)`, `newTestUsersServer(t, stub, db)`, `oidcStub(t)`, `insertUser(t, db, authstore.User{...})` |
| `~/source/hosty-design/users.html` | design reference for the list page |
| `~/source/hosty-design/user-edit.html` | design reference for the edit page |

**Critical test patterns:**
```go
stub := oidcStub(t)
defer stub.Close()
database := newUsersTestDB(t)
h := newTestUsersServer(t, stub, database)
insertUser(t, database, authstore.User{
    ID: "u1", Username: "alice", Email: "alice@example.com",
    IsAdmin: true, CreatedAt: time.Now(),
})
sess := db.Session{
    ID: "sess-1", UserID: "u1",
    Groups: []string{"bases-admins"},
    ExpiresAt: time.Now().Add(time.Hour),
}
insertSession(t, database, sess)
```

---

## File Map

| File | Change |
|------|--------|
| `~/source/hosty-design/bases.css` | Add users/user-edit CSS classes |
| `internal/server/static/style.css` | Synced from hosty-design |
| `internal/server/static/DESIGN_VERSION` | Updated by sync |
| `internal/server/server.go` | New types, routes, handlers |
| `internal/authstore/users.go` | Add `Update` method |
| `internal/authstore/users_test.go` | Test for `Update` |
| `internal/server/templates/users.html` | Redesigned list page |
| `internal/server/templates/user-row.html` | Simplified — no action buttons |
| `internal/server/templates/user-edit.html` | New per-user edit page |
| `internal/server/users_test.go` | New and updated tests |

---

## Task 1: CSS additions to design system

Add all users/user-edit CSS to `hosty-design/bases.css`, then sync to `bases`.

**Files:**
- Modify: `~/source/hosty-design/bases.css` (append after last line)
- Run: `scripts/sync-design.sh`
- Modify: `internal/server/static/style.css` (synced)
- Modify: `internal/server/static/DESIGN_VERSION` (synced)

- [ ] **Step 1: Append CSS to `~/source/hosty-design/bases.css`**

Add the following block at the very end of the file:

```css
/* ── Users list ─────────────────────────────────────────── */

.passkey-pips {
  display: inline-flex;
  gap: 3px;
  align-items: center;
}
.passkey-pip {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--accent);
  opacity: 0.6;
}
.passkey-none {
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  color: var(--text-faint);
}
.user-badge-admin {
  display: inline-flex;
  align-items: center;
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--accent);
  gap: var(--sp-1);
}
.invite-section {
  margin-top: var(--sp-10);
  padding-top: var(--sp-8);
  border-top: 1px solid var(--border);
}
.invite-title {
  font-size: var(--text-lg);
  font-weight: 600;
  letter-spacing: -0.015em;
  margin-bottom: var(--sp-2);
}
.invite-description {
  font-size: var(--text-sm);
  color: var(--text-muted);
  margin-bottom: var(--sp-5);
}
.invite-result {
  margin-top: var(--sp-4);
  padding: var(--sp-4) var(--sp-5);
  background: var(--accent-bg);
  border: 1px solid color-mix(in srgb, var(--accent) 25%, transparent);
  border-radius: var(--radius);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-4);
}
.invite-url {
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  color: var(--accent);
  word-break: break-all;
}

/* ── User edit page ──────────────────────────────────────── */

.edit-wrap {
  max-width: 36rem;
}
.back-link {
  display: inline-flex;
  align-items: center;
  gap: var(--sp-2);
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  letter-spacing: 0.06em;
  color: var(--text-muted);
  text-decoration: none;
  margin-bottom: var(--sp-6);
  transition: color 0.12s ease;
}
.back-link:hover { color: var(--text); }
.back-link svg { transition: transform 0.12s ease; }
.back-link:hover svg { transform: translateX(-2px); }
.edit-section {
  padding-bottom: var(--sp-10);
  border-bottom: 1px solid var(--border);
  margin-bottom: var(--sp-10);
}
.edit-section:last-child {
  border-bottom: none;
  padding-bottom: 0;
  margin-bottom: 0;
}
.edit-section-title {
  font-size: var(--text-base);
  font-weight: 600;
  letter-spacing: -0.015em;
  margin-bottom: var(--sp-1);
}
.edit-section-desc {
  font-size: var(--text-sm);
  color: var(--text-muted);
  margin-bottom: var(--sp-6);
  line-height: 1.6;
}
.passkey-list {
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
  margin-bottom: var(--sp-5);
}
.passkey-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-4);
  padding: var(--sp-3) var(--sp-4);
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}
.passkey-item-info {
  display: flex;
  align-items: center;
  gap: var(--sp-3);
}
.passkey-item-icon { color: var(--text-faint); flex-shrink: 0; }
.passkey-item-label { font-size: var(--text-sm); color: var(--text); }
.passkey-item-date {
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  color: var(--text-faint);
  margin-top: 0.1rem;
}
.danger-section-title {
  font-size: var(--text-base);
  font-weight: 600;
  letter-spacing: -0.015em;
  margin-bottom: var(--sp-1);
  color: var(--red);
}
```

- [ ] **Step 2: Commit in hosty-design**

```bash
cd ~/source/hosty-design
git add bases.css
git commit -m "feat: add users list and user-edit CSS classes"
git push
```

- [ ] **Step 3: Sync to bases and commit**

```bash
cd ~/source/bases
bash scripts/sync-design.sh
git add internal/server/static/style.css internal/server/static/DESIGN_VERSION
git commit -m "feat: sync users/user-edit CSS classes from design system"
```

---

## Task 2: Port users list page

**Files:**
- Modify: `internal/server/server.go` (lines 208–211 `usersData`, lines 674–705 `handleUsers`)
- Modify: `internal/server/templates/users.html`
- Modify: `internal/server/templates/user-row.html`
- Modify: `internal/server/users_test.go`

- [ ] **Step 1: Write the failing tests**

Add to `internal/server/users_test.go`:

```go
// GET /users — page-header shows account and admin counts.
func TestUsers_PageHeaderCounts(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u3", Username: "carol", Email: "c@example.com", IsAdmin: true, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "count-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/users", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	body := rr.Body.String()
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if !strings.Contains(body, "3 accounts") {
		t.Errorf("expected '3 accounts' in subtitle; got: %s", body)
	}
	if !strings.Contains(body, "2 admins") {
		t.Errorf("expected '2 admins' in subtitle; got: %s", body)
	}
}

// GET /users — rows link to user edit page (no-JS nav); passkey pips shown.
func TestUsers_RowLinksAndPips(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "row-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/users", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	body := rr.Body.String()
	// Username links to the edit page.
	if !strings.Contains(body, `href="/users/u1"`) {
		t.Errorf("expected link to /users/u1; got: %s", body)
	}
	// Passkey pip container present (0 passkeys → passkey-none).
	if !strings.Contains(body, "passkey-none") {
		t.Errorf("expected passkey-none class for user with 0 passkeys; got: %s", body)
	}
}
```

- [ ] **Step 2: Run the tests to confirm they fail**

```bash
cd /home/arne/source/bases
go test ./internal/server/ -run "TestUsers_PageHeaderCounts|TestUsers_RowLinksAndPips" -v
```

Expected: FAIL.

- [ ] **Step 3: Update `usersData` in server.go**

Find (lines 208–211):
```go
type usersData struct {
	basePage
	Users []userRow
}
```

Replace with:
```go
type usersData struct {
	basePage
	Users      []userRow
	Total      int
	AdminCount int
}
```

- [ ] **Step 4: Update `handleUsers` to populate counts**

Find (line ~702):
```go
	if err := s.pages["users"].ExecuteTemplate(w, "base.html", usersData{basePage: s.basePage(), Users: rows}); err != nil {
```

Replace with:
```go
	adminCount := 0
	for _, r := range rows {
		if r.IsAdmin {
			adminCount++
		}
	}
	if err := s.pages["users"].ExecuteTemplate(w, "base.html", usersData{
		basePage:   s.basePage(),
		Users:      rows,
		Total:      len(rows),
		AdminCount: adminCount,
	}); err != nil {
```

- [ ] **Step 5: Rewrite `users.html`**

```html
{{ define "content" }}
<div class="page-header">
  <div>
    <h1 class="page-title">Users</h1>
    <p class="page-subtitle">{{ .Total }} accounts · {{ .AdminCount }} admins</p>
  </div>
</div>

{{ if .Users }}
<div class="table-wrap">
  <table>
    <thead>
      <tr>
        <th scope="col">Username</th>
        <th scope="col">Email</th>
        <th scope="col">Role</th>
        <th scope="col">Passkeys</th>
      </tr>
    </thead>
    <tbody>
      {{ range .Users }}
      {{ template "user-row" . }}
      {{ end }}
    </tbody>
  </table>
</div>
{{ else }}
<p>No users yet.</p>
{{ end }}

<section class="invite-section">
  <h2 class="invite-title">Invite someone</h2>
  <p class="invite-description">Generate a single-use invite link. The recipient will be prompted to create a passkey on first sign-in.</p>
  <form action="/users/invite" method="post" style="display:inline">
    <button class="btn btn--primary" type="submit"
            hx-post="/users/invite" hx-target="#invite-result" hx-swap="outerHTML">
      Generate invite link
    </button>
  </form>
  <div id="invite-result"></div>
</section>
{{ end }}
```

- [ ] **Step 6: Add `PasskeySlice` to `userRow` in server.go**

The passkey pips are rendered by ranging over a pre-computed slice — no template FuncMap needed.

Find `type userRow struct` (line ~199) and add the field:

```go
type userRow struct {
	ID           string
	Username     string
	Email        string
	IsAdmin      bool
	PasskeyCount int
	PasskeySlice []struct{} // pre-computed for pip rendering
	Error        string
}
```

In `handleUsers`, where `rows[i]` is assigned, add:

```go
rows[i] = userRow{
    ID:           u.ID,
    Username:     u.Username,
    Email:        u.Email,
    IsAdmin:      u.IsAdmin,
    PasskeyCount: passkeyCount,
    PasskeySlice: make([]struct{}, passkeyCount),
}
```

- [ ] **Step 7: Rewrite `user-row.html`**

```html
{{ define "user-row" }}
<tr>
  <td class="cell-name"><a href="/users/{{ .ID }}">{{ .Username }}</a></td>
  <td class="cell-mono">{{ .Email }}</td>
  <td>
    {{ if .IsAdmin }}
    <span class="user-badge-admin">Admin</span>
    {{ else }}
    <span style="font-family: var(--font-mono); font-size: var(--text-xs); color: var(--text-muted);">Member</span>
    {{ end }}
  </td>
  <td>
    {{ if gt .PasskeyCount 0 }}
    <span class="passkey-pips" title="{{ .PasskeyCount }} passkey{{ if gt .PasskeyCount 1 }}s{{ end }}">
      {{ range .PasskeySlice }}<span class="passkey-pip"></span>{{ end }}
    </span>
    {{ else }}
    <span class="passkey-none">none</span>
    {{ end }}
  </td>
</tr>
{{ end }}

{{ define "invite-result" }}
<div id="invite-result">
  {{ if .Error }}
  <div class="notice notice--error">{{ .Error }}</div>
  {{ else if .URL }}
  <div class="invite-result">
    <span class="invite-url">{{ .URL }}</span>
  </div>
  {{ end }}
</div>
{{ end }}
```

- [ ] **Step 8: Run the tests to confirm they pass**

```bash
go test ./internal/server/ -run "TestUsers_PageHeaderCounts|TestUsers_RowLinksAndPips" -v
```

> Note: the test for `TestUsers_RowLinksAndPips` checks for `passkey-none` because u1 has 0 passkeys. This works because `PasskeyCount == 0` renders the `passkey-none` span.

Expected: PASS.

- [ ] **Step 9: Run the full test suite**

```bash
go test ./internal/server/ -v 2>&1 | tail -20
golangci-lint run ./...
```

Expected: all pass.

- [ ] **Step 10: Commit**

```bash
git add internal/server/server.go \
        internal/server/templates/users.html \
        internal/server/templates/user-row.html \
        internal/server/users_test.go
git commit -m "feat: port users list page to design system with pips and admin counts"
```

---

## Task 3: Add `UserStore.Update` for username/email editing

**Files:**
- Modify: `internal/authstore/users.go`
- Modify: `internal/authstore/users_test.go`

- [ ] **Step 1: Write the failing test**

In `internal/authstore/users_test.go`:

```go
func TestUserStore_Update(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	if err := s.Insert(ctx, authstore.User{
		ID: "u1", Username: "alice", Email: "alice@old.com",
		IsAdmin: false, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	if err := s.Update(ctx, "u1", "alice2", "alice@new.com"); err != nil {
		t.Fatalf("Update: %v", err)
	}

	got, err := s.GetByID(ctx, "u1")
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Username != "alice2" {
		t.Errorf("expected username 'alice2', got %q", got.Username)
	}
	if got.Email != "alice@new.com" {
		t.Errorf("expected email 'alice@new.com', got %q", got.Email)
	}
}

func TestUserStore_Update_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	err := s.Update(ctx, "nonexistent", "x", "x@x.com")
	if !errors.Is(err, authstore.ErrUserNotFound) {
		t.Errorf("expected ErrUserNotFound, got %v", err)
	}
}
```

- [ ] **Step 2: Run to confirm failure**

```bash
go test ./internal/authstore/ -run "TestUserStore_Update" -v
```

Expected: FAIL (method not defined).

- [ ] **Step 3: Add `Update` to `internal/authstore/users.go`**

Append after the `Delete` method:

```go
// ErrUserNotFound is already declared in this file — do not redeclare.

// Update sets the username and email for the user with the given ID.
// Returns ErrUserNotFound if no row exists.
func (s *UserStore) Update(ctx context.Context, id, username, email string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET username = ?, email = ? WHERE id = ?`,
		username, email, id,
	)
	if err != nil {
		return fmt.Errorf("authstore: update user: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("authstore: update user rows affected: %w", err)
	}
	if n == 0 {
		return ErrUserNotFound
	}
	return nil
}
```

- [ ] **Step 4: Run to confirm passing**

```bash
go test ./internal/authstore/ -run "TestUserStore_Update" -v
```

Expected: PASS.

- [ ] **Step 5: Run full authstore suite and linter**

```bash
go test ./internal/authstore/ -v 2>&1 | tail -10
golangci-lint run ./internal/authstore/...
```

- [ ] **Step 6: Commit**

```bash
git add internal/authstore/users.go internal/authstore/users_test.go
git commit -m "feat: add UserStore.Update for username/email editing"
```

---

## Task 4: User edit page (read)

A new `GET /users/{id}` route renders a full edit page for a single user.

**Files:**
- Modify: `internal/server/server.go` (new types, route, handler, template registration)
- Create: `internal/server/templates/user-edit.html`
- Modify: `internal/server/users_test.go`

**Credential ID encoding:** `authstore.Credential.ID` is `[]byte`. Encode for URLs using `base64.RawURLEncoding.EncodeToString(cred.ID)`. Decode in handlers with `base64.RawURLEncoding.DecodeString(credIDStr)`.

- [ ] **Step 1: Write the failing test**

```go
// GET /users/{id} — renders edit page with user details and passkeys.
func TestUserEdit_RendersPage(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "bob@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "edit-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/users/u2", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	body := rr.Body.String()
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body: %s", rr.Code, body)
	}
	if !strings.Contains(body, "bob") {
		t.Errorf("expected username 'bob' on edit page; got: %s", body)
	}
	if !strings.Contains(body, "bob@example.com") {
		t.Errorf("expected email on edit page; got: %s", body)
	}
	if !strings.Contains(body, "back-link") {
		t.Errorf("expected back-link to /users; got: %s", body)
	}
}

// GET /users/{id} — unknown user returns 404.
func TestUserEdit_NotFound(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "edit404-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/users/nobody", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
}
```

- [ ] **Step 2: Run to confirm failure**

```bash
go test ./internal/server/ -run "TestUserEdit_Renders|TestUserEdit_NotFound" -v
```

Expected: FAIL (route not registered).

- [ ] **Step 3: Add types to server.go**

After `inviteResultData` (line ~217), add:

```go
// passkeyRow is one passkey displayed on the user-edit page.
type passkeyRow struct {
	EncodedID string // base64url-encoded credential ID for use in URLs
	AddedAt   string // formatted date string
}

// userEditData is the page model for GET /users/{id}.
type userEditData struct {
	basePage
	ID       string
	Username string
	Email    string
	IsAdmin  bool
	Passkeys []passkeyRow
}
```

- [ ] **Step 4: Register route and add handler to server.go**

In the route registration block (around line 265), add:

```go
s.mux.Handle("GET /users/{id}", wrapAdmin(s.handleUserEdit))
```

Add the handler method:

```go
func (s *Server) handleUserEdit(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("id")
	u, err := s.userStore.GetByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, authstore.ErrUserNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	var passkeys []passkeyRow
	if s.credStore != nil {
		creds, credErr := s.credStore.GetByUserID(r.Context(), userID)
		if credErr != nil {
			log.Printf("user-edit: fetching credentials for %s: %v", userID, credErr)
		}
		passkeys = make([]passkeyRow, len(creds))
		for i, c := range creds {
			passkeys[i] = passkeyRow{
				EncodedID: base64.RawURLEncoding.EncodeToString(c.ID),
				AddedAt:   c.CreatedAt.Format("2 Jan 2006"),
			}
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.pages["user-edit"].ExecuteTemplate(w, "base.html", userEditData{
		basePage: s.basePage(),
		ID:       u.ID,
		Username: u.Username,
		Email:    u.Email,
		IsAdmin:  u.IsAdmin,
		Passkeys: passkeys,
	}); err != nil {
		log.Printf("user-edit template error: %v", err)
	}
}
```

> **Import note:** Add `"encoding/base64"` and `"errors"` to the imports at the top of server.go if not already present. Verify with:
> ```bash
> grep '"encoding/base64"\|"errors"' internal/server/server.go
> ```
> `encoding/base64` was added in a prior plan (for `generateRandomToken`). `"errors"` is new — required for `errors.Is(err, authstore.ErrUserNotFound)`. Add it if missing.

- [ ] **Step 5: Register `user-edit` in the pages map**

Find where `s.pages` is populated (search for `parsePage` calls in server.go). Add:

```go
"user-edit": parsePage("user-edit"),
```

- [ ] **Step 6: Create `internal/server/templates/user-edit.html`**

```html
{{ define "content" }}
<a href="/users" class="back-link">
  <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor"
       stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M19 12H5M12 19l-7-7 7-7"/>
  </svg>
  Users
</a>

<div class="page-header">
  <div>
    <h1 class="page-title">{{ .Username }}</h1>
    <p class="page-subtitle">{{ if .IsAdmin }}Admin{{ else }}Member{{ end }}</p>
  </div>
</div>

<div class="edit-wrap">

  <!-- Details -->
  <section class="edit-section">
    <h2 class="edit-section-title">Details</h2>
    <p class="edit-section-desc">Username and email address for this account.</p>
    <form action="/users/{{ .ID }}" method="post">
      <div class="form-group">
        <label class="form-label" for="username">Username</label>
        <input type="text" id="username" name="username" value="{{ .Username }}">
      </div>
      <div class="form-group">
        <label class="form-label" for="email">Email</label>
        <input type="email" id="email" name="email" value="{{ .Email }}">
      </div>
      <button class="btn btn--primary" type="submit">Save</button>
    </form>
  </section>

  <!-- Role -->
  <section class="edit-section">
    <h2 class="edit-section-title">Role</h2>
    <p class="edit-section-desc">Members can sign in to services. Admins can also manage this bases installation.</p>
    {{ if .IsAdmin }}
    <form action="/users/{{ .ID }}/revoke-admin" method="post">
      <button class="btn btn--secondary" type="submit"
              hx-post="/users/{{ .ID }}/revoke-admin"
              hx-target="closest section"
              hx-swap="outerHTML">
        Revoke admin
      </button>
    </form>
    {{ else }}
    <form action="/users/{{ .ID }}/grant-admin" method="post">
      <button class="btn btn--secondary" type="submit"
              hx-post="/users/{{ .ID }}/grant-admin"
              hx-target="closest section"
              hx-swap="outerHTML">
        Grant admin
      </button>
    </form>
    {{ end }}
  </section>

  <!-- Passkeys -->
  <section class="edit-section">
    <h2 class="edit-section-title">Passkeys</h2>
    <p class="edit-section-desc">Registered authenticators for this account.</p>
    {{ if .Passkeys }}
    <div class="passkey-list">
      {{ range .Passkeys }}
      <div class="passkey-item" id="passkey-{{ .EncodedID }}">
        <div class="passkey-item-info">
          <svg class="passkey-item-icon" width="14" height="14" viewBox="0 0 24 24" fill="none"
               stroke="currentColor" stroke-width="1.75" stroke-linecap="round"
               stroke-linejoin="round" aria-hidden="true">
            <rect x="5" y="2" width="14" height="20" rx="2"/>
            <line x1="12" y1="18" x2="12.01" y2="18"/>
          </svg>
          <div>
            <p class="passkey-item-label">Passkey</p>
            <p class="passkey-item-date">Added {{ .AddedAt }}</p>
          </div>
        </div>
        <form action="/users/{{ $.ID }}/passkeys/{{ .EncodedID }}/remove" method="post"
              style="display:inline">
          <button class="btn btn--ghost btn--sm" type="submit"
                  hx-delete="/users/{{ $.ID }}/passkeys/{{ .EncodedID }}"
                  hx-target="#passkey-{{ .EncodedID }}"
                  hx-swap="outerHTML">
            Remove
          </button>
        </form>
      </div>
      {{ end }}
    </div>
    {{ else }}
    <p class="edit-section-desc" style="margin-bottom: 0;">No passkeys registered yet. Use the sign-in link below to add one.</p>
    {{ end }}
  </section>

  <!-- Sign-in link -->
  <section class="edit-section" id="signin-link-section">
    <h2 class="edit-section-title">Sign-in link</h2>
    <p class="edit-section-desc">Generate a single-use link for this user to sign in and register a new passkey. Expires after 24 hours.</p>
    <form action="/users/{{ .ID }}/invite" method="post" style="display:inline">
      <button class="btn btn--secondary" type="submit"
              hx-post="/users/{{ .ID }}/invite"
              hx-target="#signin-link-result"
              hx-swap="outerHTML">
        Generate sign-in link
      </button>
    </form>
    <div id="signin-link-result"></div>
  </section>

  <!-- Danger zone -->
  <section class="edit-section">
    <h2 class="danger-section-title">Danger zone</h2>
    <p class="edit-section-desc">Permanently remove this user and all their passkeys. This cannot be undone.</p>
    <form action="/users/{{ .ID }}/remove" method="post">
      <button class="btn btn--danger" type="submit"
              hx-delete="/users/{{ .ID }}"
              hx-target="body"
              hx-push-url="/users">
        Remove user
      </button>
    </form>
  </section>

</div>
{{ end }}
```

- [ ] **Step 7: Run the tests to confirm they pass**

```bash
go test ./internal/server/ -run "TestUserEdit_Renders|TestUserEdit_NotFound" -v
```

Expected: PASS.

- [ ] **Step 8: Run full suite and linter**

```bash
go test ./internal/server/ -v 2>&1 | tail -20
golangci-lint run ./...
```

- [ ] **Step 9: Commit**

```bash
git add internal/server/server.go \
        internal/server/templates/user-edit.html \
        internal/server/users_test.go
git commit -m "feat: add user edit page GET /users/{id}"
```

---

## Task 5: User edit actions

Wire up all the action routes from the edit page: update details, toggle admin role, remove passkey, generate sign-in link, delete user.

**Files:**
- Modify: `internal/server/server.go` (new routes + handlers, update existing handlers)
- Modify: `internal/server/templates/user-edit.html` (if needed for partial responses)
- Modify: `internal/server/users_test.go`

### Role section partial

When grant/revoke admin is submitted via HTMX from the edit page, it targets `closest section` (`hx-target="closest section"`). The server needs to return the Role section HTML with the updated state. Add a new partial template `user-edit-role` for this.

Add to `user-edit.html` (append at the bottom, outside `content`):

```html
{{ define "user-edit-role" }}
<section class="edit-section">
  <h2 class="edit-section-title">Role</h2>
  <p class="edit-section-desc">Members can sign in to services. Admins can also manage this bases installation.</p>
  {{ if .IsAdmin }}
  <form action="/users/{{ .ID }}/revoke-admin" method="post">
    <button class="btn btn--secondary" type="submit"
            hx-post="/users/{{ .ID }}/revoke-admin"
            hx-target="closest section"
            hx-swap="outerHTML">
      Revoke admin
    </button>
  </form>
  {{ else }}
  <form action="/users/{{ .ID }}/grant-admin" method="post">
    <button class="btn btn--secondary" type="submit"
            hx-post="/users/{{ .ID }}/grant-admin"
            hx-target="closest section"
            hx-swap="outerHTML">
      Grant admin
    </button>
  </form>
  {{ end }}
</section>
{{ end }}
```

- [ ] **Step 1: Write the failing tests**

Add to `internal/server/users_test.go`:

```go
// POST /users/{id} — updates username and email.
func TestUserUpdate_SetsUsernameAndEmail(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "update-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	form := url.Values{"username": {"bobby"}, "email": {"bobby@example.com"}}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2",
		strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d; body: %s", rr.Code, rr.Body.String())
	}
	u, err := authstore.NewUserStore(database).GetByID(context.Background(), "u2")
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if u.Username != "bobby" {
		t.Errorf("expected username 'bobby', got %q", u.Username)
	}
	if u.Email != "bobby@example.com" {
		t.Errorf("expected email 'bobby@example.com', got %q", u.Email)
	}
}

// POST /users/{id}/passkeys/{credid}/remove — removes the passkey.
func TestPasskeyRemove_DeletesCredential(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "pkremove-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	// Insert a credential for u2.
	credID := []byte("test-credential-id-01")
	cs := authstore.NewCredentialStore(database)
	if err := cs.Insert(context.Background(), authstore.Credential{
		ID: credID, UserID: "u2", PublicKey: []byte("pk"),
		CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("inserting credential: %v", err)
	}
	encodedID := base64.RawURLEncoding.EncodeToString(credID)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/users/u2/passkeys/"+encodedID+"/remove", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body: %s", rr.Code, rr.Body.String())
	}
	creds, err := cs.GetByUserID(context.Background(), "u2")
	if err != nil {
		t.Fatalf("GetByUserID: %v", err)
	}
	if len(creds) != 0 {
		t.Errorf("expected 0 credentials after remove, got %d", len(creds))
	}
}

// POST /users/{id}/remove — deletes user and redirects to /users.
func TestUserRemove_DeletesAndRedirects(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "remove-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2/remove", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	// No-JS path: redirect to /users after deletion.
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d; body: %s", rr.Code, rr.Body.String())
	}
	if loc := rr.Header().Get("Location"); loc != "/users" {
		t.Errorf("expected redirect to /users, got %q", loc)
	}
}

// POST /users/{id}/invite — returns sign-in link for this user.
func TestUserInvite_ReturnsURL(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertUser(t, database, authstore.User{ID: "u1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	insertUser(t, database, authstore.User{ID: "u2", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})
	adminSess := db.Session{ID: "invite-per-user-sess", UserID: "u1", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/users/u2/invite", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "register") {
		t.Errorf("expected register URL in response; got: %s", rr.Body.String())
	}
}
```

- [ ] **Add imports to `users_test.go`** — before running these tests, add `"encoding/base64"` and `"net/url"` to the import block if not already present. Verify with: `grep '"encoding/base64"\|"net/url"' internal/server/users_test.go`

- [ ] **Step 2: Run to confirm failure**

```bash
go test ./internal/server/ -run "TestUserUpdate|TestPasskeyRemove|TestUserRemove_DeletesAndRedirects|TestUserInvite_ReturnsURL" -v
```

Expected: FAIL.

- [ ] **Step 3: Register new routes in server.go**

In the route registration block, add:

```go
s.mux.Handle("POST /users/{id}", wrapAdmin(s.handleUpdateUser))
s.mux.Handle("POST /users/{id}/remove", wrapAdmin(s.handleRemoveUser))
s.mux.Handle("POST /users/{id}/invite", wrapAdmin(s.handleUserInvite))
s.mux.Handle("DELETE /users/{id}/passkeys/{credid}", wrapAdmin(s.handleRemovePasskey))
s.mux.Handle("POST /users/{id}/passkeys/{credid}/remove", wrapAdmin(s.handleRemovePasskey))
```

- [ ] **Step 4: Add `handleUpdateUser` to server.go**

```go
func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("id")
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // linter: gosec requires this on body-reading handlers
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	username := r.FormValue("username")
	email := r.FormValue("email")
	if err := s.userStore.Update(r.Context(), userID, username, email); err != nil {
		if errors.Is(err, authstore.ErrUserNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/users/"+userID, http.StatusSeeOther)
}
```

- [ ] **Step 5: Add `handleRemovePasskey` to server.go**

```go
func (s *Server) handleRemovePasskey(w http.ResponseWriter, r *http.Request) {
	credIDStr := r.PathValue("credid")
	credID, err := base64.RawURLEncoding.DecodeString(credIDStr)
	if err != nil {
		http.Error(w, "invalid credential ID", http.StatusBadRequest)
		return
	}
	if err := s.credStore.Delete(r.Context(), credID); err != nil {
		log.Printf("remove-passkey: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// Return empty — HTMX outerHTML swap removes the passkey-item div.
	w.WriteHeader(http.StatusOK)
}
```

- [ ] **Step 6: Add `handleUserInvite` to server.go**

```go
func (s *Server) handleUserInvite(w http.ResponseWriter, r *http.Request) {
	inv, err := s.inviteStore.Generate(r.Context(), inviteTTL)
	if err != nil {
		log.Printf("user-invite: %v", err)
		if tmplErr := s.partials.ExecuteTemplate(w, "signin-link-result", inviteResultData{Error: err.Error()}); tmplErr != nil {
			log.Printf("signin-link-result template error: %v", tmplErr)
		}
		return
	}
	inviteURL := "https://auth." + s.cfg.Domain + "/register?token=" + inv.Token
	if tmplErr := s.partials.ExecuteTemplate(w, "signin-link-result", inviteResultData{URL: inviteURL}); tmplErr != nil {
		log.Printf("signin-link-result template error: %v", tmplErr)
	}
}
```

- [ ] **Step 7: Replace `handleRemoveUser` with no-JS-aware version**

Replace the entire `handleRemoveUser` method body with:

```go
func (s *Server) handleRemoveUser(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("id")

	// DELETE can only come from HTMX (HTML forms can't issue DELETE).
	// POST /users/{id}/remove can come from HTMX or a plain no-JS form submission.
	isHTMX := r.Method == http.MethodDelete || isHTMXRequest(r)

	// Prevent an admin from deleting their own account.
	sess, _ := auth.SessionFromContext(r.Context())
	if sess.UserID == userID {
		if isHTMX {
			if tmplErr := s.partials.ExecuteTemplate(w, "user-row-error",
				userRow{ID: userID, IsAdmin: true, Error: "cannot delete your own account"}); tmplErr != nil {
				log.Printf("user-row-error template error: %v", tmplErr)
			}
			return
		}
		http.Redirect(w, r, "/users/"+userID+"?error=cannot+delete+your+own+account", http.StatusSeeOther)
		return
	}

	if err := s.userStore.Delete(r.Context(), userID); err != nil {
		log.Printf("remove-user %s: %v", userID, err)
		if isHTMX {
			if tmplErr := s.partials.ExecuteTemplate(w, "user-row-error",
				userRow{ID: userID, Error: err.Error()}); tmplErr != nil {
				log.Printf("user-row-error template error: %v", tmplErr)
			}
			return
		}
		http.Redirect(w, r, "/users/"+userID, http.StatusSeeOther)
		return
	}
	// Invalidate all sessions for the removed user.
	store := &dbStore{db: s.db}
	if sessErr := store.DeleteSessionsByUserID(r.Context(), userID); sessErr != nil {
		log.Printf("remove-user %s: deleting sessions: %v", userID, sessErr)
	}
	if isHTMX {
		// DELETE (always HTMX) or HTMX POST: return empty body, HTMX removes element.
		w.WriteHeader(http.StatusOK)
		return
	}
	// No-JS POST /users/{id}/remove: redirect to the users list.
	http.Redirect(w, r, "/users", http.StatusSeeOther)
}
```

> **Note on existing tests:** `DELETE /users/{id}` tests send no `HX-Request` header, but `r.Method == http.MethodDelete` is true, so they still take the HTMX branch and return 200. No changes to existing DELETE tests needed.

- [ ] **Step 8: Update `handleGrantAdmin` and `handleRevokeAdmin` to return role section partial**

Both handlers currently call `s.partials.ExecuteTemplate(w, "user-row", ...)`. They now need to detect whether the request comes from the list page or the edit page and return the appropriate partial.

Use the `Referer` or a custom header for this? Simpler: always return the `user-edit-role` partial from the edit page handlers when a new `HX-Target` header indicates the edit page. Even simpler: add dedicated routes for the edit-page role toggle.

**Approach:** keep the existing handlers for the list page, add `POST /users/{id}/admin-toggle` route for the edit page that returns the `user-edit-role` partial. Update the edit page template to use `/users/{id}/admin-toggle`.

Add route:
```go
s.mux.Handle("POST /users/{id}/admin-toggle", wrapAdmin(s.handleToggleAdmin))
```

Add handler:
```go
func (s *Server) handleToggleAdmin(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("id")
	u, err := s.userStore.GetByID(r.Context(), userID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	newAdmin := !u.IsAdmin
	if err := s.userStore.SetAdmin(r.Context(), userID, newAdmin); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	store := &dbStore{db: s.db}
	if sessErr := store.DeleteSessionsByUserID(r.Context(), userID); sessErr != nil {
		log.Printf("toggle-admin %s: deleting sessions: %v", userID, sessErr)
	}
	if isHTMXRequest(r) {
		data := struct {
			ID      string
			IsAdmin bool
		}{ID: userID, IsAdmin: newAdmin}
		if tmplErr := s.partials.ExecuteTemplate(w, "user-edit-role", data); tmplErr != nil {
			log.Printf("user-edit-role template error: %v", tmplErr)
		}
		return
	}
	http.Redirect(w, r, "/users/"+userID, http.StatusSeeOther)
}
```

In `user-edit.html`, replace the Role section (both inside `content` and the `user-edit-role` partial) to use `/users/{{ .ID }}/admin-toggle`:

Replace the Role section inside `{{ define "content" }}`:
```html
  <!-- Role -->
  <section class="edit-section">
    <h2 class="edit-section-title">Role</h2>
    <p class="edit-section-desc">Members can sign in to services. Admins can also manage this bases installation.</p>
    <form action="/users/{{ .ID }}/admin-toggle" method="post">
      <button class="btn btn--secondary" type="submit"
              hx-post="/users/{{ .ID }}/admin-toggle"
              hx-target="closest section"
              hx-swap="outerHTML">
        {{ if .IsAdmin }}Revoke admin{{ else }}Grant admin{{ end }}
      </button>
    </form>
  </section>
```

Replace the `user-edit-role` partial:
```html
{{ define "user-edit-role" }}
<section class="edit-section">
  <h2 class="edit-section-title">Role</h2>
  <p class="edit-section-desc">Members can sign in to services. Admins can also manage this bases installation.</p>
  <form action="/users/{{ .ID }}/admin-toggle" method="post">
    <button class="btn btn--secondary" type="submit"
            hx-post="/users/{{ .ID }}/admin-toggle"
            hx-target="closest section"
            hx-swap="outerHTML">
      {{ if .IsAdmin }}Revoke admin{{ else }}Grant admin{{ end }}
    </button>
  </form>
</section>
{{ end }}
```

- [ ] **Step 9: Add `signin-link-result` and `user-edit-role` to partials**

In `server.go` at line ~99, `partials` is initialised with an explicit `template.ParseFS` call listing individual files. Add `user-edit.html` to that list:

```go
partials := template.Must(template.ParseFS(templateFS,
    "templates/install-preview.html",
    "templates/install-error.html",
    "templates/install-stale.html",
    "templates/install-progress.html",
    "templates/service-row.html",
    "templates/stopped.html",
    "templates/user-row.html",
    "templates/user-edit.html",  // ← add this line
))
```

Adding `user-edit.html` to `partials` makes all `{{ define "..." }}` blocks inside it available — both `user-edit-role` and `signin-link-result` are registered by this single addition.

Also add a `signin-link-result` define block to `user-edit.html`:

```html
{{ define "signin-link-result" }}
<div id="signin-link-result">
  {{ if .Error }}
  <div class="notice notice--error">{{ .Error }}</div>
  {{ else if .URL }}
  <div class="invite-result" style="margin-top: var(--sp-4);">
    <span class="invite-url">{{ .URL }}</span>
  </div>
  {{ end }}
</div>
{{ end }}
```

- [ ] **Step 10: Run the failing tests**

```bash
go test ./internal/server/ -run "TestUserUpdate|TestPasskeyRemove|TestUserRemove_DeletesAndRedirects|TestUserInvite_ReturnsURL" -v
```

Expected: PASS.

- [ ] **Step 11: Run full suite and linter**

```bash
go test ./internal/server/ -v 2>&1 | tail -20
golangci-lint run ./...
```

Expected: all pass.

- [ ] **Step 12: Commit**

```bash
git add internal/server/server.go \
        internal/server/templates/user-edit.html \
        internal/server/users_test.go
git commit -m "feat: user edit actions — update, passkey remove, invite, delete"
```
