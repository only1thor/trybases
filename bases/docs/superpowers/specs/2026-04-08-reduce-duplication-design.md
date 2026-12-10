# Reduce Code Duplication Design

**Issue:** #40 — Reduce code duplication: authstore managers, templates, render helpers
**Date:** 2026-04-08

## Overview

Remove ~230 lines of duplicated code across 6 areas without changing behavior. Pure refactoring — all existing tests must continue to pass.

## 1. Token Manager Shared Helpers

Add two unexported helpers to a new file `internal/authstore/oidc_helpers.go`:

- `deleteByKey(ctx, db, table, keyCol, value) error` — shared DELETE query
- `pruneExpired(ctx, db, table) error` — shared `DELETE WHERE expires_at < now`

Replace the Delete and PruneExpired methods on all 4 managers (CodeManager, PKCEManager, AccessTokenManager, RefreshTokenManager) with one-line calls to these helpers. Store and Get remain type-specific since they differ in column counts and field shapes.

**Net change:** ~50 lines removed, ~20 lines added.

## 2. Status Badge Partial

Create `internal/services/templates/status-badge.html` defining a `status-badge` partial with the 4-branch status conditional (running, starting, error, stopped).

Replace the duplicated badge markup in `services.html` and `service-detail.html` with `{{ template "status-badge" . }}`. Register the partial when parsing those page templates.

The `index.html` badges are different (inline with links) and stay as-is.

**Net change:** ~20 lines removed.

## 3. Auth Base Template

Create `internal/authui/templates/auth-base.html` containing:

- DOCTYPE, head (meta tags, CSS link, no-flash script)
- Theme toggle button
- `<article class="splash">` wrapper with brand header
- Noscript warning
- `{{ template "auth-content" . }}` slot
- Footer
- `<script src="/static/theme.js"></script>`
- `{{ template "auth-scripts" . }}` slot

Refactor `login.html` and `register.html` to define only `auth-content` and `auth-scripts`. Page title uses a `{{ .Title }}` field.

**Net change:** ~100 lines removed.

## 4. Template Rendering Helper

Add `RenderPartial` to `internal/web/web.go`:

```go
func RenderPartial(w http.ResponseWriter, tmpl *template.Template, name string, data any) {
    if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
        log.Printf("render %s: %v", name, err)
    }
}
```

Replace the ~28 inline `ExecuteTemplate` + `log.Printf` patterns across services, users, settings, and installer handlers. Normalizes inconsistent error message formats.

**Net change:** ~30 lines removed.

## 5. RowsAffected Helper

Add an unexported helper to `internal/authstore/users.go`:

```go
func execExpectRow(ctx context.Context, db *sql.DB, errNotFound error, query string, args ...any) error
```

Runs ExecContext, checks RowsAffected, returns `errNotFound` if zero rows. Replace the 3 identical patterns in SetAdmin, Update, and SetThemePref.

**Net change:** ~20 lines removed.

## 6. Passkey Icon Partial

Extract the shared passkey icon SVG to a `{{ define "passkey-icon" }}` partial. Both `passkey-item.html` and `passkey-item-edit.html` replace their inline SVG with `{{ template "passkey-icon" }}`.

**Net change:** ~10 lines removed.

## Constraints

- No behavioral changes — pure refactoring
- All existing tests must pass
- `golangci-lint run ./...` must pass (pre-existing issues acceptable)

## Success Criteria

- [ ] Token managers share Delete/PruneExpired implementation
- [ ] Status badge is a single template partial
- [ ] Auth templates share a layout
- [ ] Template rendering uses a helper
- [ ] RowsAffected pattern uses a helper
- [ ] Passkey icon is a shared partial
- [ ] All existing tests pass
- [ ] `golangci-lint run ./...` passes
