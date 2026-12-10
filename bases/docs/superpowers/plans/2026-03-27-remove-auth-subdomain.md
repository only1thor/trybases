# Remove Auth Subdomain Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Collapse `auth.<domain>` into the main domain so all bases traffic is served from a single origin, unblocking WebAuthn "Add passkey" on the settings page.

**Architecture:** Remove the `authMux`/host-check dispatch; register authui (`/login`, `/register`) and OIDC provider (`/.well-known/`, `/authorize`, `/token`, `/userinfo`, `/jwks.json`) routes directly on the main `http.ServeMux`. Move authui's CSS into the server's static directory. Update all hardcoded `auth.` references.

**Tech Stack:** Go, `net/http`, `html/template`, embedded FS, `go-webauthn/webauthn`, `zitadel/oidc`

---

## File Map

| File | Change |
|------|--------|
| `internal/caddy/caddy.go` | Delete `RegisterAuthRoute` |
| `internal/caddy/caddy_test.go` | Delete `TestRegisterAuthRoute_*` |
| `cmd/bases/main.go` | Remove `RegisterAuthRoute` call; update issuer, rpID, origin |
| `internal/authui/embed.go` | Remove `//go:embed static` and `staticFS` |
| `internal/authui/authui.go` | Remove `staticSub`, `GET /static/`, `io/fs` import; update login redirect URLs |
| `internal/authui/templates/login.html` | `/static/style.css` → `/static/auth.css` |
| `internal/authui/templates/register.html` | `/static/style.css` → `/static/auth.css` |
| `internal/server/static/auth.css` | **New** — moved from `internal/authui/static/style.css` |
| `internal/authui/static/` | **Deleted** — fonts are duplicates; CSS moves to server |
| `internal/server/server.go` | Remove `authMux` field; update `New()`, `ServeHTTP()`, invite URLs |
| `internal/server/setup.go` | Update setup redirect URL |
| `internal/server/auth_integration_test.go` | Add routing tests; remove `authRequest` host hack |

---

## Task 1: Delete RegisterAuthRoute from Caddy

**Files:**
- Modify: `internal/caddy/caddy_test.go`
- Modify: `internal/caddy/caddy.go`
- Modify: `cmd/bases/main.go`

- [ ] **Step 1: Delete the two RegisterAuthRoute test functions from caddy_test.go**

Delete `TestRegisterAuthRoute_Create` (line 745) and `TestRegisterAuthRoute_Idempotent` (line 836) entirely — find them by name and remove each function body.

- [ ] **Step 2: Run tests to verify caddy tests still pass**

```bash
rsync -a --delete /home/arne/bases/bases/ pifive:/home/bases/src/ --exclude='.git'
ssh pifive 'cd /home/bases/src && /usr/local/go/bin/go test ./internal/caddy/... -v 2>&1 | tail -5'
```

Expected: `ok bases/internal/caddy`

- [ ] **Step 3: Delete RegisterAuthRoute from caddy.go**

Delete the function `RegisterAuthRoute` and its doc comment (lines 181–250 approximately). The function starts at `// RegisterAuthRoute adds or replaces...` and ends at the closing `}` after the POST request block.

- [ ] **Step 4: Remove the RegisterAuthRoute call from main.go**

Delete these two lines from `cmd/bases/main.go`:

```go
if err = caddyClient.RegisterAuthRoute("auth."+cfg.Domain, hostPort); err != nil {
    return fmt.Errorf("registering auth route: %w", err)
}
```

- [ ] **Step 5: Verify build passes**

```bash
ssh pifive 'cd /home/bases/src && /usr/local/go/bin/go build ./... 2>&1'
```

Expected: no output (clean build).

- [ ] **Step 6: Run full test suite**

```bash
ssh pifive 'cd /home/bases/src && /usr/local/go/bin/go test ./... 2>&1 | grep -E "FAIL|ok"'
```

