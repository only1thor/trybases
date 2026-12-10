# Security Hardening Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add CSRF protection, security headers, cookie hardening, XSS fix, input validation, and shorter session duration to the bases admin interface.

**Architecture:** Per-session CSRF token stored in the sessions table, validated by middleware on all state-changing requests. Security headers applied via a top-level middleware wrapping the mux. Cookie flags and session duration updated in the auth handler. XSS fixed by JSON-encoding service names for JS contexts. Service name validation at handler boundaries.

**Tech Stack:** Go stdlib, crypto/rand, encoding/json, html/template

---

### File Map

| File | Action | Responsibility |
|------|--------|----------------|
| `internal/db/db.go` | Modify | Add migration 14: `csrf_token` column on sessions |
| `internal/db/session.go` | Modify | Add `CSRFToken` field to Session struct, update Create/Get queries |
| `internal/db/session_test.go` | Modify | Test CSRF token round-trip |
| `internal/auth/session.go` | Modify | Add `NewCSRFToken()` function |
| `internal/auth/session_test.go` | Modify | Test `NewCSRFToken()` |
| `internal/auth/csrf.go` | Create | `RequireCSRF` middleware |
| `internal/auth/csrf_test.go` | Create | Tests for CSRF middleware |
| `internal/web/middleware.go` | Modify | Wire CSRF into `Wrap`/`WrapAdmin`, add `SecurityHeaders` middleware |
| `internal/web/middleware_test.go` | Create | Test security headers middleware |
| `internal/web/web.go` | Modify | Add `CSRFToken` to `BasePage`, populate in `NewBasePage` |
| `internal/web/templates/base.html` | Modify | Add CSRF meta tag, configure HTMX headers |
| `internal/authhandler/handler.go` | Modify | Generate CSRF token at session creation, add SameSite, reduce duration |
| `internal/authhandler/handler_test.go` | Modify | Verify SameSite, MaxAge, CSRF token creation |
| `internal/services/handler.go` | Modify | JSON-encode Name for JS context, validate service names |
| `internal/services/templates/service-detail.html` | Modify | Use `.NameJSON` instead of raw `.Name` in JS |
| `internal/services/templates/service-controls.html` | Modify | Add CSRF hidden input to forms |
| `internal/services/templates/service-detail-confirm.html` | Modify | Add CSRF hidden input to form |
| `internal/services/handler_test.go` | Create or modify | Test name validation rejection |
| `internal/services/validate.go` | Create | `ValidateServiceName()` function |
| `internal/services/validate_test.go` | Create | Tests for name validation |
| `internal/users/templates/users.html` | Modify | Add CSRF hidden input to forms |
| `internal/users/templates/user-edit.html` | Modify | Add CSRF hidden input to forms |
| `internal/settings/templates/settings.html` | Modify | Add CSRF hidden input to forms |
| `internal/settings/templates/passkey-item.html` | Modify | Add CSRF hidden input to forms |
| `internal/settings/templates/passkey-item-edit.html` | Modify | Add CSRF hidden input to form |
| `internal/installer/templates/install.html` | Modify | Add CSRF hidden input to form |
| `internal/server/server.go` | Modify | Wrap mux with `SecurityHeaders` |

---

### Task 1: Add CSRF token to session storage

**Files:**
- Modify: `internal/db/db.go:124-126` (migrations slice)
- Modify: `internal/db/session.go:16-24` (Session struct), `27-42` (CreateSession), `45-67` (GetSession)
- Modify: `internal/db/session_test.go`

- [ ] **Step 1: Add CSRFToken field to Session struct**

In `internal/db/session.go`, add the field after `CredentialID`:

```go
type Session struct {
	ID           string
	UserID       string
	Username     string
	Groups       []string
	CredentialID string
	CSRFToken    string
	CreatedAt    time.Time
	ExpiresAt    time.Time
}
```

- [ ] **Step 2: Add migration 14**

In `internal/db/db.go`, add after the migration 13 entry (line 125):

```go
// Migration 14: per-session CSRF token for form protection.
`ALTER TABLE sessions ADD COLUMN csrf_token TEXT NOT NULL DEFAULT ''`,
```

- [ ] **Step 3: Update CreateSession to persist CSRFToken**

