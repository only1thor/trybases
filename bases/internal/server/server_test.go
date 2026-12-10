package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bases/internal/config"
	"bases/internal/db"
	"bases/internal/install"
	"bases/internal/lifecycle"
	"bases/internal/server"
	"bases/internal/web"
)

// testCSRFToken is a fixed CSRF token used across test sessions and requests.
const testCSRFToken = "test-csrf-token" //nolint:gosec

// oidcStub returns an httptest.Server that handles:
//
//	/token    -> 200 {"access_token":"test-token"}
//	/userinfo -> 200 {"sub":"u1","preferred_username":"alice","groups":["bases-admins"]}
func oidcStub(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "test-token"})
		case "/userinfo":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":                "u1",
				"preferred_username": "alice",
				"groups":             []string{"bases-admins"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
}

var errMockCreate = errors.New("mock Create error")
var errMockState = errors.New("mock State error")
var errMockStart = errors.New("mock Start error")
var errMockStop = errors.New("mock Stop error")

const mockIP = "10.0.0.5"

// --- install mocks ---

type mockIncus struct {
	errOn        string
	existsResult bool
}

func (m *mockIncus) Create(_ context.Context, name, image string) error {
	if m.errOn == "Create" {
		return errMockCreate
	}
	return nil
}
func (m *mockIncus) SetEnv(_ context.Context, name string, env map[string]string) error { return nil }
func (m *mockIncus) Start(_ context.Context, name string) error                         { return nil }
func (m *mockIncus) WaitForIP(_ context.Context, name string, _ time.Duration) (string, error) {
	return mockIP, nil
}
func (m *mockIncus) Exec(_ context.Context, name string, command []string) (string, string, int, error) {
	return "", "", 0, nil
}
func (m *mockIncus) AddDisk(_ context.Context, name, diskName, source, target string) error { return nil }
func (m *mockIncus) Stop(_ context.Context, name string, force bool) error                  { return nil }
func (m *mockIncus) Destroy(_ context.Context, name string) error                           { return nil }
func (m *mockIncus) Exists(_ context.Context, name string) (bool, error)                    { return m.existsResult, nil }
func (m *mockIncus) ReadFile(name, path string) ([]byte, error)          { return nil, nil }
func (m *mockIncus) GetContainerEnv(_ context.Context, name string) (map[string]string, error) {
	return map[string]string{}, nil
}
func (m *mockIncus) GetIP(_ context.Context, name string) (string, error)                       { return mockIP, nil }
func (m *mockIncus) SetIDMap(_ context.Context, name string, uid, gid int) error                { return nil }

type mockCaddy struct {
	addRouteCalled        bool
	addStoppedRouteCalled bool
}

func (m *mockCaddy) AddRoute(_ context.Context, name, subdomain, target string) error {
	m.addRouteCalled = true
	return nil
}
func (m *mockCaddy) AddStoppedRoute(_ context.Context, subdomain, name, hostPort string) error {
	m.addStoppedRouteCalled = true
	return nil
}
func (m *mockCaddy) RemoveRoute(_ context.Context, name string) error { return nil }
func (m *mockCaddy) RegisterMgmtRoute(_ context.Context, domain, listenPort string) error {
	return nil
}

// --- lifecycle mocks ---

type mockLifecycleIncus struct {
	state string // returned by State(); defaults to "Stopped"
	errOn string // method name that should return an error
}

func (m *mockLifecycleIncus) State(_ context.Context, name string) (string, error) {
	if m.errOn == "State" {
		return "", errMockState
	}
	if m.state == "" {
		return "Stopped", nil
	}
	return m.state, nil
}
func (m *mockLifecycleIncus) Start(_ context.Context, name string) error {
	if m.errOn == "Start" {
		return errMockStart
	}
	return nil
}
func (m *mockLifecycleIncus) Stop(_ context.Context, name string, force bool) error {
	if m.errOn == "Stop" {
		return errMockStop
	}
	return nil
}
func (m *mockLifecycleIncus) Destroy(_ context.Context, name string) error { return nil }
func (m *mockLifecycleIncus) WaitForIP(_ context.Context, name string, _ time.Duration) (string, error) {
	return mockIP, nil
}
func (m *mockLifecycleIncus) Exec(_ context.Context, name string, command []string) (string, string, int, error) {
	return "", "", 0, nil
}

