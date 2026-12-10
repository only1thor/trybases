# Reduce Code Duplication Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Remove ~230 lines of duplicated code across authstore managers, templates, and render helpers without changing behavior.

**Architecture:** Extract shared helpers for identical DB operations (delete-by-key, prune-expired, exec-expect-row), create template partials for repeated markup (status badge, passkey icon, auth layout), and add a render helper for the ubiquitous ExecuteTemplate+log pattern.

**Tech Stack:** Go stdlib, html/template

---

### File Map

| File | Action | Responsibility |
|------|--------|----------------|
| `internal/authstore/oidc_helpers.go` | Create | Shared `deleteByKey` and `pruneExpired` helpers |
| `internal/authstore/oidc_codes.go` | Modify | Replace Delete/PruneExpired with helper calls |
| `internal/authstore/oidc_pkce.go` | Modify | Replace Delete/PruneExpired with helper calls |
| `internal/authstore/oidc_tokens.go` | Modify | Replace Delete/PruneExpired with helper calls |
| `internal/authstore/users.go` | Modify | Add `execExpectRow` helper, simplify 3 methods |
| `internal/services/templates/status-badge.html` | Create | Status badge partial |
| `internal/services/templates/services.html` | Modify | Use status-badge partial |
| `internal/services/templates/service-detail.html` | Modify | Use status-badge partial |
| `internal/services/handler.go` | Modify | Register status-badge partial in template parsing |
| `internal/authui/templates/auth-base.html` | Create | Shared auth page layout |
| `internal/authui/templates/login.html` | Modify | Define auth-content and auth-scripts blocks only |
| `internal/authui/templates/register.html` | Modify | Define auth-content and auth-scripts blocks only |
| `internal/authui/authui.go` | Modify | Parse templates with auth-base.html |
| `internal/web/web.go` | Modify | Add `RenderPartial` function |
| `internal/services/handler.go` | Modify | Use `RenderPartial` |
| `internal/users/handler.go` | Modify | Use `RenderPartial` |
| `internal/settings/handler.go` | Modify | Use `RenderPartial` |
| `internal/installer/handler.go` | Modify | Use `RenderPartial` |
| `internal/settings/templates/passkey-icon.html` | Create | Shared passkey icon SVG partial |
| `internal/settings/templates/passkey-item.html` | Modify | Use passkey-icon partial |
| `internal/settings/templates/passkey-item-edit.html` | Modify | Use passkey-icon partial |

---

### Task 1: Token manager shared helpers (deleteByKey + pruneExpired)

**Files:**
- Create: `internal/authstore/oidc_helpers.go`
- Modify: `internal/authstore/oidc_codes.go:75-90`
- Modify: `internal/authstore/oidc_pkce.go:65-80`
- Modify: `internal/authstore/oidc_tokens.go:81-96,142-157`

- [ ] **Step 1: Create oidc_helpers.go with shared helpers**

Create `internal/authstore/oidc_helpers.go`:

