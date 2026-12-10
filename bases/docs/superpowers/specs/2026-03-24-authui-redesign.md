# Auth UI Redesign — Design Spec

**Date:** 2026-03-24
**Status:** Approved

## Overview

Replace the plain-HTML login and register templates in `internal/authui` with the polished design-system versions. The new UI uses the full bases design system (CSS variables, typography, animations) and shows the authenticated service name prominently.

## Goals

- Replace `internal/authui/templates/login.html` and `register.html` with the design-system versions adapted for Go templates and live WebAuthn JS.
- Show the service name on the login page (resolved from the OIDC auth request) and on the register page (leftmost label of `h.domain`, e.g. `"bases"` from `"bases.fismen.no"`).
- Bring `internal/authui/static/style.css` up to the design system standard.
- Add `internal/authui/static/theme.js` so the no-flash theme and toggle button work on the auth subdomain.

## Out of scope

- Changing any POST handler logic (`postLogin`, `postRegister`, `postClientError`).
- Persisting theme preference for unauthenticated users.
- Any other auth flows (password reset, MFA, etc.).

---

## Interface change — OIDCCompleter

`OIDCCompleter` in `authui.go` gains one method. The updated interface:

```go
type OIDCCompleter interface {
    CompleteLogin(ctx context.Context, authRequestID, userID string) error
    GetServiceName(ctx context.Context, authRequestID string) (string, error)
}
```

`getLogin` calls `GetServiceName` after `BeginLogin` and after `http.SetCookie` (i.e., between the cookie write and template rendering). On any error it falls back to `strings.SplitN(h.domain, ".", 2)[0]` — it does not abort or return an error response.

The domain fallback always returns the leftmost label. For a bare hostname (no dots), `strings.SplitN` returns a single-element slice so `[0]` is the full hostname — no special-casing needed.

`getRegister` always uses the domain fallback directly (register is not OIDC-driven).

### Provider.GetServiceName implementation

Following the `CompleteLogin`/`completeLogin` delegation pattern, `Provider.GetServiceName` delegates to a private `stor.getServiceName(ctx, authRequestID)` method on `*storage`. `Provider.GetServiceName` is a thin wrapper (matching `Provider.CompleteLogin` → `p.stor.completeLogin`).

`stor.getServiceName`:

1. RLock `stor.mu`; look up `stor.authRequests[authRequestID]` (passing `authRequestID`, which is the `?id=` query parameter from the login request); unlock. If not found, return `ErrAuthRequestNotFound` (already declared in `provider.go` line 18).
2. Get `clientID` from the auth request.
3. If `clientID == stor.client.id` (the management client — the bases admin UI itself), return a new package-level sentinel `var ErrManagementClient = errors.New("oidcprovider: management client has no service name")` declared in `provider.go`. This triggers the domain fallback in the handler (the management UI correctly shows the domain name as service name).
4. If `stor.clientLookup == nil` (no OIDC clients configured), return a new package-level sentinel `var ErrClientLookupNotConfigured = errors.New("oidcprovider: no client lookup configured")` declared in `provider.go`. Required by `err113` — do not use inline `errors.New`. Triggers domain fallback in handler.
5. Call `stor.clientLookup.GetByClientID(ctx, clientID)` and return `creds.ServiceName`.

To support step 5, `ClientCredentials` in `client_lookup.go` gains a `ServiceName string` field. The existing struct literal returned by `oidcClientStoreAdapter.GetByClientID` must be updated to add `ServiceName: c.ServiceName` (the `authstore.OIDCClient.ServiceName` field already exists).

---

## Template data

### Login

```go
struct {
    OptionsJSON    template.JS
    AuthRequestID  string
    ServiceName    string  // NEW
}
```

### Register

```go
struct {
    OptionsJSON  template.JS
    LoginURL     string
    NewUser      bool
    ServiceName  string  // NEW — leftmost domain label
}
```

---

## Static assets

### style.css

`internal/authui/static/style.css` is replaced entirely with:

1. The full design system CSS (content of `~/bases/design-system/bases.css`) — provides CSS variables, typography, form components, brand mark, dividers, buttons.
2. An appended `/* ── Auth ── */` section containing the auth-specific styles extracted from the inline `<style>` blocks in `~/bases/design-system/login.html` and `~/bases/design-system/register.html`. The two files share nearly all auth CSS; they are merged into one section covering: splash layout, grid background, `.splash-card`, `.splash-brand`, `.splash-eyebrow`, `.splash-name`, `.btn-passkey` (all states: default, hover, waiting, success), `.passkey-icon`, `.passkey-spinner`, `.passkey-arrow`, `.auth-error`, `.btn-retry`, `.invite-badge`, `.register-form`, `.form-section-label`, `.passkey-setup-area`, departure/entrance animations.

### theme.js

`internal/authui/static/theme.js` is added as a copy of `internal/server/static/theme.js`. The authui package uses `//go:embed static` (whole directory), so the new file is picked up automatically — no embed directive change is needed. This powers:
- The no-flash theme application (via the inline snippet in `<head>`)
- The `[data-theme-toggle]` button in the top-right corner

