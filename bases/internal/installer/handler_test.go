package installer_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bases/internal/basefile"
	"bases/internal/config"
	"bases/internal/db"
	"bases/internal/install"
	"bases/internal/installer"
	"bases/internal/web"
)

// --- mocks ---

var errMockCreate = errors.New("mock Create error")
var errCloneFailed = errors.New("clone failed: repo not found")
var errInstallExploded = errors.New("install exploded")
var errContainerCreationFailed = errors.New("container creation failed")

const mockIP = "10.0.0.5"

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
func (m *mockIncus) GetIP(_ context.Context, name string) (string, error)        { return mockIP, nil }
func (m *mockIncus) SetIDMap(_ context.Context, name string, uid, gid int) error { return nil }

type mockCaddy struct{}

func (m *mockCaddy) AddRoute(_ context.Context, name, subdomain, target string) error { return nil }
func (m *mockCaddy) AddStoppedRoute(_ context.Context, subdomain, name, hostPort string) error {
	return nil
}
func (m *mockCaddy) RemoveRoute(_ context.Context, name string) error { return nil }
func (m *mockCaddy) RegisterMgmtRoute(_ context.Context, domain, listenPort string) error {
	return nil
}

// --- helpers ---

func newTestInstallerWithDB(t *testing.T, incus install.IncusClient, installCfg install.Config) (*installer.Installer, *sql.DB) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	cfg := &config.Config{Listen: ":8080", Domain: "bases.test"}
	mux := http.NewServeMux()
	deps := web.Deps{
		DB:         database,
		Config:     cfg,
		Mux:        mux,
		Incus:      incus,
		Caddy:      &mockCaddy{},
		InstallCfg: installCfg,
	}
	inst := installer.Register(deps)
	t.Cleanup(func() { inst.Close() })
	return inst, database
}

func muxFor(t *testing.T, incus install.IncusClient, installCfg install.Config) (http.Handler, *sql.DB) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	cfg := &config.Config{Listen: ":8080", Domain: "bases.test"}
	mux := http.NewServeMux()
	deps := web.Deps{
		DB:         database,
		Config:     cfg,
		Mux:        mux,
		Incus:      incus,
		Caddy:      &mockCaddy{},
		InstallCfg: installCfg,
	}
	inst := installer.Register(deps)
	t.Cleanup(func() { inst.Close() })
	return mux, database
}

func defaultInstallCfg(t *testing.T) install.Config {
	t.Helper()
	return install.Config{
		DataBase:   t.TempDir(),
		SourcesDir: t.TempDir(),
		CaddyURL:   "http://localhost:2019",
		Domain:     "bases.test",
		ChownFn:    func(string, int, int) error { return nil },
	}
}

