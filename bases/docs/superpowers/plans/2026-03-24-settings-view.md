# Settings View Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Implement the Settings page with a per-user colour scheme picker (Auto/Light/Dark) stored in SQLite and applied to every page via `data-theme-pref` on `<html>`.

**Architecture:** A new `theme_pref` column on the `users` table stores the per-user preference. The `basePage` helper reads it from the DB on every page render and propagates it to `base.html`, which emits `data-theme-pref` so the existing no-flash script and `theme.js` pick it up. The settings page is a plain HTML form (no-JS path) with a JS fire-and-forget fetch overlay.

**Tech Stack:** Go 1.24, SQLite (`modernc.org/sqlite`), HTMX (progressive enhancement only), `golangci-lint` for CI gates.

**Spec:** `docs/superpowers/specs/2026-03-24-settings-view-design.md`

**Test commands** (all run inside the bases-dev VM):
```bash
# unit tests
ssh bases-dev '/usr/local/go/bin/go test ./internal/db/...'
ssh bases-dev '/usr/local/go/bin/go test ./internal/authstore/...'
ssh bases-dev '/usr/local/go/bin/go test ./internal/server/...'
# full suite + linter
ssh bases-dev 'cd /home/bases/src && /usr/local/go/bin/go test ./... && golangci-lint run ./...'
```

---

## File Map

| File | Action | What changes |
|------|--------|-------------|
| `internal/db/db.go` | Modify | Add migration 9: `ALTER TABLE users ADD COLUMN theme_pref` |
| `internal/authstore/users.go` | Modify | Add `ErrInvalidThemePref`, `GetThemePref`, `SetThemePref` |
| `internal/authstore/users_test.go` | Modify | New tests for `GetThemePref` and `SetThemePref` |
| `internal/server/server.go` | Modify | `basePage` struct field, `basePage(r)` method, 9 call sites + 2 helper signatures, settings handlers, POST route |
| `internal/server/templates/base.html` | Modify | Add `data-theme-pref="{{ .ThemePref }}"` to `<html>` |
| `internal/server/templates/settings.html` | Modify | Full settings page template |
| `internal/server/static/style.css` | Modify | Append settings CSS |
| `internal/server/static/theme.js` | Modify | Settings page JS enhancement + fix stale comment |
| `internal/server/settings_test.go` | Create | Tests for settings handlers and `basePage` propagation |

---

## Task 1: DB Migration — Add theme_pref column

**Files:**
- Modify: `internal/db/db.go`

- [ ] **Step 1: Add migration 9 to the migrations slice in `internal/db/db.go`**

  Append after the existing migration 8 entry (after the last `\`,\`` closing the `migrations` slice):

  ```go
  // Migration 9: per-user theme preference for the colour scheme picker.
  `ALTER TABLE users ADD COLUMN theme_pref TEXT NOT NULL DEFAULT 'auto'`,
  ```

  The full migrations slice in `db.go` ends at line ~115. Add the new entry so the slice ends:
  ```go
      // Migration 8: add redirect_uri to oidc_clients for per-service OIDC validation.
      `ALTER TABLE oidc_clients ADD COLUMN redirect_uri TEXT NOT NULL DEFAULT ''`,
      // Migration 9: per-user theme preference for the colour scheme picker.
      `ALTER TABLE users ADD COLUMN theme_pref TEXT NOT NULL DEFAULT 'auto'`,
  }
  ```

- [ ] **Step 2: Run the DB tests to verify the migration applies cleanly**

  ```bash
  ssh bases-dev '/usr/local/go/bin/go test ./internal/db/...'
  ```
  Expected: all tests pass. The migration test opens a fresh DB, so migration 9 will run automatically.

- [ ] **Step 3: Commit**

  ```bash
  git add internal/db/db.go
  git commit -m "feat: migration 9 — add theme_pref column to users"
  ```

---

## Task 2: UserStore — GetThemePref (TDD)

**Files:**
- Modify: `internal/authstore/users_test.go`
- Modify: `internal/authstore/users.go`

- [ ] **Step 1: Write the failing tests for GetThemePref**

  Add these tests to the bottom of `internal/authstore/users_test.go`:

  ```go
  // TestUserStore_GetThemePref_Default verifies that a new user gets "auto" by default.
  func TestUserStore_GetThemePref_Default(t *testing.T) {
  	t.Parallel()
  	database := openTestDB(t)
  	s := authstore.NewUserStore(database)
  	ctx := context.Background()

  	u := authstore.User{ID: "tp1", Username: "tpuser", Email: "tp@example.com", CreatedAt: time.Unix(1700000000, 0).UTC()}
  	if err := s.Insert(ctx, u); err != nil {
  		t.Fatalf("Insert: %v", err)
  	}

  	pref, err := s.GetThemePref(ctx, "tp1")
  	if err != nil {
  		t.Fatalf("GetThemePref: %v", err)
  	}
  	if pref != "auto" {
  		t.Errorf("got %q, want %q", pref, "auto")
  	}
  }

  // TestUserStore_GetThemePref_NotFound verifies ErrUserNotFound for unknown IDs.
  func TestUserStore_GetThemePref_NotFound(t *testing.T) {
  	t.Parallel()
  	database := openTestDB(t)
  	s := authstore.NewUserStore(database)

  	_, err := s.GetThemePref(context.Background(), "no-such-user")
  	if !errors.Is(err, authstore.ErrUserNotFound) {
  		t.Errorf("want ErrUserNotFound, got %v", err)
  	}
  }
  ```

- [ ] **Step 2: Run to verify the tests fail (function not defined)**

  ```bash
  ssh bases-dev '/usr/local/go/bin/go test ./internal/authstore/... -run TestUserStore_GetThemePref'
  ```
  Expected: compile error — `GetThemePref` undefined.

