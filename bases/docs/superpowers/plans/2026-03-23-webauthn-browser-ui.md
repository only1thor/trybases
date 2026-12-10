# WebAuthn Browser UI Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add HTML+JavaScript browser pages to `internal/authui` so that GET /login and GET /register serve usable WebAuthn ceremony pages instead of raw JSON.

**Architecture:** Server-side rendering using `html/template` with `//go:embed`. Each GET handler begins the WebAuthn ceremony, embeds the options JSON as a `template.JS` variable in the HTML response, and sets the session cookie. The page JavaScript drives the ceremony and POSTs the result back. POST /register becomes standalone (no OIDC flow during registration) and redirects to `https://<domain>/auth/login` after success.

**Tech Stack:** Go `html/template`, `io/fs`, `//go:embed`, vanilla JavaScript (no framework), existing `style.css` from management server.

---

## Codebase Context

Key files (read before starting):
- `internal/authui/authui.go` — all handlers and `New()` function
- `internal/authui/helpers_test.go` — `newTestEnv()` at line 128 calls `authui.New()`
- `internal/authui/login_test.go` — `TestGetLogin_RendersChallenge` at line 18 needs updating
- `internal/authui/register_test.go` — `TestGetRegister_RendersForm` at line 16, `TestPostRegister_ValidSubmission` at line 95 (replace entirely)
- `internal/server/server.go` — call site at line 94, authMux routes at lines 96–100
- `internal/server/static/style.css` — copy this content verbatim into `internal/authui/static/style.css`

Linter rules (enforced by `golangci-lint`):
- `t.Parallel()` on every test function
- Sentinel errors declared at package level (no inline `errors.New` in returns)
- `http.MaxBytesReader` on handlers that read request bodies
- No `context.Background()` inside handlers — use `r.Context()`

Run tests with: `go test ./internal/authui/... -v`
Run lint with: `golangci-lint run ./internal/authui/... ./internal/server/...`

---

## Task 1: Add domain field, embed files, static serving, update call sites

**Files:**
- Create: `internal/authui/embed.go`
- Create: `internal/authui/static/style.css`
- Modify: `internal/authui/authui.go`
- Modify: `internal/authui/helpers_test.go`
- Modify: `internal/server/server.go`

- [ ] **Step 1: Write a failing test for GET /static/style.css**

Add this test to `internal/authui/login_test.go` (it fits there as a handler test; use the existing package `authui_test`):

```go
// TestStaticStyleCSS verifies that GET /static/style.css returns 200 with
// text/css content type.
func TestStaticStyleCSS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	resp := doGet(t, ctx, env.server.URL+"/static/style.css")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "text/css") {
		t.Errorf("Content-Type: got %q, want text/css", ct)
	}
}
```

Also add `"strings"` to the import block in `login_test.go`.

- [ ] **Step 2: Run the test to verify it fails**

```bash
go test ./internal/authui/... -run TestStaticStyleCSS -v
```

Expected: FAIL — either compilation error (authui.New signature mismatch after next step) or 404.

- [ ] **Step 3: Create `internal/authui/static/style.css`**

Copy the exact content of `internal/server/static/style.css` verbatim. The file starts with:
```css
*, *::before, *::after {
  box-sizing: border-box;
}
```

- [ ] **Step 4: Create `internal/authui/embed.go`**

```go
package authui

import "embed"

//go:embed templates
var templateFS embed.FS

//go:embed static
var staticFS embed.FS
```

- [ ] **Step 5: Update `internal/authui/authui.go` — add domain field, update New(), add static route**

Replace the import block and handler struct and `New()` function. The rest of the handlers are unchanged in this task.

New imports (add `"html/template"`, `"io/fs"`, `"log"` to the existing list):

```go
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"bases/internal/authstore"
)
```

Replace the `handler` struct (add `domain`, `loginTmpl`, `regTmpl`):