func newTestInstallServer(t *testing.T) (http.Handler, *sql.DB) {
	t.Helper()
	return newTestInstallServerWith(t, &mockIncus{})
}

func newTestInstallServerWith(t *testing.T, incus install.IncusClient) (http.Handler, *sql.DB) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	cfg := &config.Config{Listen: ":8080", Domain: "bases.test"}
	installCfg := install.Config{DataBase: t.TempDir(), SourcesDir: t.TempDir(), CaddyURL: "http://localhost:2019", Domain: "bases.test", ChownFn: func(string, int, int) error { return nil }}
	lcDeps := lifecycle.Deps{Incus: &mockLifecycleIncus{}, Caddy: &mockCaddy{}, DB: database}
	srv := server.New(web.Deps{
		DB:         database,
		Config:     cfg,
		Mux:        http.NewServeMux(),
		Incus:      incus,
		Caddy:      &mockCaddy{},
		InstallCfg: installCfg,
		Lifecycle:  lcDeps,
	})
	t.Cleanup(func() { srv.Close() })
	return srv, database
}

func newTestLifecycleServer(t *testing.T, lcIncus lifecycle.IncusClient) (http.Handler, *sql.DB) {
	t.Helper()
	return newTestLifecycleServerFull(t, lcIncus, &mockCaddy{})
}

func newTestLifecycleServerFull(t *testing.T, lcIncus lifecycle.IncusClient, lcCaddy lifecycle.CaddyClient) (http.Handler, *sql.DB) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	cfg := &config.Config{Listen: ":8090", Domain: "bases.test"}
	installCfg := install.Config{DataBase: t.TempDir(), SourcesDir: t.TempDir(), CaddyURL: "http://localhost:2019", Domain: "bases.test", ChownFn: func(string, int, int) error { return nil }}
	lcDeps := lifecycle.Deps{Incus: lcIncus, Caddy: lcCaddy, DB: database, HostPort: "8090"}
	srv := server.New(web.Deps{
		DB:         database,
		Config:     cfg,
		Mux:        http.NewServeMux(),
		Incus:      &mockIncus{},
		Caddy:      &mockCaddy{},
		InstallCfg: installCfg,
		Lifecycle:  lcDeps,
	})
	t.Cleanup(func() { srv.Close() })
	return srv, database
}

func writeTestBasefile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	content := "name: marki\nimage: ubuntu:24.04\nport: 3000\ntasks:\n  install: echo installed\n  start: echo started\n"
	if err := os.WriteFile(filepath.Join(dir, "Basefile"), []byte(content), 0600); err != nil {
		t.Fatalf("writeTestBasefile: %v", err)
	}
	return dir
}

func post(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, nil)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func newTestServerWithDB(t *testing.T) (http.Handler, *sql.DB) {
	t.Helper()
	return newTestInstallServer(t)
}

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	h, _ := newTestInstallServer(t)
	return h
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestRoot_Status200(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	if rr.Code != http.StatusOK {
		t.Errorf("status: got %d, want %d", rr.Code, http.StatusOK)
	}
}

// T-DS-01: base.html contains an inline <script> tag with the no-flash snippet.
func TestBaseHTML_ContainsNoFlashScript(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	body := rr.Body.String()
	// Find the inline <script> tag (bare open tag, not <script src=...>)
	start := strings.Index(body, "<script>")
	if start == -1 {
		t.Fatal("expected inline <script> in <head>; none found")
	}
	end := strings.Index(body[start:], "</script>")
	if end == -1 {
		t.Fatal("inline <script> tag is not closed")
	}
	content := body[start+len("<script>") : start+end]
	if strings.TrimSpace(content) == "" {
		t.Error("inline <script> is empty; no-flash.js content was not rendered")
	}
	// Must appear before the stylesheet link
	styleIdx := strings.Index(body, "<link rel=\"stylesheet\"")
	if styleIdx != -1 && start > styleIdx {
		t.Error("no-flash <script> must appear before <link rel=\"stylesheet\"> in <head>")
	}
}

// T-DS-02: base.html loads theme.js as a deferred script.
func TestBaseHTML_LoadsThemeJS(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	body := rr.Body.String()
	if !strings.Contains(body, `src="/static/theme.js"`) {
		t.Error("expected theme.js script tag in base.html")
	}
	if !strings.Contains(body, `src="/static/theme.js" defer`) {
		t.Error("theme.js must be loaded with defer attribute")
	}
}