- [ ] **Step 3: Implement GetThemePref in `internal/authstore/users.go`**

  Add after the `Update` method:

  ```go
  // GetThemePref returns the stored colour scheme preference for the given user.
  // Returns ErrUserNotFound if no row exists.
  // The caller is responsible for applying the "auto" fallback on error.
  func (s *UserStore) GetThemePref(ctx context.Context, userID string) (string, error) {
  	var pref string
  	err := s.db.QueryRowContext(ctx, `SELECT theme_pref FROM users WHERE id = ?`, userID).Scan(&pref)
  	if errors.Is(err, sql.ErrNoRows) {
  		return "", ErrUserNotFound
  	}
  	if err != nil {
  		return "", fmt.Errorf("authstore: getting theme pref: %w", err)
  	}
  	return pref, nil
  }
  ```

- [ ] **Step 4: Run tests to verify they pass**

  ```bash
  ssh bases-dev '/usr/local/go/bin/go test ./internal/authstore/... -run TestUserStore_GetThemePref'
  ```
  Expected: PASS.

- [ ] **Step 5: Commit**

  ```bash
  git add internal/authstore/users.go internal/authstore/users_test.go
  git commit -m "feat: UserStore.GetThemePref"
  ```

---

## Task 3: UserStore — SetThemePref (TDD)

**Files:**
- Modify: `internal/authstore/users_test.go`
- Modify: `internal/authstore/users.go`

- [ ] **Step 1: Write the failing tests for SetThemePref**

  Add to the bottom of `internal/authstore/users_test.go`:

  ```go
  // TestUserStore_SetThemePref_Persists verifies that SetThemePref persists each valid value.
  func TestUserStore_SetThemePref_Persists(t *testing.T) {
  	t.Parallel()
  	database := openTestDB(t)
  	s := authstore.NewUserStore(database)
  	ctx := context.Background()

  	u := authstore.User{ID: "sp1", Username: "spuser", Email: "sp@example.com", CreatedAt: time.Unix(1700000000, 0).UTC()}
  	if err := s.Insert(ctx, u); err != nil {
  		t.Fatalf("Insert: %v", err)
  	}

  	for _, pref := range []string{"light", "dark", "auto"} {
  		if err := s.SetThemePref(ctx, "sp1", pref); err != nil {
  			t.Fatalf("SetThemePref(%q): %v", pref, err)
  		}
  		got, err := s.GetThemePref(ctx, "sp1")
  		if err != nil {
  			t.Fatalf("GetThemePref after SetThemePref(%q): %v", pref, err)
  		}
  		if got != pref {
  			t.Errorf("after SetThemePref(%q): got %q", pref, got)
  		}
  	}
  }

  // TestUserStore_SetThemePref_InvalidValue verifies ErrInvalidThemePref for bad values.
  func TestUserStore_SetThemePref_InvalidValue(t *testing.T) {
  	t.Parallel()
  	database := openTestDB(t)
  	s := authstore.NewUserStore(database)
  	ctx := context.Background()

  	u := authstore.User{ID: "sp2", Username: "spuser2", Email: "sp2@example.com", CreatedAt: time.Unix(1700000000, 0).UTC()}
  	if err := s.Insert(ctx, u); err != nil {
  		t.Fatalf("Insert: %v", err)
  	}

  	for _, bad := range []string{"", "DARK", "system", "Auto"} {
  		err := s.SetThemePref(ctx, "sp2", bad)
  		if !errors.Is(err, authstore.ErrInvalidThemePref) {
  			t.Errorf("SetThemePref(%q): want ErrInvalidThemePref, got %v", bad, err)
  		}
  	}
  }

  // TestUserStore_SetThemePref_NotFound verifies ErrUserNotFound for unknown user.
  func TestUserStore_SetThemePref_NotFound(t *testing.T) {
  	t.Parallel()
  	database := openTestDB(t)
  	s := authstore.NewUserStore(database)

  	err := s.SetThemePref(context.Background(), "ghost", "dark")
  	if !errors.Is(err, authstore.ErrUserNotFound) {
  		t.Errorf("want ErrUserNotFound, got %v", err)
  	}
  }
  ```

- [ ] **Step 2: Run to verify the tests fail**

  ```bash
  ssh bases-dev '/usr/local/go/bin/go test ./internal/authstore/... -run TestUserStore_SetThemePref'
  ```
  Expected: compile error — `SetThemePref` and `ErrInvalidThemePref` undefined.

- [ ] **Step 3: Implement ErrInvalidThemePref and SetThemePref in `internal/authstore/users.go`**

  Add the sentinel error near the top of the file, after `ErrUserNotFound`:

  ```go
  // ErrInvalidThemePref is returned when the given theme preference is not a valid value.
  var ErrInvalidThemePref = errors.New("authstore: invalid theme preference")
  ```

  Add the `SetThemePref` method after `GetThemePref`:

  ```go
  // SetThemePref validates and stores the colour scheme preference for the given user.
  // Returns ErrInvalidThemePref if pref is not "auto", "light", or "dark".
  // Returns ErrUserNotFound if the userID does not match any row.
  func (s *UserStore) SetThemePref(ctx context.Context, userID, pref string) error {
  	switch pref {
  	case "auto", "light", "dark":
  	default:
  		return ErrInvalidThemePref
  	}
  	res, err := s.db.ExecContext(ctx, `UPDATE users SET theme_pref = ? WHERE id = ?`, pref, userID)
  	if err != nil {
  		return fmt.Errorf("authstore: setting theme pref: %w", err)
  	}
  	n, err := res.RowsAffected()
  	if err != nil {
  		return fmt.Errorf("authstore: setting theme pref: %w", err)
  	}
  	if n == 0 {
  		return ErrUserNotFound
  	}
  	return nil
  }
  ```

