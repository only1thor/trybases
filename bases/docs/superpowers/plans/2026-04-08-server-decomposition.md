# Server Decomposition Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Split the `internal/server/` god-package into 6 focused packages (`web`, `services`, `installer`, `users`, `settings`, `authhandler`) with co-located templates and a thin server shell.

**Architecture:** Each handler package embeds its own templates, registers its own routes via `Register(deps)`, and depends on a shared `web` package for the base layout, static assets, middleware, and template helpers. The existing `server/` becomes a thin wiring layer that calls each package's `Register()`.

**Tech Stack:** Go stdlib (`net/http`, `html/template`, `embed`, `io/fs`), SQLite, HTMX

**Spec:** `docs/superpowers/specs/2026-04-08-server-decomposition-design.md`

---

## File Map

### New files

| File | Responsibility |
|------|---------------|
| `internal/web/web.go` | `Deps` struct, `BasePage`, `NewBasePage()`, `Render()`, `IsHTMXRequest()` |
| `internal/web/middleware.go` | `Wrap()`, `WrapAdmin()`, `dbStore` adapter |
| `internal/web/templates.go` | `ParsePage()`, `ParsePartials()`, embedded base.html, `NoFlashScript` |
| `internal/web/static.go` | Embedded static FS, `ServeStatic()` |
| `internal/web/templates/base.html` | Moved from `server/templates/base.html` |
| `internal/web/static/*` | Moved from `server/static/*` |
| `internal/services/handler.go` | `Register()`, service handlers, data structs |
| `internal/services/store.go` | `ServiceStore` — replaces 6 raw SQL queries |
| `internal/services/handler_test.go` | Tests for service handlers |
| `internal/services/store_test.go` | Tests for ServiceStore |
| `internal/services/templates/*` | `index.html`, `welcome.html`, `services.html`, `service-detail.html`, `service-controls.html`, `service-detail-confirm.html`, `stopped.html` |
| `internal/installer/handler.go` | `Register()`, install handlers |
| `internal/installer/progress.go` | `ProgressManager`, sweep goroutine, progress types |
| `internal/installer/handler_test.go` | Tests for install handlers |
| `internal/installer/templates/*` | `install.html`, `install-preview.html`, `install-progress.html`, `install-error.html`, `install-stale.html` |
| `internal/users/handler.go` | `Register()`, user/invite handlers, data structs |
| `internal/users/handler_test.go` | Tests for user handlers |
| `internal/users/templates/*` | `users.html`, `user-row.html`, `user-edit.html` |
| `internal/settings/handler.go` | `Register()`, settings/passkey handlers, data structs |
| `internal/settings/handler_test.go` | Tests for settings handlers |
| `internal/settings/templates/*` | `settings.html`, `passkey-item.html`, `passkey-item-edit.html` |
| `internal/authhandler/handler.go` | `Register()`, auth login/callback/logout, `dbStore` |
| `internal/authhandler/handler_test.go` | Tests for auth handlers |

### Modified files

| File | Change |
|------|--------|
| `internal/server/server.go` | Gutted to thin shell: `New(deps)`, `Run()`, `Close()`, `ServeHTTP()` |
| `cmd/bases/serve.go` | Build `web.Deps`, pass to `server.New()` |

### Deleted files

| File | Reason |
|------|--------|
| `internal/server/auth.go` | Moved to `internal/authhandler/handler.go` |
| `internal/server/templates/*` (all except removed) | Moved to per-package `templates/` dirs |
| `internal/server/static/*` | Moved to `internal/web/static/` |

### Test file migration

| Current test file | Destination | LOC |
|-------------------|-------------|-----|
| `server_test.go` (install + service tests) | `services/handler_test.go` + `installer/handler_test.go` | 1956 |
| `users_test.go` | `users/handler_test.go` | 1139 |
| `passkeys_test.go` | `settings/handler_test.go` | 550 |
| `settings_test.go` | `settings/handler_test.go` (merge) | 319 |
| `auth_test.go` | `authhandler/handler_test.go` | 353 |
| `auth_integration_test.go` | `authhandler/handler_test.go` (merge) | 358 |
| `admin_gate_test.go` | `users/handler_test.go` (merge) | 121 |
| `welcome_test.go` | `services/handler_test.go` (merge) | 57 |
| `uptime_test.go` | `services/handler_test.go` (merge) | 36 |
| `progress_tracker_test.go` | `installer/handler_test.go` (merge) | 76 |
| `parse_install_error_test.go` | `installer/handler_test.go` (merge) | 49 |
| `pocketid_removal_test.go` | Keep in `server/` (meta-test) | 33 |

---

## Task 1: Create `internal/web` — shared infrastructure

This is the foundation. Everything else depends on it.

**Files:**
- Create: `internal/web/web.go`
- Create: `internal/web/middleware.go`
- Create: `internal/web/templates.go`
- Create: `internal/web/static.go`
- Move: `internal/server/templates/base.html` → `internal/web/templates/base.html`
- Move: `internal/server/static/*` → `internal/web/static/*`

- [ ] **Step 1: Create directory structure and move assets**

```bash
mkdir -p internal/web/templates internal/web/static
cp internal/server/templates/base.html internal/web/templates/base.html
cp -r internal/server/static/* internal/web/static/
```

- [ ] **Step 2: Write `internal/web/web.go`**