```go
package authstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// deleteByKey deletes a row from table where keyCol matches value.
func deleteByKey(ctx context.Context, db *sql.DB, table, keyCol, value, label string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+keyCol+` = ?`, value)
	if err != nil {
		return fmt.Errorf("authstore: deleting %s: %w", label, err)
	}
	return nil
}

// pruneExpired deletes all rows from table where expires_at is in the past.
func pruneExpired(ctx context.Context, db *sql.DB, table, label string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM `+table+` WHERE expires_at < ?`, time.Now().UTC().Unix())
	if err != nil {
		return fmt.Errorf("authstore: pruning expired %s: %w", label, err)
	}
	return nil
}
```

- [ ] **Step 2: Replace CodeManager Delete and PruneExpired**

In `internal/authstore/oidc_codes.go`, replace the Delete method (lines 75-81):

```go
func (m *CodeManager) Delete(ctx context.Context, code string) error {
	return deleteByKey(ctx, m.db, "oidc_auth_codes", "code", code, "auth code")
}
```

Replace the PruneExpired method (lines 84-90):

```go
func (m *CodeManager) PruneExpired(ctx context.Context) error {
	return pruneExpired(ctx, m.db, "oidc_auth_codes", "auth codes")
}
```

- [ ] **Step 3: Replace PKCEManager Delete and PruneExpired**

In `internal/authstore/oidc_pkce.go`, replace the Delete method (lines 65-71):

```go
func (m *PKCEManager) Delete(ctx context.Context, codeChallenge string) error {
	return deleteByKey(ctx, m.db, "oidc_pkce", "code_challenge", codeChallenge, "PKCE data")
}
```

Replace the PruneExpired method (lines 74-80):

```go
func (m *PKCEManager) PruneExpired(ctx context.Context) error {
	return pruneExpired(ctx, m.db, "oidc_pkce", "PKCE data")
}
```

- [ ] **Step 4: Replace AccessTokenManager and RefreshTokenManager Delete and PruneExpired**

In `internal/authstore/oidc_tokens.go`, replace AccessTokenManager.Delete (lines 81-87):

```go
func (m *AccessTokenManager) Delete(ctx context.Context, token string) error {
	return deleteByKey(ctx, m.db, "oidc_access_tokens", "token", token, "access token")
}
```

Replace AccessTokenManager.PruneExpired (lines 90-96):

```go
func (m *AccessTokenManager) PruneExpired(ctx context.Context) error {
	return pruneExpired(ctx, m.db, "oidc_access_tokens", "access tokens")
}
```

Replace RefreshTokenManager.Delete (lines 142-148):

```go
func (m *RefreshTokenManager) Delete(ctx context.Context, token string) error {
	return deleteByKey(ctx, m.db, "oidc_refresh_tokens", "token", token, "refresh token")
}
```

Replace RefreshTokenManager.PruneExpired (lines 151-157):

```go
func (m *RefreshTokenManager) PruneExpired(ctx context.Context) error {
	return pruneExpired(ctx, m.db, "oidc_refresh_tokens", "refresh tokens")
}
```

- [ ] **Step 5: Run tests**

Run: `go test ./internal/authstore/...`
Expected: All PASS

- [ ] **Step 6: Run lint**

Run: `golangci-lint run ./internal/authstore/...`
Expected: No new issues

- [ ] **Step 7: Commit**

```bash
git add internal/authstore/oidc_helpers.go internal/authstore/oidc_codes.go \
       internal/authstore/oidc_pkce.go internal/authstore/oidc_tokens.go