Auth pages do not set `data-theme-pref` on `<html>` (no user session available), so they follow OS preference by default.

**Sync note:** `internal/authui/static/theme.js` is a manual copy of `internal/server/static/theme.js`. When `theme.js` changes in the server package, it must be copied to authui as well. No build-time automation is required — changes to `theme.js` are infrequent.

---

## Templates

Both templates:
- Drop inline `<style>` blocks (styles are in `style.css`)
- Load Google Fonts from `<head>`
- Include the no-flash inline snippet in `<head>`
- Link `/static/style.css` and `/static/theme.js`
- Show the theme toggle button (top-right, `data-theme-toggle`)
- Have `{{ .ServiceName }}` in `.splash-eyebrow` and `<h1 class="splash-name">`
- Include a `<noscript>` block inside `.splash-card` that shows a plain message ("JavaScript is required to sign in with a passkey."). The passkey flow uses `navigator.credentials`, which is a browser JS API with no HTML form equivalent — a `<noscript>` message is the correct no-JS fallback here.

### login.html

The passkey button is click-triggered (not auto-run on page load).

JS flow:
1. User clicks the button → `showWaiting()` → `navigator.credentials.get(options)`.
2. Success → `fetch('/login', { method: 'POST', redirect: 'manual', ... })`. `postLogin` returns 303; `fetch` with `redirect: 'manual'` receives it as `res.type === 'opaqueredirect'`. On `opaqueredirect` (or `res.ok`): `showSuccess()` → departure animation → `window.location.href = '/authorize/callback?id=' + authRequestID`.
3. **Browser error** (DOMException, user cancelled, hardware timeout — thrown before `POST /login` is called): the session cookie is still valid. Report to `POST /client-error`, then `showError(message)`. Retry button reruns `navigator.credentials.get(options)` with the same options — no new server round-trip needed.
4. **Server error** (POST `/login` returned a non-redirect error response): `RealCeremony.FinishLogin` calls `loadAndDeleteSession` (`sync.Map.LoadAndDelete`) unconditionally at the start of the call, consuming the session whether authentication succeeds or fails. The session is therefore gone after any `POST /login` call. Retry must reload the page (`window.location.reload()`) to get a fresh session from `GET /login`.

The JS distinguishes these cases: a thrown exception from `navigator.credentials.get` is a browser error; a non-opaqueredirect, non-ok fetch response is a server error. **Structural requirement:** the server-error branch (step 4) must be handled inline with an `if` check on the fetch response — it must NOT be routed through `throw/catch`. The existing `login.html` does `else { throw new Error((await res.text()) || 'Login failed') }` after the fetch check, routing server errors into the same catch block as browser errors; the new template removes this pattern and replaces it with an inline `showError(msg); return;` call that triggers `window.location.reload()` on retry. The `catch` block handles browser errors (navigator.credentials.get failures) only.

### register.html

Driven by `{{ .NewUser }}`:

**New user (`NewUser = true`):**
- Invite badge (`<div class="invite-badge">`) is shown.
- Username and email inputs are rendered.
- The passkey button is `type="submit"` on the form.
- JS: on submit, validate that both fields are non-empty, call `showWaiting()`, run `navigator.credentials.create(options)`, POST to `/register`.
- Server errors (e.g. `"username already taken"`) are shown via `showError(msg)` with a retry button.

**Existing user / passkey setup (`NewUser = false`):**
- No invite badge.
- No form — the passkey button is rendered standalone.
- JS: ceremony is auto-triggered on page load after a short delay (matching current behaviour).
- On failure, `showError(msg)` is shown with a retry button that re-triggers the ceremony.

Both modes share the same `showWaiting()`, `showError()`, `showSuccess()` helpers and the same departure animation (success → green glow → card slides up and fades, then redirect to `loginURL`).

---

## Testing

Tests in `internal/authui/`:

**Interface mock** (`helpers_test.go`):
- `fakeCeremony` (already present) is unchanged.
- `fakeOIDCCompleter` gains a `getServiceNameErr error` field and a `GetServiceName(ctx context.Context, authRequestID string) (string, error)` method. When `getServiceNameErr` is nil it returns `"testservice"`; otherwise it returns `"", getServiceNameErr`.

**New GET handler tests:**
- `TestGetLogin_ServiceName` — renders login page; asserts `"testservice"` appears in the HTML body.
- `TestGetLogin_ServiceName_Fallback` — uses `newTestEnv` (domain `"bases.test"`); sets `fakeOIDCCompleter.getServiceNameErr` to `errCeremonyFailed` (the existing sentinel already declared in `helpers_test.go`); asserts `"bases"` (leftmost label of `"bases.test"`) appears in the HTML body instead of `"testservice"`.
- `TestGetRegister_NewUser_ServiceName` — renders register page with `NewUser=true`; asserts service name, invite badge present, username/email inputs present.
- `TestGetRegister_ExistingUser_ServiceName` — renders register page with `NewUser=false`; asserts service name, invite badge absent, form absent.

**Existing POST handler tests** (`login_test.go`, `register_test.go`) — unchanged; POST handlers are not modified.