- [ ] **Step 4: Run tests to verify they pass**

  ```bash
  ssh bases-dev '/usr/local/go/bin/go test ./internal/authstore/...'
  ```
  Expected: all PASS.

- [ ] **Step 5: Commit**

  ```bash
  git add internal/authstore/users.go internal/authstore/users_test.go
  git commit -m "feat: UserStore.SetThemePref + ErrInvalidThemePref"
  ```

---

## Task 4: Propagate ThemePref through basePage

This task touches several files but is a mechanical change: add a field to `basePage`, update the method to fetch it, update `base.html`, and update all call sites.

**Files:**
- Modify: `internal/server/server.go`
- Modify: `internal/server/templates/base.html`
- Create: `internal/server/settings_test.go` (partial — just the basePage propagation tests)

- [ ] **Step 1: Add ThemePref field to basePage struct in `internal/server/server.go`**

  Change the `basePage` struct (around line 64):

  ```go
  // basePage is embedded in every page data struct to provide fields
  // shared across all pages that use base.html.
  type basePage struct {
  	NoFlashScript template.JS
  	ThemePref     string
  }
  ```

- [ ] **Step 2: Update the `basePage()` method to accept `r *http.Request` and fetch the preference**

  Replace the existing `basePage()` method (around line 68):

  ```go
  func (s *Server) basePage(r *http.Request) basePage {
  	sess, _ := auth.SessionFromContext(r.Context())
  	if sess.UserID == "" {
  		return basePage{NoFlashScript: s.noFlashScript, ThemePref: "auto"}
  	}
  	pref, err := s.userStore.GetThemePref(r.Context(), sess.UserID)
  	if err != nil {
  		log.Printf("basePage: getting theme pref for %s: %v", sess.UserID, err)
  		pref = "auto"
  	}
  	return basePage{NoFlashScript: s.noFlashScript, ThemePref: pref}
  }
  ```

- [ ] **Step 3: Update the 6 direct call sites in `server.go` that have `r` in scope**

  Each of the following is a mechanical substitution of `s.basePage()` → `s.basePage(r)`:

  - Line 310: inside `GET /` closure — `s.pages["index"].ExecuteTemplate(w, "base.html", s.basePage(r))`
  - Line 349: in `handleServices` — `basePage: s.basePage(r),`
  - Line 360: in `handleInstall` — `installPageData{basePage: s.basePage(r)}`
  - Line 453: in `handleInstallRun` — `installPageData{basePage: s.basePage(r), Error: err.Error()}`
  - Line 740: in `handleUsers` — `basePage: s.basePage(r),`
  - Line 778: in `handleUserEdit` — `basePage: s.basePage(r),`

  Note: line 303 (the `GET /settings` handler) will be replaced entirely in Task 5.

- [ ] **Step 4: Add `r *http.Request` parameter to `serveInstallError` and `serveInstallPreview` and update their call sites**

  Change `serveInstallError` signature (line 564):
  ```go
  func (s *Server) serveInstallError(w http.ResponseWriter, r *http.Request, isHTMX bool, msg string) {
  	w.Header().Set("Content-Type", "text/html; charset=utf-8")
  	if isHTMX {
  		if err2 := s.partials.ExecuteTemplate(w, "install-error", errorData{Error: msg}); err2 != nil {
  			log.Printf("install-error template error: %v", err2)
  		}
  		return
  	}
  	if err2 := s.pages["install"].ExecuteTemplate(w, "base.html", installPageData{basePage: s.basePage(r), Error: msg}); err2 != nil {
  		log.Printf("install template error: %v", err2)
  	}
  }
  ```

  Change `serveInstallPreview` signature (line 577):
  ```go
  func (s *Server) serveInstallPreview(w http.ResponseWriter, r *http.Request, isHTMX bool, pd *previewData) {
  	w.Header().Set("Content-Type", "text/html; charset=utf-8")
  	if isHTMX {
  		if err2 := s.partials.ExecuteTemplate(w, "install-preview", pd); err2 != nil {
  			log.Printf("install-preview template error: %v", err2)
  		}
  		return
  	}
  	if err2 := s.pages["install"].ExecuteTemplate(w, "base.html", installPageData{basePage: s.basePage(r), PreviewData: pd}); err2 != nil {
  		log.Printf("install template error: %v", err2)
  	}
  }
  ```

  Update the 5 call sites for these two methods — all have `r` in scope:
  - Line ~401: `s.serveInstallError(w, r, isHTMX, ...)`
  - Line ~406: `s.serveInstallPreview(w, r, isHTMX, ...)`
  - Line ~607: `s.serveInstallError(w, r, isHTMX, ...)`
  - Line ~617: `s.serveInstallError(w, r, isHTMX, ...)`
  - Line ~621: `s.serveInstallPreview(w, r, isHTMX, ...)`

- [ ] **Step 5: Update `base.html` to emit data-theme-pref**

  In `internal/server/templates/base.html`, change the `<html>` opening tag:

  ```html
  <html lang="en" data-theme-pref="{{ .ThemePref }}">
  ```

- [ ] **Step 6: Build to check for compile errors**

  ```bash
  ssh bases-dev '/usr/local/go/bin/go build ./...'
  ```
  Expected: no errors.