git commit -m "refactor: extract shared deleteByKey and pruneExpired helpers"
```

---

### Task 2: RowsAffected helper in authstore/users.go

**Files:**
- Modify: `internal/authstore/users.go:105-180`

- [ ] **Step 1: Add execExpectRow helper**

In `internal/authstore/users.go`, add before the SetAdmin method:

```go
// execExpectRow runs query and returns errNotFound if no rows were affected.
func execExpectRow(ctx context.Context, db *sql.DB, errNotFound error, label, query string, args ...any) error {
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("authstore: %s: %w", label, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("authstore: %s: %w", label, err)
	}
	if n == 0 {
		return errNotFound
	}
	return nil
}
```

- [ ] **Step 2: Simplify SetAdmin**

Replace the exec+RowsAffected block in SetAdmin (keep the `val` logic):

```go
func (s *UserStore) SetAdmin(ctx context.Context, id string, isAdmin bool) error {
	val := 0
	if isAdmin {
		val = 1
	}
	return execExpectRow(ctx, s.db, ErrUserNotFound, "setting admin flag",
		`UPDATE users SET is_admin = ? WHERE id = ?`, val, id)
}
```

- [ ] **Step 3: Simplify Update**

```go
func (s *UserStore) Update(ctx context.Context, id, username, email string) error {
	return execExpectRow(ctx, s.db, ErrUserNotFound, "updating user",
		`UPDATE users SET username = ?, email = ? WHERE id = ?`, username, email, id)
}
```

- [ ] **Step 4: Simplify SetThemePref**

Keep the switch validation, replace the exec block:

```go
func (s *UserStore) SetThemePref(ctx context.Context, userID, pref string) error {
	switch pref {
	case "auto", "light", "dark":
	default:
		return ErrInvalidThemePref
	}
	return execExpectRow(ctx, s.db, ErrUserNotFound, "setting theme pref",
		`UPDATE users SET theme_pref = ? WHERE id = ?`, pref, userID)
}
```

- [ ] **Step 5: Run tests**

Run: `go test ./internal/authstore/...`
Expected: All PASS

- [ ] **Step 6: Commit**

```bash
git add internal/authstore/users.go
git commit -m "refactor: extract execExpectRow helper for RowsAffected pattern"
```

---

### Task 3: Status badge template partial

**Files:**
- Create: `internal/services/templates/status-badge.html`
- Modify: `internal/services/templates/services.html:28-36`
- Modify: `internal/services/templates/service-detail.html:16-24`
- Modify: `internal/services/handler.go:114-120` (template registration)

- [ ] **Step 1: Create status-badge.html**

Create `internal/services/templates/status-badge.html`:

```html
{{ define "status-badge" }}
{{- if eq .Status "running" }}
<span class="badge badge--running"><span class="badge-dot" aria-hidden="true"></span>Running</span>
{{- else if eq .Status "starting" }}
<span class="badge badge--starting"><span class="badge-dot" aria-hidden="true"></span>Starting</span>
{{- else if eq .Status "error" }}
<span class="badge badge--error"><span class="badge-dot" aria-hidden="true"></span>Error</span>
{{- else }}
<span class="badge badge--stopped"><span class="badge-dot" aria-hidden="true"></span>Stopped</span>
{{- end }}
{{ end }}
```

- [ ] **Step 2: Replace badge markup in services.html**

In `internal/services/templates/services.html`, replace lines 28-36 (the full if/else if/else block) with:

```html
{{ template "status-badge" . }}
```

- [ ] **Step 3: Replace badge markup in service-detail.html**

In `internal/services/templates/service-detail.html`, replace lines 16-24 (the full if/else if/else block) with:

```html
{{ template "status-badge" . }}
```

- [ ] **Step 4: Register status-badge partial in template parsing**

In `internal/services/handler.go`, update the page template parsing to include `status-badge`:

```go
pages: map[string]*template.Template{
	"index":                  web.ParsePage("index", templateFS),
	"services":               web.ParsePage("services", templateFS, "status-badge"),
	"service-detail":         web.ParsePage("service-detail", templateFS, "service-controls", "status-badge"),
	"service-detail-confirm": web.ParsePage("service-detail-confirm", templateFS),
},
```

- [ ] **Step 5: Run build and tests**

Run: `go build ./... && go test ./...`
Expected: All PASS

- [ ] **Step 6: Commit**

```bash
git add internal/services/templates/status-badge.html \
       internal/services/templates/services.html \
       internal/services/templates/service-detail.html \
       internal/services/handler.go
git commit -m "refactor: extract status badge to shared template partial"
```

---

### Task 4: Auth base template layout

**Files:**
- Create: `internal/authui/templates/auth-base.html`
- Modify: `internal/authui/templates/login.html`
- Modify: `internal/authui/templates/register.html`
- Modify: `internal/authui/authui.go:58-59` (template parsing)

- [ ] **Step 1: Create auth-base.html**

Create `internal/authui/templates/auth-base.html`:

```html
<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>{{ .Title }}</title>
  <link rel="stylesheet" href="/static/auth.css">
  <script>/* no-flash */(function(){var p=document.documentElement.getAttribute('data-theme-pref');var d=p==='dark'||(p!=='light'&&window.matchMedia('(prefers-color-scheme: dark)').matches);if(d)document.documentElement.setAttribute('data-theme','dark');})()</script>
