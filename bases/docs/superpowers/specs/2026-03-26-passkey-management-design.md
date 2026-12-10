# Passkey Management — Design Spec

**Date:** 2026-03-26
**Status:** Approved

## Overview

Add a passkey management section to the user-facing settings page. Users can view their registered passkeys, add new ones, rename them, and remove them. The "current" passkey (the one used to authenticate the active session) is highlighted with a badge. A user can never reduce their passkey count below 1, and can never delete the passkey they used to log in with this session.

The UI matches the design-system mockup at `../design-system/settings.html` exactly (markup, CSS, JS). All icons use the generic passkey SVG — per-AAGUID icon selection is future scope. AAGUID is used only for deriving an initial name at registration time.

---

## Database

### Migration 11: passkey names

```sql
ALTER TABLE webauthn_credentials ADD COLUMN name TEXT NOT NULL DEFAULT '';
```

Existing passkeys get an empty name. Users can rename at any time.

### Migration 12: session credential tracking

```sql
ALTER TABLE sessions ADD COLUMN credential_id TEXT NOT NULL DEFAULT '';
```

Set at login time. Empty for sessions created before this migration.

---

## Data Layer

### AAGUID lookup

A package-level map `aaguidNames map[string]string` (hex AAGUID string → human-readable name) covering common authenticators: Apple Touch ID / Face ID, Google Password Manager, Windows Hello, YubiKey 5 series, Android, etc.

Called at credential insert time to set the initial `name`. Falls back to empty string for unknown AAGUIDs. Icon selection from AAGUID is explicitly out of scope for this PR.

### authstore changes

`Credential` struct gains `Name string`.

New/updated methods:

- `ListByUserID(ctx context.Context, userID string) ([]Credential, error)` — all credentials for a user, ordered by `created_at ASC`
- `Insert` — sets initial `name` via AAGUID lookup at insert time
- `Rename(ctx context.Context, credID, userID, name string) error` — updates `name` where `id = credID AND user_id = userID`; no-op if credential not found (no ownership leak)
- `Delete(ctx context.Context, credID, userID string) error` — deletes credential scoped to userID; returns `ErrLastCredential` if the user would have 0 credentials remaining (checked in a transaction)

Sentinel errors (package-level):

```go
var ErrLastCredential = errors.New("cannot remove last passkey")
```

### Session store changes

`CreateSession` gains a `credentialID string` parameter. `GetSession` returns it in the `Session` struct as `CredentialID string`.

`FinishLogin` in `authui` passes the credential ID (already available as `credID` at line 163 of `authui.go`) when calling `CreateSession`.

---

## HTTP Layer

All new routes require a valid session (no admin required). Mounted in the server's `routes()` function under the `wrap` middleware.

| Method | Route | Handler |
|--------|-------|---------|
| `GET` | `/settings/passkeys/begin-add` | `handleBeginAddPasskey` |
| `POST` | `/settings/passkeys/finish-add` | `handleFinishAddPasskey` |
| `POST` | `/settings/passkeys/{credid}/rename` | `handleRenamePasskey` |
| `POST` | `/settings/passkeys/{credid}/delete` | `handleDeletePasskey` |

### handleBeginAddPasskey

Calls `ceremony.BeginRegistration(ctx, sess.UserID, sess.Username)`. Returns the WebAuthn options JSON. No invite token — user identity comes from the session.

### handleFinishAddPasskey

Receives credential JSON from the JS client. Calls `ceremony.FinishRegistration`. Inserts the new credential scoped to `sess.UserID`. Returns JSON with the new credential's ID, name, and created_at on success; JSON error on failure.

### handleRenamePasskey

Reads `name` from the form body. Rejects empty names (400). Calls `credStore.Rename(ctx, credID, sess.UserID, name)`. On success: redirect to `/settings` (no-JS) or 200 (HTMX/JS).

### handleDeletePasskey

Checks: if `credID == sess.CredentialID`, reject with a user-facing error (cannot delete the passkey used to log in with this session). Calls `credStore.Delete(ctx, credID, sess.UserID)`. Maps `ErrLastCredential` to a 400 with a user-facing message. On success: redirect to `/settings` (no-JS) or 200 (HTMX/JS).

### handleSettings (updated)

Fetches `credStore.ListByUserID(ctx, sess.UserID)`. Passes the credential list and `sess.CredentialID` to the template.

---

## UI / Templates

### Passkeys section in `settings.html`

Markup and CSS copied verbatim from the design-system mockup. The section renders above the Appearance section.

**Passkey list:** iterates over credentials. Each item:
- Generic passkey SVG icon (same for all passkeys)
- Name (falls back to `"Passkey"` if empty)
- `current` badge if `cred.ID == currentCredentialID`
- Meta: "Added {date}" (no last-used tracking in this PR)
- Rename and Remove buttons

**No-JS forms:**
- Remove: `<form action="/settings/passkeys/{id}/delete" method="POST">` wrapping the Remove button
- Rename: `<form action="/settings/passkeys/{id}/rename" method="POST">` containing a text input + submit button. Hidden by default via CSS (`display: none`). A small inline `<script>` at the bottom of the page adds a `js-enabled` class to `<html>` — when present, the JS rename flow takes over and the fallback form remains hidden. Without JS the form is shown via a CSS rule on the absence of `.js-enabled`.

**Add passkey button:** inert `<button>` with no form wrapper. Without JS it does nothing (graceful degradation). No disabled state. Email-based fallback is future scope.

**Error display:** A `?error=` query param on `/settings` renders an inline error banner at the top of the passkeys section (e.g. "Cannot remove your last passkey", "Cannot remove the passkey used to log in").

**JS behaviour:** Matches the mockup exactly:
- Rename: inline input replaces name text; Save/Cancel replace action buttons; Enter confirms, Escape cancels
- Remove: fade-out animation, then DOM removal after server confirms success
- Add: calls `begin-add`, runs `navigator.credentials.create()`, posts to `finish-add`, inserts returned HTML fragment for the new row

---

## Error Handling Summary

| Scenario | Store | Handler | User-facing |
|----------|-------|---------|-------------|
| Delete last passkey | Returns `ErrLastCredential` | 400 | "Cannot remove your last passkey" |
| Delete current passkey | — | 400 (handler-level check) | "Cannot remove the passkey used to log in" |
| Rename with empty name | — | 400 (handler-level check) | "Name cannot be empty" |
| WebAuthn ceremony failure | — | JSON error | Shown inline by JS |
| Rename/delete wrong user's passkey | Scoped query (no-op) | 404 | — |

---

## Testing

### authstore

- `TestListByUserID`: returns credentials in created_at order; empty list for user with no credentials
- `TestRename`: renames own credential; does not affect another user's credential with same ID
- `TestDelete_success`: removes credential, count decrements
- `TestDelete_lastCredential`: returns `ErrLastCredential`, credential is not removed
- All tests use real SQLite, `t.Parallel()`

### server handlers

- `TestHandleRenamePasskey`: valid rename, empty name rejected, wrong user's credential returns 404
- `TestHandleDeletePasskey`: valid delete, last-credential rejected, current-credential rejected, wrong user's credential returns 404
- `TestHandleSettings_passkeys`: settings page includes credential list in template data

### AAGUID lookup

- Table-driven test: known AAGUIDs return expected names; unknown AAGUID returns empty string

---

## Out of Scope

- Per-AAGUID icon selection (future PR)
- Last-used timestamp tracking
- Email-based add-passkey fallback (future PR)
- Admin managing other users' passkeys (already exists on `/users/{id}`)