Expected: all `ok`, no `FAIL` (except the pre-existing `TestInviteUser_NonAdmin_Returns403` which is on a separate PR).

- [ ] **Step 7: Commit**

```bash
git add internal/caddy/caddy.go internal/caddy/caddy_test.go cmd/bases/main.go
git commit -m "refactor: remove RegisterAuthRoute — auth routes now on main domain"
```

---

## Task 2: Move authui static files into server static

**Files:**
- Create: `internal/server/static/auth.css`
- Delete: `internal/authui/static/` (entire directory)
- Modify: `internal/authui/embed.go`
- Modify: `internal/authui/authui.go`
- Modify: `internal/authui/templates/login.html`
- Modify: `internal/authui/templates/register.html`

- [ ] **Step 1: Copy authui's style.css to server static as auth.css**

```bash
cp internal/authui/static/style.css internal/server/static/auth.css
```

- [ ] **Step 2: Delete the authui static directory**

```bash
rm -rf internal/authui/static
```

The font files are byte-for-byte identical to `internal/server/static/fonts/`. The CSS is now at `internal/server/static/auth.css`.

- [ ] **Step 3: Remove the static embed from internal/authui/embed.go**

Current content of `internal/authui/embed.go`:
```go
package authui

import "embed"

//go:embed templates
var templateFS embed.FS

//go:embed static
var staticFS embed.FS
```

Replace with:
```go
package authui

import "embed"

//go:embed templates
var templateFS embed.FS
```

- [ ] **Step 4: Remove static serving from internal/authui/authui.go**

Remove the `"io/fs"` import (it is only used for `fs.Sub`).

Remove these three lines from the `New()` function:
```go
staticSub, err := fs.Sub(staticFS, "static")
if err != nil {
    panic("authui: sub static fs: " + err.Error())
}
```

Remove this route registration line from `New()`:
```go
mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticSub))))
```

- [ ] **Step 5: Update stylesheet link in login.html**

In `internal/authui/templates/login.html`, change:
```html
<link rel="stylesheet" href="/static/style.css">
```
to:
```html
<link rel="stylesheet" href="/static/auth.css">
```

- [ ] **Step 6: Update stylesheet link in register.html**

In `internal/authui/templates/register.html`, change:
```html
<link rel="stylesheet" href="/static/style.css">
```
to:
```html
<link rel="stylesheet" href="/static/auth.css">
```

- [ ] **Step 7: Verify build passes**

```bash
ssh pifive 'cd /home/bases/src && rsync -a --delete /home/arne/bases/bases/ /home/bases/src/ --exclude=".git" 2>/dev/null; true'
rsync -a --delete /home/arne/bases/bases/ pifive:/home/bases/src/ --exclude='.git'
ssh pifive 'cd /home/bases/src && /usr/local/go/bin/go build ./... 2>&1'
```

Expected: no output.

- [ ] **Step 8: Run authui tests**

```bash
ssh pifive 'cd /home/bases/src && /usr/local/go/bin/go test ./internal/authui/... -v 2>&1 | tail -10'
```

Expected: `ok bases/internal/authui`

- [ ] **Step 9: Commit**

```bash
git add internal/server/static/auth.css internal/authui/embed.go internal/authui/authui.go internal/authui/templates/login.html internal/authui/templates/register.html
git rm -r internal/authui/static
git commit -m "refactor: move authui CSS to server static, remove duplicate fonts"
```

---

## Task 3: Update all hardcoded auth. URLs

**Files:**
- Modify: `cmd/bases/main.go`
- Modify: `internal/server/server.go`
- Modify: `internal/server/setup.go`
- Modify: `internal/authui/authui.go`

- [ ] **Step 1: Update OIDC issuer in main.go**

In `cmd/bases/main.go`, change:
```go
cfg.EmbeddedAuth.Issuer = "https://auth." + cfg.Domain
```
to:
```go
cfg.EmbeddedAuth.Issuer = "https://" + cfg.Domain
```