func get(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/install", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func post(t *testing.T, h http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func hxPost(t *testing.T, h http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func hxGet(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil)
	req.Header.Set("HX-Request", "true")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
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

// installIDFromBody extracts the install ID from an install-progress partial response.
func installIDFromBody(t *testing.T, body string) string {
	t.Helper()
	const prefix = `hx-get="/install/progress/`
	idx := strings.Index(body, prefix)
	if idx == -1 {
		t.Fatalf("install-progress partial not found in response body: %s", body)
	}
	start := idx + len(prefix)
	end := strings.Index(body[start:], `"`)
	if end == -1 {
		t.Fatalf("could not parse install ID from response body")
	}
	return body[start : start+end]
}

const servicesPath = "/services"

// --- tests ---

func TestInstall_Status200(t *testing.T) {
	t.Parallel()
	h, _ := muxFor(t, &mockIncus{}, defaultInstallCfg(t))
	rr := get(t, h)
	if rr.Code != http.StatusOK {
		t.Errorf("/install: got %d, want 200", rr.Code)
	}
}

func TestInstall_ContentType(t *testing.T) {
	t.Parallel()
	h, _ := muxFor(t, &mockIncus{}, defaultInstallCfg(t))
	rr := get(t, h)
	if !strings.Contains(rr.Header().Get("Content-Type"), "text/html") {
		t.Errorf("Content-Type: got %q, want text/html", rr.Header().Get("Content-Type"))
	}
}

func TestInstall_FormPresent(t *testing.T) {
	t.Parallel()
	h, _ := muxFor(t, &mockIncus{}, defaultInstallCfg(t))
	rr := get(t, h)
	body := rr.Body.String()
	if !strings.Contains(body, "<form") || !strings.Contains(body, `name="source"`) {
		t.Errorf("expected <form with name=\"source\" in /install body")
	}
}

func TestInstallPreview_BadPath(t *testing.T) {
	t.Parallel()
	h, _ := muxFor(t, &mockIncus{}, defaultInstallCfg(t))
	rr := post(t, h, "/install/preview", "source=not-a-valid-source")
	if rr.Code != http.StatusOK {
		t.Errorf("/install/preview bad path: got %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "git URL") {
		t.Errorf("expected git URL error; body: %s", rr.Body.String())
	}
}

func TestInstallPreview_GoodPath_SubdomainDefault(t *testing.T) {
	t.Parallel()
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		ParseURLPreview: func(_ context.Context, _, _ string) (*basefile.Basefile, error) {
			return &basefile.Basefile{Name: "marki", Image: "ubuntu:24.04", Port: 3000}, nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := post(t, h, "/install/preview", "source=https://example.com/marki")
	body := rr.Body.String()
	if !strings.Contains(body, `value="marki"`) {
		t.Errorf("expected subdomain prefix 'marki'; body: %s", body)
	}
	if !strings.Contains(body, "bases.test") {
		t.Errorf("expected domain 'bases.test' in subdomain suffix; body: %s", body)
	}
}

func TestInstallRun_SubdomainAssembly(t *testing.T) {
	t.Parallel()
	var gotSubdomain string
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		RunFunc: func(_ context.Context, _, subdomain string, _ install.Config, _ install.Deps, _ func(string)) error {
			gotSubdomain = subdomain
			return nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := post(t, h, "/install/run", "source=https://example.com/wiki&subdomain=wiki&name=wiki")
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d; body: %s", rr.Code, rr.Body.String())
	}
	if gotSubdomain != "wiki.bases.test" {
		t.Errorf("subdomain: got %q, want %q", gotSubdomain, "wiki.bases.test")
	}
}

func TestInstallRun_Success(t *testing.T) {
	t.Parallel()
	h, _ := muxFor(t, &mockIncus{}, defaultInstallCfg(t))
	dir := writeTestBasefile(t)
	rr := post(t, h, "/install/run", "source="+dir+"&subdomain=marki")
	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303", rr.Code)
	}
	if rr.Header().Get("Location") != servicesPath {
		t.Errorf("Location: got %q, want /services", rr.Header().Get("Location"))
	}
}

func TestInstallRun_BadBasefile(t *testing.T) {
	t.Parallel()
	h, _ := muxFor(t, &mockIncus{}, defaultInstallCfg(t))
	rr := post(t, h, "/install/run", "source=/nonexistent/path&subdomain=x")
	if rr.Code != http.StatusOK {
		t.Errorf("/install/run bad basefile: got %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "<html") {
		t.Error("/install/run bad basefile: expected full page")
	}
	if !strings.Contains(body, "Basefile") {
		t.Errorf("expected error content in /install/run bad basefile body; got: %s", body)
	}
}

func TestInstallRun_InstallError(t *testing.T) {
	t.Parallel()
	h, _ := muxFor(t, &mockIncus{errOn: "Create"}, defaultInstallCfg(t))
	dir := writeTestBasefile(t)
	rr := post(t, h, "/install/run", "source="+dir+"&subdomain=marki")
	if rr.Code != http.StatusOK {
		t.Errorf("/install/run install error: got %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "<html") {
		t.Error("/install/run install error: expected full page")
	}
	if !strings.Contains(body, "Something went wrong") {
		t.Errorf("expected generic error message in /install/run install error body; got: %s", body)
	}
	if strings.Contains(body, "mock Create error") {
		t.Errorf("raw error chain leaked into body: %s", body)
	}
}

func TestInstallRun_WhitespacePrefixIsTrimmed(t *testing.T) {
	t.Parallel()
	var gotSubdomain string
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		RunFunc: func(_ context.Context, _, subdomain string, _ install.Config, _ install.Deps, _ func(string)) error {
			gotSubdomain = subdomain
			return nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := post(t, h, "/install/run", "source=https://example.com/wiki&subdomain=+wiki+&name=wiki")
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d; body: %s", rr.Code, rr.Body.String())
	}
	if gotSubdomain != "wiki.bases.test" {
		t.Errorf("subdomain with whitespace: got %q, want %q", gotSubdomain, "wiki.bases.test")
	}
}

func TestInstallRun_EmptySubdomainReturnsError(t *testing.T) {
	t.Parallel()
	h, _ := muxFor(t, &mockIncus{}, defaultInstallCfg(t))
	rr := post(t, h, "/install/run", "source=https://example.com/wiki&subdomain=&name=wiki")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 error page, got %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "required") {
		t.Errorf("expected error about required subdomain; body: %s", rr.Body.String())
	}
}

func TestInstall_LabelContainsRepositoryURL(t *testing.T) {
	t.Parallel()
	h, _ := muxFor(t, &mockIncus{}, defaultInstallCfg(t))
	rr := get(t, h)
	if !strings.Contains(rr.Body.String(), "Repository URL") {
		t.Errorf("expected 'Repository URL' in /install label; body: %s", rr.Body.String())
	}
}

func TestInstallPreview_URL_Success(t *testing.T) {
	t.Parallel()
	cfg := install.Config{
		DataBase: t.TempDir(),
		CaddyURL: "http://localhost:2019",
		Domain:   "bases.test",
		ParseURLPreview: func(_ context.Context, _, _ string) (*basefile.Basefile, error) {
			return &basefile.Basefile{Name: "marki", Image: "ubuntu:24.04", Port: 3000}, nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := post(t, h, "/install/preview", "source=https://example.com/marki")
	if rr.Code != http.StatusOK {
		t.Errorf("/install/preview URL: got %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "marki") {
		t.Errorf("expected service name 'marki' in preview body; got: %s", rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `name="subdomain"`) {
		t.Errorf("expected subdomain input in preview body")
	}
}

func TestInstallPreview_URL_Error(t *testing.T) {
	t.Parallel()
	cfg := install.Config{
		DataBase: t.TempDir(),
		CaddyURL: "http://localhost:2019",
		Domain:   "bases.test",
		ParseURLPreview: func(_ context.Context, _, _ string) (*basefile.Basefile, error) {
			return nil, errCloneFailed
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := hxPost(t, h, "/install/preview", "source=https://example.com/nonexistent")
	if rr.Code != http.StatusOK {
		t.Errorf("/install/preview URL error: got %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Start over") {
		t.Errorf("expected error partial with 'Start over' link; got: %s", rr.Body.String())
	}
}

func TestInstallPreview_CloneError_RendersHumanMessageAndDetail(t *testing.T) {
	t.Parallel()
	cloneErr := &basefile.CloneError{
		URL:    "https://example.com/nonexistent",
		Output: "Cloning into '/tmp/x'...\nfatal: repository 'https://example.com/nonexistent' not found",
		Err:    errCloneFailed,
	}
	cfg := install.Config{
		DataBase: t.TempDir(),
		CaddyURL: "http://localhost:2019",
		Domain:   "bases.test",
		ParseURLPreview: func(_ context.Context, _, _ string) (*basefile.Basefile, error) {
			return nil, fmt.Errorf("cloning https://example.com/nonexistent: %w", cloneErr)
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := hxPost(t, h, "/install/preview", "source=https://example.com/nonexistent")
	if rr.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Could not clone the repository at https://example.com/nonexistent.") {
		t.Errorf("expected human clone summary; got: %s", body)
	}
	if !strings.Contains(body, "<pre class=\"log-error-output\">") {
		t.Errorf("expected <pre> detail block; got: %s", body)
	}
	if !strings.Contains(body, "fatal: repository") {
		t.Errorf("expected git output in detail; got: %s", body)
	}
	if strings.Contains(body, "cloning https://example.com/nonexistent: git clone") {
		t.Errorf("raw error chain leaked into body: %s", body)
	}
}

func TestInstallPreview_UnknownError_RendersGenericMessage(t *testing.T) {
	t.Parallel()
	cfg := install.Config{
		DataBase: t.TempDir(),
		CaddyURL: "http://localhost:2019",
		Domain:   "bases.test",
		ParseURLPreview: func(_ context.Context, _, _ string) (*basefile.Basefile, error) {
			return nil, errCloneFailed
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := hxPost(t, h, "/install/preview", "source=https://example.com/nonexistent")
	body := rr.Body.String()
	if strings.Contains(body, "clone failed: repo not found") {
		t.Errorf("raw error leaked into body: %s", body)
	}
	if !strings.Contains(body, "Something went wrong") {
		t.Errorf("expected generic error message; got: %s", body)
	}
}

func TestInstallPreview_Shorthand_ExpandsToFullURL(t *testing.T) {
	t.Parallel()
	var gotURL string
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		ParseURLPreview: func(_ context.Context, url, _ string) (*basefile.Basefile, error) {
			gotURL = url
			return &basefile.Basefile{Name: "marki", Image: "ubuntu:24.04", Port: 3000}, nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := post(t, h, "/install/preview", "source=arne/marki")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body: %s", rr.Code, rr.Body.String())
	}
	if gotURL != "https://code.bas.es/arne/marki" {
		t.Errorf("expanded URL: got %q, want %q", gotURL, "https://code.bas.es/arne/marki")
	}
}

func TestInstallPreview_LocalPath_ReturnsError(t *testing.T) {
	t.Parallel()
	h, _ := muxFor(t, &mockIncus{}, defaultInstallCfg(t))
	rr := post(t, h, "/install/preview", "source=/some/local/path")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "git URL") {
		t.Errorf("expected error about git URL; body: %s", rr.Body.String())
	}
}

func TestInstallRun_URL_Success(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	clonePath := sourcesDir + "/marki"
	cfg := install.Config{
		DataBase:   t.TempDir(),
		CaddyURL:   "http://localhost:2019",
		Domain:     "bases.test",
		SourcesDir: sourcesDir,
		ChownFn:    func(string, int, int) error { return nil },
		ParseURL: func(_ context.Context, _, _ string) (*basefile.Basefile, string, error) {
			return &basefile.Basefile{Name: "marki", Image: "ubuntu:24.04", Port: 3000}, clonePath, nil
		},
	}
	h, database := muxFor(t, &mockIncus{}, cfg)
	rr := post(t, h, "/install/run", "source=https://example.com/marki&subdomain=marki")
	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303; body: %s", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("Location") != servicesPath {
		t.Errorf("Location: got %q, want /services; body: %s", rr.Header().Get("Location"), rr.Body.String())
	}
	var sourcePath string
	if err := database.QueryRowContext(context.Background(), "SELECT source_path FROM services WHERE name='marki'").Scan(&sourcePath); err != nil {
		t.Fatalf("querying source_path: %v", err)
	}
	if !strings.HasPrefix(sourcePath, sourcesDir) {
		t.Errorf("source_path %q should be inside sourcesDir %q", sourcePath, sourcesDir)
	}
}

func TestInstallRun_StaleSource_RendersError(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(sourcesDir, "marki"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	installCfg := install.Config{
		DataBase:   t.TempDir(),
		CaddyURL:   "http://localhost:2019",
		Domain:     "bases.test",
		SourcesDir: sourcesDir,
		ParseURL: func(_ context.Context, _, _ string) (*basefile.Basefile, string, error) {
			return nil, "", &basefile.SourceExistsError{Name: "marki"}
		},
	}
	h, _ := muxFor(t, &mockIncus{}, installCfg)

	rr := post(t, h, "/install/run", "source=https://example.com/marki&subdomain=marki")
	if rr.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "<html") {
		t.Error("expected full page for no-JS stale error")
	}
	if !strings.Contains(body, "marki") {
		t.Errorf("expected service name in error page, got: %s", body)
	}
}

func TestInstallRun_RealConflict_RendersErrorPage(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(sourcesDir, "marki"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	installCfg := install.Config{
		DataBase:   t.TempDir(),
		CaddyURL:   "http://localhost:2019",
		Domain:     "bases.test",
		SourcesDir: sourcesDir,
		ParseURL: func(_ context.Context, _, _ string) (*basefile.Basefile, string, error) {
			return nil, "", &basefile.SourceExistsError{Name: "marki"}
		},
	}
	h, database := muxFor(t, &mockIncus{}, installCfg)

	// Insert a DB row to make it a real conflict (not stale).
	_, err := database.ExecContext(context.Background(),
		`INSERT INTO services (name, subdomain, source_path, image, status) VALUES ('marki', 'marki.bases.test', '/src/marki', 'ubuntu:24.04', 'running')`)
	if err != nil {
		t.Fatalf("insert service: %v", err)
	}

	rr := post(t, h, "/install/run", "source=https://example.com/marki&subdomain=marki")
	body := rr.Body.String()
	if !strings.Contains(body, "<html") {
		t.Error("expected full page for no-JS conflict error")
	}
	if strings.Contains(strings.ToLower(body), "clean up") {
		t.Errorf("expected generic error for real conflict, got stale UI: %s", body)
	}
}

func TestInstallRun_OrphanedContainer_RendersErrorPage(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()

	installCfg := install.Config{
		DataBase:   t.TempDir(),
		Domain:     "bases.test",
		SourcesDir: sourcesDir,
		ParseURL: func(_ context.Context, _, _ string) (*basefile.Basefile, string, error) {
			return nil, "", &basefile.SourceExistsError{Name: "marki"}
		},
	}
	// existsResult=true: StaleCheck sees the container as an orphan (no DB row, container exists).
	h, _ := muxFor(t, &mockIncus{existsResult: true}, installCfg)
	rr := post(t, h, "/install/run", "source=https://git.example.com/marki.git&subdomain=marki")
	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "<html") {
		t.Error("expected full page for no-JS orphan error")
	}
	if !strings.Contains(body, "marki") {
		t.Errorf("expected service name in error page, got: %s", body)
	}
}

func TestInstallCleanup_CleansUpAndReturnsPreview(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(sourcesDir, "marki"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	installCfg := install.Config{
		DataBase:   t.TempDir(),
		CaddyURL:   "http://localhost:2019",
		Domain:     "bases.test",
		SourcesDir: sourcesDir,
		ParseURLPreview: func(_ context.Context, _, _ string) (*basefile.Basefile, error) {
			return &basefile.Basefile{Name: "marki", Image: "ubuntu:24.04", Port: 3000}, nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, installCfg)

	rr := post(t, h, "/install/cleanup", "source=https://example.com/marki&name=marki")
	if rr.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "marki") {
		t.Errorf("expected preview content with service name, got: %s", body)
	}
	if _, err := os.Stat(filepath.Join(sourcesDir, "marki")); !os.IsNotExist(err) {
		t.Error("expected source dir to be removed after cleanup")
	}
}

func TestInstallCleanup_PreviewFailure_RendersError(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	installCfg := install.Config{
		DataBase:   t.TempDir(),
		CaddyURL:   "http://localhost:2019",
		Domain:     "bases.test",
		SourcesDir: sourcesDir,
		ParseURLPreview: func(_ context.Context, _, _ string) (*basefile.Basefile, error) {
			return nil, errCloneFailed
		},
	}
	h, _ := muxFor(t, &mockIncus{}, installCfg)

	rr := post(t, h, "/install/cleanup", "source=https://example.com/marki&name=marki")
	body := rr.Body.String()
	if !strings.Contains(strings.ToLower(body), "error") && !strings.Contains(body, "clone failed") {
		t.Errorf("expected error partial, got: %s", body)
	}
}

func TestInstallCleanup_EmptyName_ReturnsBadRequest(t *testing.T) {
	t.Parallel()
	installCfg := install.Config{
		DataBase:   t.TempDir(),
		CaddyURL:   "http://localhost:2019",
		Domain:     "bases.test",
		SourcesDir: t.TempDir(),
	}
	h, _ := muxFor(t, &mockIncus{}, installCfg)
	rr := post(t, h, "/install/cleanup", "source=https://example.com/svc&name=")
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for empty name, got %d", rr.Code)
	}
}

func TestInstall_PageLayout(t *testing.T) {
	t.Parallel()
	h, _ := muxFor(t, &mockIncus{}, defaultInstallCfg(t))
	rr := get(t, h)
	body := rr.Body.String()
	if !strings.Contains(body, "install-wrap") {
		t.Error("GET /install: missing install-wrap class")
	}
	if !strings.Contains(body, "page-title") {
		t.Error("GET /install: missing page-title class")
	}
	if !strings.Contains(body, "form-hint") {
		t.Error("GET /install: missing form-hint class")
	}
	if !strings.Contains(body, `action="/install/preview"`) {
		t.Error("GET /install: form missing action attribute")
	}
}

func TestInstallPreview_HTMX_ReturnsPartial(t *testing.T) {
	t.Parallel()
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		ParseURLPreview: func(_ context.Context, _, _ string) (*basefile.Basefile, error) {
			return &basefile.Basefile{Name: "wiki", Image: "ubuntu:24.04", Port: 3000}, nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := hxPost(t, h, "/install/preview", "source=https://example.com/wiki")
	body := rr.Body.String()
	if !strings.Contains(body, "preview-card") {
		t.Errorf("HTMX preview: missing preview-card class; body: %s", body)
	}
	if !strings.Contains(body, "wiki") {
		t.Error("HTMX preview: missing service name")
	}
	if strings.Contains(body, "<html") {
		t.Error("HTMX preview: must return partial, not full page")
	}
}

func TestInstallPreview_NoJS_ReturnsFullPage(t *testing.T) {
	t.Parallel()
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		ParseURLPreview: func(_ context.Context, _, _ string) (*basefile.Basefile, error) {
			return &basefile.Basefile{Name: "wiki", Image: "ubuntu:24.04", Port: 3000}, nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := post(t, h, "/install/preview", "source=https://example.com/wiki")
	body := rr.Body.String()
	if !strings.Contains(body, "<html") {
		t.Errorf("expected full HTML page, got partial; body: %s", body)
	}
	if !strings.Contains(body, "preview-card") {
		t.Errorf("expected preview-card in full page; body: %s", body)
	}
}

func TestInstallRun_HTMX_ReturnsProgressPartial(t *testing.T) {
	t.Parallel()
	ready := make(chan struct{})
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		RunFunc: func(_ context.Context, _, _ string, _ install.Config, _ install.Deps, _ func(string)) error {
			<-ready
			return nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := hxPost(t, h, "/install/run", "source=/tmp/wiki&subdomain=wiki&name=wiki")
	body := rr.Body.String()
	if !strings.Contains(body, "install-progress") {
		t.Errorf("expected install-progress partial; body: %s", body)
	}
	if !strings.Contains(body, `hx-trigger="every 1s"`) {
		t.Error("install-progress partial must contain hx-trigger")
	}
	close(ready)
}

func TestInstallRun_NoJS_RedirectsOnSuccess(t *testing.T) {
	t.Parallel()
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		RunFunc: func(_ context.Context, _, _ string, _ install.Config, _ install.Deps, _ func(string)) error {
			return nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	dir := writeTestBasefile(t)
	rr := post(t, h, "/install/run", "source="+dir+"&subdomain=wiki&name=wiki")
	if rr.Code != http.StatusSeeOther {
		t.Errorf("no-JS run success: got %d, want 303", rr.Code)
	}
	if rr.Header().Get("Location") != servicesPath {
		t.Errorf("no-JS run success: Location got %q, want /services", rr.Header().Get("Location"))
	}
}

func TestInstallRun_NoJS_ErrorRendersInstallPage(t *testing.T) {
	t.Parallel()
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		RunFunc: func(_ context.Context, _, _ string, _ install.Config, _ install.Deps, _ func(string)) error {
			return errInstallExploded
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := post(t, h, "/install/run", "source=/tmp/wiki&subdomain=wiki&name=wiki")
	body := rr.Body.String()
	if !strings.Contains(body, "<html") {
		t.Error("no-JS error: must return full page")
	}
	if !strings.Contains(body, "Something went wrong") {
		t.Errorf("no-JS error: missing generic error message; body: %s", body)
	}
	if strings.Contains(body, "install exploded") {
		t.Errorf("no-JS error: raw error chain leaked into body: %s", body)
	}
}

func TestInstallRun_NoJS_ErrorShowsProgress(t *testing.T) {
	t.Parallel()
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		RunFunc: func(_ context.Context, _, _ string, _ install.Config, _ install.Deps, progress func(string)) error {
			progress(`Creating container "wiki" from ubuntu:24.04...`)
			progress("Running install task...")
			return errContainerCreationFailed
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	req := httptest.NewRequestWithContext(t.Context(), "POST", "/install/run", strings.NewReader("source=/tmp/wiki&subdomain=wiki&name=wiki"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	body := rr.Body.String()
	if !strings.Contains(body, "log-line--error") {
		t.Errorf("no-JS error: missing log-line--error; body: %s", body)
	}
	if !strings.Contains(body, "Something went wrong") {
		t.Errorf("no-JS error: missing generic error message; body: %s", body)
	}
	if strings.Contains(body, "container creation failed") {
		t.Errorf("no-JS error: raw error chain leaked into body: %s", body)
	}
	if !strings.Contains(body, "Start over") {
		t.Errorf("no-JS error: missing 'Start over' link; body: %s", body)
	}
}

func TestInstallProgress_Running_ReturnsLogLines(t *testing.T) {
	t.Parallel()
	ready := make(chan struct{})
	logged := make(chan struct{})
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		RunFunc: func(_ context.Context, _, _ string, _ install.Config, _ install.Deps, progress func(string)) error {
			progress(`Creating container "wiki" from ubuntu:24.04...`)
			close(logged)
			<-ready
			return nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := hxPost(t, h, "/install/run", "source=/tmp/wiki&subdomain=wiki&name=wiki")
	id := installIDFromBody(t, rr.Body.String())
	<-logged
	prr := hxGet(t, h, "/install/progress/"+id)
	body := prr.Body.String()
	if !strings.Contains(body, "Create container") {
		t.Errorf("progress while running: missing log line; body: %s", body)
	}
	if !strings.Contains(body, `hx-trigger="every 1s"`) {
		t.Error("progress while running: must keep polling trigger")
	}
	close(ready)
}

func TestInstallProgress_Success_SetsHXRedirect(t *testing.T) {
	t.Parallel()
	done := make(chan struct{})
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		RunFunc: func(_ context.Context, _, _ string, _ install.Config, _ install.Deps, _ func(string)) error {
			close(done)
			return nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := hxPost(t, h, "/install/run", "source=/tmp/wiki&subdomain=wiki&name=wiki")
	id := installIDFromBody(t, rr.Body.String())
	<-done
	var prr *httptest.ResponseRecorder
	for range 10 {
		prr = hxGet(t, h, "/install/progress/"+id)
		if prr.Header().Get("HX-Redirect") != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if prr.Header().Get("HX-Redirect") != servicesPath {
		t.Errorf("progress success: HX-Redirect got %q, want /services", prr.Header().Get("HX-Redirect"))
	}
}

func TestInstallProgress_Failure_ReturnsErrorInline(t *testing.T) {
	t.Parallel()
	done := make(chan struct{})
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		RunFunc: func(_ context.Context, _, _ string, _ install.Config, _ install.Deps, progress func(string)) error {
			progress(`Creating container "wiki" from ubuntu:24.04...`)
			close(done)
			return errContainerCreationFailed
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := hxPost(t, h, "/install/run", "source=/tmp/wiki&subdomain=wiki&name=wiki")
	id := installIDFromBody(t, rr.Body.String())
	<-done
	var prr *httptest.ResponseRecorder
	for range 10 {
		prr = hxGet(t, h, "/install/progress/"+id)
		if strings.Contains(prr.Body.String(), "log-line--error") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	body := prr.Body.String()
	if !strings.Contains(body, "log-line--error") {
		t.Errorf("progress failure: missing log-line--error class; body: %s", body)
	}
	if !strings.Contains(body, "Something went wrong") {
		t.Errorf("progress failure: missing generic error message; body: %s", body)
	}
	if strings.Contains(body, "container creation failed") {
		t.Errorf("progress failure: raw error chain leaked into body: %s", body)
	}
	if strings.Contains(body, `hx-trigger`) {
		t.Error("progress failure: must not contain hx-trigger (polling should stop)")
	}
	if !strings.Contains(body, "Start over") {
		t.Errorf("progress failure: missing 'Start over' link; body: %s", body)
	}
	if prr.Header().Get("HX-Retarget") != "" {
		t.Errorf("should not set HX-Retarget; got %q", prr.Header().Get("HX-Retarget"))
	}
}

func TestInstallProgress_Failure_BeforeAnyStep(t *testing.T) {
	t.Parallel()
	done := make(chan struct{})
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		RunFunc: func(_ context.Context, _, _ string, _ install.Config, _ install.Deps, _ func(string)) error {
			close(done)
			return errContainerCreationFailed
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := hxPost(t, h, "/install/run", "source=/tmp/wiki&subdomain=wiki&name=wiki")
	id := installIDFromBody(t, rr.Body.String())
	<-done
	var prr *httptest.ResponseRecorder
	for range 10 {
		prr = hxGet(t, h, "/install/progress/"+id)
		if strings.Contains(prr.Body.String(), "log-line--error") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	body := prr.Body.String()
	if !strings.Contains(body, "log-line--error") {
		t.Errorf("pre-step failure: missing log-line--error; body: %s", body)
	}
	if !strings.Contains(body, "Pre-flight checks") {
		t.Errorf("pre-step failure: expected failure on the pre-flight line; body: %s", body)
	}
	if !strings.Contains(body, "Something went wrong") {
		t.Errorf("pre-step failure: missing generic error message; body: %s", body)
	}
}

func TestInstallProgress_UnknownID_Returns404(t *testing.T) {
	t.Parallel()
	h, _ := muxFor(t, &mockIncus{}, defaultInstallCfg(t))
	rr := hxGet(t, h, "/install/progress/doesnotexist")
	if rr.Code != http.StatusNotFound {
		t.Errorf("unknown ID: got %d, want 404", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "not found") {
		t.Errorf("unknown ID: missing 'not found' message; body: %s", rr.Body.String())
	}
}

func TestInstallProgress_AllStepsShownUpfront(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		RunFunc: func(_ context.Context, _, _ string, _ install.Config, _ install.Deps, _ func(string)) error {
			close(started)
			time.Sleep(5 * time.Second)
			return nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := hxPost(t, h, "/install/run", "source=/tmp/wiki&subdomain=wiki&name=wiki")
	id := installIDFromBody(t, rr.Body.String())
	<-started
	rr = hxGet(t, h, "/install/progress/"+id)
	body := rr.Body.String()
	if !strings.Contains(body, "Create container") {
		t.Errorf("expected 'Create container' step upfront; body: %s", body)
	}
	if !strings.Contains(body, "Run install task") {
		t.Errorf("expected 'Run install task' step upfront; body: %s", body)
	}
	if !strings.Contains(body, "log-line--pending") {
		t.Errorf("expected pending steps; body: %s", body)
	}
}

func TestInstallProgress_CompletedStepsShowDone(t *testing.T) {
	t.Parallel()
	progressed := make(chan struct{})
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		RunFunc: func(_ context.Context, _, _ string, _ install.Config, _ install.Deps, progress func(string)) error {
			progress(`Creating container "wiki" from ubuntu:24.04...`)
			progress("Injecting BASE_URL...")
			close(progressed)
			time.Sleep(5 * time.Second)
			return nil
		},
	}
	h, _ := muxFor(t, &mockIncus{}, cfg)
	rr := hxPost(t, h, "/install/run", "source=/tmp/wiki&subdomain=wiki&name=wiki")
	id := installIDFromBody(t, rr.Body.String())
	<-progressed
	rr = hxGet(t, h, "/install/progress/"+id)
	body := rr.Body.String()
	if !strings.Contains(body, "log-line--done") {
		t.Errorf("expected done step; body: %s", body)
	}
	if !strings.Contains(body, "log-line--active") {
		t.Errorf("expected active step; body: %s", body)
	}
	if !strings.Contains(body, "\u2713") {
		t.Errorf("expected at least one completed step (check prefix); body: %s", body)
	}
	if !strings.Contains(body, "\u203a") {
		t.Errorf("expected at least one active step (arrow prefix); body: %s", body)
	}
}

func TestInstallCancel_ValidID_CallsCancelAndRedirects(t *testing.T) {
	t.Parallel()
	inst, _ := newTestInstallerWithDB(t, &mockIncus{}, defaultInstallCfg(t))

	cancelled := false
	inst.InjectProgress("test-id", func() { cancelled = true })

	mux := http.NewServeMux()
	// Re-register by creating a fresh installer that shares the same mux.
	// Instead, we test via the mux that Register attached to.
	// We need access to the mux. Let's use a different approach:
	// Create a fresh setup.
	cfg := defaultInstallCfg(t)
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	deps := web.Deps{
		DB:         database,
		Config:     &config.Config{Listen: ":8080", Domain: "bases.test"},
		Mux:        mux,
		Incus:      &mockIncus{},
		Caddy:      &mockCaddy{},
		InstallCfg: cfg,
	}
	inst2 := installer.Register(deps)
	t.Cleanup(func() { inst2.Close() })

	cancelled = false
	inst2.InjectProgress("test-id", func() { cancelled = true })

	req := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/install/test-id", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303", rr.Code)
	}
	if rr.Header().Get("Location") != "/services" {
		t.Errorf("Location: got %q, want /services", rr.Header().Get("Location"))
	}
	if !cancelled {
		t.Error("expected cancel func to be called")
	}
}

func TestInstallCancel_NoJSPath_ValidID(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	cfg := defaultInstallCfg(t)
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	deps := web.Deps{
		DB:         database,
		Config:     &config.Config{Listen: ":8080", Domain: "bases.test"},
		Mux:        mux,
		Incus:      &mockIncus{},
		Caddy:      &mockCaddy{},
		InstallCfg: cfg,
	}
	inst := installer.Register(deps)
	t.Cleanup(func() { inst.Close() })

	cancelled := false
	inst.InjectProgress("test-id2", func() { cancelled = true })

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/install/test-id2/cancel", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Errorf("status: got %d, want 303", rr.Code)
	}
	if !cancelled {
		t.Error("expected cancel func to be called")
	}
}

func TestInstallCancel_UnknownID_Returns404(t *testing.T) {
	t.Parallel()
	h, _ := muxFor(t, &mockIncus{}, defaultInstallCfg(t))

	req := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/install/no-such-id", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", rr.Code)
	}
}