</head>
<body>
  <div class="bg-grid" aria-hidden="true"></div>

  <div class="theme-corner">
    <button class="btn-theme" data-theme-toggle aria-label="Toggle colour theme">
      <svg class="icon-moon" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg>
      <svg class="icon-sun"  width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="5"/><line x1="12" y1="1" x2="12" y2="3"/><line x1="12" y1="21" x2="12" y2="23"/><line x1="4.22" y1="4.22" x2="5.64" y2="5.64"/><line x1="18.36" y1="18.36" x2="19.78" y2="19.78"/><line x1="1" y1="12" x2="3" y2="12"/><line x1="21" y1="12" x2="23" y2="12"/><line x1="4.22" y1="19.78" x2="5.64" y2="18.36"/><line x1="18.36" y1="5.64" x2="19.78" y2="4.22"/></svg>
      <span class="theme-label-dark">dark</span>
      <span class="theme-label-light">light</span>
    </button>
  </div>

  <article class="splash" role="main">
    <div class="splash-card">

      <header class="splash-brand">
        <a href="/" class="brand">
          <span class="brand-mark" aria-hidden="true"></span>
          bases
        </a>
      </header>

      <noscript>
        <p>JavaScript is required to sign in with a passkey.</p>
      </noscript>

      {{ template "auth-content" . }}

      <hr class="divider splash-divider">

      <footer class="splash-footer">
        bases — self-hosted service manager
      </footer>

    </div>
  </article>

  <script src="/static/theme.js"></script>
  {{ template "auth-scripts" . }}
</body>
</html>
```

- [ ] **Step 2: Refactor login.html to define blocks only**

Replace the entire content of `internal/authui/templates/login.html` with just the `auth-content` and `auth-scripts` definitions. The content block contains everything between the noscript warning and the divider in the current template. The scripts block contains the inline `<script>` with the WebAuthn login ceremony JS.

Extract the login-specific content (the passkey button area, lines ~36-76 of the current file) into `{{ define "auth-content" }}` and the login JS (lines ~88-249) into `{{ define "auth-scripts" }}`.

- [ ] **Step 3: Refactor register.html to define blocks only**

Same approach: extract register-specific content (invite badge, form or existing-user passkey area, lines ~36-146) into `{{ define "auth-content" }}` and the register JS (lines ~158-340) into `{{ define "auth-scripts" }}`.

- [ ] **Step 4: Add Title field to auth template data**

In `internal/authui/authui.go`, check how the template data is structured. The `getLogin` handler builds data with `ServiceName` and `LoginURL` fields. Add a `Title` field populated with the appropriate title string.

For login: `Title: serviceName + " — sign in · bases"`
For register (new user): `Title: serviceName + " — create account · bases"`
For register (existing user): `Title: serviceName + " — new passkey · bases"`

- [ ] **Step 5: Update template parsing in authui.go**

In `internal/authui/authui.go`, change the template parsing (lines 58-59) to parse `auth-base.html` together with each content template:

```go
loginTmpl := template.Must(template.ParseFS(templateFS, "templates/auth-base.html", "templates/login.html"))
regTmpl := template.Must(template.ParseFS(templateFS, "templates/auth-base.html", "templates/register.html"))
```

Update the Execute calls in `getLogin` and `getRegister` to use `ExecuteTemplate(w, "auth-base.html", data)` instead of `Execute(w, data)`.

- [ ] **Step 6: Run tests**

Run: `go test ./internal/authui/...`
Expected: All PASS

- [ ] **Step 7: Test manually if possible**

Run: `go build ./...`
Expected: Success — verify login and register pages render correctly if a dev instance is available.

- [ ] **Step 8: Commit**

```bash
git add internal/authui/templates/auth-base.html \
       internal/authui/templates/login.html \
       internal/authui/templates/register.html \
       internal/authui/authui.go
