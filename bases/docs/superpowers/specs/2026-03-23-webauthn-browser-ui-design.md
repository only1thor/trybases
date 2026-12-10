# WebAuthn Browser UI Design

## Goal

Add HTML+JavaScript pages to the `authui` package so that the login and register endpoints serve usable browser pages instead of raw JSON.

## Background

`internal/authui` currently has API-only handlers. `GET /login` and `GET /register` return raw WebAuthn ceremony options JSON. Browsers visiting these URLs see JSON, not a UI. This spec adds the browser-facing layer.

## Architecture

Option A: embed ceremony options in the rendered HTML template. The server begins the WebAuthn ceremony, embeds the resulting options JSON as a JS variable in the page, and sets the session cookie — all in a single response. The page JS drives the ceremony without any extra round trips.

## Tech Stack

- Go templates (`//go:embed`) for HTML
- Vanilla JavaScript (no framework)
- Shared CSS (copy of management server's `style.css`, served by authui at `/static/style.css`)

## File Structure

```
internal/authui/
  embed.go          — //go:embed directives for templates and static
  templates/
    login.html
    register.html
  static/
    style.css       — copy of internal/server/static/style.css
```

## Request Flows

### Login

1. OIDC provider redirects browser to `GET /login?id=<authRequestID>`
2. Handler validates `id`, calls `BeginLogin`, sets `bases-webauthn-session` cookie
3. Renders `login.html` with `OptionsJSON` and `AuthRequestID` as template variables
4. Page JS auto-calls `navigator.credentials.get(options)` on load
5. On success, JS POSTs `{ authRequestID, credential }` to `POST /login`
6. Server completes OIDC flow, redirects to `/authorize/callback?id=<authRequestID>`
7. On failure, JS displays an inline error message without reloading

### Register

1. Admin sends user an invite URL: `https://auth.<domain>/register?token=<inviteToken>`
2. `GET /register?token=<inviteToken>` validates invite, calls `BeginRegistration`, sets session cookie (format `sessionKey|token` as before)
3. Renders `register.html` with `OptionsJSON` embedded as a JS variable
4. Page shows username + email form
5. On form submit, JS calls `navigator.credentials.create(options)`, then POSTs `{ username, email, credential }` to `POST /register`
6. Server creates user, inserts credential, marks invite used
7. Redirects to `https://<domain>/auth/login` to start a fresh OIDC login

**Note on OIDC flow:** Registration is intentionally standalone — no active OIDC auth request is involved. After registering, the user starts a fresh login. This means `postRegister` does not call `CompleteLogin`. The invite URL contains only `?token=...`; there is no `authRequestID` at registration time.

8. On failure, JS displays an inline error message without reloading

## Template Data Types

`OptionsJSON` must be typed as `template.JS` (not `string`) in template data structs. This prevents `html/template` from HTML-escaping the JSON (which would corrupt characters like `<`, `>`, `&`).

```go
// login page
struct {
    OptionsJSON    template.JS
    AuthRequestID  string
}

// register page
struct {
    OptionsJSON template.JS
}
```

The invite token is not needed in the template data — it is already stored in the session cookie by `getRegister` and is retrieved by `postRegister` from the cookie.

## Handler Changes

### `GET /login`

Logic unchanged. Response changes from `Content-Type: application/json` + raw JSON body to rendered `login.html`.

### `POST /login`

Unchanged. Still calls `h.oidc.CompleteLogin` and redirects to `/authorize/callback?id=<authRequestID>`.

### `GET /register`

Logic unchanged. Response changes from `Content-Type: application/json` + raw JSON body to rendered `register.html`.

### `POST /register`

- Remove `authRequestID` field from request JSON body
- Remove `CompleteLogin` call (registration is standalone; no OIDC flow is active)
- After creating user + credential and marking invite used, redirect to `https://<domain>/auth/login`
- The domain comes from `h.domain` (new field on `handler`, set from the `domain` argument to `New()`)

## Signature Changes

### `authui.New()`

Old:
```go
func New(ceremony Ceremony, oidc OIDCCompleter, users *authstore.UserStore, creds *authstore.CredentialStore, invites *authstore.InviteStore) http.Handler
```

New (add `domain string` after `oidc`; keep `oidc OIDCCompleter` since `postLogin` still uses it):
```go
func New(ceremony Ceremony, oidc OIDCCompleter, domain string, users *authstore.UserStore, creds *authstore.CredentialStore, invites *authstore.InviteStore) http.Handler
```

### `server.go` call site

```go
auiHandler := authui.New(ceremony, provider, s.cfg.Domain, userStore, credStore, inviteStore)
```

`provider` remains as the `OIDCCompleter` argument. `s.cfg.Domain` is passed for `domain`.

### `server.go` authMux route registration

Add a `/static/` route so the static file handler inside `auiHandler` is reachable:

```go
authMux.Handle("GET /login", auiHandler)
authMux.Handle("POST /login", auiHandler)
authMux.Handle("GET /register", auiHandler)
authMux.Handle("POST /register", auiHandler)
authMux.Handle("GET /static/", auiHandler)   // add this
authMux.Handle("/", provider.Handler())
```

## Static File Serving

Inside `New()`, register a static file handler on the authui mux:

```go
staticSub, _ := fs.Sub(staticFS, "static")
mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticSub))))
```

This mirrors the pattern used in the management server.

## Template Error Handling

If template execution fails, return HTTP 500 using `http.Error(w, "internal error", http.StatusInternalServerError)`.

## Error Handling (Browser)

Both pages include a hidden `<p id="error">` element. JS populates it on:
- WebAuthn API errors (e.g. user cancelled, no credential found)
- Non-2xx responses from POST endpoints

No page reload on error.

## Testing

### Updated existing tests

- `TestGetLogin_RendersChallenge`: change body assertion from checking raw base64 JSON bytes to checking response body contains `navigator.credentials.get`; assert `Content-Type` is `text/html`
- `TestGetRegister_RendersForm` (or equivalent): add assertion that response body contains `navigator.credentials.create` and `Content-Type` is `text/html`
- All existing `postRegister` tests that send `authRequestID` or assert `CompleteLogin` was called must be deleted and replaced (see new tests below)
- `helpers_test.go` `newTestEnv` / `authui.New` call must be updated to pass domain `"bases.test"` in the new parameter position

### New / replacement tests

- `GET /register?token=<valid>` returns `200 text/html` containing `navigator.credentials.create`
- `GET /register` with missing token returns `400`
- `GET /register` with invalid/expired token returns `400`
- `POST /register` with valid submission: does NOT call `CompleteLogin`; redirects to `https://bases.test/auth/login`
- `POST /register` with already-used invite token returns error
- `GET /static/style.css` returns `200` with `Content-Type: text/css`
