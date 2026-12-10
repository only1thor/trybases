package install_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bases/internal/authstore"
	"bases/internal/basefile"
	"bases/internal/db"
	"bases/internal/install"
	"bases/internal/lifecycle"
)

const testIssuer = "https://auth.bases.fismen.no"

var errCreateFailed = errors.New("create failed")
var errStartFailed = errors.New("start failed")
var errWaitIPTimeout = errors.New("timeout")
var errCaddyFailed = errors.New("caddy error")
var errDestroyFailed = errors.New("instance not found")
var errAddDiskFailed = errors.New("disk device error")
var errIncusUnavailable = errors.New("incus unavailable")

// --- mocks ---

type mockIncus struct {
	calls        []string
	createErr    error
	setEnvErr    error
	addDiskErr   error
	addDiskCalls []string
	setEnvMaps   []map[string]string
	startErr     error
	waitIPErr    error
	waitIPAddr   string
	execErr      error
	execExit     int
	execExits    []int         // per-call exit codes; pops from front, falls back to execExit
	blockExec    chan struct{} // if non-nil, Exec blocks until closed or ctx cancelled
	stopErr      error
	destroyErr   error
	existsResult bool
	existsErr    error
	setIDMapErr  error
}

func (m *mockIncus) record(call string) { m.calls = append(m.calls, call) }

func (m *mockIncus) Create(_ context.Context, name, image string) error {
	m.record(fmt.Sprintf("Create(%s,%s)", name, image))
	return m.createErr
}
func (m *mockIncus) SetEnv(_ context.Context, name string, env map[string]string) error {
	m.record(fmt.Sprintf("SetEnv(%s)", name))
	m.setEnvMaps = append(m.setEnvMaps, env)
	return m.setEnvErr
}
func (m *mockIncus) AddDisk(_ context.Context, name, diskName, source, target string) error {
	m.record(fmt.Sprintf("AddDisk(%s,%s,%s,%s)", name, diskName, source, target))
	m.addDiskCalls = append(m.addDiskCalls, fmt.Sprintf("%s|%s|%s|%s", name, diskName, source, target))
	return m.addDiskErr
}
func (m *mockIncus) Start(_ context.Context, name string) error {
	m.record(fmt.Sprintf("Start(%s)", name))
	return m.startErr
}
func (m *mockIncus) WaitForIP(_ context.Context, name string, _ time.Duration) (string, error) {
	m.record(fmt.Sprintf("WaitForIP(%s)", name))
	if m.waitIPErr != nil {
		return "", m.waitIPErr
	}
	addr := m.waitIPAddr
	if addr == "" {
		addr = "10.0.0.5"
	}
	return addr, nil
}
func (m *mockIncus) Exec(ctx context.Context, name string, command []string) (string, string, int, error) {
	m.record(fmt.Sprintf("Exec(%s,%s)", name, strings.Join(command, " ")))
	if m.blockExec != nil {
		select {
		case <-ctx.Done():
			return "", "", 0, ctx.Err()
		case <-m.blockExec:
		}
	}
	exit := m.execExit
	if len(m.execExits) > 0 {
		exit = m.execExits[0]
		m.execExits = m.execExits[1:]
	}
	return "", "", exit, m.execErr
}
func (m *mockIncus) Stop(_ context.Context, name string, force bool) error {
	m.record(fmt.Sprintf("Stop(%s)", name))
	return m.stopErr
}
func (m *mockIncus) Destroy(_ context.Context, name string) error {
	m.record(fmt.Sprintf("Destroy(%s)", name))
	return m.destroyErr
}
func (m *mockIncus) Exists(_ context.Context, name string) (bool, error) {
	m.record(fmt.Sprintf("Exists(%s)", name))
	return m.existsResult, m.existsErr
}
func (m *mockIncus) ReadFile(name, path string) ([]byte, error)          { return nil, nil }
func (m *mockIncus) GetContainerEnv(_ context.Context, name string) (map[string]string, error) {
	return map[string]string{}, nil
}
func (m *mockIncus) GetIP(_ context.Context, name string) (string, error) { return "10.0.0.5", nil }
func (m *mockIncus) SetIDMap(_ context.Context, name string, uid, gid int) error {
	m.record(fmt.Sprintf("SetIDMap(%s,%d,%d)", name, uid, gid))
	return m.setIDMapErr
}
func (m *mockIncus) called(prefix string) bool {
	for _, c := range m.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

type mockCaddy struct {
	calls       []string
	addRouteErr error
	removeErr   error
}

func (m *mockCaddy) AddRoute(_ context.Context, name, subdomain, target string) error {
	m.calls = append(m.calls, fmt.Sprintf("AddRoute(%s,%s,%s)", name, subdomain, target))
	return m.addRouteErr
}
func (m *mockCaddy) RemoveRoute(_ context.Context, name string) error {
	m.calls = append(m.calls, fmt.Sprintf("RemoveRoute(%s)", name))
	return m.removeErr
}
func (m *mockCaddy) RegisterMgmtRoute(_ context.Context, domain, listenPort string) error { return nil }
func (m *mockCaddy) called(prefix string) bool {
	for _, c := range m.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// --- helpers ---

func testBF(t *testing.T, opts ...func(*basefile.Basefile)) *basefile.Basefile {
	t.Helper()
	bf := &basefile.Basefile{
		Name:  "svc",
		Image: "ubuntu:24.04",
		Port:  8080,
		Env:   map[string]string{"FOO": "bar"},
		Setup: basefile.SetupConfig{
			BaseURL: "BASE_URL", // must set explicitly — bypasses UnmarshalYAML/applyDefaults
			Data:    []basefile.DataEntry{{Name: "data", Path: "/data/data"}},
		},
		Tasks: basefile.TaskList{
			{Key: "install", Commands: []string{"echo hi"}},
			{Key: "start", Commands: []string{"svc --port 8080"}},
		},
	}
	for _, o := range opts {
		o(bf)
	}
	return bf
}

func testDeps(t *testing.T, incus *mockIncus, caddy *mockCaddy) (install.Deps, func()) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	return install.Deps{
		Incus: incus,
		Caddy: caddy,
		DB:    database,
	}, func() { _ = database.Close() }
}

func testCfg(base string, bf *basefile.Basefile) install.Config {
	return install.Config{
		DataBase: base,
		CaddyURL: "http://localhost:2019",
		Domain:   "bases.fismen.no",
		ParseLocalPath: func(string) (*basefile.Basefile, error) {
			return bf, nil
		},
		ChownFn: func(string, int, int) error { return nil },
	}
}

func noop(_ string) {}

// --- tests ---

func TestInstall_HappyPath(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	base := t.TempDir()
	bf := testBF(t)
	err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		testCfg(base, bf), deps, noop)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Verify call sequence.
	// Order: Create → SetEnv → AddDisk → Start → WaitForIP → install Exec → Caddy → start Exec
	wantPrefix := []string{"Create", "SetEnv", "AddDisk(svc,svc-data,", "Start", "WaitForIP", "Exec(svc,sh -c echo hi", "Exec(svc,sh -c nohup sh -c 'svc --port 8080'"}
	for _, p := range wantPrefix {
		if !incus.called(p) {
			t.Errorf("expected incus call with prefix %q; calls: %v", p, incus.calls)
		}
	}
	if !caddy.called("AddRoute") {
		t.Errorf("expected caddy AddRoute call; calls: %v", caddy.calls)
	}

	// Verify DB row.
	var status string
	err = deps.DB.QueryRow("SELECT status FROM services WHERE name='svc'").Scan(&status)
	if err != nil {
		t.Fatalf("select services: %v", err)
	}
	if status != "running" {
		t.Errorf("status: got %q, want %q", status, "running")
	}
}