```go
type handler struct {
	ceremony  Ceremony
	oidc      OIDCCompleter
	domain    string
	users     *authstore.UserStore
	creds     *authstore.CredentialStore
	invites   *authstore.InviteStore
	loginTmpl *template.Template
	regTmpl   *template.Template
}
```

Replace `New()` (add `domain string` parameter after `oidc`, parse templates, add static route):

```go
// New returns an http.Handler that serves the WebAuthn login and registration
// UI. domain is the management server hostname (e.g. "bases.fismen.no") used
// to build the post-registration redirect URL.
func New(ceremony Ceremony, oidc OIDCCompleter, domain string, users *authstore.UserStore, creds *authstore.CredentialStore, invites *authstore.InviteStore) http.Handler {
	loginTmpl := template.Must(template.ParseFS(templateFS, "templates/login.html"))
	regTmpl := template.Must(template.ParseFS(templateFS, "templates/register.html"))

	staticSub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic("authui: sub static fs: " + err.Error())
	}

	h := &handler{
		ceremony:  ceremony,
		oidc:      oidc,
		domain:    domain,
		users:     users,
		creds:     creds,
		invites:   invites,
		loginTmpl: loginTmpl,
		regTmpl:   regTmpl,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", h.getLogin)
	mux.HandleFunc("POST /login", h.postLogin)
	mux.HandleFunc("GET /register", h.getRegister)
	mux.HandleFunc("POST /register", h.postRegister)
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticSub))))
	return mux
}
```

- [ ] **Step 6: Update `internal/authui/helpers_test.go` — add domain arg to authui.New()**

On line 142, change:
```go
h := authui.New(ceremony, completer, users, creds, invites)
```
to:
```go
h := authui.New(ceremony, completer, "bases.test", users, creds, invites)
```

- [ ] **Step 7: Update `internal/server/server.go` — update call site and add /static/ route**

On line 94, change:
```go
auiHandler := authui.New(ceremony, provider, userStore, credStore, inviteStore)
```
to:
```go
auiHandler := authui.New(ceremony, provider, s.cfg.Domain, userStore, credStore, inviteStore)
```

On lines 96–100, add the `/static/` route:
```go
authMux.Handle("GET /login", auiHandler)
authMux.Handle("POST /login", auiHandler)
authMux.Handle("GET /register", auiHandler)
authMux.Handle("POST /register", auiHandler)
authMux.Handle("GET /static/", auiHandler)
authMux.Handle("/", provider.Handler())
```

- [ ] **Step 8: The templates directory must exist for embed to compile. Create placeholder templates.**

Create `internal/authui/templates/login.html` with minimal content (will be replaced in Task 2):

```html
<!DOCTYPE html><html><body>login placeholder</body></html>
```

Create `internal/authui/templates/register.html` with minimal content (will be replaced in Task 3):

```html
<!DOCTYPE html><html><body>register placeholder</body></html>
```

- [ ] **Step 9: Run the static CSS test to verify it passes**

```bash
go test ./internal/authui/... -run TestStaticStyleCSS -v
```

Expected: PASS

- [ ] **Step 10: Run all authui tests to ensure nothing is broken**

```bash
go test ./internal/authui/... -v
```

Expected: all existing tests PASS (placeholder templates serve 200 OK for GET handlers, static file 200 OK).

- [ ] **Step 11: Run the linter**

```bash
golangci-lint run ./internal/authui/... ./internal/server/...
```

Expected: no errors.

- [ ] **Step 12: Commit**

```bash
git add internal/authui/embed.go internal/authui/static/style.css \
        internal/authui/templates/login.html internal/authui/templates/register.html \
        internal/authui/authui.go internal/authui/helpers_test.go \
        internal/authui/login_test.go internal/server/server.go
git commit -m "feat(authui): add domain param, embed FS, static file serving"
```

---

## Task 2: Render login.html from GET /login