In `internal/db/session.go`, update the INSERT statement:

```go
func CreateSession(ctx context.Context, db *sql.DB, s Session) error {
	groups, err := json.Marshal(s.Groups)
	if err != nil {
		return fmt.Errorf("db: marshalling groups: %w", err)
	}
	_, err = db.ExecContext(ctx,
		`INSERT INTO sessions (id, user_id, username, groups, credential_id, csrf_token, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.UserID, s.Username, string(groups), s.CredentialID, s.CSRFToken,
		s.CreatedAt.UTC().Unix(), s.ExpiresAt.UTC().Unix(),
	)
	if err != nil {
		return fmt.Errorf("db: creating session: %w", err)
	}
	return nil
}
```

- [ ] **Step 4: Update GetSession to read CSRFToken**

In `internal/db/session.go`, update the SELECT and Scan:

```go
func GetSession(ctx context.Context, db *sql.DB, id string) (Session, error) {
	var s Session
	var groupsJSON string
	var createdUnix, expiresUnix int64

	err := db.QueryRowContext(ctx,
		`SELECT id, user_id, username, groups, credential_id, csrf_token, created_at, expires_at
		 FROM sessions WHERE id = ?`, id,
	).Scan(&s.ID, &s.UserID, &s.Username, &groupsJSON, &s.CredentialID, &s.CSRFToken, &createdUnix, &expiresUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrSessionNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("db: getting session: %w", err)
	}

	if err := json.Unmarshal([]byte(groupsJSON), &s.Groups); err != nil {
		return Session{}, fmt.Errorf("db: unmarshalling groups: %w", err)
	}
	s.CreatedAt = time.Unix(createdUnix, 0).UTC()
	s.ExpiresAt = time.Unix(expiresUnix, 0).UTC()
	return s, nil
}
```

- [ ] **Step 5: Write test for CSRF token round-trip**

In `internal/db/session_test.go`, add a new test after the existing ones:

```go
func TestSession_CSRFToken_RoundTrip(t *testing.T) {
	t.Parallel()
	db := testDB(t)

	sess := Session{
		ID:        "csrf-round-trip",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"g1"},
		CSRFToken: "abc123tokenvalue",
		CreatedAt: time.Now().UTC().Truncate(time.Second),
		ExpiresAt: time.Now().UTC().Add(2 * time.Hour).Truncate(time.Second),
	}
	if err := CreateSession(context.Background(), db, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	got, err := GetSession(context.Background(), db, sess.ID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if got.CSRFToken != "abc123tokenvalue" {
		t.Errorf("CSRFToken = %q, want %q", got.CSRFToken, "abc123tokenvalue")
	}
}
```

- [ ] **Step 6: Run tests**

Run: `go test ./internal/db/...`
Expected: All PASS including new test

- [ ] **Step 7: Commit**

```bash
git add internal/db/db.go internal/db/session.go internal/db/session_test.go
git commit -m "feat: add csrf_token column to sessions table"
```

---

### Task 2: Add NewCSRFToken generator

**Files:**
- Modify: `internal/auth/session.go`
- Modify: `internal/auth/session_test.go`

- [ ] **Step 1: Write test for NewCSRFToken**

In `internal/auth/session_test.go`, add:

```go
func TestNewCSRFToken(t *testing.T) {
	t.Parallel()

	token, err := NewCSRFToken()
	if err != nil {
		t.Fatalf("NewCSRFToken() error: %v", err)
	}
	if len(token) != 64 {
		t.Errorf("token length = %d, want 64", len(token))
	}

	// Verify uniqueness (not deterministic).
	token2, err := NewCSRFToken()
	if err != nil {
		t.Fatalf("NewCSRFToken() second call error: %v", err)
	}
	if token == token2 {
		t.Error("two calls returned identical tokens")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/auth/ -run TestNewCSRFToken -v`
Expected: FAIL — `NewCSRFToken` undefined

- [ ] **Step 3: Implement NewCSRFToken**

In `internal/auth/session.go`, add after `NewStateToken`:

```go
// NewCSRFToken generates a 32-byte random hex string for CSRF protection.
func NewCSRFToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", ErrSessionIDGen
	}
	return hex.EncodeToString(b), nil
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/auth/ -v`
Expected: All PASS

- [ ] **Step 5: Commit**

```bash
git add internal/auth/session.go internal/auth/session_test.go
git commit -m "feat: add NewCSRFToken generator"
```

---

### Task 3: CSRF validation middleware

**Files:**
- Create: `internal/auth/csrf.go`
- Create: `internal/auth/csrf_test.go`

- [ ] **Step 1: Write tests for RequireCSRF**

Create `internal/auth/csrf_test.go`:

```go
package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"bases/internal/auth"
	"bases/internal/db"
)

func TestRequireCSRF_ValidFormToken(t *testing.T) {
	t.Parallel()

	called := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})

	handler := auth.RequireCSRF(next)

	sess := db.Session{CSRFToken: "valid-token"}
	ctx := auth.WithSession(context.Background(), sess)

	form := url.Values{"_csrf": {"valid-token"}}
	req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if !called {
		t.Error("next handler was not called")
	}
}