```go
package web

import (
	"html/template"
	"log"
	"net/http"

	"bases/internal/auth"
	"bases/internal/authstore"
	"bases/internal/authui"
	"bases/internal/config"
	"bases/internal/install"
	"bases/internal/lifecycle"
	"bases/internal/oidcprovider"

	"database/sql"
)

// Deps is the shared dependency bag passed to each handler package's Register().
type Deps struct {
	DB          *sql.DB
	Config      *config.Config
	Mux         *http.ServeMux
	UserStore   *authstore.UserStore
	InviteStore *authstore.InviteStore
	CredStore   *authstore.CredentialStore
	OIDCClients *authstore.OIDCClientStore
	Incus       install.IncusClient
	Caddy       install.CaddyClient
	InstallCfg  install.Config
	Lifecycle   lifecycle.Deps
	Ceremony    authui.Ceremony
	Provider    *oidcprovider.Provider
}

// BasePage holds fields shared by every full-page template render.
type BasePage struct {
	NoFlashScript template.JS
	ThemePref     string
	IsAdmin       bool
}

// NewBasePage builds a BasePage from the request context.
func NewBasePage(r *http.Request, userStore *authstore.UserStore) BasePage {
	sess, _ := auth.SessionFromContext(r.Context())
	if sess.UserID == "" || userStore == nil {
		return BasePage{NoFlashScript: noFlashScript, ThemePref: "auto"}
	}
	pref, err := userStore.GetThemePref(r.Context(), sess.UserID)
	if err != nil {
		log.Printf("basePage: getting theme pref for %s: %v", sess.UserID, err)
		pref = "auto"
	}
	return BasePage{NoFlashScript: noFlashScript, ThemePref: pref, IsAdmin: auth.IsAdmin(sess)}
}

// Render executes a named template into the response, logging errors consistently.
func Render(w http.ResponseWriter, tmpl *template.Template, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("%s template error: %v", name, err)
	}
}

// IsHTMXRequest reports whether the request was initiated by HTMX.
func IsHTMXRequest(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true"
}
```

- [ ] **Step 3: Write `internal/web/templates.go`**

```go
package web

import (
	"embed"
	"html/template"
	"io/fs"
	"log"
)

//go:embed templates
var baseTemplateFS embed.FS

// noFlashScript is read once at init from the embedded static assets.
var noFlashScript template.JS

func init() {
	raw, err := staticFS.ReadFile("static/no-flash.js")
	if err != nil {
		log.Printf("warning: no-flash.js not found in static assets; dark mode may flash on load")
		raw = []byte{}
	}
	noFlashScript = template.JS(raw) //nolint:gosec // G203: trusted static content embedded at build time
}

// ParsePage parses a full-page template by combining web's base.html
// with page-specific files from the caller's embedded FS.
// The files slice should contain paths relative to the caller's "templates/" dir,
// e.g. ParsePage("index", myFS, "index.html").
func ParsePage(name string, pageFS fs.FS, files ...string) *template.Template {
	// Start with base.html from web's embedded FS.
	tmpl := template.Must(template.ParseFS(baseTemplateFS, "templates/base.html"))
	// Add page-specific templates from the caller's FS.
	pageSub, err := fs.Sub(pageFS, "templates")
	if err != nil {
		panic("web.ParsePage: " + err.Error())
	}
	template.Must(tmpl.ParseFS(pageSub, files...))
	return tmpl
}

// ParsePartials parses standalone partial templates from the caller's FS.
// These are used for HTMX fragment responses (not wrapped in base.html).
func ParsePartials(pageFS fs.FS, files ...string) *template.Template {
	pageSub, err := fs.Sub(pageFS, "templates")
	if err != nil {
		panic("web.ParsePartials: " + err.Error())
	}
	return template.Must(template.ParseFS(pageSub, files...))
}
```

- [ ] **Step 4: Write `internal/web/static.go`**

```go
package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static
var staticFS embed.FS

// ServeStatic registers GET /static/ on the mux to serve embedded static assets.
func ServeStatic(mux *http.ServeMux) {
	sub, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(sub))))
}
```

- [ ] **Step 5: Write `internal/web/middleware.go`**

```go
package web

import (
	"context"
	"database/sql"
	"net/http"

	"bases/internal/auth"
	"bases/internal/config"
	dbpkg "bases/internal/db"
)

// DBStore adapts *sql.DB to auth.SessionStore.
type DBStore struct{ DB *sql.DB }

func (s *DBStore) GetSession(ctx context.Context, id string) (dbpkg.Session, error) {
	return dbpkg.GetSession(ctx, s.DB, id)
}

func (s *DBStore) CreateSession(ctx context.Context, sess dbpkg.Session) error {
	return dbpkg.CreateSession(ctx, s.DB, sess)
}

func (s *DBStore) DeleteSession(ctx context.Context, id string) error {
	return dbpkg.DeleteSession(ctx, s.DB, id)
}

func (s *DBStore) DeleteSessionsByUserID(ctx context.Context, userID string) error {
	return dbpkg.DeleteSessionsByUserID(ctx, s.DB, userID)
}

// Wrap returns middleware requiring a valid session.
// No-op if OIDC is not configured (cfg.OIDC.Issuer == "").
func Wrap(cfg *config.Config, db *sql.DB) func(http.HandlerFunc) http.Handler {
	return func(h http.HandlerFunc) http.Handler {
		if cfg.OIDC.Issuer == "" {
			return h
		}
		store := &DBStore{DB: db}
		return auth.RequireSession(store, h)
	}
}

// WrapAdmin returns middleware requiring session + admin role.
// No-op if OIDC is not configured.
func WrapAdmin(cfg *config.Config, db *sql.DB) func(http.HandlerFunc) http.Handler {
	return func(h http.HandlerFunc) http.Handler {
		if cfg.OIDC.Issuer == "" {
			return h
		}
		store := &DBStore{DB: db}
		return auth.RequireSession(store, auth.RequireAdmin(h))
	}
}
```