- [ ] **Step 7: Write the basePage propagation tests in a new file `internal/server/settings_test.go`**

  ```go
  package server_test

  import (
  	"context"
  	"database/sql"
  	"net/http"
  	"net/http/httptest"
  	"strings"
  	"testing"
  	"time"

  	"bases/internal/authstore"
  	"bases/internal/config"
  	"bases/internal/db"
  	"bases/internal/install"
  	"bases/internal/lifecycle"
  	"bases/internal/server"
  )

  // newSettingsTestDB creates a fresh in-memory database for settings tests.
  func newSettingsTestDB(t *testing.T) *sql.DB {
  	t.Helper()
  	database, err := db.Open(":memory:")
  	if err != nil {
  		t.Fatalf("db.Open: %v", err)
  	}
  	database.SetMaxOpenConns(1)
  	t.Cleanup(func() { database.Close() })
  	if err := db.SetSetupComplete(context.Background(), database); err != nil {
  		t.Fatalf("SetSetupComplete: %v", err)
  	}
  	return database
  }

  // T-S-BP-01: authenticated user with stored "dark" preference → data-theme-pref="dark" in HTML.
  func TestBasePage_ThemePref_PropagatedToHTML(t *testing.T) {
  	t.Parallel()

  	stub := oidcStub(t)
  	defer stub.Close()

  	database := newSettingsTestDB(t)
  	insertUser(t, database, authstore.User{ID: "bp1", Username: "alice", Email: "alice@example.com", IsAdmin: true, CreatedAt: time.Now()})

  	userStore := authstore.NewUserStore(database)
  	if err := userStore.SetThemePref(context.Background(), "bp1", "dark"); err != nil {
  		t.Fatalf("SetThemePref: %v", err)
  	}

  	h := newTestUsersServer(t, stub, database)

  	sess := db.Session{
  		ID:        "bp-dark-sess",
  		UserID:    "bp1",
  		Username:  "alice",
  		Groups:    []string{"bases-admins"},
  		ExpiresAt: time.Now().Add(time.Hour),
  	}
  	insertSession(t, database, sess)

  	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
  	req.AddCookie(sessionCookie(sess.ID))
  	rr := httptest.NewRecorder()
  	h.ServeHTTP(rr, req)

  	if rr.Code != http.StatusOK {
  		t.Fatalf("status: got %d, want 200", rr.Code)
  	}
  	if !strings.Contains(rr.Body.String(), `data-theme-pref="dark"`) {
  		t.Errorf("expected data-theme-pref=\"dark\" in HTML; got:\n%s", rr.Body.String())
  	}
  }

  // T-S-BP-02: no OIDC configured → wrap passes through, basePage sees empty UserID → "auto".
  // This exercises the `if sess.UserID == ""` branch of basePage().
  func TestBasePage_ThemePref_FallsBackToAutoWhenUnauthenticated(t *testing.T) {
  	t.Parallel()

  	database := newSettingsTestDB(t)
  	// Build a server with no OIDC config — wrap passes through without RequireSession,
  	// so the request context carries no session and sess.UserID == "".
  	srv := server.New(
  		database,
  		&config.Config{Listen: ":8080", Domain: "bases.test"}, // no OIDC.Issuer
  		&mockIncus{}, &mockCaddy{},
  		install.Config{DataBase: t.TempDir(), CaddyURL: "http://localhost:2019", Domain: "bases.test"},
  		lifecycle.Deps{Incus: &mockLifecycleIncus{}, Caddy: &mockCaddy{}, DB: database},
  		authstore.NewUserStore(database), authstore.NewInviteStore(database),
  		authstore.NewCredentialStore(database), nil, nil, nil,
  	)
  	t.Cleanup(func() { srv.Close() })

  	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
  	rr := httptest.NewRecorder()
  	srv.ServeHTTP(rr, req)

  	if rr.Code != http.StatusOK {
  		t.Fatalf("status: got %d, want 200", rr.Code)
  	}
  	if !strings.Contains(rr.Body.String(), `data-theme-pref="auto"`) {
  		t.Errorf("expected data-theme-pref=\"auto\" for unauthenticated; got:\n%s", rr.Body.String())
  	}
  }

  // T-S-BP-03: session with a deleted user → basePage falls back to "auto" without crashing.
  // This exercises the ErrUserNotFound → "auto" fallback path in basePage().
  func TestBasePage_ThemePref_FallsBackToAutoOnGetError(t *testing.T) {
  	t.Parallel()

  	stub := oidcStub(t)
  	defer stub.Close()

  	database := newSettingsTestDB(t)
  	insertUser(t, database, authstore.User{ID: "bp3", Username: "carol", Email: "carol@example.com", IsAdmin: true, CreatedAt: time.Now()})

  	h := newTestUsersServer(t, stub, database)

  	// Session references "ghost-id" which has no users row → GetThemePref returns ErrUserNotFound.
  	sess := db.Session{
  		ID:        "bp-ghost-sess",
  		UserID:    "ghost-id",
  		Username:  "ghost",
  		Groups:    []string{"bases-admins"},
  		ExpiresAt: time.Now().Add(time.Hour),
  	}
  	insertSession(t, database, sess)

  	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
  	req.AddCookie(sessionCookie(sess.ID))
  	rr := httptest.NewRecorder()
  	h.ServeHTTP(rr, req)

  	if rr.Code != http.StatusOK {
  		t.Fatalf("status: got %d, want 200", rr.Code)
  	}
  	if !strings.Contains(rr.Body.String(), `data-theme-pref="auto"`) {
  		t.Errorf("expected data-theme-pref=\"auto\" fallback; got:\n%s", rr.Body.String())
  	}
  }
  ```

- [ ] **Step 8: Run all server tests to verify no regressions**

  ```bash
  ssh bases-dev '/usr/local/go/bin/go test ./internal/server/...'
  ```
  Expected: all existing tests pass.

- [ ] **Step 9: Run linter to catch golangci-lint issues early**

  ```bash
  ssh bases-dev 'cd /home/bases/src && golangci-lint run ./internal/server/... ./internal/authstore/...'
  ```
  Expected: clean. Fix any issues before committing.