func TestRequireCSRF_ValidHeader(t *testing.T) {
	t.Parallel()

	called := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})

	handler := auth.RequireCSRF(next)

	sess := db.Session{CSRFToken: "valid-token"}
	ctx := auth.WithSession(context.Background(), sess)

	req := httptest.NewRequest(http.MethodPost, "/test", nil)
	req.Header.Set("X-CSRF-Token", "valid-token")
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if !called {
		t.Error("next handler was not called")
	}
}

func TestRequireCSRF_InvalidToken(t *testing.T) {
	t.Parallel()

	called := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})

	handler := auth.RequireCSRF(next)

	sess := db.Session{CSRFToken: "valid-token"}
	ctx := auth.WithSession(context.Background(), sess)

	form := url.Values{"_csrf": {"wrong-token"}}
	req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if called {
		t.Error("next handler was called with invalid token")
	}
	if rr.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rr.Code)
	}
}

func TestRequireCSRF_MissingToken(t *testing.T) {
	t.Parallel()

	called := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})

	handler := auth.RequireCSRF(next)

	sess := db.Session{CSRFToken: "valid-token"}
	ctx := auth.WithSession(context.Background(), sess)

	req := httptest.NewRequest(http.MethodPost, "/test", nil)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if called {
		t.Error("next handler was called with missing token")
	}
	if rr.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rr.Code)
	}
}

func TestRequireCSRF_NoSession(t *testing.T) {
	t.Parallel()

	called := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})

	handler := auth.RequireCSRF(next)

	req := httptest.NewRequest(http.MethodPost, "/test", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if called {
		t.Error("next handler was called without session")
	}
	if rr.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rr.Code)
	}
}