- [ ] **Step 6: Verify it compiles**

```bash
cd /home/arne/source/bases/bases && go build ./internal/web/...
```

- [ ] **Step 7: Commit**

```bash
git add internal/web/
git commit -m "refactor: create internal/web package with shared infra

Extracts BasePage, Render, ParsePage, ParsePartials, middleware
(Wrap/WrapAdmin), static asset serving, and base.html into a shared
web package. This is the foundation for the server decomposition.

Ref: #38"
```

---

## Task 2: Extract `internal/authhandler`

The smallest handler group (3 handlers, ~160 LOC). Validates the pattern before tackling bigger packages.

**Files:**
- Create: `internal/authhandler/handler.go`
- Create: `internal/authhandler/handler_test.go`

- [ ] **Step 1: Write `internal/authhandler/handler.go`**

Move `handleAuthLogin`, `handleAuthCallback`, `handleAuthLogout` from `server/auth.go`. The `dbStore` adapter is already in `web/middleware.go` as `DBStore`, so use that.

```go
package authhandler

import (
	"encoding/base64"
	"log"
	"net/http"
	"time"

	"bases/internal/auth"
	"bases/internal/authstore"
	dbpkg "bases/internal/db"
	"bases/internal/web"
)

type handlers struct {
	deps web.Deps
}

// Register adds auth routes to the mux. No middleware — these are public.
func Register(deps web.Deps) {
	h := &handlers{deps: deps}
	deps.Mux.HandleFunc("GET /auth/login", h.handleAuthLogin)
	deps.Mux.HandleFunc("GET /auth/callback", h.handleAuthCallback)
	deps.Mux.HandleFunc("POST /auth/logout", h.handleAuthLogout)
}

func (h *handlers) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	state, err := auth.NewStateToken()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.StateCookieName,
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		MaxAge:   300,
	})
	http.Redirect(w, r, auth.BuildAuthURL(h.deps.Config.OIDC, state), http.StatusFound)
}

func (h *handlers) handleAuthCallback(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("error") != "" {
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}
	stateCookie, err := r.Cookie(auth.StateCookieName)
	if err != nil {
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}
	if r.URL.Query().Get("state") != stateCookie.Value {
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:   auth.StateCookieName,
		Value:  "",
		Path:   "/",
		MaxAge: -1,
	})
	code := r.URL.Query().Get("code")
	token, err := auth.ExchangeCode(r.Context(), h.deps.Config.OIDC, code)
	if err != nil {
		log.Printf("auth: token exchange failed: %v", err)
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}
	info, err := auth.FetchUserinfo(r.Context(), h.deps.Config.OIDC.Issuer, token)
	if err != nil {
		log.Printf("auth: userinfo fetch failed: %v", err)
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}
	sessionID, err := auth.NewSessionID()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	now := time.Now().UTC()
	credentialID := ""
	if h.deps.CredStore != nil {
		if creds, lookupErr := h.deps.CredStore.GetByUserID(r.Context(), info.Sub); lookupErr == nil {
			const recentWindow = 2 * time.Minute
			for _, c := range creds {
				if !c.LastUsedAt.IsZero() && time.Since(c.LastUsedAt) < recentWindow {
					credentialID = base64.RawURLEncoding.EncodeToString(c.ID)
					break
				}
			}
		}
	}
	sess := dbpkg.Session{
		ID:           sessionID,
		UserID:       info.Sub,
		Username:     info.Username,
		Groups:       info.Groups,
		CredentialID: credentialID,
		CreatedAt:    now,
		ExpiresAt:    now.Add(8 * time.Hour),
	}
	store := &web.DBStore{DB: h.deps.DB}
	if err := store.CreateSession(r.Context(), sess); err != nil {
		log.Printf("auth: creating session: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    sessionID,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		MaxAge:   int((8 * time.Hour).Seconds()),
	})
	http.Redirect(w, r, "/", http.StatusFound)
}

func (h *handlers) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(auth.SessionCookieName)
	if err == nil {
		store := &web.DBStore{DB: h.deps.DB}
		if delErr := store.DeleteSession(r.Context(), cookie.Value); delErr != nil {
			log.Printf("auth: deleting session: %v", delErr)
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:   auth.SessionCookieName,
		Value:  "",
		Path:   "/",
		MaxAge: -1,
	})
	http.Redirect(w, r, "/auth/login", http.StatusFound)
}
```

- [ ] **Step 2: Move tests from `server/auth_test.go` and `server/auth_integration_test.go` to `internal/authhandler/handler_test.go`**

Copy both test files, update the package to `authhandler_test`, and update the test helpers to build `web.Deps` and call `authhandler.Register()` instead of `server.New()`. The tests should use `httptest.NewRecorder` + `mux.ServeHTTP()` pattern.

- [ ] **Step 3: Remove auth handlers from `server/auth.go`**

Delete `internal/server/auth.go` entirely. The `dbStore` type and the three handlers have moved.

- [ ] **Step 4: Remove auth routes from `server.go` routes()**

Remove these three lines from `routes()`:
```go
s.mux.HandleFunc("GET /auth/login", s.handleAuthLogin)
s.mux.HandleFunc("GET /auth/callback", s.handleAuthCallback)
s.mux.HandleFunc("POST /auth/logout", s.handleAuthLogout)
```