func TestInstall_NoInstallTask(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t, func(b *basefile.Basefile) {
		b.Tasks = basefile.TaskList{{Key: "start", Commands: []string{"svc --port 8080"}}}
	})
	if err := install.Run(context.Background(), "/src", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop); err != nil {
		t.Fatalf("Run: %v", err)
	}

	execCount := 0
	for _, c := range incus.calls {
		if strings.HasPrefix(c, "Exec") {
			execCount++
		}
	}
	if execCount != 1 {
		t.Errorf("Exec call count: got %d, want 1 (start only)", execCount)
	}
}

func TestInstall_NoStartTask(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t, func(b *basefile.Basefile) {
		b.Tasks = basefile.TaskList{{Key: "install", Commands: []string{"echo hi"}}}
	})
	if err := install.Run(context.Background(), "/src", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop); err != nil {
		t.Fatalf("Run: %v", err)
	}

	execCount := 0
	for _, c := range incus.calls {
		if strings.HasPrefix(c, "Exec") {
			execCount++
		}
	}
	if execCount != 1 {
		t.Errorf("Exec call count: got %d, want 1 (install only)", execCount)
	}

	var status string
	_ = deps.DB.QueryRow("SELECT status FROM services WHERE name='svc'").Scan(&status)
	if status != "installed" {
		t.Errorf("status: got %q, want %q", status, "installed")
	}
}

func TestInstall_CreateFails(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{createErr: errCreateFailed}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t)
	err := install.Run(context.Background(), "/src", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if incus.called("Start") || caddy.called("AddRoute") || incus.called("Exec") {
		t.Errorf("unexpected calls after Create failure: incus=%v caddy=%v", incus.calls, caddy.calls)
	}
	if incus.called("Destroy") {
		t.Errorf("Destroy should not be called when Create failed")
	}

	var count int
	_ = deps.DB.QueryRow("SELECT COUNT(*) FROM services").Scan(&count)
	if count != 0 {
		t.Errorf("expected no DB row, got %d", count)
	}
}

func TestInstall_StartFails(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{startErr: errStartFailed}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t)
	err := install.Run(context.Background(), "/src", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if caddy.called("AddRoute") {
		t.Errorf("AddRoute should not be called after Start failure")
	}
	if !incus.called("Stop") || !incus.called("Destroy") {
		t.Errorf("expected rollback (Stop+Destroy): calls=%v", incus.calls)
	}
}

