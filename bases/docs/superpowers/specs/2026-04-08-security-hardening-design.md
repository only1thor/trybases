# Security Hardening Design

**Issue:** #39 — Security hardening: CSRF, headers, cookie flags, XSS  
**Date:** 2026-04-08

## Overview

Add defense-in-depth security layers to the bases admin interface: CSRF protection, security headers, cookie hardening, XSS fix, input validation, and shorter session duration.

## 1. CSRF Protection

Per-session token approach. A single CSRF token is generated when a session is created and stored alongside it.

### Storage

Add a `csrf_token` TEXT column to the sessions table. Generate a 32-byte random hex token at session creation time, stored with the session row.

### Middleware

New `RequireCSRF` middleware applied to all POST/DELETE routes:

- Checks `_csrf` form value OR `X-CSRF-Token` request header (header covers HTMX requests)
- Compares against the session's stored token using `subtle.ConstantTimeCompare`
- Returns 403 Forbidden on mismatch

### Template Integration

- Templates receive the CSRF token via context and render it as `<input type="hidden" name="_csrf" value="...">` in every form
- For HTMX: a `<meta name="csrf-token">` tag in `base.html`, with `hx-headers` configured globally to send `X-CSRF-Token` on every request

## 2. Cookie Flags & Session Duration

- Add `SameSite: http.SameSiteLaxMode` to both the session cookie and the OAuth state cookie in `internal/authhandler/handler.go`
- Change session expiration from 8 hours to 2 hours
- Change cookie `MaxAge` from 28800 to 7200 to match

## 3. Security Headers Middleware

A new middleware in `internal/web/middleware.go` applied at the top of the chain, covering all routes including `/stopped/{name}`. Sets on every response:

| Header | Value | Purpose |
|--------|-------|---------|
| `X-Frame-Options` | `SAMEORIGIN` | Prevent external iframing (not DENY — breaks iPad Safari WebAuthn) |
| `X-Content-Type-Options` | `nosniff` | Prevent MIME sniffing |
| `Referrer-Policy` | `strict-origin-when-cross-origin` | Limit referrer leakage |
| `Content-Security-Policy` | `default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'` | Lock down resource loading (unsafe-inline needed for auth page scripts) |

No HSTS — Caddy owns transport security.

## 4. XSS Fix

In `internal/services/templates/service-detail.html` line 184, replace the unsafe JavaScript interpolation:

```javascript
// Before (unsafe):
var serviceName = '{{ .Name }}';

// After (safe — .NameJSON is json.Marshal'd server-side):
var serviceName = {{ .NameJSON }};
```

The handler JSON-marshals the service name and passes it as a `template.JS` value, producing a properly quoted and escaped JavaScript string literal. Go's `json.Marshal` handles all special characters correctly for JS contexts.

## 5. Service Name Validation

A validation function enforcing the pattern `^[a-z0-9]([a-z0-9-]*[a-z0-9])?$` with a 63-character max length (DNS label limit, since names become Caddy subdomains).

Applied in:

- Installer handler (`/install/preview`, `/install/run`) when accepting new service names
- Services handlers when reading `r.PathValue("name")` — return 400 on invalid names
- `/stopped/{name}` route — validate even though public, to prevent abuse

## Decisions

- `/stopped/{name}` remains public and unauthenticated (intentional — it's a user-facing "service is down" page)
- Session duration is fixed at 2 hours, not configurable (WebAuthn re-auth is fast enough)
- No HSTS at the application level (Caddy handles it)
- Per-session CSRF token (not per-request) — appropriate for a low-traffic admin tool with 2-hour sessions

## Success Criteria

- [ ] CSRF token required on all POST/DELETE endpoints
- [ ] Session cookie has `SameSite=Lax`
- [ ] Security headers present on all responses
- [ ] No XSS in template JS contexts
- [ ] Service name validation rejects special characters
- [ ] `golangci-lint run ./...` passes
- [ ] All existing tests pass + new tests for security middleware