- [ ] **Step 5: Wire `authhandler.Register(deps)` in `server.go` New()**

Add `authhandler.Register(deps)` call after constructing the deps.

- [ ] **Step 6: Run tests**

```bash
go test ./internal/authhandler/... ./internal/server/... -count=1
golangci-lint run ./internal/authhandler/... ./internal/server/...
```

- [ ] **Step 7: Commit**

```bash
git add internal/authhandler/ internal/server/
git commit -m "refactor: extract authhandler package from server

Moves handleAuthLogin, handleAuthCallback, handleAuthLogout and
their tests into internal/authhandler. Deletes server/auth.go.

Ref: #38"
```

---

## Task 3: Extract `internal/settings`

Self-contained settings + passkey CRUD. No raw SQL. Uses `wrap` middleware (user-level).

**Files:**
- Create: `internal/settings/handler.go`
- Create: `internal/settings/handler_test.go`
- Move templates: `settings.html`, `passkey-item.html`, `passkey-item-edit.html`

- [ ] **Step 1: Move templates**

```bash
mkdir -p internal/settings/templates
cp internal/server/templates/settings.html internal/settings/templates/
cp internal/server/templates/passkey-item.html internal/settings/templates/
cp internal/server/templates/passkey-item-edit.html internal/settings/templates/
```

- [ ] **Step 2: Write `internal/settings/handler.go`**

Move from `server.go`:
- Types: `passkeyRow`, `settingsData`
- Handlers: `handleSettings`, `handleUpdateSettings`, `handleBeginAddPasskey`, `handleFinishAddPasskey`, `handleRenamePasskey`, `handleDeletePasskey`, `handleGetPasskeyEdit`, `handleGetPasskeyItem` (lines 1117-1393)
- Use `web.BasePage`, `web.Render`, `web.IsHTMXRequest`, `web.Wrap`
- Embed templates via `//go:embed templates`

The `handlers` struct needs: `deps web.Deps`, `pages map[string]*template.Template`, `partials *template.Template`.

```go
func Register(deps web.Deps) {
	h := &handlers{
		deps: deps,
		pages: map[string]*template.Template{
			"settings": web.ParsePage("settings", templateFS, "settings.html", "passkey-item.html"),
		},
		partials: web.ParsePartials(templateFS, "passkey-item.html", "passkey-item-edit.html"),
	}
	wrap := web.Wrap(deps.Config, deps.DB)
	deps.Mux.Handle("GET /settings", wrap(h.handleSettings))
	deps.Mux.Handle("POST /settings", wrap(h.handleUpdateSettings))
	deps.Mux.Handle("GET /settings/passkeys/begin-add", wrap(h.handleBeginAddPasskey))
	deps.Mux.Handle("POST /settings/passkeys/finish-add", wrap(h.handleFinishAddPasskey))
	deps.Mux.Handle("GET /settings/passkeys/{credid}/edit", wrap(h.handleGetPasskeyEdit))
	deps.Mux.Handle("GET /settings/passkeys/{credid}", wrap(h.handleGetPasskeyItem))
	deps.Mux.Handle("POST /settings/passkeys/{credid}/rename", wrap(h.handleRenamePasskey))
	deps.Mux.Handle("POST /settings/passkeys/{credid}/delete", wrap(h.handleDeletePasskey))
}
```

- [ ] **Step 3: Move tests from `server/settings_test.go` and `server/passkeys_test.go`**

Merge into `internal/settings/handler_test.go`. Update package to `settings_test`. Adapt test helpers to build `web.Deps` and call `settings.Register()`.

- [ ] **Step 4: Remove settings handlers and routes from `server.go`**

Remove `passkeyRow`, `settingsData` types, all 8 handlers, and the 8 settings route registrations.