func TestInstall_WaitForIPFails(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{waitIPErr: errWaitIPTimeout}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t)
	err := install.Run(context.Background(), "/src", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if caddy.called("AddRoute") {
		t.Errorf("AddRoute should not be called after WaitForIP failure")
	}
	if !incus.called("Stop") || !incus.called("Destroy") {
		t.Errorf("expected rollback: calls=%v", incus.calls)
	}
}

func TestInstall_CaddyFails(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{addRouteErr: errCaddyFailed}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t)
	err := install.Run(context.Background(), "/src", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	// Install task runs before Caddy; it should have been called.
	if !incus.called("Exec") {
		t.Errorf("expected install Exec to be called before AddRoute: calls=%v", incus.calls)
	}
	// Start task must NOT have run (Caddy failed before it).
	startCalls := 0
	for _, c := range incus.calls {
		if strings.HasPrefix(c, "Exec") {
			startCalls++
		}
	}
	if startCalls > 1 {
		t.Errorf("start task Exec should not be called after AddRoute failure")
	}
	// Rollback: container stopped and destroyed; Caddy not added so no RemoveRoute.
	if !incus.called("Stop") || !incus.called("Destroy") {
		t.Errorf("expected rollback Stop+Destroy: incus=%v", incus.calls)
	}
}

func TestInstall_InstallTaskFails(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{execExit: 1}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t)
	err := install.Run(context.Background(), "/src", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	// Only install task ran, not start task.
	execCount := 0
	for _, c := range incus.calls {
		if strings.HasPrefix(c, "Exec") {
			execCount++
		}
	}
	if execCount != 1 {
		t.Errorf("Exec call count: got %d, want 1 (install only before failure)", execCount)
	}
	// Caddy was never added (install task failed before AddRoute), so no RemoveRoute.
	if caddy.called("RemoveRoute") {
		t.Errorf("RemoveRoute should not be called when Caddy route was never added")
	}
	if !incus.called("Stop") || !incus.called("Destroy") {
		t.Errorf("expected rollback Stop+Destroy: incus=%v", incus.calls)
	}
}

func TestInstall_StartTaskFails(t *testing.T) {
	t.Parallel()
	// First Exec (install task) succeeds, second Exec (start task) fails.
	incus := &mockIncus{execExits: []int{0, 1}}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t)
	err := install.Run(context.Background(), "/src", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, install.ErrStartTaskFailed) {
		t.Errorf("expected ErrStartTaskFailed, got: %v", err)
	}
	// Both install and start Exec calls should have been made.
	execCount := 0
	for _, c := range incus.calls {
		if strings.HasPrefix(c, "Exec") {
			execCount++
		}
	}
	if execCount != 2 {
		t.Errorf("Exec call count: got %d, want 2 (install + start)", execCount)
	}
	// Rollback should have cleaned up Caddy route (it was added before start task).
	if !caddy.called("RemoveRoute") {
		t.Errorf("expected rollback RemoveRoute: caddy=%v", caddy.calls)
	}
	if !incus.called("Stop") || !incus.called("Destroy") {
		t.Errorf("expected rollback Stop+Destroy: incus=%v", incus.calls)
	}
}

func TestInstall_SubdomainConflict(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	// Pre-insert conflicting subdomain.
	_, err := deps.DB.Exec(`INSERT INTO services (name, subdomain, source_path, image, status)
		VALUES ('other', 'svc.bases.fismen.no', '/other', 'ubuntu:24.04', 'running')`)
	if err != nil {
		t.Fatalf("pre-insert: %v", err)
	}

	bf := testBF(t)
	err = install.Run(context.Background(), "/src", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop)
	if err == nil {
		t.Fatal("expected error for subdomain conflict, got nil")
	}
	if len(incus.calls) != 0 || len(caddy.calls) != 0 {
		t.Errorf("expected no adapter calls before uniqueness check: incus=%v caddy=%v", incus.calls, caddy.calls)
	}
}

func TestInstall_ProgressCalled(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	var msgs []string
	progress := func(s string) { msgs = append(msgs, s) }
	bf := testBF(t)
	if err := install.Run(context.Background(), "/src", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, progress); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(msgs) < 5 {
		t.Errorf("expected at least 5 progress messages, got %d: %v", len(msgs), msgs)
	}
}