// T-DS-03: base.html uses site-header class on <header>.
func TestBaseHTML_UsesSiteHeaderClass(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	if !strings.Contains(rr.Body.String(), `class="site-header"`) {
		t.Error("expected class=\"site-header\" on <header> element")
	}
}

func TestRoot_ContentType(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	ct := rr.Header().Get("Content-Type")
	if !strings.Contains(ct, "text/html") {
		t.Errorf("Content-Type: got %q, want text/html", ct)
	}
}

func TestRoot_DocType(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	if !strings.Contains(strings.ToLower(rr.Body.String()), "<!doctype html>") {
		t.Errorf("response body missing <!DOCTYPE html>")
	}
}

func TestRoot_HTMLTag(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	if !strings.Contains(rr.Body.String(), "<html") {
		t.Errorf("response body missing <html> tag")
	}
}

func TestRoot_HeadTag(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	if !strings.Contains(rr.Body.String(), "<head") {
		t.Errorf("response body missing <head> tag")
	}
}

func TestRoot_BodyTag(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	if !strings.Contains(rr.Body.String(), "<body") {
		t.Errorf("response body missing <body> tag")
	}
}

func TestRoot_NavLinks(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	body := rr.Body.String()
	count := strings.Count(body, "<a href=")
	if count < 2 {
		t.Errorf("expected at least 2 nav <a href= elements, got %d", count)
	}
}

func TestRoot_HTMXScriptTag(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	if !strings.Contains(rr.Body.String(), "htmx.min.js") {
		t.Errorf("response body missing htmx.min.js script reference")
	}
}

func TestStatic_HTMX(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/static/htmx.min.js")
	if rr.Code != http.StatusOK {
		t.Errorf("/static/htmx.min.js: got %d, want 200", rr.Code)
	}
}

func TestStatic_CSS(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/static/style.css")
	if rr.Code != http.StatusOK {
		t.Errorf("/static/style.css: got %d, want 200", rr.Code)
	}
}

func TestStatic_AuthCSS(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/static/auth.css")
	if rr.Code != http.StatusOK {
		t.Errorf("/static/auth.css: got %d, want 200", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Errorf("/static/auth.css Content-Type: got %q, want text/css", ct)
	}
}

func TestHealthz_Regression(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/healthz")
	if rr.Code != http.StatusOK {
		t.Errorf("/healthz: got %d, want 200", rr.Code)
	}
	if rr.Body.String() != "ok" {
		t.Errorf("/healthz body: got %q, want %q", rr.Body.String(), "ok")
	}
}

// testSourcePath is a sentinel used in tests that store a source_path in the DB
// but never actually parse the Basefile. It is not a real directory.
const testSourcePath = "/test-sentinel/no-basefile"

func insertTestService(t *testing.T, database *sql.DB) {
	t.Helper()
	insertTestServiceFull(t, database, "running", testSourcePath)
}

func insertTestServiceFull(t *testing.T, database *sql.DB, status, sourcePath string) {
	t.Helper()
	_, err := database.ExecContext(context.Background(),
		`INSERT INTO services (name, subdomain, source_path, image, status) VALUES (?,?,?,?,?)`,
		"marki", "marki.bases.test", sourcePath, "ubuntu:24.04", status,
	)
	if err != nil {
		t.Fatalf("insert service: %v", err)
	}
}

func TestServices_Status200(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/services")
	if rr.Code != http.StatusOK {
		t.Errorf("/services: got %d, want 200", rr.Code)
	}
}

func TestServices_ContentType(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/services")
	ct := rr.Header().Get("Content-Type")
	if !strings.Contains(ct, "text/html") {
		t.Errorf("Content-Type: got %q, want text/html", ct)
	}
}

func TestServices_EmptyState(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/services")
	if !strings.Contains(rr.Body.String(), "No services installed yet.") {
		t.Errorf("expected empty-state message in body; got: %s", rr.Body.String())
	}
}

func TestServices_WithService_NamePresent(t *testing.T) {
	t.Parallel()
	h, database := newTestServerWithDB(t)
	insertTestService(t, database)
	rr := get(t, h, "/services")
	if !strings.Contains(rr.Body.String(), "marki") {
		t.Errorf("expected service name %q in body", "marki")
	}
}

func TestServices_WithService_SubdomainLink(t *testing.T) {
	t.Parallel()
	h, database := newTestServerWithDB(t)
	insertTestService(t, database)
	rr := get(t, h, "/services")
	if !strings.Contains(rr.Body.String(), "https://marki.bases.test") {
		t.Errorf("expected subdomain link in body")
	}
}

func TestServices_WithService_UptimePresent(t *testing.T) {
	t.Parallel()
	h, database := newTestServerWithDB(t)
	insertTestService(t, database)
	rr := get(t, h, "/services")
	if !strings.Contains(rr.Body.String(), "cell-mono") {
		t.Errorf("expected uptime cell in body")
	}
}

func TestServices_WithService_StatusPresent(t *testing.T) {
	t.Parallel()
	h, database := newTestServerWithDB(t)
	insertTestService(t, database)
	rr := get(t, h, "/services")
	if !strings.Contains(rr.Body.String(), "running") {
		t.Errorf("expected status %q in body", "running")
	}
}

func TestServices_NavLink_Services_Admin(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	adminSess := db.Session{ID: "svc-navlink-admin-sess", UserID: "u1", Username: "alice", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if !strings.Contains(rr.Body.String(), `href="/services"`) {
		t.Errorf("expected nav link href=\"/services\" in GET / body for admin")
	}
}

// --- F-012: Lifecycle controls via UI ---

func TestServiceStart_NotFound(t *testing.T) {
	t.Parallel()
	h, _ := newTestLifecycleServer(t, &mockLifecycleIncus{})
	rr := post(t, h, "/services/nosuchservice/start")
	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303", rr.Code)
	}
	loc := rr.Header().Get("Location")
	if !strings.HasPrefix(loc, "/services/nosuchservice?error=") {
		t.Errorf("Location: got %q, want /services/nosuchservice?error=...", loc)
	}
	if !strings.Contains(loc, "Service+not+found") {
		t.Errorf("Location: got %q, want human-readable not-found message", loc)
	}
}

func TestServiceStart_AlreadyRunning(t *testing.T) {
	t.Parallel()
	h, database := newTestLifecycleServer(t, &mockLifecycleIncus{state: "Running"})
	insertTestServiceFull(t, database, "running", testSourcePath)
	rr := post(t, h, "/services/marki/start")
	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303", rr.Code)
	}
	if loc := rr.Header().Get("Location"); !strings.HasPrefix(loc, "/services/marki?error=") {
		t.Errorf("Location: got %q, want /services/marki?error=...", loc)
	}
}

