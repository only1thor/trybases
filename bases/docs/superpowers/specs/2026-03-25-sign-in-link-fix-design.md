# Sign-In Link Fix Design

## Problem

The "Generate sign-in link" button on the user edit page (`POST /users/{id}/invite`) generates a new-user invite token — one with `UserID = ""`. When the admin shares this link with a user who has lost their passkey, the register page treats it as a new account creation flow, prompting for username and email instead of adding a passkey to the existing account.

## Root Cause

`handleUserInvite` calls `inviteStore.Generate` (which sets `UserID = ""`), rather than `inviteStore.GenerateForUser` with the target user's ID.

## Design

### 1. Fix the invite handler

`handleUserInvite` reads `userID` from `r.PathValue("id")` and calls `inviteStore.GenerateForUser(ctx, inviteTTL, userID)` instead of `inviteStore.Generate(ctx, inviteTTL)`.

No other changes to the handler. The generated URL remains `https://auth.{domain}/register?token=...`.

### 2. Update register page wording for the existing-user path

The `NewUser = false` branch of `register.html` currently says:

- Page title: `set up passkey`
- Eyebrow: `Set up passkey for`
- Button label: `Set up passkey`
- Button hint: `Touch ID · Face ID · hardware key`

Change to:

- Page title: `new passkey`
- Eyebrow: `New passkey for`
- Button label: `Add new passkey`
- Button hint: unchanged

The `NewUser = true` branch (new account creation) is unchanged.

### 3. What does not change

- `postRegister` existing-user path is correct and unchanged — it looks up the user by `inv.UserID`, skips account creation, and adds the credential to the existing user.
- No new routes, templates, or data model changes.
- The `NewUser = true` flow (setup and future new-user invites) is unchanged.

## Files Affected

| File | Change |
|------|--------|
| `internal/server/server.go` | `handleUserInvite`: use `GenerateForUser` with user ID from path |
| `internal/authui/templates/register.html` | Update `NewUser = false` wording |

## Tests

- `TestUserInvite_TokenLinkedToUser` — `POST /users/{id}/invite` generates a token whose `UserID` matches the path `{id}`
- `TestUserInvite_URLContainsToken` — `POST /users/{id}/invite` returns a response containing an `https://auth.{domain}/register?token=` URL
- Register template wording is verified visually; no new template tests needed.