- [ ] **Step 10: Commit**

  ```bash
  git add internal/server/server.go internal/server/templates/base.html internal/server/settings_test.go
  git commit -m "feat: propagate per-user ThemePref through basePage to base.html"
  ```

---

## Task 5: Settings Handlers (TDD)

**Files:**
- Modify: `internal/server/settings_test.go` (add handler tests)
- Modify: `internal/server/server.go` (add handlers + POST route)

- [ ] **Step 1: Write the failing handler tests in `internal/server/settings_test.go`**

  Append to the existing file. **Note: add `"net/url"` to the import block** — it is used for `url.Values` in the POST tests below.

  ```go
  // --- Settings handler tests ---

  // newTestSettingsServer builds a server for settings handler tests.
  // Reuses newTestUsersServer since the constructor is identical.
  var newTestSettingsServer = newTestUsersServer

  // T-S-GET-01: GET /settings renders the correct active option for each stored pref.
  func TestSettings_GET_ShowsActivePref(t *testing.T) {
  	t.Parallel()

  	stub := oidcStub(t)
  	defer stub.Close()

  	for _, pref := range []string{"auto", "light", "dark"} {
  		pref := pref
  		t.Run(pref, func(t *testing.T) {
  			t.Parallel()

  			database := newSettingsTestDB(t)
  			uid := "sg-" + pref
  			insertUser(t, database, authstore.User{ID: uid, Username: "u" + pref, Email: uid + "@example.com", IsAdmin: false, CreatedAt: time.Now()})

  			userStore := authstore.NewUserStore(database)
  			if err := userStore.SetThemePref(context.Background(), uid, pref); err != nil {
  				t.Fatalf("SetThemePref: %v", err)
  			}

  			h := newTestSettingsServer(t, stub, database)

  			sess := db.Session{
  				ID: uid + "-sess", UserID: uid, Username: "u" + pref,
  				Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
  			}
  			insertSession(t, database, sess)

  			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/settings", nil)
  			req.AddCookie(sessionCookie(sess.ID))
  			rr := httptest.NewRecorder()
  			h.ServeHTTP(rr, req)

  			if rr.Code != http.StatusOK {
  				t.Fatalf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
  			}
  			body := rr.Body.String()

  			// Exactly one button should have the active CSS class.
  			if strings.Count(body, `class="theme-option active"`) != 1 {
  				t.Errorf("pref=%q: expected exactly 1 active button; body:\n%s", pref, body)
  			}
  			// Exactly one button should have aria-pressed="true".
  			if strings.Count(body, `aria-pressed="true"`) != 1 {
  				t.Errorf("pref=%q: expected exactly 1 aria-pressed=true; body:\n%s", pref, body)
  			}
  			// The page head must emit the correct data-theme-pref.
  			if !strings.Contains(body, `data-theme-pref="`+pref+`"`) {
  				t.Errorf("pref=%q: expected data-theme-pref=%q in page; body:\n%s", pref, pref, body)
  			}
  		})
  	}
  }

  // T-S-GET-02: GET /settings unauthenticated → 302 to /auth/login.
  func TestSettings_GET_Unauthenticated_RedirectsToLogin(t *testing.T) {
  	t.Parallel()

  	stub := oidcStub(t)
  	defer stub.Close()

  	h := newTestSettingsServer(t, stub, newSettingsTestDB(t))

  	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/settings", nil)
  	rr := httptest.NewRecorder()
  	h.ServeHTTP(rr, req)

  	if rr.Code != http.StatusFound {
  		t.Errorf("status: got %d, want 302", rr.Code)
  	}
  	if !strings.HasSuffix(rr.Header().Get("Location"), "/auth/login") {
  		t.Errorf("Location: got %q, want /auth/login", rr.Header().Get("Location"))
  	}
  }

  // T-S-POST-01: POST /settings with valid pref → 303 redirect to /settings.
  func TestSettings_POST_ValidPref_Redirects(t *testing.T) {
  	t.Parallel()

  	stub := oidcStub(t)
  	defer stub.Close()

  	database := newSettingsTestDB(t)
  	insertUser(t, database, authstore.User{ID: "sp1s", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Now()})

  	h := newTestSettingsServer(t, stub, database)

  	sess := db.Session{
  		ID: "sp1s-sess", UserID: "sp1s", Username: "alice",
  		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
  	}
  	insertSession(t, database, sess)

  	for _, pref := range []string{"auto", "light", "dark"} {
  		form := url.Values{"theme": {pref}}
  		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/settings",
  			strings.NewReader(form.Encode()))
  		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
  		req.AddCookie(sessionCookie(sess.ID))
  		rr := httptest.NewRecorder()
  		h.ServeHTTP(rr, req)

  		if rr.Code != http.StatusSeeOther {
  			t.Errorf("pref=%q: status: got %d, want 303; body: %s", pref, rr.Code, rr.Body.String())
  		}
  		if rr.Header().Get("Location") != "/settings" {
  			t.Errorf("pref=%q: Location: got %q, want /settings", pref, rr.Header().Get("Location"))
  		}

  		// Verify the preference was stored.
  		userStore := authstore.NewUserStore(database)
  		got, err := userStore.GetThemePref(context.Background(), "sp1s")
  		if err != nil {
  			t.Fatalf("pref=%q: GetThemePref: %v", pref, err)
  		}
  		if got != pref {
  			t.Errorf("pref=%q: stored %q", pref, got)
  		}
  	}
  }

  // T-S-POST-02: POST /settings with invalid pref → 400.
  func TestSettings_POST_InvalidPref_Returns400(t *testing.T) {
  	t.Parallel()

  	stub := oidcStub(t)
  	defer stub.Close()

  	database := newSettingsTestDB(t)
  	insertUser(t, database, authstore.User{ID: "sp2s", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Now()})

  	h := newTestSettingsServer(t, stub, database)

  	sess := db.Session{
  		ID: "sp2s-sess", UserID: "sp2s", Username: "alice",
  		Groups: []string{}, ExpiresAt: time.Now().Add(time.Hour),
  	}
  	insertSession(t, database, sess)

  	form := url.Values{"theme": {"invalid"}}
  	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/settings",
  		strings.NewReader(form.Encode()))
  	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
  	req.AddCookie(sessionCookie(sess.ID))
  	rr := httptest.NewRecorder()
  	h.ServeHTTP(rr, req)

  	if rr.Code != http.StatusBadRequest {
  		t.Errorf("status: got %d, want 400", rr.Code)
  	}
  }

  // T-S-POST-03: POST /settings unauthenticated → 302 to /auth/login.
  func TestSettings_POST_Unauthenticated_RedirectsToLogin(t *testing.T) {
  	t.Parallel()

  	stub := oidcStub(t)
  	defer stub.Close()

  	h := newTestSettingsServer(t, stub, newSettingsTestDB(t))

  	form := url.Values{"theme": {"dark"}}
  	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/settings",
  		strings.NewReader(form.Encode()))
  	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
  	rr := httptest.NewRecorder()
  	h.ServeHTTP(rr, req)

  	if rr.Code != http.StatusFound {
  		t.Errorf("status: got %d, want 302", rr.Code)
  	}
  	if !strings.HasSuffix(rr.Header().Get("Location"), "/auth/login") {
  		t.Errorf("Location: got %q, want /auth/login", rr.Header().Get("Location"))
  	}
  }
  ```