func TestServiceStart_Success(t *testing.T) {
	t.Parallel()
	h, database := newTestLifecycleServer(t, &mockLifecycleIncus{state: "Stopped"})
	dir := writeTestBasefile(t)
	insertTestServiceFull(t, database, "stopped", dir)
	rr := post(t, h, "/services/marki/start")
	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303", rr.Code)
	}
	if loc := rr.Header().Get("Location"); loc != "/services/marki" {
		t.Errorf("Location: got %q, want /services/marki", loc)
	}
}

func TestServiceStart_IncusError(t *testing.T) {
	t.Parallel()
	h, database := newTestLifecycleServer(t, &mockLifecycleIncus{state: "Stopped", errOn: "Start"})
	insertTestServiceFull(t, database, "stopped", testSourcePath)
	rr := post(t, h, "/services/marki/start")
	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303", rr.Code)
	}
	loc := rr.Header().Get("Location")
	if !strings.HasPrefix(loc, "/services/marki?error=") {
		t.Errorf("Location: got %q, want /services/marki?error=...", loc)
	}
	// Raw error chains must not leak into the redirect message.
	if strings.Contains(loc, "mock+Start+error") {
		t.Errorf("Location leaks raw error: %q", loc)
	}
}

func TestServiceStop_NotFound(t *testing.T) {
	t.Parallel()
	h, _ := newTestLifecycleServer(t, &mockLifecycleIncus{})
	rr := post(t, h, "/services/nosuchservice/stop")
	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303", rr.Code)
	}
	if loc := rr.Header().Get("Location"); !strings.HasPrefix(loc, "/services/nosuchservice?error=") {
		t.Errorf("Location: got %q, want /services/nosuchservice?error=...", loc)
	}
}