- [ ] **Step 2: Update WebAuthn rpID and origin in main.go**

In `cmd/bases/main.go`, change:
```go
// Construct RealCeremony (rpID = auth subdomain, origin = auth subdomain).
// RPID must match the effective domain of the origin exactly; using the
// parent domain breaks Bitwarden and likely other passkey managers.
ceremony, err := authui.NewRealCeremony(
    "auth."+cfg.Domain,         // rpID (auth subdomain)
    cfg.Domain,                 // display name
    "https://auth."+cfg.Domain, // expected origin
    credStore,
    userStore,
)
```
to:
```go
// Construct RealCeremony (rpID = main domain, origin = main domain).
ceremony, err := authui.NewRealCeremony(
    cfg.Domain,           // rpID
    cfg.Domain,           // display name
    "https://"+cfg.Domain, // expected origin
    credStore,
    userStore,
)
```

- [ ] **Step 3: Update two invite URLs in server.go**

In `internal/server/server.go`, change both occurrences of:
```go
inviteURL := "https://auth." + s.cfg.Domain + "/register?token=" + inv.Token
```
to:
```go
inviteURL := "https://" + s.cfg.Domain + "/register?token=" + inv.Token
```

(Lines ~1332 and ~1391 — search for `"https://auth." + s.cfg.Domain + "/register"`)

- [ ] **Step 4: Update setup redirect URL in setup.go**

In `internal/server/setup.go`, change:
```go
http.Redirect(w, r, "https://auth."+s.cfg.Domain+"/register?token="+inv.Token, http.StatusFound)
```
to:
```go
http.Redirect(w, r, "https://"+s.cfg.Domain+"/register?token="+inv.Token, http.StatusFound)
```

- [ ] **Step 5: Update login redirect URLs in authui.go**

In `internal/authui/authui.go`, change both occurrences of:
```go
"https://" + h.domain + "/auth/login"
```
to:
```go
"https://" + h.domain + "/login"
```

(Lines ~242 and ~346 — search for `"/auth/login"`)

- [ ] **Step 6: Verify build passes**

```bash
rsync -a --delete /home/arne/bases/bases/ pifive:/home/bases/src/ --exclude='.git'
ssh pifive 'cd /home/bases/src && /usr/local/go/bin/go build ./... 2>&1'
```

Expected: no output.

- [ ] **Step 7: Commit**

```bash
git add cmd/bases/main.go internal/server/server.go internal/server/setup.go internal/authui/authui.go
git commit -m "refactor: replace auth. subdomain URLs with main domain"
```

---

## Task 4: Collapse routing — remove authMux and host check

**Files:**
- Modify: `internal/server/auth_integration_test.go`
- Modify: `internal/server/server.go`

- [ ] **Step 1: Write failing routing tests in auth_integration_test.go**

Add these two test functions to `internal/server/auth_integration_test.go`:

```go
func TestLoginRouteOnMainDomain(t *testing.T) {
	t.Parallel()
	srv, _, _ := setupIntegrationEnv(t)

	// Without Host: auth.* — /login must be reachable on the main domain.
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/login", nil)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	resp, err := noFollow.Do(req)
	if err != nil {
		t.Fatalf("GET /login: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /login: status %d, want 200", resp.StatusCode)
	}
}

func TestOIDCDiscoveryOnMainDomain(t *testing.T) {
	t.Parallel()
	srv, _, _ := setupIntegrationEnv(t)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
		srv.URL+"/.well-known/openid-configuration", nil)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /.well-known/openid-configuration: %v", err)
	}
	defer func() { _, _ = io.Copy(io.Discard, resp.Body); _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /.well-known/openid-configuration: status %d, want 200", resp.StatusCode)
	}
	var discovery map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&discovery); err != nil {
		t.Fatalf("decoding discovery doc: %v", err)
	}
	issuer, _ := discovery["issuer"].(string)
	if strings.Contains(issuer, "auth.") {
		t.Errorf("issuer %q still contains 'auth.' — should be main domain", issuer)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

```bash
rsync -a --delete /home/arne/bases/bases/ pifive:/home/bases/src/ --exclude='.git'
ssh pifive 'cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/... -run "TestLoginRouteOnMainDomain|TestOIDCDiscoveryOnMainDomain" -v 2>&1'
```

Expected: both tests FAIL — `TestLoginRouteOnMainDomain` gets 404, `TestOIDCDiscoveryOnMainDomain` gets 404.

- [ ] **Step 3: Remove authMux field from Server struct in server.go**

In `internal/server/server.go`, remove this line from the `Server` struct:
```go
authMux       http.Handler // nil when no provider is configured
```

- [ ] **Step 4: Replace authMux setup with direct route registration in New()**

In `internal/server/server.go`, replace:
```go
if provider != nil && ceremony != nil {
    auiHandler := authui.New(ceremony, provider, s.cfg.Domain, userStore, credStore, inviteStore)
    authMux := http.NewServeMux()
    authMux.Handle("GET /login", auiHandler)
    authMux.Handle("POST /login", auiHandler)
    authMux.Handle("GET /register", auiHandler)
    authMux.Handle("POST /register", auiHandler)
    authMux.Handle("GET /static/", auiHandler)
    authMux.Handle("/", provider.Handler())
    s.authMux = authMux
}
```

with:
```go
if provider != nil && ceremony != nil {
    auiHandler := authui.New(ceremony, provider, s.cfg.Domain, userStore, credStore, inviteStore)
    // Auth UI — public routes, no session middleware.
    s.mux.Handle("GET /login", auiHandler)
    s.mux.Handle("POST /login", auiHandler)
    s.mux.Handle("GET /register", auiHandler)
    s.mux.Handle("POST /register", auiHandler)
    s.mux.Handle("POST /client-error", auiHandler)
    // OIDC provider — reserved paths, must not be shadowed by other routes.
    oidcHandler := provider.Handler()
    s.mux.Handle("/.well-known/", oidcHandler)
    s.mux.Handle("/authorize", oidcHandler)
    s.mux.Handle("/authorize/callback", oidcHandler)
    s.mux.Handle("/token", oidcHandler)
    s.mux.Handle("/userinfo", oidcHandler)
    s.mux.Handle("/jwks.json", oidcHandler)
}
```

- [ ] **Step 5: Simplify ServeHTTP in server.go**

Replace:
```go
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Exact host match — avoids incorrectly matching "notauth.example.com".
	if s.authMux != nil && r.Host == "auth."+s.cfg.Domain {
		s.authMux.ServeHTTP(w, r)
		return
	}
	s.setupGate(s.mux).ServeHTTP(w, r)
}
```

with:
```go
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.setupGate(s.mux).ServeHTTP(w, r)
}
```

- [ ] **Step 6: Run the new tests to verify they pass**

```bash
rsync -a --delete /home/arne/bases/bases/ pifive:/home/bases/src/ --exclude='.git'
ssh pifive 'cd /home/bases/src && /usr/local/go/bin/go test ./internal/server/... -run "TestLoginRouteOnMainDomain|TestOIDCDiscoveryOnMainDomain" -v 2>&1'
```

Expected: both PASS.

- [ ] **Step 7: Run full test suite**

```bash
ssh pifive 'cd /home/bases/src && /usr/local/go/bin/go test ./... 2>&1 | grep -E "FAIL|ok"'
```

Expected: all `ok`. (`TestInviteUser_NonAdmin_Returns403` is a pre-existing failure on a separate PR — ignore it.)

- [ ] **Step 8: Clean up authRequest helper in auth_integration_test.go**

Update the `authRequest` helper comment and remove the now-meaningless host override. Replace:
```go
// authRequest builds an HTTP request with Host set to "auth.bases.test"
// so that server.ServeHTTP dispatches it to authMux.
func authRequest(t *testing.T, method, rawURL string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, rawURL, body)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	req.Host = "auth.bases.test"
	return req
}
```

with:
```go
// authRequest builds a test HTTP request. Previously set Host: auth.bases.test
// for auth-subdomain dispatch; retained as a thin wrapper for test readability.
func authRequest(t *testing.T, method, rawURL string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, rawURL, body)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	return req
}
```

- [ ] **Step 9: Run full test suite again to verify cleanup didn't break anything**

```bash
ssh pifive 'cd /home/bases/src && /usr/local/go/bin/go test ./... 2>&1 | grep -E "FAIL|ok"'
```

Expected: same result as Step 7.

- [ ] **Step 10: Run golangci-lint**

```bash
ssh pifive 'cd /home/bases/src && golangci-lint run ./... 2>&1'
```

Expected: no new issues (pre-existing `datadir_test.go` gosec warning is acceptable).

- [ ] **Step 11: Commit**

```bash
git add internal/server/server.go internal/server/auth_integration_test.go
git commit -m "refactor: serve login, register, and OIDC routes on main domain"
```

---

## Task 5: Wipe pifive and run manual test script

**Context:** pifive has a stale bases install with the old `auth.` issuer and passkeys. It must be wiped before testing. The test script lives here as a reference.

- [ ] **Step 1: Build the new binary on pifive**

```bash
rsync -a --delete /home/arne/bases/bases/ pifive:/home/bases/src/ --exclude='.git'
ssh pifive 'cd /home/bases/src && /usr/local/go/bin/go build -o /tmp/bases ./cmd/bases/'
```

- [ ] **Step 2: Wipe pifive state**

```bash
ssh pifive '
sudo systemctl stop bases
sudo rm -f /etc/bases.yaml
sudo rm -rf /var/lib/bases
sudo cp /tmp/bases /usr/local/bin/bases
sudo systemctl start bases
'
```

- [ ] **Step 3: Manual test — setup and registration**

Open `https://<domain>/setup` in browser.

