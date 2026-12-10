# WebAuthn Diagnostic Logging

**Date:** 2026-03-29
**Status:** Draft

## Problem

Users (mostly on Linux) experience intermittent failures during both registration and login WebAuthn ceremonies. They see generic messages like "authentication failed" or "registration failed". Server logs show only `authui: FinishLogin: authui: session not found or expired` with no way to distinguish between:

- Session key never existed in the map (process restart, cookie not sent back)
- Session was already consumed by a prior attempt (double-submit)
- Session genuinely expired (TTL exceeded)
- go-webauthn verification failed (bad signature, origin mismatch, etc.)

The working vonheim implementation uses structured `slog` logging with detailed error context. Bases uses `log.Printf` with generic messages that collapse multiple failure modes into one line.

## Context: Key Differences From Vonheim

For reference, the full comparison of the two webauthn implementations:

| Aspect | Bases | Vonheim |
|--------|-------|---------|
| Session TTL | 2 minutes | 5 minutes |
| Logging | `log.Printf` generic | Structured `slog` with operation+error |
| go-webauthn version | v0.16.1 | v0.15.0 |
| Login finish API | `FinishDiscoverableLogin` (synthetic request) | `FinishPasskeyLogin` (real request) |
| UserVerification | Not set (library default) | Explicitly `Preferred` |
| AuthenticatorSelection | Per-call on registration only | In global config |
| Ceremony cookies | Single `bases-webauthn-session` | Separate per ceremony type |
| Cookie SameSite | Lax | Strict |
| Cookie Secure | Always true | Conditional on devMode |
| Cookie MaxAge | Not set (session cookie) | 300s explicit |
| CSRF on webauthn endpoints | None | Double-submit cookie |

This spec addresses logging and the UserVerification setting. The other differences are documented here for future investigation if logging reveals they matter.

## Changes

### 1. Set UserVerification to Preferred

**File:** `internal/authui/ceremony.go` — `NewRealCeremony`

Add `AuthenticatorSelection` to the webauthn config:

```go
wa, err := webauthn.New(&webauthn.Config{
    RPID:          rpID,
    RPDisplayName: rpDisplayName,
    RPOrigins:     []string{origin},
    AuthenticatorSelection: protocol.AuthenticatorSelection{
        ResidentKey:      protocol.ResidentKeyRequirementRequired,
        UserVerification: protocol.VerificationPreferred,
    },
})
```

This also moves the `ResidentKeyRequirementRequired` from the per-call `BeginRegistration` option into the global config, matching vonheim's pattern. The per-call `WithResidentKeyRequirement` option in `BeginRegistration` can then be removed.

**Why:** While functionally equivalent to the current unset default in go-webauthn v0.16.1, explicitly setting `Preferred` is defensive — it protects against future library version changes and makes the intent clear in the code.

### 2. Split Session Errors Into Distinct Cases

**File:** `internal/authui/ceremony.go`

Replace the single `ErrSessionNotFound` with three distinct sentinel errors:

```go
var (
    ErrSessionNotFound  = errors.New("authui: session key not found in store")
    ErrSessionExpired   = errors.New("authui: session expired")
    ErrSessionInvalid   = errors.New("authui: invalid session entry type")
)
```

Update `loadAndDeleteSession` to return the appropriate error:

```go
func (c *RealCeremony) loadAndDeleteSession(key string) (*sessionEntry, error) {
    val, ok := c.sessions.LoadAndDelete(key)
    if !ok {
        return nil, ErrSessionNotFound
    }
    entry, ok := val.(*sessionEntry)
    if !ok {
        return nil, ErrSessionInvalid
    }
    if time.Now().After(entry.expiresAt) {
        return nil, ErrSessionExpired
    }
    return entry, nil
}
```

### 3. Add Structured Logging to Ceremony Layer

**File:** `internal/authui/ceremony.go`

Add a `*log.Logger` to `RealCeremony` (bases uses `log.Printf` throughout — no `slog`). Log at each step:

**BeginLogin:**
```
authui: BeginLogin: session created (key=<first8chars>...)
```