- [ ] **Step 2: Run to verify the tests fail (no POST route yet)**

  ```bash
  ssh bases-dev '/usr/local/go/bin/go test ./internal/server/... -run TestSettings'
  ```
  Expected: GET tests fail with `settings template` using stub "Coming soon."; POST tests fail with 405.

- [ ] **Step 3: Extract GET /settings into a named handler method and replace the inline closure in `server.go`**

  Add a `settingsData` struct and `handleSettings` method. In `server.go`, after `handleUserEdit`:

  ```go
  type settingsData struct {
  	basePage
  }

  func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
  	w.Header().Set("Content-Type", "text/html; charset=utf-8")
  	if err := s.pages["settings"].ExecuteTemplate(w, "base.html", settingsData{
  		basePage: s.basePage(r),
  	}); err != nil {
  		log.Printf("settings template error: %v", err)
  	}
  }

  func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
  	r.Body = http.MaxBytesReader(w, r.Body, 512)
  	pref := r.FormValue("theme")

  	sess, _ := auth.SessionFromContext(r.Context())

  	if err := s.userStore.SetThemePref(r.Context(), sess.UserID, pref); err != nil {
  		if errors.Is(err, authstore.ErrInvalidThemePref) {
  			http.Error(w, "invalid theme", http.StatusBadRequest)
  			return
  		}
  		log.Printf("settings: set theme pref for %s: %v", sess.UserID, err)
  		http.Error(w, "internal error", http.StatusInternalServerError)
  		return
  	}

  	http.Redirect(w, r, "/settings", http.StatusSeeOther)
  }
  ```

- [ ] **Step 4: Replace the inline `GET /settings` closure and add `POST /settings` in the `routes()` function**

  Replace:
  ```go
  s.mux.Handle("GET /settings", wrap(func(w http.ResponseWriter, r *http.Request) {
  	w.Header().Set("Content-Type", "text/html; charset=utf-8")
  	if err := s.pages["settings"].ExecuteTemplate(w, "base.html", s.basePage()); err != nil {
  		log.Printf("settings template error: %v", err)
  	}
  }))
  ```

  With:
  ```go
  s.mux.Handle("GET /settings", wrap(s.handleSettings))
  s.mux.Handle("POST /settings", wrap(s.handleUpdateSettings))
  ```

- [ ] **Step 5: Build to verify no compile errors**

  ```bash
  ssh bases-dev '/usr/local/go/bin/go build ./...'
  ```

- [ ] **Step 6: Run the settings tests**

  ```bash
  ssh bases-dev '/usr/local/go/bin/go test ./internal/server/... -run TestSettings'
  ```
  Expected: GET tests should now 200 (template stub renders); POST tests pass. GET active-class tests may still fail until Task 6 (template) is done.

- [ ] **Step 7: Run full test suite**

  ```bash
  ssh bases-dev '/usr/local/go/bin/go test ./internal/server/...'
  ```
  Expected: all pass.

- [ ] **Step 8: Commit**

  ```bash
  git add internal/server/server.go internal/server/settings_test.go
  git commit -m "feat: GET /settings and POST /settings handlers"
  ```

---

## Task 6: Settings Template and CSS

**Files:**
- Modify: `internal/server/templates/settings.html`
- Modify: `internal/server/static/style.css`

