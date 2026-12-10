# Server Package Decomposition

**Date:** 2026-04-08
**Status:** Draft
**Issue:** [#38](https://code.bas.es/bases/bases/issues/38)

## Problem

`internal/server/` is a god-package: 7,181 LOC, 24+ data structs, 48 HTTP handlers, and a 13-parameter constructor. It mixes service management, user management, passkey management, install orchestration, settings, and auth into a single package. `server.go` alone is ~1,970 LOC.

This makes the codebase hard to navigate, hard to test in isolation, and risky to extend.

## Design

Split `server/` into 6 focused handler packages plus a shared `web` package. Each handler package co-locates its templates, registers its own routes, and depends only on what it uses. A thin `server/` shell wires everything together.

### Package Layout

```
internal/
├── web/                         Shared infra: layout, static, middleware, helpers
│   ├── web.go                   BasePage, Deps, Wrap/WrapAdmin, Render, ParsePage
│   ├── templates/
│   │   └── base.html
│   └── static/
│       ├── style.css
│       ├── auth.css
│       ├── htmx.min.js
│       ├── no-flash.js
│       ├── theme.js
│       └── fonts/
│
├── services/                    Service lifecycle UI
│   ├── handler.go               Register(), 8 handlers
│   ├── store.go                 ServiceStore (replaces raw SQL in server.go)
│   ├── templates/
│   │   ├── index.html
│   │   ├── welcome.html
│   │   ├── services.html
│   │   ├── service-detail.html
│   │   ├── service-controls.html
│   │   ├── service-detail-confirm.html
│   │   └── stopped.html
│   └── handler_test.go
│
├── installer/                   Install flow + progress tracking
│   ├── handler.go               Register(), 6 handlers
│   ├── progress.go              Progress map, sweep goroutine, mutex
│   ├── templates/
│   │   ├── install.html
│   │   ├── install-preview.html
│   │   ├── install-progress.html
│   │   ├── install-error.html
│   │   └── install-stale.html
│   └── handler_test.go
│
├── users/                       User & invite management
│   ├── handler.go               Register(), 9 handlers
│   ├── templates/
│   │   ├── users.html
│   │   ├── user-row.html
│   │   └── user-edit.html
│   └── handler_test.go
│
├── settings/                    Per-user settings + passkey CRUD
│   ├── handler.go               Register(), 8 handlers
│   ├── templates/
│   │   ├── settings.html
│   │   ├── passkey-item.html
│   │   └── passkey-item-edit.html
│   └── handler_test.go
│
├── authhandler/                 OIDC login/callback/logout
│   ├── handler.go               Register(), 3 handlers, dbStore adapter
│   └── handler_test.go
│
└── server/                      Thin wiring shell
    ├── server.go                New(), Run(), Close() (~150 LOC)
    └── server_test.go           Smoke tests only
```

### The `web` Package

The shared foundation. Owns `base.html`, static assets, middleware, and template helpers.

```go
package web

// Deps is the shared dependency bag. Each handler package's Register()
// receives this and picks what it needs.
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
}

// BasePage holds fields embedded in every full-page template render.
type BasePage struct {
    NoFlashScript template.JS
    ThemePref     string
    IsAdmin       bool
}

// NewBasePage builds a BasePage from the request context.
// Reads session, queries theme preference, determines admin status.
// Falls back to ThemePref="auto" on any error.
func NewBasePage(r *http.Request, userStore *authstore.UserStore) BasePage

// ParsePage parses a full-page template by chaining web's base.html
// with page-specific files from the caller's embedded FS.
func ParsePage(name string, pageFS fs.FS, files ...string) *template.Template

// ParsePartials parses standalone partial templates from the caller's FS.
func ParsePartials(pageFS fs.FS, files ...string) *template.Template

// Render executes a template into the response, logging errors consistently.
// Replaces 32+ inline log.Printf("... template error: %v", err) calls.
func Render(w http.ResponseWriter, tmpl *template.Template, name string, data any)

// Wrap returns middleware requiring a valid session.
// No-op if OIDC is not configured (cfg.OIDC.Issuer == "").
func Wrap(cfg *config.Config, db *sql.DB) func(http.HandlerFunc) http.Handler

// WrapAdmin returns middleware requiring session + admin role.
// No-op if OIDC is not configured.
func WrapAdmin(cfg *config.Config, db *sql.DB) func(http.HandlerFunc) http.Handler

// ServeStatic registers GET /static/ serving from the embedded FS.
func ServeStatic(mux *http.ServeMux)
```

`NoFlashScript` is read once at package init from the embedded `static/no-flash.js` and stored as a package-level `template.JS` value. `NewBasePage` references it directly rather than receiving it as a parameter.

### Handler Package Pattern

Every handler package follows the same structure:

```go
package services

//go:embed templates
var templateFS embed.FS

type handlers struct {
    deps     web.Deps
    store    *ServiceStore
    pages    map[string]*template.Template
    partials *template.Template
}

func Register(deps web.Deps) {
    h := &handlers{
        deps:  deps,
        store: NewServiceStore(deps.DB),
        pages: map[string]*template.Template{
            "index":    web.ParsePage("index", templateFS, "index.html"),
            "services": web.ParsePage("services", templateFS, "services.html"),
            // ...
        },
        partials: web.ParsePartials(templateFS, "service-controls.html"),
    }

    wrap := web.Wrap(deps.Config, deps.DB)
    wrapAdmin := web.WrapAdmin(deps.Config, deps.DB)

    deps.Mux.Handle("GET /", wrap(h.handleIndex))
    deps.Mux.Handle("GET /services", wrap(h.handleServices))
    deps.Mux.Handle("POST /services/{name}/start", wrapAdmin(h.handleServiceStart))
    deps.Mux.Handle("POST /services/{name}/stop", wrapAdmin(h.handleServiceStop))
    // ...
}
```

Page data structs are defined in the same package, next to the handlers that populate them. They embed `web.BasePage`:

```go
type indexData struct {
    web.BasePage
    Services []serviceRow
    Total    int
    Running  int
}
```

### ServiceStore

The 6 raw SQL queries currently in `server.go` all read the `services` table. They move into `services/store.go`:

```go
package services

type ServiceStore struct {
    db *sql.DB
}

func (s *ServiceStore) ListSummary(ctx context.Context) ([]serviceRow, error)
func (s *ServiceStore) ListWithUptime(ctx context.Context) ([]serviceRow, error)
func (s *ServiceStore) GetStatus(ctx context.Context, name string) (string, error)
func (s *ServiceStore) GetDetail(ctx context.Context, name string) (*serviceDetail, error)
func (s *ServiceStore) Exists(ctx context.Context, name string) (bool, error)
```

### Install Progress

The `progresses` map, `progressesMu` mutex, `sweepProgresses` goroutine, and `InjectInstallProgress` test helper all move into `installer/progress.go`. The `installer` package owns the sweep lifecycle:

```go
package installer

type ProgressManager struct {
    progresses map[string]*installProgress
    mu         sync.RWMutex
    sweepDone  chan struct{}
}

func NewProgressManager() *ProgressManager
func (pm *ProgressManager) Close()  // stops sweep goroutine

// InjectProgress is a test helper for simulating in-flight installs.
func (pm *ProgressManager) InjectProgress(id string, p *installProgress)
```

`server.Close()` calls `installer.Close()` to stop the sweep.

### Server Wiring

`server.go` becomes a thin shell:

```go
package server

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
        w.Write([]byte("ok"))
    })

    return &Server{mux: deps.Mux, installer: inst}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
    s.mux.ServeHTTP(w, r)
}

func (s *Server) Run(addr string) error { /* listen and serve */ }
func (s *Server) Close() { s.installer.Close() }
```

The `cmd/bases/serve.go` wiring changes from 13 positional arguments to building a `web.Deps` struct.

### Route Ownership

| Package | Routes | Middleware |
|---------|--------|------------|
| `services` | `GET /`, `GET /services`, `GET /services/{name}`, `GET /services/{name}/logs/stream`, `GET /services/{name}/destroy/confirm`, `POST /services/{name}/start`, `POST /services/{name}/stop`, `DELETE\|POST /services/{name}`, `GET /stopped/{name}` | wrap (index, services), wrapAdmin (rest), none (stopped) |
| `installer` | `GET /install`, `POST /install/preview`, `POST /install/run`, `GET /install/progress/{id}`, `POST /install/cleanup`, `DELETE\|POST /install/{id}` | wrapAdmin |
| `users` | `GET /users`, `GET /users/{id}`, `POST /users/{id}`, `POST /users/{id}/grant-admin`, `POST /users/{id}/revoke-admin`, `POST /users/{id}/admin-toggle`, `DELETE\|POST /users/{id}`, `POST /users/{id}/invite`, `POST /users/invite`, `DELETE\|POST /users/{id}/passkeys/{credid}` | wrapAdmin |
| `settings` | `GET /settings`, `POST /settings`, `GET /settings/passkeys/begin-add`, `POST /settings/passkeys/finish-add`, `GET /settings/passkeys/{credid}/edit`, `GET /settings/passkeys/{credid}`, `POST /settings/passkeys/{credid}/rename`, `POST /settings/passkeys/{credid}/delete` | wrap |
| `authhandler` | `GET /auth/login`, `GET /auth/callback`, `POST /auth/logout` | none |
| `server` | `GET /healthz`, `GET /static/` | none |

### Test Migration

Each handler package gets its own test helpers. The pattern stays the same but scoped to what the package needs:

```go
func newTestHandlers(t *testing.T) (*handlers, *http.ServeMux) {
    database, _ := db.Open(":memory:")
    mux := http.NewServeMux()
    deps := web.Deps{
        DB:     database,
        Config: &config.Config{Listen: ":8080", Domain: "bases.test"},
        Mux:    mux,
        Incus:  &mockIncus{},
        Caddy:  &mockCaddy{},
        // only populate stores this package actually uses
    }
    Register(deps)
    t.Cleanup(func() { database.Close() })
    return h, mux
}
```

Tests that currently pass nil for unused stores continue to work because each package only touches the stores it needs. Mock types shared across packages (e.g., `mockIncus`, `mockCaddy`) are duplicated per package. They're small (~20 LOC each) and keeping them local avoids a shared test dependency. If they grow, consolidation into `internal/testutil/` can happen later.

### OIDC Route Registration

Currently, OIDC provider routes and auth UI routes are conditionally registered in `New()` if `provider != nil && ceremony != nil`. This logic moves to `authhandler.Register()`, which checks `deps.Ceremony != nil` before registering auth routes. The OIDC provider route registration (`.Mount()`) stays in `server.New()` since the provider is a standalone HTTP handler.

## Sizing

**Net growth: ~200-300 LOC** (structural glue). No single file exceeds ~500 LOC after the split.

| Package | Estimated LOC |
|---------|---------------|
| `web` | ~150 |
| `services` | ~700 (handlers) + ~80 (store) |
| `installer` | ~600 (handlers) + ~150 (progress) |
| `users` | ~550 |
| `settings` | ~400 |
| `authhandler` | ~170 |
| `server` | ~150 |

## Migration Strategy

This is a pure refactor with no behavioral changes. Move one package at a time, keeping tests green at each step:

1. Create `web/` with shared infra (base.html, static, helpers, middleware)
2. Extract `authhandler/` (smallest, fewest deps — validates the pattern)
3. Extract `settings/` (self-contained, no raw SQL)
4. Extract `users/` (uses stores, no raw SQL)
5. Extract `services/` (introduces ServiceStore for raw SQL)
6. Extract `installer/` (moves progress tracking — most complex)
7. Slim `server/` to wiring shell

Each step is a standalone commit. Tests must pass after every step.