// TestInstall_AuthOIDC_CreatesOIDCClientRow verifies that installing a service
// with auth: oidc inserts a row into oidc_clients and does not call any Pocket ID API.
func TestInstall_AuthOIDC_CreatesOIDCClientRow(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}

	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	oidcClients := authstore.NewOIDCClientStore(database)
	deps := install.Deps{
		Incus:       incus,
		Caddy:       caddy,
		DB:          database,
		OIDCClients: oidcClients,
	}
	bf := testBF(t, func(b *basefile.Basefile) {
		b.Name = "svc"
		b.Setup.Auth = basefile.AuthConfig{
			Type:         "oidc",
			CallbackPath: "/auth/callback",
			Env: basefile.OIDCEnvNames{ //nolint:gosec // test: env var name strings are not credentials
				Issuer:       "OIDC_ISSUER",
				ClientID:     "OIDC_CLIENT_ID",
				ClientSecret: "OIDC_CLIENT_SECRET",
				CallbackURL:  "OIDC_CALLBACK_URL",
			},
		}
	})
	cfg := testCfg(t.TempDir(), bf)
	cfg.Issuer = testIssuer
	if err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		cfg, deps, noop); err != nil {
		t.Fatalf("Run: %v", err)
	}

	client, err := oidcClients.GetByServiceName(context.Background(), "svc")
	if err != nil {
		t.Fatalf("GetByServiceName: %v", err)
	}
	if client.ClientID == "" {
		t.Error("expected non-empty ClientID in oidc_clients row")
	}
	if client.ClientSecret == "" {
		t.Error("expected non-empty ClientSecret in oidc_clients row")
	}
	if client.RedirectURI != "https://svc.bases.fismen.no/auth/callback" {
		t.Errorf("RedirectURI = %q, want %q", client.RedirectURI, "https://svc.bases.fismen.no/auth/callback")
	}
}

// TestInstall_NoOIDC_NoClientRow verifies that installing a service without
// auth: oidc does not insert a row into oidc_clients.
func TestInstall_NoOIDC_NoClientRow(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}

	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	oidcClients := authstore.NewOIDCClientStore(database)
	deps := install.Deps{
		Incus:       incus,
		Caddy:       caddy,
		DB:          database,
		OIDCClients: oidcClients,
	}
	bf := testBF(t) // no Auth field set
	if err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop); err != nil {
		t.Fatalf("Run: %v", err)
	}

	_, err = oidcClients.GetByServiceName(context.Background(), "svc")
	if err == nil {
		t.Error("expected ErrOIDCClientNotFound for non-oidc service, got nil")
	}
}