- [ ] **Step 1: Replace `internal/server/templates/settings.html` with the full template**

  ```html
  {{ define "content" }}
  <div class="page-header">
    <div>
      <h1 class="page-title">Settings</h1>
      <p class="page-subtitle">Manage your bases installation</p>
    </div>
  </div>

  <div class="settings-wrap">

    <!-- Appearance -->
    <section class="settings-section">
      <h2 class="settings-section-title">Appearance</h2>
      <p class="settings-section-desc">Controls the colour scheme for all pages served by bases, including the admin UI and service login pages.</p>

      <div class="setting-row">
        <div>
          <p class="setting-label">Colour scheme</p>
          <p class="setting-hint">
            {{- if eq .ThemePref "light" -}}Always light, regardless of OS setting
            {{- else if eq .ThemePref "dark" -}}Always dark, regardless of OS setting
            {{- else -}}Following system preference
            {{- end -}}
          </p>
        </div>

        <form action="/settings" method="POST" role="group" aria-label="Colour scheme">
          <div class="theme-picker">
            <button type="submit" name="theme" value="auto"
              class="theme-option{{ if eq .ThemePref "auto" }} active{{ end }}"
              aria-pressed="{{ if eq .ThemePref "auto" }}true{{ else }}false{{ end }}">
              <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <path d="M12 2a10 10 0 1 0 0 20V2z" fill="currentColor" stroke="none" opacity="0.35"/>
                <circle cx="12" cy="12" r="10"/>
              </svg>
              Auto
            </button>
            <button type="submit" name="theme" value="light"
              class="theme-option{{ if eq .ThemePref "light" }} active{{ end }}"
              aria-pressed="{{ if eq .ThemePref "light" }}true{{ else }}false{{ end }}">
              <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <circle cx="12" cy="12" r="5"/>
                <line x1="12" y1="1" x2="12" y2="3"/><line x1="12" y1="21" x2="12" y2="23"/>
                <line x1="4.22" y1="4.22" x2="5.64" y2="5.64"/><line x1="18.36" y1="18.36" x2="19.78" y2="19.78"/>
                <line x1="1" y1="12" x2="3" y2="12"/><line x1="21" y1="12" x2="23" y2="12"/>
                <line x1="4.22" y1="19.78" x2="5.64" y2="18.36"/><line x1="18.36" y1="5.64" x2="19.78" y2="4.22"/>
              </svg>
              Light
            </button>
            <button type="submit" name="theme" value="dark"
              class="theme-option{{ if eq .ThemePref "dark" }} active{{ end }}"
              aria-pressed="{{ if eq .ThemePref "dark" }}true{{ else }}false{{ end }}">
              <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/>
              </svg>
              Dark
            </button>
          </div>

          <p class="os-indicator" id="osIndicator">
            <span class="os-indicator-dot"></span>
            <span id="osIndicatorText">OS: —</span>
          </p>
        </form>
      </div>
    </section>

  </div>
  {{ end }}
  ```

- [ ] **Step 2: Append the settings CSS to `internal/server/static/style.css`**

  Add at the end of the file:

  ```css
  /* ── Settings ── */
  .settings-wrap {
    max-width: 36rem;
  }

  .settings-section {
    padding-bottom: var(--sp-10);
    border-bottom: 1px solid var(--border);
    margin-bottom: var(--sp-10);
  }
  .settings-section:last-child {
    border-bottom: none;
    padding-bottom: 0;
    margin-bottom: 0;
  }
  .settings-section-title {
    font-size: var(--text-base);
    font-weight: 600;
    letter-spacing: -0.015em;
    margin-bottom: var(--sp-1);
  }
  .settings-section-desc {
    font-size: var(--text-sm);
    color: var(--text-muted);
    margin-bottom: var(--sp-6);
    line-height: 1.6;
  }

  .setting-row {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--sp-8);
  }
  .setting-label {
    font-size: var(--text-sm);
    font-weight: 500;
    color: var(--text);
    margin-bottom: var(--sp-1);
  }
  .setting-hint {
    font-size: var(--text-xs);
    font-family: var(--font-mono);
    color: var(--text-faint);
    letter-spacing: 0.02em;
  }

  .theme-picker {
    display: inline-flex;
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    padding: 3px;
    gap: 2px;
    flex-shrink: 0;
  }

  .theme-option {
    display: flex;
    align-items: center;
    gap: var(--sp-2);
    padding: 0.35rem 0.75rem;
    border-radius: calc(var(--radius) - 1px);
    border: 1px solid transparent;
    background: transparent;
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    letter-spacing: 0.06em;
    color: var(--text-muted);
    cursor: pointer;
    transition: color 0.12s ease, background 0.12s ease, border-color 0.12s ease, box-shadow 0.12s ease;
    white-space: nowrap;
  }
  .theme-option svg {
    flex-shrink: 0;
    transition: color 0.12s ease;
  }
  .theme-option:hover:not(.active) {
    color: var(--text);
    background: color-mix(in srgb, var(--border) 50%, transparent);
  }
  .theme-option.active {
    background: var(--surface-raised);
    border-color: var(--border-strong);
    color: var(--text);
    box-shadow: 0 1px 2px color-mix(in srgb, var(--text) 6%, transparent);
  }
  .theme-option.active svg {
    color: var(--accent);
  }

  .os-indicator {
    display: flex;
    align-items: center;
    gap: var(--sp-2);
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    color: var(--text-faint);
    letter-spacing: 0.04em;
    margin-top: var(--sp-3);
  }
  .os-indicator-dot {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--text-faint);
    flex-shrink: 0;
  }
  .os-indicator[data-scheme="dark"] .os-indicator-dot {
    background: var(--accent);
  }
  ```

- [ ] **Step 3: Run the settings tests**

  ```bash
  ssh bases-dev '/usr/local/go/bin/go test ./internal/server/... -run TestSettings'
  ```
  Expected: all pass, including the active-class test.

- [ ] **Step 4: Run the full test suite**

  ```bash
  ssh bases-dev '/usr/local/go/bin/go test ./...'
  ```
  Expected: all pass.

- [ ] **Step 5: Commit**

  ```bash
  git add internal/server/templates/settings.html internal/server/static/style.css
  git commit -m "feat: settings template and CSS"
  ```

---

## Task 7: JS Enhancement

**Files:**
- Modify: `internal/server/static/theme.js`