func TestServiceStop_AlreadyStopped(t *testing.T) {
	t.Parallel()
	h, database := newTestLifecycleServer(t, &mockLifecycleIncus{state: "Stopped"})
	insertTestServiceFull(t, database, "stopped", testSourcePath)
	rr := post(t, h, "/services/marki/stop")
	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303", rr.Code)
	}
	if loc := rr.Header().Get("Location"); !strings.HasPrefix(loc, "/services/marki?error=") {
		t.Errorf("Location: got %q, want /services/marki?error=...", loc)
	}
}

func TestServiceStop_Success(t *testing.T) {
	t.Parallel()
	h, database := newTestLifecycleServer(t, &mockLifecycleIncus{state: "Running"})
	insertTestServiceFull(t, database, "running", testSourcePath)
	rr := post(t, h, "/services/marki/stop")
	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303", rr.Code)
	}
	if loc := rr.Header().Get("Location"); loc != "/services/marki" {
		t.Errorf("Location: got %q, want /services/marki", loc)
	}
}

func TestServiceStop_IncusError(t *testing.T) {
	t.Parallel()
	h, database := newTestLifecycleServer(t, &mockLifecycleIncus{state: "Running", errOn: "Stop"})
	insertTestServiceFull(t, database, "running", testSourcePath)
	rr := post(t, h, "/services/marki/stop")
	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303", rr.Code)
	}
	if loc := rr.Header().Get("Location"); !strings.HasPrefix(loc, "/services/marki?error=") {
		t.Errorf("Location: got %q, want /services/marki?error=...", loc)
	}
}

func TestServiceStart_HTMX_ReturnsControlsPartial(t *testing.T) {
	t.Parallel()
	h, database := newTestLifecycleServer(t, &mockLifecycleIncus{state: "Stopped"})
	dir := writeTestBasefile(t)
	insertTestServiceFull(t, database, "stopped", dir)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/services/marki/start", nil)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, `service-controls-wrap`) {
		t.Errorf("expected service-controls-wrap in body; got:\n%s", body)
	}
}

func TestServiceStop_HTMX_ReturnsControlsPartial(t *testing.T) {
	t.Parallel()
	h, database := newTestLifecycleServer(t, &mockLifecycleIncus{state: "Running"})
	insertTestServiceFull(t, database, "running", testSourcePath)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/services/marki/stop", nil)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, `service-controls-wrap`) {
		t.Errorf("expected service-controls-wrap in body; got:\n%s", body)
	}
}

func TestServiceRow_RunningShowsBadge(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertTestServiceFull(t, database, "running", testSourcePath)
	adminSess := db.Session{ID: "svcrow-stop-sess", UserID: "u1", Username: "alice", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/services", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if !strings.Contains(rr.Body.String(), `badge--running`) {
		t.Errorf("expected badge--running in running service row")
	}
}

func TestServiceRow_StoppedShowsBadge(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertTestServiceFull(t, database, "stopped", testSourcePath)
	adminSess := db.Session{ID: "svcrow-start-sess", UserID: "u1", Username: "alice", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/services", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if !strings.Contains(rr.Body.String(), `badge--stopped`) {
		t.Errorf("expected badge--stopped in stopped service row")
	}
}

func TestServiceRow_ClickableRow(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	insertTestServiceFull(t, database, "running", testSourcePath)
	adminSess := db.Session{ID: "svcrow-disabled-sess", UserID: "u1", Username: "alice", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/services", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if !strings.Contains(rr.Body.String(), `data-href="/services/marki"`) {
		t.Errorf("expected data-href=\"/services/marki\" on service row")
	}
}

func TestServiceRow_HasDataHref(t *testing.T) {
	t.Parallel()
	h, database := newTestLifecycleServer(t, &mockLifecycleIncus{})
	insertTestServiceFull(t, database, "running", testSourcePath)
	rr := get(t, h, "/services")
	if !strings.Contains(rr.Body.String(), `data-href="/services/marki"`) {
		t.Errorf("expected data-href=\"/services/marki\" in /services body")
	}
}

// --- F-020: Service stopped page ---

func TestStoppedPage_Status503(t *testing.T) {
	t.Parallel()
	h, _ := newTestLifecycleServer(t, &mockLifecycleIncus{})
	rr := get(t, h, "/stopped/marki")
	if rr.Code != http.StatusServiceUnavailable {
		t.Errorf("/stopped/marki: got %d, want 503", rr.Code)
	}
}

func TestStoppedPage_BodyContainsName(t *testing.T) {
	t.Parallel()
	h, _ := newTestLifecycleServer(t, &mockLifecycleIncus{})
	rr := get(t, h, "/stopped/marki")
	if !strings.Contains(rr.Body.String(), "marki") {
		t.Errorf("/stopped/marki: expected service name in body")
	}
}