func TestStaleCheck_StaleWhenDirExistsNoDBRow(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(sourcesDir, "svc"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	stale, err := install.StaleCheck(context.Background(), "svc", sourcesDir, database, &mockIncus{})
	if err != nil {
		t.Fatalf("StaleCheck: %v", err)
	}
	if !stale {
		t.Error("expected stale=true when dir exists and no DB row")
	}
}

func TestStaleCheck_NotStaleWhenDBRowExists(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(sourcesDir, "svc"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()
	_, err = database.ExecContext(context.Background(),
		`INSERT INTO services (name, subdomain, source_path, image, status) VALUES ('svc', 'svc.bases.test', '/src/svc', 'ubuntu:24.04', 'running')`)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}

	stale, err := install.StaleCheck(context.Background(), "svc", sourcesDir, database, &mockIncus{})
	if err != nil {
		t.Fatalf("StaleCheck: %v", err)
	}
	if stale {
		t.Error("expected stale=false when DB row exists")
	}
}

func TestStaleCheck_NotStaleWhenDirAbsent(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	stale, err := install.StaleCheck(context.Background(), "svc", sourcesDir, database, &mockIncus{})
	if err != nil {
		t.Fatalf("StaleCheck: %v", err)
	}
	if stale {
		t.Error("expected stale=false when dir does not exist")
	}
}

func TestStaleCheck_StaleWhenContainerExistsNoDBRow(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	// No source directory — only an orphaned container.
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	incus := &mockIncus{existsResult: true}
	stale, err := install.StaleCheck(context.Background(), "svc", sourcesDir, database, incus)
	if err != nil {
		t.Fatalf("StaleCheck: %v", err)
	}
	if !stale {
		t.Error("expected stale=true when container exists and no DB row")
	}
}

func TestCleanupStale_ContainerExists_DestroysContainer(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	svcDir := filepath.Join(sourcesDir, "svc")
	if err := os.Mkdir(svcDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	incus := &mockIncus{existsResult: true}
	if err := install.CleanupStale(context.Background(), "svc", sourcesDir, incus); err != nil {
		t.Fatalf("CleanupStale: %v", err)
	}
	if _, statErr := os.Stat(svcDir); !os.IsNotExist(statErr) {
		t.Error("expected source dir to be removed")
	}
	if !incus.called("Destroy") {
		t.Errorf("expected Destroy to be called; calls: %v", incus.calls)
	}
}

func TestCleanupStale_ContainerExists_DestroyFails_ReturnsError(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(sourcesDir, "svc"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	incus := &mockIncus{existsResult: true, destroyErr: errDestroyFailed}
	err := install.CleanupStale(context.Background(), "svc", sourcesDir, incus)
	if err == nil {
		t.Fatal("expected error when Destroy fails for existing container, got nil")
	}
	if !errors.Is(err, errDestroyFailed) {
		t.Errorf("expected errDestroyFailed in error chain, got: %v", err)
	}
}

func TestCleanupStale_ContainerAbsent_Succeeds(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	svcDir := filepath.Join(sourcesDir, "svc")
	if err := os.Mkdir(svcDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// existsResult=false (default) — container does not exist.
	incus := &mockIncus{}
	if err := install.CleanupStale(context.Background(), "svc", sourcesDir, incus); err != nil {
		t.Fatalf("CleanupStale: %v", err)
	}
	if _, statErr := os.Stat(svcDir); !os.IsNotExist(statErr) {
		t.Error("expected source dir to be removed")
	}
	if incus.called("Destroy") {
		t.Errorf("Destroy should not be called when container does not exist; calls: %v", incus.calls)
	}
}

func TestInstall_PreflightDetectsOrphanedContainer(t *testing.T) {
	t.Parallel()
	// Container already exists in Incus (existsResult=true) but no DB row.
	incus := &mockIncus{existsResult: true}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t)
	err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop)
	if err == nil {
		t.Fatal("expected error for orphaned container, got nil")
	}
	var sErr *basefile.SourceExistsError
	if !errors.As(err, &sErr) {
		t.Errorf("expected *basefile.SourceExistsError, got %T: %v", err, err)
	}
	// Verify Create was never called — the pre-flight check fired first.
	if incus.called("Create") {
		t.Errorf("Create should not be called when pre-flight detects stale state; calls: %v", incus.calls)
	}
}

func TestInstall_AddDiskCalledForDataEntries(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	base := t.TempDir()
	bf := testBF(t, func(b *basefile.Basefile) {
		b.Setup.Data = []basefile.DataEntry{
			{Name: "db", Path: "/data/db"},
			{Name: "uploads", Path: "/srv/uploads"},
		}
	})
	if err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		testCfg(base, bf), deps, noop); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(incus.addDiskCalls) != 2 {
		t.Fatalf("expected 2 AddDisk calls, got %d: %v", len(incus.addDiskCalls), incus.addDiskCalls)
	}
	wantFirst := fmt.Sprintf("svc|svc-db|%s|/data/db", filepath.Join(base, "svc", "db"))
	if incus.addDiskCalls[0] != wantFirst {
		t.Errorf("AddDisk[0]: got %q, want %q", incus.addDiskCalls[0], wantFirst)
	}
	wantSecond := fmt.Sprintf("svc|svc-uploads|%s|/srv/uploads", filepath.Join(base, "svc", "uploads"))
	if incus.addDiskCalls[1] != wantSecond {
		t.Errorf("AddDisk[1]: got %q, want %q", incus.addDiskCalls[1], wantSecond)
	}
}

func TestInstall_BaseURLAlwaysInjected(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t, func(b *basefile.Basefile) {
		b.Setup.Data = nil
	})
	if err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop); err != nil {
		t.Fatalf("Run: %v", err)
	}

	found := false
	for _, env := range incus.setEnvMaps {
		if v, ok := env["BASE_URL"]; ok {
			if v != "https://svc.bases.fismen.no" {
				t.Errorf("BASE_URL: got %q, want %q", v, "https://svc.bases.fismen.no")
			}
			found = true
		}
	}
	if !found {
		t.Errorf("BASE_URL was never injected via SetEnv; setEnvMaps: %v", incus.setEnvMaps)
	}
}

func TestInstall_OIDCCredsInjectedBeforeStart(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()
	oidcClients := authstore.NewOIDCClientStore(database)
	deps := install.Deps{
		Incus:       incus,
		Caddy:       caddy,
		DB:          database,
		OIDCClients: oidcClients,
	}

	bf := testBF(t, func(b *basefile.Basefile) {
		b.Setup.Auth = basefile.AuthConfig{
			Type:         "oidc",
			CallbackPath: "/auth/callback",
			Env: basefile.OIDCEnvNames{ //nolint:gosec // test: env var name strings are not credentials
				Issuer:       "OIDC_ISSUER",
				ClientID:     "OIDC_CLIENT_ID",
				ClientSecret: "OIDC_CLIENT_SECRET",
				CallbackURL:  "OIDC_CALLBACK_URL",
			},
		}
		b.Setup.Data = nil
	})
	cfg := testCfg(t.TempDir(), bf)
	cfg.Issuer = testIssuer

	if err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		cfg, deps, noop); err != nil {
		t.Fatalf("Run: %v", err)
	}

	var oidcEnv map[string]string
	for _, env := range incus.setEnvMaps {
		if _, ok := env["OIDC_ISSUER"]; ok {
			oidcEnv = env
			break
		}
	}
	if oidcEnv == nil {
		t.Fatalf("no SetEnv call with OIDC_ISSUER found; calls: %v", incus.setEnvMaps)
	}
	if oidcEnv["OIDC_ISSUER"] != testIssuer {
		t.Errorf("OIDC_ISSUER: got %q, want %q", oidcEnv["OIDC_ISSUER"], testIssuer)
	}
	if oidcEnv["OIDC_CALLBACK_URL"] != "https://svc.bases.fismen.no/auth/callback" {
		t.Errorf("OIDC_CALLBACK_URL: got %q, want %q", oidcEnv["OIDC_CALLBACK_URL"], "https://svc.bases.fismen.no/auth/callback")
	}
	if oidcEnv["OIDC_CLIENT_ID"] == "" {
		t.Error("OIDC_CLIENT_ID should be non-empty")
	}
	if oidcEnv["OIDC_CLIENT_SECRET"] == "" {
		t.Error("OIDC_CLIENT_SECRET should be non-empty")
	}

	setEnvBeforeStart := 0
	startSeen := false
	for _, call := range incus.calls {
		if strings.HasPrefix(call, "Start") {
			startSeen = true
			break
		}
		if strings.HasPrefix(call, "SetEnv") {
			setEnvBeforeStart++
		}
	}
	if !startSeen {
		t.Error("Start was never called")
	}
	if setEnvBeforeStart < 2 {
		t.Errorf("expected at least 2 SetEnv calls before Start (BASE_URL + OIDC), got %d; calls: %v", setEnvBeforeStart, incus.calls)
	}
}