- [ ] Setup page loads (not 404, not 502)
- [ ] Complete setup — invite link shown, URL is `https://<domain>/register?token=...` (no `auth.`)
- [ ] Register page loads at `https://<domain>/register?token=...`
- [ ] Passkey registration succeeds (browser prompts for passkey)
- [ ] Redirected to `/services` after registration

- [ ] **Step 4: Manual test — login**

Log out and log back in.

- [ ] Login page is at `https://<domain>/login` (no `auth.`)
- [ ] Passkey login succeeds
- [ ] Session created, redirected to `/services`
- [ ] Logout works (`POST /auth/logout`)

- [ ] **Step 5: Manual test — OIDC discovery**

```bash
curl -s https://<domain>/.well-known/openid-configuration | python3 -m json.tool | grep issuer
```

- [ ] Returns 200 JSON
- [ ] `"issuer"` field is `"https://<domain>"` (no `auth.`)

```bash
curl -s https://<domain>/jwks.json | python3 -m json.tool | head -5
```

- [ ] Returns 200 JSON with `"keys"` array

- [ ] **Step 6: Manual test — passkey management**

Go to `/settings`.

- [ ] Passkey list shows the registered passkey with "current" badge
- [ ] "Add passkey" button works — browser prompts, new passkey added to list
- [ ] Rename passkey — inline rename works, change persists on reload
- [ ] Delete passkey blocked when it is the current session passkey (error shown)
- [ ] Delete the second passkey (not current) works — list updates

- [ ] **Step 7: Manual test — service install (OIDC flow)**

Install a service that uses bases OIDC.

- [ ] Service receives `OIDC_ISSUER=https://<domain>` (check the service's env)
- [ ] Service OIDC login redirects to `https://<domain>/authorize`
- [ ] Login flow completes, service session created

- [ ] **Step 8: Commit test script reference**

The manual test script is embedded in this plan. No separate commit needed.