func TestStoppedPage_NonexistentService(t *testing.T) {
	t.Parallel()
	h, _ := newTestLifecycleServer(t, &mockLifecycleIncus{})
	rr := get(t, h, "/stopped/nosuchservice")
	if rr.Code != http.StatusServiceUnavailable {
		t.Errorf("/stopped/nosuchservice: got %d, want 503", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "nosuchservice") {
		t.Errorf("/stopped/nosuchservice: expected service name in body")
	}
}

// newTestInstallServerWithCfg creates a test server with a fully specified install.Config.
func newTestInstallServerWithCfg(t *testing.T, cfg install.Config) (http.Handler, *sql.DB) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	config := &config.Config{Listen: ":8080", Domain: "bases.test"}
	lcDeps := lifecycle.Deps{Incus: &mockLifecycleIncus{}, Caddy: &mockCaddy{}, DB: database}
	srv := server.New(web.Deps{
		DB:         database,
		Config:     config,
		Mux:        http.NewServeMux(),
		Incus:      &mockIncus{},
		Caddy:      &mockCaddy{},
		InstallCfg: cfg,
		Lifecycle:  lcDeps,
	})
	t.Cleanup(func() { srv.Close() })
	return srv, database
}
func TestServiceStop_CallsAddStoppedRoute(t *testing.T) {
	t.Parallel()
	caddy := &mockCaddy{}
	h, database := newTestLifecycleServerFull(t, &mockLifecycleIncus{state: "Running"}, caddy)
	insertTestServiceFull(t, database, "running", testSourcePath)
	post(t, h, "/services/marki/stop")
	if !caddy.addStoppedRouteCalled {
		t.Errorf("expected AddStoppedRoute to be called after stop")
	}
}

func TestServiceStart_CallsAddRoute(t *testing.T) {
	t.Parallel()
	caddy := &mockCaddy{}
	h, database := newTestLifecycleServerFull(t, &mockLifecycleIncus{state: "Stopped"}, caddy)
	dir := writeTestBasefile(t)
	insertTestServiceFull(t, database, "stopped", dir)
	post(t, h, "/services/marki/start")
	if !caddy.addRouteCalled {
		t.Errorf("expected AddRoute to be called after start")
	}
}

// T-NAV-01: nav contains Services, Users, Settings; does not contain Install link.
func TestNav_Links_NonAdmin(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	body := rr.Body.String()
	// Non-admin sees only You; Services and Users are admin-only.
	if !strings.Contains(body, `href="/settings"`) {
		t.Error("nav missing href=\"/settings\"")
	}
	for _, absent := range []string{`href="/services"`, `href="/users"`, `href="/install"`} {
		if strings.Contains(body, absent) {
			t.Errorf("nav must not contain %q for non-admin", absent)
		}
	}
}