func TestInstall_ErrNoIssuerWhenOIDCAndNoIssuer(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t, func(b *basefile.Basefile) {
		b.Setup.Auth = basefile.AuthConfig{
			Type:         "oidc",
			CallbackPath: "/auth/callback",
			Env: basefile.OIDCEnvNames{ //nolint:gosec // test: env var name strings are not credentials
				Issuer: "OIDC_ISSUER", ClientID: "OIDC_CLIENT_ID",
				ClientSecret: "OIDC_CLIENT_SECRET", CallbackURL: "OIDC_CALLBACK_URL",
			},
		}
		b.Setup.Data = nil
	})
	cfg := testCfg(t.TempDir(), bf)
	// cfg.Issuer is "" — no issuer configured.

	err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		cfg, deps, noop)
	if !errors.Is(err, install.ErrNoIssuer) {
		t.Errorf("expected ErrNoIssuer, got: %v", err)
	}
	if incus.called("Create") {
		t.Error("Create should not be called when ErrNoIssuer")
	}
}

func TestInstall_AddDiskFails_RollsBack(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{addDiskErr: errAddDiskFailed}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	base := t.TempDir()
	bf := testBF(t, func(b *basefile.Basefile) {
		b.Setup.Data = []basefile.DataEntry{{Name: "db", Path: "/data/db"}}
	})
	err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		testCfg(base, bf), deps, noop)
	if err == nil {
		t.Fatal("expected error from AddDisk failure, got nil")
	}
	// Container must have been stopped and destroyed on rollback.
	if !incus.called("Stop") {
		t.Error("Stop should be called on rollback")
	}
	if !incus.called("Destroy") {
		t.Error("Destroy should be called on rollback")
	}
	// Caddy should not have been touched.
	if caddy.called("AddRoute") {
		t.Error("AddRoute should not be called when AddDisk fails")
	}
}

// TestInstallRun_ContextCancelled_TriggersRollback verifies that cancelling the
// context while Exec is blocking causes the install to roll back.
func TestInstallRun_ContextCancelled_TriggersRollback(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	incusMock := &mockIncus{blockExec: block}
	caddy := &mockCaddy{}
	base := t.TempDir()
	bf := testBF(t)
	deps, cleanup := testDeps(t, incusMock, caddy)
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		done <- install.Run(ctx, "/src/svc", "svc.bases.fismen.no", testCfg(base, bf), deps, noop)
	}()

	// Wait briefly for Exec to be entered, then cancel.
	time.Sleep(20 * time.Millisecond)
	cancel()

	err := <-done
	if err == nil {
		t.Fatal("expected error after context cancel, got nil")
	}
	// Container must have been destroyed by rollback.
	if !incusMock.called("Destroy") {
		t.Errorf("expected container Destroy in rollback; calls: %v", incusMock.calls)
	}
}

func TestInstall_SetsIDMapWithOwnerUID(t *testing.T) {
	t.Parallel()
	incusMock := &mockIncus{}
	caddyMock := &mockCaddy{}
	deps, cleanup := testDeps(t, incusMock, caddyMock)
	defer cleanup()

	base := t.TempDir()
	bf := testBF(t)
	cfg := testCfg(base, bf)
	cfg.OwnerUID = 5000
	cfg.OwnerGID = 5000

	err := install.Run(context.Background(), base, "svc.bases.fismen.no", cfg, deps, noop)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if !incusMock.called("SetIDMap") {
		t.Error("expected SetIDMap to be called")
	}
}

// urlCfg returns a Config whose ParseURL injectable creates a real directory at
// sourcesDir/<bf.Name>, mimicking basefile.ParseFromURL's permanent clone.
func urlCfg(t *testing.T, bf *basefile.Basefile, sourcesDir string) install.Config {
	t.Helper()
	cfg := testCfg(t.TempDir(), bf)
	cfg.SourcesDir = sourcesDir
	cfg.ParseURL = func(_ context.Context, _, sd string) (*basefile.Basefile, string, error) {
		dest := filepath.Join(sd, bf.Name)
		if err := os.MkdirAll(dest, 0750); err != nil {
			return nil, "", err
		}
		return bf, dest, nil
	}
	return cfg
}