**Files:**
- Modify: `internal/authui/templates/login.html`
- Modify: `internal/authui/authui.go` (getLogin handler)
- Modify: `internal/authui/login_test.go`

- [ ] **Step 1: Update the failing test for GET /login**

In `internal/authui/login_test.go`, replace the body assertion in `TestGetLogin_RendersChallenge` (lines 30–33):

```go
// Replace this:
body, _ := io.ReadAll(resp.Body)
if !bytes.Contains(body, []byte("dGVzdA")) {
    t.Error("response body missing WebAuthn challenge")
}

// With this:
ct := resp.Header.Get("Content-Type")
if !strings.HasPrefix(ct, "text/html") {
    t.Errorf("Content-Type: got %q, want text/html", ct)
}
body, _ := io.ReadAll(resp.Body)
if !bytes.Contains(body, []byte("navigator.credentials.get")) {
    t.Error("response body missing navigator.credentials.get call")
}
```

Also add `"strings"` to the import block if not already present (it was added in Task 1).

- [ ] **Step 2: Run the test to verify it fails**

```bash
go test ./internal/authui/... -run TestGetLogin_RendersChallenge -v
```

Expected: FAIL — body check fails because placeholder template doesn't contain `navigator.credentials.get`.

- [ ] **Step 3: Replace `internal/authui/templates/login.html` with the full template**

```html
<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>bases — sign in</title>
  <link rel="stylesheet" href="/static/style.css">
</head>
<body>
  <main>
    <div class="container">
      <h1>Sign in</h1>
      <p id="status">Authenticating…</p>
      <p id="error" class="error" style="display:none"></p>
    </div>
  </main>
  <script>
    (async () => {
      const options = {{.OptionsJSON}};
      const authRequestID = "{{.AuthRequestID}}";

      function b64url(s) {
        s = s.replace(/-/g, '+').replace(/_/g, '/');
        const str = atob(s);
        const buf = new Uint8Array(str.length);
        for (let i = 0; i < str.length; i++) buf[i] = str.charCodeAt(i);
        return buf.buffer;
      }
      function b64urlEnc(buf) {
        const bytes = new Uint8Array(buf);
        let s = '';
        for (const b of bytes) s += String.fromCharCode(b);
        return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=/g, '');
      }

      try {
        options.publicKey.challenge = b64url(options.publicKey.challenge);
        if (options.publicKey.allowCredentials) {
          options.publicKey.allowCredentials = options.publicKey.allowCredentials.map(
            c => ({...c, id: b64url(c.id)})
          );
        }

        const cred = await navigator.credentials.get(options);
        const r = cred.response;
        const payload = {
          authRequestID,
          credential: {
            id: cred.id,
            rawId: b64urlEnc(cred.rawId),
            type: cred.type,
            response: {
              authenticatorData: b64urlEnc(r.authenticatorData),
              clientDataJSON:    b64urlEnc(r.clientDataJSON),
              signature:         b64urlEnc(r.signature),
              userHandle:        r.userHandle ? b64urlEnc(r.userHandle) : null,
            },
          },
        };

        const res = await fetch('/login', {
          method: 'POST',
          headers: {'Content-Type': 'application/json'},
          body: JSON.stringify(payload),
          redirect: 'manual',
        });

        if (res.type === 'opaqueredirect' || res.ok) {
          window.location.href = '/authorize/callback?id=' + encodeURIComponent(authRequestID);
        } else {
          throw new Error((await res.text()) || 'Login failed');
        }
      } catch (e) {
        document.getElementById('status').style.display = 'none';
        const err = document.getElementById('error');
        err.textContent = e.message || 'Authentication failed. Please try again.';
        err.style.display = '';
      }
    })();
  </script>
</body>
</html>
```

- [ ] **Step 4: Update `getLogin` in `internal/authui/authui.go` to render the template**

Replace the `getLogin` function (lines 66–88):