func TestNav_Links_Admin(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	adminSess := db.Session{ID: "nav-admin-sess", UserID: "u1", Username: "alice", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	body := rr.Body.String()
	for _, want := range []string{`href="/services"`, `href="/users"`, `href="/settings"`} {
		if !strings.Contains(body, want) {
			t.Errorf("admin nav missing %q", want)
		}
	}
}

// T-SET-01: GET /settings renders the Settings page header.
func TestSettings_PageHeader(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/settings")
	if rr.Code != http.StatusOK {
		t.Errorf("GET /settings: got %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Settings") {
		t.Error("GET /settings: body missing 'Settings'")
	}
}

// T-SVC-01: GET /services renders page-header; Install link only visible to admins.
func TestServices_PageHeader_NonAdmin(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/services")
	body := rr.Body.String()
	if !strings.Contains(body, "page-header") {
		t.Error("GET /services: missing page-header class")
	}
	if strings.Contains(body, `href="/install"`) {
		t.Error("GET /services: non-admin must not see Install service link")
	}
}

func TestServices_PageHeader_Admin(t *testing.T) {
	t.Parallel()
	stub := oidcStub(t)
	defer stub.Close()
	database := newUsersTestDB(t)
	h := newTestUsersServer(t, stub, database)
	adminSess := db.Session{ID: "svc-header-admin-sess", UserID: "u1", Username: "alice", Groups: []string{"bases-admins"}, ExpiresAt: time.Now().Add(time.Hour)}
	insertSession(t, database, adminSess)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/services", nil)
	req.AddCookie(sessionCookie(adminSess.ID))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	body := rr.Body.String()
	if !strings.Contains(body, "page-header") {
		t.Error("GET /services: missing page-header class")
	}
	if !strings.Contains(body, `href="/install"`) {
		t.Error("GET /services: admin must see Install service link")
	}
	if !strings.Contains(body, "Install service") {
		t.Error("GET /services: admin must see 'Install service' button text")
	}
}

// T-SVC-02: GET /services subtitle shows correct counts.
func TestServices_SubtitleCounts(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServerWithDB(t)
	_, err := sqlDB.ExecContext(context.Background(), `INSERT INTO services (name, subdomain, source_path, image, status) VALUES
		('svc1','s1.test','/src1','img:1','running'),
		('svc2','s2.test','/src2','img:2','stopped'),
		('svc3','s3.test','/src3','img:3','running')`)
	if err != nil {
		t.Fatalf("insert services: %v", err)
	}
	body := get(t, h, "/services").Body.String()
	if !strings.Contains(body, "3 services") {
		t.Errorf("expected '3 services' in subtitle; got body: %s", body)
	}
	if !strings.Contains(body, "2 running") {
		t.Errorf("expected '2 running' in subtitle; got body: %s", body)
	}
}

// T-SVC-03: running service row renders badge--running and Stop button.
func TestServiceRow_Running(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServerWithDB(t)
	_, err := sqlDB.ExecContext(context.Background(), `INSERT INTO services (name, subdomain, source_path, image, status) VALUES ('wiki','wiki.test','/src','ubuntu:24.04','running')`)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	body := get(t, h, "/services").Body.String()
	if !strings.Contains(body, "badge--running") {
		t.Error("running service: missing badge--running")
	}
	if !strings.Contains(body, `data-href="/services/wiki"`) {
		t.Error("running service: missing data-href")
	}
}

// T-SVC-04: stopped service row renders badge--stopped.
func TestServiceRow_Stopped(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServerWithDB(t)
	_, err := sqlDB.ExecContext(context.Background(), `INSERT INTO services (name, subdomain, source_path, image, status) VALUES ('wiki','wiki.test','/src','ubuntu:24.04','stopped')`)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	body := get(t, h, "/services").Body.String()
	if !strings.Contains(body, "badge--stopped") {
		t.Error("stopped service: missing badge--stopped")
	}
	if !strings.Contains(body, `data-href="/services/wiki"`) {
		t.Error("stopped service: missing data-href")
	}
}

// T-SVC-05: error service row renders badge--error.
func TestServiceRow_Error(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServerWithDB(t)
	_, err := sqlDB.ExecContext(context.Background(), `INSERT INTO services (name, subdomain, source_path, image, status) VALUES ('wiki','wiki.test','/src','ubuntu:24.04','error')`)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	body := get(t, h, "/services").Body.String()
	if !strings.Contains(body, "badge--error") {
		t.Error("error service: missing badge--error")
	}
	if !strings.Contains(body, `data-href="/services/wiki"`) {
		t.Error("error service: missing data-href")
	}
}

// T-SVC-06: non-admin sees no Logs or Destroy buttons (auth not configured → no session → no buttons).
func TestServiceRow_NonAdmin_NoControls(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServerWithDB(t)
	_, err := sqlDB.ExecContext(context.Background(), `INSERT INTO services (name, subdomain, source_path, image, status) VALUES ('wiki','wiki.test','/src','ubuntu:24.04','running')`)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	body := get(t, h, "/services").Body.String()
	// No OIDC configured in test server → IsAdmin = false → no control buttons
	if strings.Contains(body, "Logs") {
		t.Error("non-admin should not see Logs button")
	}
	if strings.Contains(body, "Destroy") {
		t.Error("non-admin should not see Destroy button")
	}
}

func TestIndex_PageTitle(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	if !strings.Contains(rr.Body.String(), "Your services") {
		t.Error("expected page title \"Your services\" on index page")
	}
}

func TestIndex_EmptyState_ShowsZeroCounts(t *testing.T) {
	t.Parallel()
	rr := get(t, newTestServer(t), "/")
	body := rr.Body.String()
	if !strings.Contains(body, "0 installed") {
		t.Error("expected \"0 installed\" in subtitle")
	}
	if !strings.Contains(body, "0 running") {
		t.Error("expected \"0 running\" in subtitle")
	}
}

func TestIndex_WithService_ShowsName(t *testing.T) {
	t.Parallel()
	h, database := newTestServerWithDB(t)
	insertTestService(t, database)
	rr := get(t, h, "/")
	if !strings.Contains(rr.Body.String(), "marki") {
		t.Error("expected service name \"marki\" in index page")
	}
}

func TestIndex_WithService_RunningCardLinksToSubdomain(t *testing.T) {
	t.Parallel()
	h, database := newTestServerWithDB(t)
	insertTestService(t, database)
	rr := get(t, h, "/")
	if !strings.Contains(rr.Body.String(), "https://marki.bases.test") {
		t.Error("expected running service card to link to https://marki.bases.test")
	}
}

func TestIndex_WithService_CountsInSubtitle(t *testing.T) {
	t.Parallel()
	h, database := newTestServerWithDB(t)
	insertTestService(t, database)
	rr := get(t, h, "/")
	body := rr.Body.String()
	if !strings.Contains(body, "1 installed") {
		t.Error("expected \"1 installed\" in subtitle")
	}
	if !strings.Contains(body, "1 running") {
		t.Error("expected \"1 running\" in subtitle")
	}
}

func TestIndex_WithStoppedService_ShowsStoppedBadge(t *testing.T) {
	t.Parallel()
	h, database := newTestServerWithDB(t)
	insertTestServiceFull(t, database, "stopped", testSourcePath)
	rr := get(t, h, "/")
	if !strings.Contains(rr.Body.String(), "Stopped") {
		t.Error("expected stopped badge on index page")
	}
}

func TestHandleServiceDetail_NotFound(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	rr := get(t, srv, "/services/doesnotexist")
	if rr.Code != http.StatusNotFound {
		t.Errorf("code: got %d, want %d", rr.Code, http.StatusNotFound)
	}
}

func TestHandleServiceDetail_Found(t *testing.T) {
	t.Parallel()
	srv, database := newTestServerWithDB(t)
	insertTestService(t, database)
	rr := get(t, srv, "/services/marki")
	if rr.Code != http.StatusOK {
		t.Errorf("code: got %d, want %d", rr.Code, http.StatusOK)
	}
	if !strings.Contains(rr.Body.String(), "marki") {
		t.Error("response body does not contain service name")
	}
}

func TestHandleServiceLogsStream_NotFound(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	rr := get(t, srv, "/services/doesnotexist/logs/stream?log=0")
	if rr.Code != http.StatusNotFound {
		t.Errorf("code: got %d, want %d", rr.Code, http.StatusNotFound)
	}
}

func TestHandleServiceLogsStream_NoLogs(t *testing.T) {
	t.Parallel()
	srv, database := newTestServerWithDB(t)
	insertTestService(t, database)
	rr := get(t, srv, "/services/marki/logs/stream?log=0")
	if rr.Code != http.StatusBadRequest {
		t.Errorf("code: got %d, want %d", rr.Code, http.StatusBadRequest)
	}
}

func TestHandleServiceDetail_HealthOverride(t *testing.T) {
	t.Parallel()

	// Create a sources dir with a Basefile that has a port.
	sourcesDir := t.TempDir()
	serviceDir := filepath.Join(sourcesDir, "marki")
	if err := os.MkdirAll(serviceDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	bf := "name: marki\nimage: ubuntu:24.04\nport: 3000\ntasks:\n  install: echo ok\n  start: echo ok\n"
	if err := os.WriteFile(filepath.Join(serviceDir, "Basefile"), []byte(bf), 0600); err != nil {
		t.Fatalf("write basefile: %v", err)
	}

	cfg := install.Config{
		DataBase:   t.TempDir(),
		SourcesDir: sourcesDir,
		CaddyURL:   "http://localhost:2019",
		Domain:     "bases.test",
		ChownFn:    func(string, int, int) error { return nil },
	}
	srv, database := newTestInstallServerWithCfg(t, cfg)
	insertTestServiceFull(t, database, "running", serviceDir)

	rr := get(t, srv, "/services/marki")
	if rr.Code != http.StatusOK {
		t.Fatalf("code: got %d, want %d", rr.Code, http.StatusOK)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "badge--error") {
		t.Error("expected badge--error in response (probe should fail for mock container)")
	}
}