func TestRequireCSRF_GETPassesThrough(t *testing.T) {
	t.Parallel()

	called := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})

	handler := auth.RequireCSRF(next)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if !called {
		t.Error("GET request was blocked")
	}
}
```

- [ ] **Step 2: Add WithSession helper to auth package**

The tests need a `WithSession` function to inject a session into context. In `internal/auth/middleware.go`, add:

```go
// WithSession returns a new context with the given session attached.
// Exported for use in tests.
func WithSession(ctx context.Context, s db.Session) context.Context {
	return context.WithValue(ctx, contextKey{}, s)
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `go test ./internal/auth/ -run TestRequireCSRF -v`
Expected: FAIL — `RequireCSRF` undefined

- [ ] **Step 4: Implement RequireCSRF**

Create `internal/auth/csrf.go`:

```go
package auth

import (
	"crypto/subtle"
	"net/http"
)

// RequireCSRF validates a CSRF token on POST, PUT, PATCH, and DELETE requests.
// The token is read from the _csrf form field or the X-CSRF-Token header and
// compared against the token stored in the session context.
// GET, HEAD, and OPTIONS requests pass through without validation.
func RequireCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}

		sess, ok := SessionFromContext(r.Context())
		if !ok || sess.CSRFToken == "" {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		token := r.Header.Get("X-CSRF-Token")
		if token == "" {
			// For non-JS form submissions. ParseForm is safe to call
			// before handlers — subsequent FormValue calls reuse the
			// parsed result. Body size is bounded by MaxBytesReader
			// in the handler, but authenticated-only reach here.
			token = r.FormValue("_csrf")
		}

		if subtle.ConstantTimeCompare([]byte(token), []byte(sess.CSRFToken)) != 1 {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}
```

- [ ] **Step 5: Run tests**

Run: `go test ./internal/auth/ -v`
Expected: All PASS

- [ ] **Step 6: Commit**

```bash
git add internal/auth/csrf.go internal/auth/csrf_test.go internal/auth/middleware.go
git commit -m "feat: add RequireCSRF middleware"
```

---

### Task 4: Wire CSRF into Wrap/WrapAdmin and add security headers

**Files:**
- Modify: `internal/web/middleware.go`
- Create: `internal/web/middleware_test.go`
- Modify: `internal/server/server.go`

- [ ] **Step 1: Write test for SecurityHeaders middleware**

Create `internal/web/middleware_test.go`:

```go
package web_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"bases/internal/web"
)

func TestSecurityHeaders(t *testing.T) {
	t.Parallel()

	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := web.SecurityHeaders(inner)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	tests := []struct {
		header string
		want   string
	}{
		{"X-Frame-Options", "DENY"},
		{"X-Content-Type-Options", "nosniff"},
		{"Referrer-Policy", "strict-origin-when-cross-origin"},
		{"Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'"},
	}

	for _, tc := range tests {
		t.Run(tc.header, func(t *testing.T) {
			t.Parallel()
			got := rr.Header().Get(tc.header)
			if got != tc.want {
				t.Errorf("%s = %q, want %q", tc.header, got, tc.want)
			}
		})
	}
}

func TestSecurityHeaders_NoHSTS(t *testing.T) {
	t.Parallel()

	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := web.SecurityHeaders(inner)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if got := rr.Header().Get("Strict-Transport-Security"); got != "" {
		t.Errorf("HSTS header should not be set, got %q", got)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/web/ -run TestSecurityHeaders -v`
Expected: FAIL — `SecurityHeaders` undefined

- [ ] **Step 3: Implement SecurityHeaders middleware**

In `internal/web/middleware.go`, add:

```go
// SecurityHeaders wraps a handler to set security-related HTTP headers
// on every response. HSTS is intentionally omitted — Caddy handles TLS.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'")
		next.ServeHTTP(w, r)
	})
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/web/ -v`
Expected: All PASS

- [ ] **Step 5: Wire CSRF into Wrap and WrapAdmin**

In `internal/web/middleware.go`, update `Wrap` and `WrapAdmin`:

```go
func Wrap(cfg *config.Config, db *sql.DB) func(http.HandlerFunc) http.Handler {
	return func(h http.HandlerFunc) http.Handler {
		if cfg.OIDC.Issuer == "" {
			return h
		}
		store := &DBStore{DB: db}
		return auth.RequireSession(store, auth.RequireCSRF(h))
	}
}

func WrapAdmin(cfg *config.Config, db *sql.DB) func(http.HandlerFunc) http.Handler {
	return func(h http.HandlerFunc) http.Handler {
		if cfg.OIDC.Issuer == "" {
			return h
		}
		store := &DBStore{DB: db}
		return auth.RequireSession(store, auth.RequireCSRF(auth.RequireAdmin(h)))
	}
}
```

- [ ] **Step 6: Wrap mux with SecurityHeaders in server.go**

In `internal/server/server.go`, update `ServeHTTP`:

```go
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	web.SecurityHeaders(s.mux).ServeHTTP(w, r)
}
```

- [ ] **Step 7: Run all tests**

Run: `go test ./...`
Expected: All PASS

- [ ] **Step 8: Commit**

```bash
git add internal/web/middleware.go internal/web/middleware_test.go internal/server/server.go
git commit -m "feat: wire CSRF middleware and security headers"
```

---

### Task 5: Add CSRFToken to BasePage and templates

**Files:**
- Modify: `internal/web/web.go`
- Modify: `internal/web/templates/base.html`

- [ ] **Step 1: Add CSRFToken to BasePage**

In `internal/web/web.go`, update `BasePage` and `NewBasePage`:

```go
type BasePage struct {
	NoFlashScript template.JS
	ThemePref     string
	IsAdmin       bool
	CSRFToken     string
}
```

Update `NewBasePage` to read the CSRF token from the session:

```go
func NewBasePage(r *http.Request, userStore *authstore.UserStore) BasePage {
	sess, _ := auth.SessionFromContext(r.Context())
	if sess.UserID == "" || userStore == nil {
		return BasePage{NoFlashScript: noFlashScript, ThemePref: "auto"}
	}
	pref, err := userStore.GetThemePref(r.Context(), sess.UserID)
	if err != nil {
		log.Printf("NewBasePage: getting theme pref for %s: %v", sess.UserID, err)
		pref = "auto"
	}
	return BasePage{
		NoFlashScript: noFlashScript,
		ThemePref:     pref,
		IsAdmin:       auth.IsAdmin(sess),
		CSRFToken:     sess.CSRFToken,
	}
}
```

- [ ] **Step 2: Add CSRF meta tag and HTMX config to base.html**

In `internal/web/templates/base.html`, add the meta tag in `<head>` after the viewport meta, and configure HTMX to send the token:

```html
<!DOCTYPE html>
<html lang="en" data-theme-pref="{{ .ThemePref }}">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  {{ if .CSRFToken }}<meta name="csrf-token" content="{{ .CSRFToken }}">{{ end }}
  <title>bases</title>
  <script>{{ .NoFlashScript }}</script>
  <link rel="stylesheet" href="/static/style.css">
  <script src="/static/theme.js" defer></script>
  <script src="/static/htmx.min.js" defer></script>
</head>
<body hx-headers='{"X-CSRF-Token":"{{ .CSRFToken }}"}'>
```

Note: The `hx-headers` attribute on `<body>` makes HTMX include the CSRF token header on every request automatically.

- [ ] **Step 3: Run build**

Run: `go build ./...`
Expected: Success

- [ ] **Step 4: Commit**

```bash
git add internal/web/web.go internal/web/templates/base.html
git commit -m "feat: add CSRF token to BasePage and base template"
```

---

### Task 6: Add CSRF hidden inputs to all form templates

**Files:**
- Modify: `internal/services/templates/service-controls.html`
- Modify: `internal/services/templates/service-detail.html`
- Modify: `internal/services/templates/service-detail-confirm.html`
- Modify: `internal/users/templates/users.html`
- Modify: `internal/users/templates/user-edit.html`
- Modify: `internal/settings/templates/settings.html`
- Modify: `internal/settings/templates/passkey-item.html`
- Modify: `internal/settings/templates/passkey-item-edit.html`
- Modify: `internal/installer/templates/install.html`

For every `<form>` with `method="post"`, add a hidden CSRF input immediately after the opening `<form>` tag:

```html
<input type="hidden" name="_csrf" value="{{ .CSRFToken }}">
```

- [ ] **Step 1: Update service-controls.html**

Each of the three forms in this file needs the hidden input. The CSRF token in partials comes from the parent template data. Check how `serviceControlsData` is rendered — it doesn't embed `BasePage`, so the token needs to be passed explicitly.

In `internal/services/handler.go`, update `serviceControlsData`:

```go
type serviceControlsData struct {
	Name      string
	Status    string
	CSRFToken string
}
```

And wherever `serviceControlsData` is constructed (in handlers that render this partial), pass the token:

```go
sess, _ := auth.SessionFromContext(r.Context())
// ... in the struct literal:
CSRFToken: sess.CSRFToken,
```

Then in `service-controls.html`, add after each `<form ... method="post">`:

```html
<form action="/services/{{ .Name }}/stop" method="post">
  <input type="hidden" name="_csrf" value="{{ .CSRFToken }}">
```

```html
<form action="/services/{{ .Name }}/start" method="post">
  <input type="hidden" name="_csrf" value="{{ .CSRFToken }}">
```

```html
<form action="/services/{{ .Name }}/destroy" method="post">
  <input type="hidden" name="_csrf" value="{{ .CSRFToken }}">
```

- [ ] **Step 2: Update service-detail.html**

The destroy form around line 23:

```html
<form action="/services/{{ .Name }}/destroy" method="post">
  <input type="hidden" name="_csrf" value="{{ .CSRFToken }}">
```

- [ ] **Step 3: Update service-detail-confirm.html**

The destroy confirmation form:

```html
<form action="/services/{{ .Name }}/destroy" method="post">
  <input type="hidden" name="_csrf" value="{{ .CSRFToken }}">
```

- [ ] **Step 4: Update users.html**

The invite form:

```html
<form action="/users/invite" method="post">
  <input type="hidden" name="_csrf" value="{{ .CSRFToken }}">
```

- [ ] **Step 5: Update user-edit.html**

All POST forms (admin toggle, user details, passkey removal, user removal). Each form gets:

```html
<input type="hidden" name="_csrf" value="{{ .CSRFToken }}">
```

- [ ] **Step 6: Update settings.html**

The settings form and logout form:

```html
<form action="/settings" method="POST">
  <input type="hidden" name="_csrf" value="{{ .CSRFToken }}">
```

```html
<form action="/auth/logout" method="POST">
  <input type="hidden" name="_csrf" value="{{ .CSRFToken }}">
```

- [ ] **Step 7: Update passkey-item.html**

The delete form:

```html
<form action="/settings/passkeys/{{ .IDStr }}/delete" method="POST">
  <input type="hidden" name="_csrf" value="{{ .CSRFToken }}">
```

The passkey partials are rendered with `passkeyRow` directly, not `settingsData`. Add `CSRFToken string` to `passkeyRow` in `internal/settings/handler.go`, and populate it from the session context wherever `passkeyRow` is constructed for partial rendering.

- [ ] **Step 8: Update passkey-item-edit.html**

The rename form:

```html
<form action="/settings/passkeys/{{ .IDStr }}/rename" method="POST">
  <input type="hidden" name="_csrf" value="{{ .CSRFToken }}">
```

- [ ] **Step 9: Update install.html**

The install preview form:

```html
<form ... method="post">
  <input type="hidden" name="_csrf" value="{{ .CSRFToken }}">
```

- [ ] **Step 10: Run build**

Run: `go build ./...`
Expected: Success — all templates parse correctly

- [ ] **Step 11: Run lint**

Run: `golangci-lint run ./...`
Expected: No new lint errors

- [ ] **Step 12: Commit**

```bash
git add internal/services/templates/ internal/services/handler.go \
       internal/users/templates/ internal/settings/templates/ \
       internal/installer/templates/
git commit -m "feat: add CSRF hidden inputs to all POST forms"
```

---

### Task 7: Cookie flags and session duration

**Files:**
- Modify: `internal/authhandler/handler.go:34-41` (state cookie), `107-115` (session creation), `123-130` (session cookie)
- Modify: `internal/authhandler/handler_test.go`

- [ ] **Step 1: Write tests for SameSite and MaxAge**

In `internal/authhandler/handler_test.go`, add or update tests:

```go
func TestAuthLogin_StateCookie_HasSameSiteLax(t *testing.T) {
	t.Parallel()
	// ... setup (reuse existing oidcStub and handler setup) ...

	req := httptest.NewRequest(http.MethodGet, "/auth/login", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	cookies := rr.Result().Cookies()
	var stateCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "bases_oauth_state" {
			stateCookie = c
			break
		}
	}
	if stateCookie == nil {
		t.Fatal("state cookie not found")
	}
	if stateCookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite = %v, want Lax", stateCookie.SameSite)
	}
}

func TestAuthCallback_SessionCookie_HasSameSiteLaxAnd2HourMaxAge(t *testing.T) {
	t.Parallel()
	// ... setup (reuse existing callback test setup) ...

	// After successful callback:
	cookies := rr.Result().Cookies()
	var sessCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "bases_session" {
			sessCookie = c
			break
		}
	}
	if sessCookie == nil {
		t.Fatal("session cookie not found")
	}
	if sessCookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite = %v, want Lax", sessCookie.SameSite)
	}
	if sessCookie.MaxAge != 7200 {
		t.Errorf("MaxAge = %d, want 7200", sessCookie.MaxAge)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/authhandler/ -run "SameSite|2Hour" -v`
Expected: FAIL

- [ ] **Step 3: Update state cookie**

In `internal/authhandler/handler.go`, update the state cookie (lines 34-41):

```go
http.SetCookie(w, &http.Cookie{
	Name:     auth.StateCookieName,
	Value:    state,
	Path:     "/",
	HttpOnly: true,
	Secure:   true,
	SameSite: http.SameSiteLaxMode,
	MaxAge:   300,
})
```

- [ ] **Step 4: Update session creation and cookie**

In `internal/authhandler/handler.go`, update session expiration (line ~109):

```go
ExpiresAt:    now.Add(2 * time.Hour),
```

Generate and store CSRF token. After `sessionID, err := auth.NewSessionID()`, add:

```go
csrfToken, err := auth.NewCSRFToken()
if err != nil {
	http.Error(w, "internal error", http.StatusInternalServerError)
	return
}
```

Add to session struct:

```go
sess := dbpkg.Session{
	ID:           sessionID,
	UserID:       info.Sub,
	Username:     info.Username,
	Groups:       info.Groups,
	CredentialID: credentialID,
	CSRFToken:    csrfToken,
	CreatedAt:    now,
	ExpiresAt:    now.Add(2 * time.Hour),
}
```

Update session cookie (lines 123-130):

```go
http.SetCookie(w, &http.Cookie{
	Name:     auth.SessionCookieName,
	Value:    sessionID,
	Path:     "/",
	HttpOnly: true,
	Secure:   true,
	SameSite: http.SameSiteLaxMode,
	MaxAge:   int((2 * time.Hour).Seconds()),
})
```

- [ ] **Step 5: Run tests**

Run: `go test ./internal/authhandler/ -v`
Expected: All PASS

- [ ] **Step 6: Commit**

```bash
git add internal/authhandler/handler.go internal/authhandler/handler_test.go
git commit -m "feat: add SameSite=Lax, reduce session to 2h, generate CSRF token"
```

---

### Task 8: Fix XSS in service-detail.html JS context

**Files:**
- Modify: `internal/services/handler.go`
- Modify: `internal/services/templates/service-detail.html`

- [ ] **Step 1: Add NameJSON to serviceDetailData**

In `internal/services/handler.go`, add import for `encoding/json` and `html/template`, then update the struct:

```go
type serviceDetailData struct {
	web.BasePage
	Name      string
	NameJSON  template.JS
	Subdomain string
	Image     string
	Version   string
	Status    string
	Uptime    string
	Logs      []logSource
	Env       []envVar
	Storage   []storageEntry
	IsAdmin   bool
	ActiveLog int
}
```

- [ ] **Step 2: Populate NameJSON in handleServiceDetail**

In `handleServiceDetail`, after `name := r.PathValue("name")`, add:

```go
nameBytes, err := json.Marshal(name)
if err != nil {
	http.Error(w, "internal error", http.StatusInternalServerError)
	return
}
nameJSON := template.JS(nameBytes)
```

Then in the struct literal passed to Render, add:

```go
NameJSON:  nameJSON,
```

- [ ] **Step 3: Update service-detail.html**

In `internal/services/templates/service-detail.html` line 184, change:

```javascript
var serviceName = '{{ .Name }}';
```

to:

```javascript
var serviceName = {{ .NameJSON }};
```

- [ ] **Step 4: Run build**

Run: `go build ./...`
Expected: Success

- [ ] **Step 5: Commit**

```bash
git add internal/services/handler.go internal/services/templates/service-detail.html
git commit -m "fix: XSS — JSON-encode service name in JS context"
```

---

### Task 9: Service name validation

**Files:**
- Create: `internal/services/validate.go`
- Create: `internal/services/validate_test.go`
- Modify: `internal/services/handler.go`
- Modify: `internal/installer/handler.go`

- [ ] **Step 1: Write validation tests**

Create `internal/services/validate_test.go`:

```go
package services

import (
	"testing"
)

func TestValidateServiceName(t *testing.T) {
	t.Parallel()

	valid := []string{
		"myapp",
		"my-app",
		"a",
		"app123",
		"123app",
		"a-b-c",
	}
	for _, name := range valid {
		t.Run("valid/"+name, func(t *testing.T) {
			t.Parallel()
			if err := ValidateServiceName(name); err != nil {
				t.Errorf("ValidateServiceName(%q) = %v, want nil", name, err)
			}
		})
	}

	invalid := []string{
		"",
		"-leadinghyphen",
		"trailinghyphen-",
		"UPPERCASE",
		"has space",
		"has.dot",
		"has_underscore",
		"special!char",
		"a/b",
		"'; alert('xss'); //",
		string(make([]byte, 64)), // 64 chars, over limit
	}
	for _, name := range invalid {
		label := name
		if len(label) > 20 {
			label = label[:20] + "..."
		}
		t.Run("invalid/"+label, func(t *testing.T) {
			t.Parallel()
			if err := ValidateServiceName(name); err == nil {
				t.Errorf("ValidateServiceName(%q) = nil, want error", name)
			}
		})
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/services/ -run TestValidateServiceName -v`
Expected: FAIL — `ValidateServiceName` undefined

- [ ] **Step 3: Implement ValidateServiceName**

Create `internal/services/validate.go`:

```go
package services

import (
	"errors"
	"regexp"
)

// ErrInvalidServiceName is returned when a service name does not match
// the allowed pattern: lowercase alphanumeric with hyphens, 1-63 chars.
var ErrInvalidServiceName = errors.New("invalid service name: must be 1-63 lowercase alphanumeric characters or hyphens, must start and end with alphanumeric")

var serviceNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidateServiceName checks that name is a valid DNS label suitable for
// use as a subdomain. It must be 1-63 characters, lowercase alphanumeric
// with hyphens allowed in the middle.
func ValidateServiceName(name string) error {
	if !serviceNameRe.MatchString(name) {
		return ErrInvalidServiceName
	}
	return nil
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/services/ -run TestValidateServiceName -v`
Expected: All PASS

- [ ] **Step 5: Add validation to service handlers**

In `internal/services/handler.go`, add validation at the top of each handler that reads `r.PathValue("name")`. For example in `handleServiceDetail`:

```go
func (h *handlers) handleServiceDetail(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := ValidateServiceName(name); err != nil {
		http.Error(w, "invalid service name", http.StatusBadRequest)
		return
	}
	// ... rest of handler
}
```

Apply the same pattern to: `handleServiceStart`, `handleServiceStop`, `handleServiceDestroy`, `handleServiceDestroyConfirm`, `handleServiceLogsStream`, `handleStoppedPage`.

- [ ] **Step 6: Add validation to installer handlers**

In `internal/installer/handler.go`, validate the service name in `handleInstallRun` where the subdomain/name is extracted from the form. The validation function needs to be accessible — since it's in the `services` package, import it:

```go
import "bases/internal/services"

// In handleInstallRun, after extracting the service name:
if err := services.ValidateServiceName(name); err != nil {
	inst.serveInstallError(w, r, isHTMX, "Invalid service name: must be lowercase alphanumeric with hyphens, 1-63 characters")
	return
}
```

- [ ] **Step 7: Run all tests and lint**

Run: `go test ./... && golangci-lint run ./...`
Expected: All PASS, no lint errors

- [ ] **Step 8: Commit**

```bash
git add internal/services/validate.go internal/services/validate_test.go \
       internal/services/handler.go internal/installer/handler.go
git commit -m "feat: validate service names against DNS label pattern"
```

---

### Task 10: Final verification

- [ ] **Step 1: Run full test suite**

Run: `go test ./...`
Expected: All PASS

- [ ] **Step 2: Run linter**

Run: `golangci-lint run ./...`
Expected: Clean

- [ ] **Step 3: Run build**

Run: `go build ./...`
Expected: Success

- [ ] **Step 4: Manual smoke check list**

Verify these manually if a running instance is available:
- Login creates session with CSRF token
- Forms submit successfully with CSRF token
- POST without CSRF token returns 403
- HTMX requests include X-CSRF-Token header
- Response headers include X-Frame-Options, X-Content-Type-Options, Referrer-Policy, CSP
- No HSTS header in response
- Session cookie has SameSite=Lax
- Service names with special characters are rejected
- `/stopped/valid-name` works, `/stopped/invalid!name` returns 400

- [ ] **Step 5: Final commit if any fixups needed**