```go
func (h *handler) getLogin(w http.ResponseWriter, r *http.Request) {
	authRequestID := r.URL.Query().Get("id")
	if authRequestID == "" {
		http.Error(w, "missing id parameter", http.StatusBadRequest)
		return
	}

	optionsJSON, sessionKey, err := h.ceremony.BeginLogin(r.Context())
	if err != nil {
		http.Error(w, "failed to begin login", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    sessionKey,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})

	data := struct {
		OptionsJSON   template.JS
		AuthRequestID string
	}{
		OptionsJSON:   template.JS(optionsJSON), //nolint:gosec // safe: server-generated WebAuthn options
		AuthRequestID: authRequestID,
	}
	var buf bytes.Buffer
	if err := h.loginTmpl.Execute(&buf, data); err != nil {
		log.Printf("authui: login template: %v", err)
		http.Error(w, msgInternalError, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}
```

- [ ] **Step 5: Run the test to verify it passes**

```bash
go test ./internal/authui/... -run TestGetLogin -v
```

Expected: all `TestGetLogin_*` tests PASS.

- [ ] **Step 6: Run all authui tests**

```bash
go test ./internal/authui/... -v
```

Expected: all tests PASS.

- [ ] **Step 7: Run the linter**

```bash
golangci-lint run ./internal/authui/...
```

Expected: no errors.

- [ ] **Step 8: Commit**

```bash
git add internal/authui/templates/login.html internal/authui/authui.go \
        internal/authui/login_test.go
git commit -m "feat(authui): render login.html from GET /login"
```

---

## Task 3: Render register.html from GET /register

**Files:**
- Modify: `internal/authui/templates/register.html`
- Modify: `internal/authui/authui.go` (getRegister handler)
- Modify: `internal/authui/register_test.go`

- [ ] **Step 1: Update the failing test for GET /register**

In `internal/authui/register_test.go`, replace `TestGetRegister_RendersForm` entirely:

```go
func TestGetRegister_RendersForm(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	inv, err := env.invites.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate invite: %v", err)
	}

	resp := doGet(t, ctx, env.server.URL+"/register?token="+inv.Token)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "text/html") {
		t.Errorf("Content-Type: got %q, want text/html", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	if !bytes.Contains(body, []byte("navigator.credentials.create")) {
		t.Error("response body missing navigator.credentials.create call")
	}
	if sessionCookieFrom(resp) == nil {
		t.Error("response missing WebAuthn session cookie")
	}
}
```

Add the required imports to `register_test.go`. The full import block should be:

```go
import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"bases/internal/authstore"
)
```

- [ ] **Step 2: Run the test to verify it fails**

```bash
go test ./internal/authui/... -run TestGetRegister_RendersForm -v
```

Expected: FAIL — body check fails because placeholder template doesn't contain `navigator.credentials.create`.

- [ ] **Step 3: Replace `internal/authui/templates/register.html` with the full template**

Note: The template data struct uses `LoginURL string` in addition to `OptionsJSON`. The spec's template data section omits `LoginURL`, but it is needed so the JS can redirect to the correct management server URL after registration. This is an intentional deviation — hardcoding the URL in the template is not an option since the domain is dynamic.

