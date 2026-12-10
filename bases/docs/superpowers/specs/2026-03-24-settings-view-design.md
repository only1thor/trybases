# Settings View — Design Spec

**Date:** 2026-03-24
**Status:** Approved

## Overview

Implement the Settings page for the bases admin UI. V1 contains a single section: **Appearance**, with a three-option colour scheme picker (Auto / Light / Dark). The preference is stored per-user in the database so it spans devices.

## Goals

- Replace the "Coming soon." stub at `GET /settings` with a functional page.
- Persist the authenticated user's colour scheme preference in the database.
- Apply the preference on every page load via `data-theme-pref` on `<html>`, so the existing no-flash snippet and `theme.js` pick it up without changes.
- Satisfy the no-JS requirement: the picker must work as a plain HTML form.

## Out of scope (v1)

- Propagating the preference to auth UI pages (`internal/authui`). That is a separate todo.
- Any settings sections beyond Appearance.

## Database

**Migration 9** adds a column to the `users` table:

```sql
ALTER TABLE users ADD COLUMN theme_pref TEXT NOT NULL DEFAULT 'auto'
```

Valid values: `'auto'` (follow OS), `'light'`, `'dark'`. `'auto'` is the default for all existing and new users.

## UserStore

Two new methods on `*UserStore`:

```go
// GetThemePref returns the stored theme preference for the given user.
// Returns ErrUserNotFound if no row exists (consistent with other UserStore methods).
// The caller is responsible for applying the "auto" fallback on error.
func (s *UserStore) GetThemePref(ctx context.Context, userID string) (string, error)

// SetThemePref validates and stores the theme preference for the given user.
// Returns ErrInvalidThemePref if pref is not "auto", "light", or "dark".
// Returns ErrUserNotFound if the userID does not match any row.
func (s *UserStore) SetThemePref(ctx context.Context, userID string, pref string) error
```

`ErrInvalidThemePref` is declared as a package-level sentinel error alongside the existing `ErrUserNotFound`.

## Theme propagation

`basePage` gains a `ThemePref string` field.

`s.basePage()` is updated to accept `r *http.Request`. It reads the session from the request context via `SessionFromContext` and checks `sess.UserID`. If `sess.UserID == ""` (covers both: no OIDC configured at all, and OIDC configured but no active session) it skips the DB call and returns `ThemePref: "auto"` directly. Otherwise it calls `GetThemePref`; on any error (including `ErrUserNotFound`) it logs the error and falls back to `"auto"`.

All existing call sites of `s.basePage()` in `server.go` are updated to pass `r`. At time of writing there are nine call sites (lines 303, 310, 349, 360, 453, 572, 585, 740, 778). Each is a mechanical substitution of `s.basePage()` → `s.basePage(r)`, ensuring no page silently renders `ThemePref: ""`.

`base.html` gains `data-theme-pref="{{ .ThemePref }}"` on the `<html>` element. The no-flash inline script and `theme.js` already read that attribute — no changes needed to either.

## HTTP handlers

### GET /settings

Renders the settings page. `s.basePage(r)` already fetches the preference; the handler passes the full page struct (embedding `basePage`) to the template. The template uses `ThemePref` to mark the active option.

The route uses `wrap` (session required), not `wrapAdmin` — Settings is a per-user page accessible to all authenticated users, not just admins. Unauthenticated requests are redirected to login.

### POST /settings

1. Calls `http.MaxBytesReader` on the request body (required by linter).
2. Reads the `theme` form value via `r.FormValue("theme")`.
3. Validates it is one of `"auto"`, `"light"`, `"dark"`. Returns `400 Bad Request` otherwise.
4. Calls `SetThemePref` for the authenticated user. On DB error, returns `500 Internal Server Error` (consistent with the pattern used in `handleUserUpdate` and other mutation handlers).
5. Redirects `303 See Other` to `GET /settings`.

No new route registration needed beyond adding the `POST /settings` handler alongside the existing `GET /settings`.

## Settings template

The template mirrors the design-system spec at `~/bases/design-system/settings.html`:

- Page header: "Settings" / "Manage your bases installation".
- A single `<section class="settings-section">` for Appearance.
- The picker is wrapped in `<form action="/settings" method="POST">`.
- Each option is `<button type="submit" name="theme" value="auto|light|dark">`.
- The active option is marked server-side: `{{ if eq .ThemePref "auto" }}active{{ end }}` etc.
- The hint text (`<p class="setting-hint">`) is also rendered server-side based on `ThemePref`.

CSS from the design spec (`.settings-wrap`, `.settings-section`, `.setting-row`, `.theme-picker`, `.theme-option`, `.os-indicator`) is added to `internal/server/static/style.css`.

## JavaScript enhancement

`static/theme.js` gains an enhancement for the settings page. When a `.theme-option` button is clicked on the settings page:

1. Calls `window.basesTheme.setPref(pref === 'auto' ? null : pref)` — this updates `data-theme-pref` on `<html>` and applies the theme visually (consistent with the existing design-system approach).
2. Updates the active class and hint text immediately.
3. A fire-and-forget fetch persists the choice: `fetch('/settings', { method: 'POST', body: new URLSearchParams({ theme: pref }) })`.

**Fire-and-forget trade-off:** network errors and non-2xx responses are silently ignored. The active class is not reverted on failure. This is an accepted trade-off for a cosmetic preference — the preference is not safety-critical and the user can correct it by re-selecting. The next full page load will reflect the server-stored state regardless.

This is a progressive enhancement — without JS the form submits normally and the 303 redirect re-renders the page with the correct server-side active state.

The header `[data-theme-toggle]` button is already marked "legacy" in `theme.js` and is not present in the actual `base.html` template. It is not removed or changed as part of this work. The stale comment in `theme.js` at line 48 (`// In production: PATCH /api/settings { theme: pref }`) must be updated to remove or correct it — the production endpoint is `POST /settings`. The `window.basesTheme.setPref` API is otherwise left as-is; the settings page wires its own click handlers directly.

## Database migration number

This is Migration 9 based on the current codebase (migrations 1–8 exist). The implementer must verify no other in-flight branch has added a migration before this one merges, and adjust the number if needed.

## Testing

Tests are written before implementation (TDD). Test surface:

- **`UserStore`**:
  - `GetThemePref` returns the default `"auto"` for a newly created user.
  - `GetThemePref` returns `ErrUserNotFound` for an unknown user ID.
  - `GetThemePref` returns the stored value after `SetThemePref` has been called.
  - `SetThemePref` persists each of `"auto"`, `"light"`, `"dark"` correctly.
  - `SetThemePref` returns `ErrInvalidThemePref` for an invalid value.
  - `SetThemePref` returns `ErrUserNotFound` for an unknown user ID.
- **`GET /settings`**:
  - Renders with the correct active option for each of the three prefs (`auto`, `light`, `dark`).
  - Unauthenticated request → redirected to login.
- **`POST /settings`**:
  - Valid pref → stores preference and redirects 303 to `/settings`.
  - Invalid pref → 400.
  - Unauthenticated → redirected to login.
- **`basePage`**:
  - `ThemePref` is correctly populated from the authenticated user's stored preference.
  - Falls back to `"auto"` for unauthenticated requests (no DB call made).
  - Falls back to `"auto"` (with error logged) when `GetThemePref` returns a DB error.