// A failed install must not delete data directories that existed before the
// install started (e.g. preserved across a destroy/reinstall cycle).
func TestInstall_RollbackPreservesPreexistingDataDirs(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{startErr: errStartFailed}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	base := t.TempDir()
	// Pre-existing data dir with user data, as left behind by lifecycle.Destroy.
	sentinel := filepath.Join(base, "svc", "data", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(sentinel), 0750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(sentinel, []byte("user data"), 0600); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}

	bf := testBF(t)
	err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		testCfg(base, bf), deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if _, statErr := os.Stat(sentinel); statErr != nil {
		t.Errorf("pre-existing user data was deleted by rollback: %v", statErr)
	}
}

// When the service root pre-exists but a subdirectory is new, rollback must
// remove only the new subdirectory and leave the root (and its contents) alone.
func TestInstall_RollbackRemovesOnlyCreatedSubdirs(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{startErr: errStartFailed}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	base := t.TempDir()
	root := filepath.Join(base, "svc")
	if err := os.MkdirAll(root, 0750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	sentinel := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("user data"), 0600); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}

	bf := testBF(t) // declares the "data" entry, which does not exist yet
	err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		testCfg(base, bf), deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if _, statErr := os.Stat(sentinel); statErr != nil {
		t.Errorf("pre-existing root contents deleted by rollback: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(root, "data")); !os.IsNotExist(statErr) {
		t.Error("expected newly created data subdir to be removed by rollback")
	}
}

// On a fully fresh install, rollback still removes everything it created.
func TestInstall_RollbackRemovesCreatedDataDirs(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{startErr: errStartFailed}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	base := t.TempDir()
	bf := testBF(t)
	err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		testCfg(base, bf), deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if _, statErr := os.Stat(filepath.Join(base, "svc")); !os.IsNotExist(statErr) {
		t.Error("expected freshly created service data root to be removed by rollback")
	}
}

// A container-creation failure on a URL install must remove the permanent
// clone so the next attempt does not fail with SourceExistsError.
func TestInstall_URLInstall_CreateFails_RemovesClone(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{createErr: errCreateFailed}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	sourcesDir := t.TempDir()
	bf := testBF(t)
	cfg := urlCfg(t, bf, sourcesDir)
	err := install.Run(context.Background(), "https://example.com/repo.git", "svc.bases.fismen.no",
		cfg, deps, noop)
	if !errors.Is(err, errCreateFailed) {
		t.Fatalf("expected errCreateFailed, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(sourcesDir, "svc")); !os.IsNotExist(statErr) {
		t.Error("expected clone to be removed after Create failure")
	}
}

// The OIDC-issuer guard fires after the clone is created; it must clean up.
func TestInstall_URLInstall_NoIssuer_RemovesClone(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	sourcesDir := t.TempDir()
	bf := testBF(t, func(b *basefile.Basefile) {
		b.Setup.Auth = basefile.AuthConfig{
			Type:         "oidc",
			CallbackPath: "/auth/callback",
			Env: basefile.OIDCEnvNames{ //nolint:gosec // test: env var name strings are not credentials
				Issuer: "OIDC_ISSUER", ClientID: "OIDC_CLIENT_ID",
				ClientSecret: "OIDC_CLIENT_SECRET", CallbackURL: "OIDC_CALLBACK_URL",
			},
		}
	})
	cfg := urlCfg(t, bf, sourcesDir) // cfg.Issuer is "" — no issuer configured
	err := install.Run(context.Background(), "https://example.com/repo.git", "svc.bases.fismen.no",
		cfg, deps, noop)
	if !errors.Is(err, install.ErrNoIssuer) {
		t.Fatalf("expected ErrNoIssuer, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(sourcesDir, "svc")); !os.IsNotExist(statErr) {
		t.Error("expected clone to be removed when ErrNoIssuer aborts the install")
	}
}

// The subdomain uniqueness check must run before the permanent clone is made.
func TestInstall_SubdomainConflict_DoesNotClone(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	_, err := deps.DB.Exec(`INSERT INTO services (name, subdomain, source_path, image, status)
		VALUES ('other', 'svc.bases.fismen.no', '/other', 'ubuntu:24.04', 'running')`)
	if err != nil {
		t.Fatalf("pre-insert: %v", err)
	}

	sourcesDir := t.TempDir()
	bf := testBF(t)
	cfg := urlCfg(t, bf, sourcesDir)
	parseCalled := false
	inner := cfg.ParseURL
	cfg.ParseURL = func(ctx context.Context, url, sd string) (*basefile.Basefile, string, error) {
		parseCalled = true
		return inner(ctx, url, sd)
	}
	err = install.Run(context.Background(), "https://example.com/repo.git", "svc.bases.fismen.no",
		cfg, deps, noop)
	if !errors.Is(err, install.ErrSubdomainInUse) {
		t.Fatalf("expected ErrSubdomainInUse, got: %v", err)
	}
	if parseCalled {
		t.Error("ParseURL (clone) should not be called when the subdomain is already taken")
	}
}

// When rollback steps fail, the user must be told about leftover state.
func TestInstall_RollbackFailure_ReportsLeftoverState(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{startErr: errStartFailed, destroyErr: errDestroyFailed}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	var msgs []string
	progress := func(s string) { msgs = append(msgs, s) }
	bf := testBF(t)
	err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, progress)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	joined := strings.Join(msgs, "\n")
	if !strings.Contains(joined, "Rollback incomplete") {
		t.Errorf("expected a progress note about incomplete rollback; got: %v", msgs)
	}
	if !strings.Contains(joined, "container") {
		t.Errorf("expected leftover note to mention the container; got: %v", msgs)
	}
}

// A failing Incus during the pre-flight stale check must abort the install
// rather than being treated as "container does not exist".
func TestInstall_StaleCheckError_AbortsInstall(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{existsErr: errIncusUnavailable}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t)
	cfg := testCfg(t.TempDir(), bf)
	cfg.SourcesDir = t.TempDir()
	err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		cfg, deps, noop)
	if !errors.Is(err, errIncusUnavailable) {
		t.Fatalf("expected errIncusUnavailable, got: %v", err)
	}
	if incus.called("Create") {
		t.Errorf("Create should not be called when the stale check fails; calls: %v", incus.calls)
	}
}