**FinishLogin:**
```
authui: FinishLogin: starting (key=<first8chars>...)
authui: FinishLogin: session loaded
authui: FinishLogin: credential lookup (rawID=<hex>)
authui: FinishLogin: user resolved (userID=<id>)
authui: FinishLogin: success (userID=<id>, credID=<hex>)
```

On failure:
```
authui: FinishLogin: session error (key=<first8chars>...): session key not found in store
authui: FinishLogin: credential lookup failed: <wrapped error>
authui: FinishLogin: webauthn verification failed: <go-webauthn error detail>
```

**BeginRegistration:**
```
authui: BeginRegistration: session created (key=<first8chars>..., userID=<id>)
```

**FinishRegistration:**
```
authui: FinishRegistration: starting (key=<first8chars>...)
authui: FinishRegistration: session loaded (userID=<id>)
authui: FinishRegistration: success (userID=<id>, credID=<hex>)
```

On failure:
```
authui: FinishRegistration: session error (key=<first8chars>...): session expired
authui: FinishRegistration: webauthn verification failed: <go-webauthn error detail>
```

**Key principle:** Always log the truncated session key so begin/finish pairs can be correlated. Always log the full go-webauthn error — these contain the actual verification failure reason (origin mismatch, bad signature, sign count regression, etc.) that is currently lost behind `fmt.Errorf` wrapping.

### 4. Add Structured Logging to HTTP Handlers

**File:** `internal/authui/authui.go`

Improve the handler-level logging to capture the full context at each failure point:

**postLogin failures:**
- Missing cookie: `authui: postLogin: no session cookie present`
- Decode error: `authui: postLogin: body decode error: <err>`
- FinishLogin error: `authui: postLogin: FinishLogin failed: <err>` (already exists, but now the underlying error is more specific)
- Credential not found after successful ceremony: `authui: postLogin: credential vanished after login (credID=<hex>)`
- CompleteLogin error: `authui: postLogin: OIDC CompleteLogin failed (authRequestID=<id>): <err>`

**postRegister failures:**
- Cookie parsing error: `authui: postRegister: invalid session cookie format`
- Invite re-validation error: `authui: postRegister: invite invalid on finish (token=<first8chars>...)`
- FinishRegistration error: `authui: postRegister: FinishRegistration failed: <err>`
- User insert error: `authui: postRegister: user insert failed: <err>`
- Credential insert error: `authui: postRegister: credential insert failed: <err>`

### 5. Enhance Client Error Reporting

**File:** `internal/authui/templates/login.html`, `internal/authui/templates/register.html`

Add more context to the `/client-error` POST payload from JavaScript:

```javascript
fetch('/client-error', {
    method:  'POST',
    headers: {'Content-Type': 'application/json'},
    body:    JSON.stringify({
        context: 'login',
        message: String(e),
        name:    e.name || '',
        ua:      navigator.userAgent,
    }),
});
```

**File:** `internal/authui/authui.go` — `postClientError`

Log the extra fields:

```
authui: client error [login] name="NotAllowedError" msg="..." ua="Mozilla/5.0 ..."
```

The `name` field is critical — `NotAllowedError` means user cancelled or no credential found, `SecurityError` means origin/RP mismatch, `InvalidStateError` means credential already registered, etc.

## Files Changed

| File | Change |
|------|--------|
| `internal/authui/ceremony.go` | Add UserVerification config, split session errors, add logging |
| `internal/authui/authui.go` | Improve handler error logging, enhance client-error handler |
| `internal/authui/templates/login.html` | Add `name` and `ua` to client-error payload |
| `internal/authui/templates/register.html` | Add `name` and `ua` to client-error payload |
| `internal/authui/ceremony_test.go` | Update for new error types |
| `internal/authui/helpers_test.go` | Update if test helpers reference old errors |

## Out of Scope

- Changing the synthetic request pattern in `FinishDiscoverableLogin` (investigate after logging deployed)
- Changing session TTL (not believed to be the primary issue)
- Adding CSRF to webauthn endpoints
- Changing cookie SameSite/MaxAge behavior
- Switching from `log.Printf` to `slog` project-wide