git commit -m "refactor: extract shared auth base template layout"
```

---

### Task 5: RenderPartial helper

**Files:**
- Modify: `internal/web/web.go`
- Modify: `internal/services/handler.go`
- Modify: `internal/users/handler.go`
- Modify: `internal/settings/handler.go`
- Modify: `internal/installer/handler.go`

- [ ] **Step 1: Add RenderPartial to web.go**

In `internal/web/web.go`, add after the existing `Render` function:

```go
// RenderPartial executes a named template partial and logs on error.
// Unlike Render, it does not set Content-Type (partials are fragments
// within an existing response).
func RenderPartial(w http.ResponseWriter, tmpl *template.Template, name string, data any) {
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}
```

- [ ] **Step 2: Replace ExecuteTemplate+log in services/handler.go**

Find each `ExecuteTemplate` + `log.Printf` pair and replace with `web.RenderPartial`. Example for the stopped partial (line 257):

Before:
```go
if err := h.partials.ExecuteTemplate(w, "stopped", struct{ ServiceName string }{name}); err != nil {
    log.Printf("stopped template error: %v", err)
}
```

After:
```go
web.RenderPartial(w, h.partials, "stopped", struct{ ServiceName string }{name})
```

Apply the same to the `service-controls` partial call.

- [ ] **Step 3: Replace ExecuteTemplate+log in settings/handler.go**

Replace all 3 occurrences (passkey-item and passkey-item-edit partials at lines 223, 290, 325).

- [ ] **Step 4: Replace ExecuteTemplate+log in users/handler.go**

Replace all ~12 occurrences (user-row, user-row-error, invite-result, signin-link-result, user-edit-role partials).

- [ ] **Step 5: Replace ExecuteTemplate+log in installer/handler.go**

Replace all ~8 occurrences (install-progress, install-error, install-preview partials).

Note: Some installer calls render full pages using `inst.pages["install"].ExecuteTemplate(w, "base.html", ...)`. Those should use the existing `web.Render` function instead (which sets Content-Type). Only partial renders use `RenderPartial`.

- [ ] **Step 6: Remove unused log import if needed**

After replacing all patterns, some handler files may no longer import `"log"` directly. Remove unused imports.

- [ ] **Step 7: Run tests and lint**

Run: `go test ./... && golangci-lint run ./...`
Expected: All PASS, no new lint issues

- [ ] **Step 8: Commit**

```bash
git add internal/web/web.go internal/services/handler.go \
       internal/users/handler.go internal/settings/handler.go \
       internal/installer/handler.go
git commit -m "refactor: extract RenderPartial helper for template execution"
```

---

### Task 6: Passkey icon partial

**Files:**
- Create: `internal/settings/templates/passkey-icon.html`
- Modify: `internal/settings/templates/passkey-item.html`
- Modify: `internal/settings/templates/passkey-item-edit.html`
- Modify: `internal/settings/handler.go` (template registration)

- [ ] **Step 1: Create passkey-icon.html**

Create `internal/settings/templates/passkey-icon.html`:

```html
{{ define "passkey-icon" }}
<svg class="passkey-icon" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 10v4M7.5 8a5.5 5.5 0 0 1 9 0"/><rect x="5" y="14" width="14" height="8" rx="2"/><circle cx="12" cy="18" r="1"/></svg>
{{ end }}
```

- [ ] **Step 2: Replace icon SVG in passkey-item.html**

In `internal/settings/templates/passkey-item.html`, replace the inline SVG (the `<svg class="passkey-icon" ...>...</svg>` element) with:

```html
{{ template "passkey-icon" }}
```

- [ ] **Step 3: Replace icon SVG in passkey-item-edit.html**

In `internal/settings/templates/passkey-item-edit.html`, replace the inline SVG with:

```html
{{ template "passkey-icon" }}
```

- [ ] **Step 4: Register passkey-icon partial**

In `internal/settings/handler.go`, update the template parsing to include `passkey-icon`:

```go
pages: map[string]*template.Template{
	"settings": web.ParsePage("settings", templateFS, "passkey-item", "passkey-icon"),
},
partials: web.ParsePartials(templateFS, "passkey-item", "passkey-item-edit", "passkey-icon"),
```

- [ ] **Step 5: Run build and tests**

Run: `go build ./... && go test ./...`
Expected: All PASS

- [ ] **Step 6: Commit**

```bash
git add internal/settings/templates/passkey-icon.html \
       internal/settings/templates/passkey-item.html \
       internal/settings/templates/passkey-item-edit.html \
       internal/settings/handler.go
git commit -m "refactor: extract passkey icon to shared template partial"
```

---

### Task 7: Final verification

- [ ] **Step 1: Run full test suite**

Run: `go test ./...`
Expected: All PASS

- [ ] **Step 2: Run linter**

Run: `golangci-lint run ./...`
Expected: No new issues (pre-existing ones acceptable)

- [ ] **Step 3: Run build**

Run: `go build ./...`
Expected: Success

- [ ] **Step 4: Verify line count reduction**

Run: `git diff --stat main`
Expect net line reduction of ~200+ lines.