```html
<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>bases — register</title>
  <link rel="stylesheet" href="/static/style.css">
</head>
<body>
  <main>
    <div class="container">
      <h1>Register passkey</h1>
      <p id="error" class="error" style="display:none"></p>
      <form id="form">
        <label>Username<br>
          <input type="text" name="username" required autocomplete="username">
        </label>
        <label>Email<br>
          <input type="text" name="email" required autocomplete="email">
        </label>
        <button type="submit">Register</button>
      </form>
    </div>
  </main>
  <script>
    const options = {{.OptionsJSON}};
    const loginURL = "{{.LoginURL}}";

    function b64url(s) {
      s = s.replace(/-/g, '+').replace(/_/g, '/');
      const str = atob(s);
      const buf = new Uint8Array(str.length);
      for (let i = 0; i < str.length; i++) buf[i] = str.charCodeAt(i);
      return buf.buffer;
    }
    function b64urlEnc(buf) {
      const bytes = new Uint8Array(buf);
      let s = '';
      for (const b of bytes) s += String.fromCharCode(b);
      return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=/g, '');
    }

    document.getElementById('form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const username = e.target.username.value.trim();
      const email    = e.target.email.value.trim();

      try {
        options.publicKey.challenge = b64url(options.publicKey.challenge);
        if (options.publicKey.user && options.publicKey.user.id) {
          options.publicKey.user.id = b64url(options.publicKey.user.id);
        }
        if (options.publicKey.excludeCredentials) {
          options.publicKey.excludeCredentials = options.publicKey.excludeCredentials.map(
            c => ({...c, id: b64url(c.id)})
          );
        }

        const cred = await navigator.credentials.create(options);
        const r = cred.response;
        const payload = {
          username,
          email,
          credential: {
            id: cred.id,
            rawId: b64urlEnc(cred.rawId),
            type: cred.type,
            response: {
              attestationObject: b64urlEnc(r.attestationObject),
              clientDataJSON:    b64urlEnc(r.clientDataJSON),
            },
          },
        };

        const res = await fetch('/register', {
          method: 'POST',
          headers: {'Content-Type': 'application/json'},
          body: JSON.stringify(payload),
          redirect: 'manual',
        });

        if (res.type === 'opaqueredirect' || res.ok) {
          window.location.href = loginURL;
        } else {
          throw new Error((await res.text()) || 'Registration failed');
        }
      } catch (e) {
        const err = document.getElementById('error');
        err.textContent = e.message || 'Registration failed. Please try again.';
        err.style.display = '';
      }
    });
  </script>
</body>
</html>
```

- [ ] **Step 4: Update `getRegister` in `internal/authui/authui.go` to render the template**

Replace the `getRegister` function (lines 138–170):

```go
func (h *handler) getRegister(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		http.Error(w, "missing token parameter", http.StatusBadRequest)
		return
	}

	inv, err := h.invites.Get(r.Context(), token)
	if err != nil {
		http.Error(w, "invalid or expired invite token", http.StatusBadRequest)
		return
	}
	if inv.Used {
		http.Error(w, "invite token already used", http.StatusBadRequest)
		return
	}

	optionsJSON, sessionKey, err := h.ceremony.BeginRegistration(r.Context(), "", "")
	if err != nil {
		http.Error(w, "failed to begin registration", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    sessionKey + "|" + token,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})

	data := struct {
		OptionsJSON template.JS
		LoginURL    string
	}{
		OptionsJSON: template.JS(optionsJSON), //nolint:gosec // safe: server-generated WebAuthn options
		LoginURL:    "https://" + h.domain + "/auth/login",
	}
	var buf bytes.Buffer
	if err := h.regTmpl.Execute(&buf, data); err != nil {
		log.Printf("authui: register template: %v", err)
		http.Error(w, msgInternalError, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}
```

- [ ] **Step 5: Run the test to verify it passes**

```bash
go test ./internal/authui/... -run TestGetRegister_RendersForm -v
```

Expected: PASS

- [ ] **Step 6: Run all authui tests**

```bash
go test ./internal/authui/... -v
```

Expected: all tests PASS.

- [ ] **Step 7: Run the linter**

```bash
golangci-lint run ./internal/authui/...
```

Expected: no errors.

- [ ] **Step 8: Commit**

```bash
git add internal/authui/templates/register.html internal/authui/authui.go \
        internal/authui/register_test.go
git commit -m "feat(authui): render register.html from GET /register"
```

---

## Task 4: Make POST /register standalone (no OIDC flow)

**Files:**
- Modify: `internal/authui/authui.go` (postRegister handler)
- Modify: `internal/authui/register_test.go` (replace ValidSubmission test, clean up others)