func TestStaleCheck_ExistsError_Propagates(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	incus := &mockIncus{existsErr: errIncusUnavailable}
	_, err = install.StaleCheck(context.Background(), "svc", sourcesDir, database, incus)
	if !errors.Is(err, errIncusUnavailable) {
		t.Errorf("expected errIncusUnavailable, got: %v", err)
	}
}

func TestCleanupStale_ExistsError_ReturnsError(t *testing.T) {
	t.Parallel()
	sourcesDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(sourcesDir, "svc"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	incus := &mockIncus{existsErr: errIncusUnavailable}
	err := install.CleanupStale(context.Background(), "svc", sourcesDir, incus)
	if !errors.Is(err, errIncusUnavailable) {
		t.Fatalf("expected errIncusUnavailable, got: %v", err)
	}
	if incus.called("Destroy") {
		t.Errorf("Destroy should not be called when Exists fails; calls: %v", incus.calls)
	}
}

// TestInstall_ServiceURLOverride verifies that Config.ServiceURL (path-based
// URLs in the guest runtime) drives BASE_URL and the OIDC redirect URI.
func TestInstall_ServiceURLOverride(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()
	deps := install.Deps{
		Incus:       incus,
		Caddy:       caddy,
		DB:          database,
		OIDCClients: authstore.NewOIDCClientStore(database),
	}
	bf := testBF(t, func(b *basefile.Basefile) {
		b.Setup.Auth = basefile.AuthConfig{
			Type:         "oidc",
			CallbackPath: "/auth/callback",
			Env: basefile.OIDCEnvNames{ //nolint:gosec // test: env var name strings are not credentials
				Issuer:       "OIDC_ISSUER",
				ClientID:     "OIDC_CLIENT_ID",
				ClientSecret: "OIDC_CLIENT_SECRET",
				CallbackURL:  "OIDC_CALLBACK_URL",
			},
		}
		b.Setup.Data = nil
	})
	cfg := testCfg(t.TempDir(), bf)
	cfg.Issuer = testIssuer
	cfg.ServiceURL = func(name, subdomain string) string {
		return "http://localhost:8080/s/" + name + "?sub=" + subdomain
	}
	if err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no", cfg, deps, noop); err != nil {
		t.Fatalf("Run: %v", err)
	}
	const want = "http://localhost:8080/s/svc?sub=svc.bases.fismen.no"
	var baseURL, callback string
	for _, env := range incus.setEnvMaps {
		if v, ok := env["BASE_URL"]; ok {
			baseURL = v
		}
		if v, ok := env["OIDC_CALLBACK_URL"]; ok {
			callback = v
		}
	}
	if baseURL != want {
		t.Errorf("BASE_URL = %q; want %q", baseURL, want)
	}
	if callback != want+"/auth/callback" {
		t.Errorf("OIDC_CALLBACK_URL = %q; want %q", callback, want+"/auth/callback")
	}
}

// TestInstall_StartTaskRunsInBackground verifies the start task is launched
// like lifecycle.Start does (nohup + short health window), so a foreground
// server in the Basefile does not block the install forever.
func TestInstall_StartTaskRunsInBackground(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	bf := testBF(t, func(b *basefile.Basefile) { b.Setup.Data = nil })
	if err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no", testCfg(t.TempDir(), bf), deps, noop); err != nil {
		t.Fatalf("Run: %v", err)
	}
	last := ""
	for _, c := range incus.calls {
		if strings.HasPrefix(c, "Exec(") {
			last = c
		}
	}
	if !strings.Contains(last, "nohup sh -c") || !strings.Contains(last, lifecycle.StartLogPath) {
		t.Fatalf("start task not launched in background: %q", last)
	}
}