- [ ] **Step 5: Delete moved templates from server/templates/**

```bash
rm internal/server/templates/settings.html
rm internal/server/templates/passkey-item.html
rm internal/server/templates/passkey-item-edit.html
```

- [ ] **Step 6: Wire `settings.Register(deps)` in server.go**

- [ ] **Step 7: Run tests**

```bash
go test ./internal/settings/... ./internal/server/... -count=1
golangci-lint run ./internal/settings/... ./internal/server/...
```

- [ ] **Step 8: Commit**

```bash
git commit -m "refactor: extract settings package from server

Moves settings page, theme preferences, and passkey CRUD (8 handlers)
into internal/settings with co-located templates.

Ref: #38"
```

---

## Task 4: Extract `internal/users`

User management, admin role toggling, invites. Uses `wrapAdmin` middleware. Depends on `web.DBStore` for session deletion on role changes.

**Files:**
- Create: `internal/users/handler.go`
- Create: `internal/users/handler_test.go`
- Move templates: `users.html`, `user-row.html`, `user-edit.html`

- [ ] **Step 1: Move templates**

```bash
mkdir -p internal/users/templates
cp internal/server/templates/users.html internal/users/templates/
cp internal/server/templates/user-row.html internal/users/templates/
cp internal/server/templates/user-edit.html internal/users/templates/
```

- [ ] **Step 2: Write `internal/users/handler.go`**

Move from `server.go`:
- Types: `userRow`, `usersData`, `inviteResultData`, `userPasskeyRow`, `userEditData` (lines 371-411)
- Constants: `inviteTTL`
- Handlers: `handleUsers`, `handleUserEdit`, `handleUpdateUser`, `handleGrantAdmin`, `handleRevokeAdmin`, `handleToggleAdmin`, `handleRemoveUser`, `handleRemovePasskey`, `handleUserInvite`, `handleInviteUser`, `blockIfLastAdmin` (lines 1029-1693)
- Uses `web.DBStore` for `DeleteSessionsByUserID` calls in grant/revoke/toggle/remove

```go
func Register(deps web.Deps) {
	h := &handlers{
		deps: deps,
		pages: map[string]*template.Template{
			"users":     web.ParsePage("users", templateFS, "users.html", "user-row.html"),
			"user-edit": web.ParsePage("user-edit", templateFS, "user-edit.html"),
		},
		partials: web.ParsePartials(templateFS, "user-row.html", "user-edit.html"),
	}
	wrapAdmin := web.WrapAdmin(deps.Config, deps.DB)
	deps.Mux.Handle("GET /users", wrapAdmin(h.handleUsers))
	deps.Mux.Handle("GET /users/{id}", wrapAdmin(h.handleUserEdit))
	deps.Mux.Handle("POST /users/{id}", wrapAdmin(h.handleUpdateUser))
	deps.Mux.Handle("POST /users/{id}/grant-admin", wrapAdmin(h.handleGrantAdmin))
	deps.Mux.Handle("POST /users/{id}/revoke-admin", wrapAdmin(h.handleRevokeAdmin))
	deps.Mux.Handle("DELETE /users/{id}", wrapAdmin(h.handleRemoveUser))
	deps.Mux.Handle("POST /users/{id}/remove", wrapAdmin(h.handleRemoveUser))
	deps.Mux.Handle("POST /users/{id}/invite", wrapAdmin(h.handleUserInvite))
	deps.Mux.Handle("DELETE /users/{id}/passkeys/{credid}", wrapAdmin(h.handleRemovePasskey))
	deps.Mux.Handle("POST /users/{id}/passkeys/{credid}/remove", wrapAdmin(h.handleRemovePasskey))
	deps.Mux.Handle("POST /users/{id}/admin-toggle", wrapAdmin(h.handleToggleAdmin))
	deps.Mux.Handle("POST /users/invite", wrapAdmin(h.handleInviteUser))
}
```

- [ ] **Step 3: Move tests from `server/users_test.go` and `server/admin_gate_test.go`**

Merge into `internal/users/handler_test.go`. Update package and test helpers.

- [ ] **Step 4: Remove user handlers, types, and routes from `server.go`**

- [ ] **Step 5: Delete moved templates from server/templates/**

- [ ] **Step 6: Wire `users.Register(deps)` in server.go**

- [ ] **Step 7: Run tests**

```bash
go test ./internal/users/... ./internal/server/... -count=1
golangci-lint run ./internal/users/... ./internal/server/...
```

- [ ] **Step 8: Commit**

```bash
git commit -m "refactor: extract users package from server

Moves user management, admin role toggling, and invite handlers
(12 handlers) into internal/users with co-located templates.

Ref: #38"
```

---

## Task 5: Create `internal/services` with ServiceStore

The service handlers have raw SQL queries. First create the store, then extract the handlers.

**Files:**
- Create: `internal/services/store.go`
- Create: `internal/services/store_test.go`
- Create: `internal/services/handler.go`
- Create: `internal/services/handler_test.go`
- Move templates: `index.html`, `welcome.html`, `services.html`, `service-detail.html`, `service-controls.html`, `service-detail-confirm.html`, `stopped.html`

- [ ] **Step 1: Write the store tests `internal/services/store_test.go`**

Test `ListSummary`, `ListWithUptime`, `GetStatus`, `GetDetail`, `Exists` against an in-memory SQLite database. Seed test data with direct SQL inserts.

- [ ] **Step 2: Write `internal/services/store.go`**

```go
package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var ErrServiceNotFound = errors.New("services: not found")

type ServiceStore struct {
	db *sql.DB
}

func NewServiceStore(db *sql.DB) *ServiceStore {
	return &ServiceStore{db: db}
}

type ServiceSummary struct {
	Name      string
	Subdomain string
	Image     string
	Status    string
}

type ServiceDetail struct {
	Subdomain string
	Image     string
	Status    string
	StartedAt *time.Time
}

func (s *ServiceStore) ListSummary(ctx context.Context) ([]ServiceSummary, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT name, subdomain, image, status FROM services ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("services: list summary: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var result []ServiceSummary
	for rows.Next() {
		var svc ServiceSummary
		if err := rows.Scan(&svc.Name, &svc.Subdomain, &svc.Image, &svc.Status); err != nil {
			return nil, fmt.Errorf("services: scan summary: %w", err)
		}
		result = append(result, svc)
	}
	return result, rows.Err()
}

// ServiceWithUptime extends ServiceSummary with a parsed start time.
type ServiceWithUptime struct {
	ServiceSummary
	StartedAt *time.Time
}

func (s *ServiceStore) ListWithUptime(ctx context.Context) ([]ServiceWithUptime, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT name, subdomain, image, status, started_at FROM services ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("services: list with uptime: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var result []ServiceWithUptime
	for rows.Next() {
		var svc ServiceWithUptime
		var startedAtStr *string
		if err := rows.Scan(&svc.Name, &svc.Subdomain, &svc.Image, &svc.Status, &startedAtStr); err != nil {
			return nil, fmt.Errorf("services: scan with uptime: %w", err)
		}
		if startedAtStr != nil {
			if t, parseErr := time.Parse(time.RFC3339, *startedAtStr); parseErr == nil {
				svc.StartedAt = &t
			}
		}
		result = append(result, svc)
	}
	return result, rows.Err()
}

func (s *ServiceStore) GetStatus(ctx context.Context, name string) (string, error) {
	var status string
	err := s.db.QueryRowContext(ctx,
		"SELECT status FROM services WHERE name=?", name).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrServiceNotFound
	}
	if err != nil {
		return "", fmt.Errorf("services: get status: %w", err)
	}
	return status, nil
}

func (s *ServiceStore) GetDetail(ctx context.Context, name string) (*ServiceDetail, error) {
	var d ServiceDetail
	var startedAtStr *string
	err := s.db.QueryRowContext(ctx,
		"SELECT subdomain, image, status, started_at FROM services WHERE name=?", name,
	).Scan(&d.Subdomain, &d.Image, &d.Status, &startedAtStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrServiceNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("services: get detail: %w", err)
	}
	if startedAtStr != nil {
		if t, parseErr := time.Parse(time.RFC3339, *startedAtStr); parseErr == nil {
			d.StartedAt = &t
		}
	}
	return &d, nil
}

func (s *ServiceStore) Exists(ctx context.Context, name string) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM services WHERE name=?", name).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("services: exists: %w", err)
	}
	return count > 0, nil
}
```

- [ ] **Step 3: Run store tests**

```bash
go test ./internal/services/... -count=1 -run TestServiceStore
```

- [ ] **Step 4: Move templates**

```bash
mkdir -p internal/services/templates
cp internal/server/templates/index.html internal/services/templates/
cp internal/server/templates/welcome.html internal/services/templates/
cp internal/server/templates/services.html internal/services/templates/
cp internal/server/templates/service-detail.html internal/services/templates/
cp internal/server/templates/service-controls.html internal/services/templates/
cp internal/server/templates/service-detail-confirm.html internal/services/templates/
cp internal/server/templates/stopped.html internal/services/templates/
```

- [ ] **Step 5: Write `internal/services/handler.go`**

Move from `server.go`:
- Types: `serviceRow`, `indexData`, `servicesData`, `serviceDetailData`, `serviceControlsData`, `logSource`, `envVar`, `storageEntry` (lines 196-450)
- Helpers: `formatUptime` (lines 525-539)
- Handlers: `handleIndex`, `handleServices`, `handleServiceStart`, `handleServiceStop`, `handleServiceDestroy`, `handleStoppedPage`, `handleServiceDetail`, `handleServiceDestroyConfirm`, `handleServiceLogsStream`, `serveServiceControls` (lines 541-632, 954-1027, 1703-1972)
- Replace raw SQL with `ServiceStore` calls

```go
func Register(deps web.Deps) {
	store := NewServiceStore(deps.DB)
	h := &handlers{
		deps:  deps,
		store: store,
		pages: map[string]*template.Template{
			"index":                  web.ParsePage("index", templateFS, "index.html"),
			"services":               web.ParsePage("services", templateFS, "services.html"),
			"service-detail":         web.ParsePage("service-detail", templateFS, "service-detail.html", "service-controls.html"),
			"service-detail-confirm": web.ParsePage("service-detail-confirm", templateFS, "service-detail-confirm.html"),
		},
		partials: web.ParsePartials(templateFS, "service-controls.html", "stopped.html"),
	}
	wrap := web.Wrap(deps.Config, deps.DB)
	wrapAdmin := web.WrapAdmin(deps.Config, deps.DB)

	deps.Mux.Handle("GET /{$}", wrap(h.handleIndex))
	deps.Mux.Handle("GET /services", wrap(h.handleServices))
	deps.Mux.Handle("POST /services/{name}/start", wrapAdmin(h.handleServiceStart))
	deps.Mux.Handle("POST /services/{name}/stop", wrapAdmin(h.handleServiceStop))
	deps.Mux.Handle("DELETE /services/{name}", wrapAdmin(h.handleServiceDestroy))
	deps.Mux.Handle("POST /services/{name}/destroy", wrapAdmin(h.handleServiceDestroy))
	deps.Mux.Handle("GET /services/{name}/destroy/confirm", wrapAdmin(h.handleServiceDestroyConfirm))
	deps.Mux.Handle("GET /services/{name}", wrapAdmin(h.handleServiceDetail))
	deps.Mux.Handle("GET /services/{name}/logs/stream", wrapAdmin(h.handleServiceLogsStream))
	deps.Mux.Handle("GET /stopped/{name}", http.HandlerFunc(h.handleStoppedPage))
}
```

- [ ] **Step 6: Move tests from `server_test.go` (service/lifecycle tests), `welcome_test.go`, `uptime_test.go`**

Move to `internal/services/handler_test.go`. The service-related tests in `server_test.go` are the ones testing `/`, `/services`, `/services/{name}/*` endpoints. Keep install-related tests in server_test.go for now (they move in Task 6).

- [ ] **Step 7: Remove service handlers, types, and routes from `server.go`**

- [ ] **Step 8: Delete moved templates from server/templates/**

- [ ] **Step 9: Wire `services.Register(deps)` in server.go**

- [ ] **Step 10: Run tests**

```bash
go test ./internal/services/... ./internal/server/... -count=1
golangci-lint run ./internal/services/... ./internal/server/...
```

- [ ] **Step 11: Commit**

```bash
git commit -m "refactor: extract services package from server

Moves service listing, detail, lifecycle handlers (10 handlers) and
ServiceStore into internal/services with co-located templates.
Replaces 6 raw SQL queries with ServiceStore methods.

Ref: #38"
```

---

## Task 6: Extract `internal/installer`

The most complex extraction — includes the progress tracking system with goroutines and mutexes.

**Files:**
- Create: `internal/installer/handler.go`
- Create: `internal/installer/progress.go`
- Create: `internal/installer/handler_test.go`
- Move templates: `install.html`, `install-preview.html`, `install-progress.html`, `install-error.html`, `install-stale.html`

- [ ] **Step 1: Move templates**

```bash
mkdir -p internal/installer/templates
cp internal/server/templates/install.html internal/installer/templates/
cp internal/server/templates/install-preview.html internal/installer/templates/
cp internal/server/templates/install-progress.html internal/installer/templates/
cp internal/server/templates/install-error.html internal/installer/templates/
cp internal/server/templates/install-stale.html internal/installer/templates/
```

- [ ] **Step 2: Write `internal/installer/progress.go`**

Move from `server.go`:
- Types: `progressLine`, `progressTracker`, `installProgress`, `progressData` (lines 235-369)
- Constants: `classActive`, `classDone`, `classError`, `classPending`, `installStepKeys`, `defaultSourcesDir`
- Functions: `newProgressTracker`, `parseInstallError` (lines 247-322)
- `ProgressManager` struct wrapping the `progresses` map, `progressesMu`, `sweepDone`, `sweepProgresses()` goroutine

```go
package installer

// ProgressManager manages in-flight install progress entries.
type ProgressManager struct {
	progresses map[string]*installProgress
	mu         sync.RWMutex
	sweepDone  chan struct{}
}

func NewProgressManager() *ProgressManager {
	pm := &ProgressManager{
		progresses: make(map[string]*installProgress),
		sweepDone:  make(chan struct{}),
	}
	go pm.sweep()
	return pm
}

func (pm *ProgressManager) Close() {
	close(pm.sweepDone)
}

// InjectProgress inserts a fake in-progress install entry for testing.
func (pm *ProgressManager) InjectProgress(id string, cancel context.CancelFunc) {
	pm.mu.Lock()
	pm.progresses[id] = &installProgress{ID: id, Name: "test", cancelFunc: cancel}
	pm.mu.Unlock()
}
```

- [ ] **Step 3: Write `internal/installer/handler.go`**

Move from `server.go`:
- Types: `installPageData`, `previewData`, `errorData` (lines 220-226, 641-652)
- Helpers: `expandShorthand`, `shorthandRE` (lines 47-56)
- Handlers: `handleInstall`, `handleInstallPreview`, `handleInstallRun`, `handleInstallProgress`, `handleInstallCancel`, `handleInstallCleanup`, `doInstall`, `serveInstallError`, `serveInstallPreview` (lines 634-951)

```go
// Installer holds the handler state and progress manager.
type Installer struct {
	deps     web.Deps
	pm       *ProgressManager
	pages    map[string]*template.Template
	partials *template.Template
}

// Register adds install routes and returns the Installer (for Close()).
func Register(deps web.Deps) *Installer {
	inst := &Installer{
		deps: deps,
		pm:   NewProgressManager(),
		pages: map[string]*template.Template{
			"install": web.ParsePage("install", templateFS, "install.html", "install-preview.html", "install-progress.html"),
		},
		partials: web.ParsePartials(templateFS,
			"install-preview.html", "install-error.html",
			"install-stale.html", "install-progress.html"),
	}
	wrapAdmin := web.WrapAdmin(deps.Config, deps.DB)
	deps.Mux.Handle("GET /install", wrapAdmin(inst.handleInstall))
	deps.Mux.Handle("POST /install/preview", wrapAdmin(inst.handleInstallPreview))
	deps.Mux.Handle("POST /install/run", wrapAdmin(inst.handleInstallRun))
	deps.Mux.Handle("GET /install/progress/{id}", wrapAdmin(inst.handleInstallProgress))
	deps.Mux.Handle("POST /install/cleanup", wrapAdmin(inst.handleInstallCleanup))
	deps.Mux.Handle("DELETE /install/{id}", wrapAdmin(inst.handleInstallCancel))
	deps.Mux.Handle("POST /install/{id}/cancel", wrapAdmin(inst.handleInstallCancel))
	return inst
}

func (inst *Installer) Close() {
	inst.pm.Close()
}
```

- [ ] **Step 4: Move tests from remaining `server_test.go` (install tests) + `progress_tracker_test.go` + `parse_install_error_test.go`**

Move to `internal/installer/handler_test.go`. Update test helpers.

- [ ] **Step 5: Remove install handlers, types, progress tracking, and routes from `server.go`**

This should remove the bulk of remaining code from `server.go`.

- [ ] **Step 6: Delete moved templates from server/templates/**

- [ ] **Step 7: Update server.go to wire installer and manage its lifecycle**

```go
type Server struct {
	mux       *http.ServeMux
	installer *installer.Installer
}

func (s *Server) Close() {
	s.installer.Close()
}
```

- [ ] **Step 8: Run tests**

```bash
go test ./internal/installer/... ./internal/server/... -count=1
golangci-lint run ./internal/installer/... ./internal/server/...
```

- [ ] **Step 9: Commit**

```bash
git commit -m "refactor: extract installer package from server

Moves install flow handlers (7 handlers), progress tracking
(ProgressManager, sweep goroutine), and related types into
internal/installer with co-located templates.

Ref: #38"
```

---

## Task 7: Slim `server.go` to wiring shell + update `cmd/bases/serve.go`

At this point, `server.go` should only contain `New()`, `Run()`, `Close()`, `ServeHTTP()`, healthz, and OIDC/authui route registration.

**Files:**
- Modify: `internal/server/server.go`
- Modify: `cmd/bases/serve.go`

- [ ] **Step 1: Rewrite `server.go` to thin shell**

```go
package server

import (
	"net/http"

	"bases/internal/authhandler"
	"bases/internal/authui"
	"bases/internal/installer"
	"bases/internal/oidcprovider"
	"bases/internal/services"
	"bases/internal/settings"
	"bases/internal/users"
	"bases/internal/web"
)

type Server struct {
	mux       *http.ServeMux
	installer *installer.Installer
}

func New(deps web.Deps) *Server {
	web.ServeStatic(deps.Mux)

	inst := installer.Register(deps)
	services.Register(deps)
	users.Register(deps)
	settings.Register(deps)
	authhandler.Register(deps)

	deps.Mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	// Register OIDC provider and auth UI routes if configured.
	if deps.Provider != nil && deps.Ceremony != nil {
		auiHandler := authui.New(deps.Ceremony, deps.Provider, deps.Config.Domain,
			deps.UserStore, deps.CredStore, deps.InviteStore)
		deps.Mux.Handle("GET /login", auiHandler)
		deps.Mux.Handle("GET /login/begin", auiHandler)
		deps.Mux.Handle("POST /login", auiHandler)
		deps.Mux.Handle("GET /register", auiHandler)
		deps.Mux.Handle("GET /register/begin", auiHandler)
		deps.Mux.Handle("POST /register", auiHandler)
		deps.Mux.Handle("POST /client-error", auiHandler)

		oidcHandler := deps.Provider.Handler()
		deps.Mux.Handle("GET /.well-known/", oidcHandler)
		deps.Mux.Handle("GET /authorize", oidcHandler)
		deps.Mux.Handle("GET /authorize/callback", oidcHandler)
		deps.Mux.Handle("POST /token", oidcHandler)
		deps.Mux.Handle("GET /userinfo", oidcHandler)
		deps.Mux.Handle("POST /userinfo", oidcHandler)
		deps.Mux.Handle("GET /jwks.json", oidcHandler)
		deps.Mux.Handle("GET /ready", oidcHandler)
		deps.Mux.Handle("POST /oauth/introspect", oidcHandler)
		deps.Mux.Handle("POST /revoke", oidcHandler)
		deps.Mux.Handle("GET /end_session", oidcHandler)
		deps.Mux.Handle("POST /end_session", oidcHandler)
		deps.Mux.Handle("POST /device_authorization", oidcHandler)
	}

	return &Server{mux: deps.Mux, installer: inst}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) Run(addr string) error {
	return http.ListenAndServe(addr, s) //nolint:gosec
}

func (s *Server) Close() {
	s.installer.Close()
}
```

- [ ] **Step 2: Update `cmd/bases/serve.go` to build `web.Deps`**

Replace the 13-parameter `server.New()` call with:

```go
deps := web.Deps{
	DB:          database,
	Config:      cfg,
	Mux:         http.NewServeMux(),
	UserStore:   userStore,
	InviteStore: inviteStore,
	CredStore:   credStore,
	OIDCClients: oidcClients,
	Incus:       incusClient,
	Caddy:       caddyClient,
	InstallCfg:  installCfg,
	Lifecycle:   lcDeps,
	Ceremony:    ceremony,
	Provider:    provider,
}
srv := server.New(deps)
```

Note: `server.Run()` signature changes — it now takes `addr string` since `cfg` is no longer stored on the server. Update the call:
```go
if err := srv.Run(cfg.Listen); err != nil {
```

- [ ] **Step 3: Delete remaining old templates and static from server/**

```bash
rm -rf internal/server/templates/ internal/server/static/
```

Only `pocketid_removal_test.go` should remain in `internal/server/` alongside `server.go` and a minimal `server_test.go`.

- [ ] **Step 4: Clean up old test files from server/**

Delete all test files that were moved to handler packages. Keep only `pocketid_removal_test.go` and a minimal `server_test.go` with a smoke test (healthz returns 200).

- [ ] **Step 5: Run full test suite**

```bash
go test ./... -count=1
golangci-lint run ./...
```

- [ ] **Step 6: Verify build**

```bash
go build ./cmd/bases/...
```

- [ ] **Step 7: Commit**

```bash
git commit -m "refactor: slim server.go to wiring shell, update serve.go

server.New() now takes web.Deps instead of 13 positional parameters.
server.go is ~80 LOC — route registration for OIDC/authui plus
healthz. All handler logic lives in dedicated packages.

Ref: #38"
```

---

## Task 8: Final verification and cleanup

- [ ] **Step 1: Run full test suite**

```bash
go test ./... -count=1 -v 2>&1 | tail -50
```

- [ ] **Step 2: Run linter**

```bash
golangci-lint run ./...
```

- [ ] **Step 3: Verify no template files remain in server/**

```bash
ls internal/server/templates/ 2>&1  # should fail or be empty
ls internal/server/static/ 2>&1     # should fail or be empty
```

- [ ] **Step 4: Verify server.go line count**

```bash
wc -l internal/server/server.go  # target: under 150 LOC
```

- [ ] **Step 5: Verify no circular imports**

```bash
go build ./...
```

- [ ] **Step 6: Verify each package has templates**

```bash
ls internal/services/templates/
ls internal/installer/templates/
ls internal/users/templates/
ls internal/settings/templates/
ls internal/web/templates/
ls internal/web/static/
```

- [ ] **Step 7: Commit any cleanup**

```bash
git commit -m "refactor: server decomposition cleanup

Ref: #38"
```