- [ ] **Step 1: Update `internal/server/static/theme.js`**

  Replace the entire file with:

  ```js
  /* bases theme
     Preference is server-injected via data-theme-pref on <html>:
       "dark"  — always dark
       "light" — always light
       absent / "auto" — follow prefers-color-scheme

     The no-flash inline snippet in each <head> applies the resolved
     theme before first paint. This file wires up interactive controls
     and exposes window.basesTheme for the settings page. */

  (function () {
    const root = document.documentElement;
    const mq = window.matchMedia('(prefers-color-scheme: dark)');

    function resolveTheme(pref) {
      if (pref === 'dark')  return 'dark';
      if (pref === 'light') return 'light';
      return mq.matches ? 'dark' : 'light';
    }

    function applyTheme(theme, animate) {
      if (animate) root.classList.add('theme-transitioning');
      if (theme === 'dark') {
        root.setAttribute('data-theme', 'dark');
      } else {
        root.removeAttribute('data-theme');
      }
      if (animate) setTimeout(() => root.classList.remove('theme-transitioning'), 300);
    }

    // Re-resolve when OS preference changes — only matters in auto mode
    mq.addEventListener('change', function (e) {
      const pref = root.getAttribute('data-theme-pref');
      if (!pref || pref === 'auto') {
        applyTheme(e.matches ? 'dark' : 'light', true);
      }
    });

    // Public API used by the settings page
    window.basesTheme = {
      setPref: function (pref) {
        if (!pref || pref === 'auto') {
          root.removeAttribute('data-theme-pref');
        } else {
          root.setAttribute('data-theme-pref', pref);
        }
        applyTheme(resolveTheme(pref), true);
      },
      getPref: function () {
        return root.getAttribute('data-theme-pref') || 'auto';
      }
    };

    // Legacy header toggle button — acts as a temporary light/dark override
    document.addEventListener('DOMContentLoaded', function () {
      document.querySelectorAll('[data-theme-toggle]').forEach(function (btn) {
        btn.addEventListener('click', function () {
          const isDark = root.getAttribute('data-theme') === 'dark';
          window.basesTheme.setPref(isDark ? 'light' : 'dark');
        });
      });

      // Settings page: intercept theme-option button clicks for instant visual
      // feedback and fire-and-forget server persistence.
      const hints = {
        auto:  'Following system preference',
        light: 'Always light, regardless of OS setting',
        dark:  'Always dark, regardless of OS setting',
      };

      document.querySelectorAll('.theme-picker .theme-option').forEach(function (btn) {
        btn.addEventListener('click', function (e) {
          e.preventDefault();
          const pref = btn.value; // 'auto', 'light', or 'dark'

          // Apply theme visually.
          window.basesTheme.setPref(pref === 'auto' ? null : pref);

          // Update active class and hint text.
          document.querySelectorAll('.theme-picker .theme-option').forEach(function (b) {
            const isActive = b.value === pref;
            b.classList.toggle('active', isActive);
            b.setAttribute('aria-pressed', isActive ? 'true' : 'false');
          });
          const hint = btn.closest('.setting-row').querySelector('.setting-hint');
          if (hint) hint.textContent = hints[pref] || hints.auto;

          // Update OS indicator.
          const osIndicator = document.getElementById('osIndicator');
          const osIndicatorText = document.getElementById('osIndicatorText');
          if (osIndicator && osIndicatorText) {
            const scheme = mq.matches ? 'dark' : 'light';
            osIndicatorText.textContent = 'OS: ' + scheme;
            osIndicator.setAttribute('data-scheme', scheme);
          }

          // Persist to server — fire-and-forget (failures silently ignored;
          // next full page load reflects server state).
          fetch('/settings', {
            method: 'POST',
            body: new URLSearchParams({ theme: pref }),
          });
        });
      });

      // Initialise OS indicator on settings page.
      const osIndicator = document.getElementById('osIndicator');
      const osIndicatorText = document.getElementById('osIndicatorText');
      if (osIndicator && osIndicatorText) {
        const scheme = mq.matches ? 'dark' : 'light';
        osIndicatorText.textContent = 'OS: ' + scheme;
        osIndicator.setAttribute('data-scheme', scheme);
        mq.addEventListener('change', function (e) {
          osIndicatorText.textContent = 'OS: ' + (e.matches ? 'dark' : 'light');
          osIndicator.setAttribute('data-scheme', e.matches ? 'dark' : 'light');
        });
      }
    });
  })();
  ```

- [ ] **Step 2: Build and run the full suite + linter**

  ```bash
  ssh bases-dev 'cd /home/bases/src && /usr/local/go/bin/go test ./... && golangci-lint run ./...'
  ```
  Expected: all tests pass, linter clean.

- [ ] **Step 3: Commit**

  ```bash
  git add internal/server/static/theme.js
  git commit -m "feat: settings page JS enhancement — instant visual + fire-and-forget persist"
  ```

---

## Final Verification

- [ ] **Run the complete test suite and linter**

  ```bash
  ssh bases-dev 'cd /home/bases/src && /usr/local/go/bin/go test ./... && golangci-lint run ./...'
  ```
  Expected: PASS / no linter issues.

- [ ] **Manual smoke test in the VM**

  Start the server:
  ```bash
  ssh bases-dev '/usr/local/go/bin/go run ./cmd/bases'
  ```
  1. Navigate to `http://bases-dev:8080/settings`
  2. Verify the three-option picker renders
  3. Click "Dark" → page switches theme instantly, no full reload
  4. Reload the page → "Dark" option is still active (preference persisted)
  5. Disable JS in the browser → click "Light" → form POSTs, redirects back with "Light" active
  6. Open a second browser → verify the stored preference is reflected (spans devices)