- [ ] **Step 1: Replace `TestPostRegister_ValidSubmission` in `register_test.go`**

Delete the old `TestPostRegister_ValidSubmission` (lines 92–178) and replace with:

```go
// TestPostRegister_ValidSubmission verifies the full success path: user is
// created, credential is stored, invite is marked used, CompleteLogin is NOT
// called, and the response redirects to the management server login page.
func TestPostRegister_ValidSubmission(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newTestEnv(t)

	inv, err := env.invites.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate invite: %v", err)
	}

	env.ceremony.finishRegCred = authstore.Credential{
		ID:         []byte("reg-cred-1"),
		PublicKey:  []byte("fake-public-key"),
		AAGUID:     []byte{},
		Transports: []string{"internal"},
		CreatedAt:  time.Now().UTC().Truncate(time.Second),
	}

	// GET /register to initiate the ceremony and obtain the session cookie.
	getResp := doGet(t, ctx, env.server.URL+"/register?token="+inv.Token)
	getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /register: want 200, got %d", getResp.StatusCode)
	}
	sessionCookie := sessionCookieFrom(getResp)
	if sessionCookie == nil {
		t.Fatal("no session cookie from GET /register")
	}

	// POST /register — no authRequestID field.
	body, _ := json.Marshal(map[string]any{
		"username":   "bob",
		"email":      "bob@example.com",
		"credential": map[string]any{"id": "cmVnLWNyZWQtMQ", "type": "public-key"},
	})
	resp := doPostJSON(t, ctx, env.server.URL+"/register", body, sessionCookie)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /register: want 303, got %d", resp.StatusCode)
	}
	wantLoc := "https://bases.test/auth/login"
	if got := resp.Header.Get("Location"); got != wantLoc {
		t.Errorf("Location: got %q, want %q", got, wantLoc)
	}

	// User was created in the DB.
	user, err := env.users.GetByUsername(ctx, "bob")
	if err != nil {
		t.Fatalf("GetByUsername: %v", err)
	}
	if user.Email != "bob@example.com" {
		t.Errorf("email: got %q, want %q", user.Email, "bob@example.com")
	}

	// Credential was stored and associated with the new user.
	storedCred, err := env.creds.GetByID(ctx, []byte("reg-cred-1"))
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if storedCred.UserID != user.ID {
		t.Errorf("credential UserID: got %q, want %q", storedCred.UserID, user.ID)
	}

	// Invite was marked used.
	inv2, err := env.invites.Get(ctx, inv.Token)
	if err != nil {
		t.Fatalf("Get invite after registration: %v", err)
	}
	if !inv2.Used {
		t.Error("invite should be marked used after registration")
	}

	// CompleteLogin must NOT have been called.
	if env.completer.lastAuthRequestID != "" {
		t.Errorf("CompleteLogin should not be called; got authRequestID %q", env.completer.lastAuthRequestID)
	}
}
```

Also update `TestPostRegister_DuplicateUsername_Returns409` and `TestPostRegister_InvalidAssertion_Returns400` — both already do a GET /register first to obtain a session cookie (no change needed there). Only remove the `"authRequestID"` key from their `json.Marshal` calls:

```go
// In TestPostRegister_DuplicateUsername_Returns409, change:
body, _ := json.Marshal(map[string]any{
    "authRequestID": "req-dup",
    "username":      "carol",
    "email":         "carol2@example.com",
    "credential":    map[string]any{},
})
// to:
body, _ := json.Marshal(map[string]any{
    "username":   "carol",
    "email":      "carol2@example.com",
    "credential": map[string]any{},
})

// In TestPostRegister_InvalidAssertion_Returns400, change:
body, _ := json.Marshal(map[string]any{
    "authRequestID": "req-bad-reg",
    "username":      "dave",
    "email":         "dave@example.com",
    "credential":    map[string]any{},
})
// to:
body, _ := json.Marshal(map[string]any{
    "username":   "dave",
    "email":      "dave@example.com",
    "credential": map[string]any{},
})
```

Note: `env.completer.lastAuthRequestID` used in the new `TestPostRegister_ValidSubmission` already exists on `fakeOIDCCompleter` in `helpers_test.go` — no stub changes needed.

- [ ] **Step 2: Run the test to verify it fails**

```bash
go test ./internal/authui/... -run TestPostRegister_ValidSubmission -v
```

Expected: FAIL — Location is `/authorize/callback?id=` instead of `https://bases.test/auth/login`.

- [ ] **Step 3: Update `postRegister` in `internal/authui/authui.go`**

Replace the `postRegister` function (lines 172–237). Key changes: remove `AuthRequestID` from the request struct, remove the `CompleteLogin` call, redirect to `https://<domain>/auth/login`:

```go
func (h *handler) postRegister(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	cookie, err := r.Cookie(SessionCookieName)
	if err != nil {
		http.Error(w, "missing session cookie", http.StatusUnauthorized)
		return
	}
	parts := strings.SplitN(cookie.Value, "|", 2)
	if len(parts) != 2 {
		http.Error(w, "invalid session cookie", http.StatusUnauthorized)
		return
	}
	sessionKey, inviteToken := parts[0], parts[1]

	var req struct {
		Username   string          `json:"username"`
		Email      string          `json:"email"`
		Credential json.RawMessage `json:"credential"`
	}
	if decErr := json.NewDecoder(r.Body).Decode(&req); decErr != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	cred, err := h.ceremony.FinishRegistration(r.Context(), sessionKey, req.Username, req.Email, bytes.NewReader(req.Credential))
	if err != nil {
		http.Error(w, "registration failed", http.StatusBadRequest)
		return
	}

	userID := uuid.New().String()
	user := authstore.User{
		ID:        userID,
		Username:  req.Username,
		Email:     req.Email,
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}
	if insertErr := h.users.Insert(r.Context(), user); insertErr != nil {
		if strings.Contains(insertErr.Error(), "UNIQUE constraint") {
			http.Error(w, "username already taken", http.StatusConflict)
			return
		}
		http.Error(w, msgInternalError, http.StatusInternalServerError)
		return
	}

	cred.UserID = userID
	if insertErr := h.creds.Insert(r.Context(), cred); insertErr != nil {
		http.Error(w, msgInternalError, http.StatusInternalServerError)
		return
	}

	if markErr := h.invites.MarkUsed(r.Context(), inviteToken); markErr != nil {
		http.Error(w, msgInternalError, http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "https://"+h.domain+"/auth/login", http.StatusSeeOther)
}
```

- [ ] **Step 4: Run the failing test to verify it now passes**

```bash
go test ./internal/authui/... -run TestPostRegister_ValidSubmission -v
```

Expected: PASS

- [ ] **Step 5: Run all authui tests**

```bash
go test ./internal/authui/... -v
```

Expected: all tests PASS.

- [ ] **Step 6: Run the full test suite**

```bash
go test ./... -v 2>&1 | tail -30
```

Expected: all tests PASS (including server package).

- [ ] **Step 7: Run the linter on all affected packages**

```bash
golangci-lint run ./internal/authui/... ./internal/server/...
```

Expected: no errors.

- [ ] **Step 8: Commit**

```bash
git add internal/authui/authui.go internal/authui/register_test.go
git commit -m "feat(authui): make POST /register standalone, redirect to management login"
```

---

## Verification

After all 4 tasks, the complete behavior should be:

- `GET /login?id=<authRequestID>` → 200 `text/html` with auto-triggering passkey prompt
- `GET /register?token=<token>` → 200 `text/html` with username/email form + passkey creation
- `POST /register` → 303 `https://<domain>/auth/login` (no CompleteLogin call)
- `GET /static/style.css` → 200 `text/css`
- All existing login/POST-register tests pass
- `golangci-lint` reports no errors
