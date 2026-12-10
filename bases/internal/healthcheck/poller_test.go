package healthcheck_test

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	"bases/internal/db"
	"bases/internal/healthcheck"
)

const statusRunning = "running"

type mockIncus struct {
	mu    sync.Mutex
	ips   map[string]string
	ipErr error
}

func (m *mockIncus) GetIP(_ context.Context, name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ipErr != nil {
		return "", m.ipErr
	}
	ip, ok := m.ips[name]
	if !ok {
		return "", net.UnknownNetworkError("no IP for " + name)
	}
	return ip, nil
}

type mockCaddy struct {
	mu    sync.Mutex
	calls []string
}

func (m *mockCaddy) AddRoute(_ context.Context, name, subdomain, target string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, "AddRoute:"+name)
	return nil
}

func (m *mockCaddy) AddStoppedRoute(_ context.Context, subdomain, name, hostPort string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, "AddStoppedRoute:"+name)
	return nil
}

func setupDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	// In-memory SQLite databases are per-connection. Limit to one connection
	// so all queries and updates share the same migrated database.
	database.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func insertService(t *testing.T, database *sql.DB, name, subdomain, status, sourcePath string) {
	t.Helper()
	ctx := context.Background()
	_, err := database.ExecContext(ctx,
		`INSERT INTO services (name, subdomain, source_path, image, status, started_at) VALUES (?,?,?,?,?,datetime('now', '-5 minutes'))`,
		name, subdomain, sourcePath, "ubuntu:24.04", status,
	)
	if err != nil {
		t.Fatal(err)
	}
}

func writeBasefile(t *testing.T, dir, name string, port int, health string) {
	t.Helper()
	svcDir := dir + "/" + name
	if err := os.MkdirAll(svcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := fmt.Sprintf("name: %s\nimage: ubuntu:24.04\nport: %d\n", name, port)
	if health != "" {
		content += fmt.Sprintf("health: %s\n", health)
	}
	if err := os.WriteFile(svcDir+"/Basefile", []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func listenTCP(t *testing.T) int {
	t.Helper()
	lc := net.ListenConfig{}
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			c.Close()
		}
	}()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("expected *net.TCPAddr")
	}
	return addr.Port
}

func TestPoller_HealthyServiceStaysRunning(t *testing.T) {
	t.Parallel()
	port := listenTCP(t)

	dir := t.TempDir()
	writeBasefile(t, dir, "testsvc", port, "")

	database := setupDB(t)
	insertService(t, database, "testsvc", "testsvc.example.com", statusRunning, dir+"/testsvc")

	incus := &mockIncus{ips: map[string]string{"testsvc": "127.0.0.1"}}
	caddy := &mockCaddy{}

	deps := healthcheck.Deps{
		DB:       database,
		Incus:    incus,
		Caddy:    caddy,
		HostPort: "8090",
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { healthcheck.Run(ctx, deps, 50*time.Millisecond); close(done) }()
	time.Sleep(150 * time.Millisecond)
	cancel()
	<-done

	var status string
	_ = database.QueryRowContext(context.Background(), "SELECT status FROM services WHERE name='testsvc'").Scan(&status)
	if status != statusRunning {
		t.Errorf("status: got %q, want %q", status, statusRunning)
	}
	caddy.mu.Lock()
	defer caddy.mu.Unlock()
	if len(caddy.calls) != 0 {
		t.Errorf("caddy calls: got %v, want none", caddy.calls)
	}
}

func TestPoller_UnhealthyServiceMarkedError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeBasefile(t, dir, "badsvc", 1, "")

	database := setupDB(t)
	insertService(t, database, "badsvc", "badsvc.example.com", statusRunning, dir+"/badsvc")

	incus := &mockIncus{ips: map[string]string{"badsvc": "127.0.0.1"}}
	caddy := &mockCaddy{}

	deps := healthcheck.Deps{
		DB:       database,
		Incus:    incus,
		Caddy:    caddy,
		HostPort: "8090",
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { healthcheck.Run(ctx, deps, 50*time.Millisecond); close(done) }()
	time.Sleep(250 * time.Millisecond)
	cancel()
	<-done

	var status string
	_ = database.QueryRowContext(context.Background(), "SELECT status FROM services WHERE name='badsvc'").Scan(&status)
	if status != "error" {
		t.Errorf("status: got %q, want %q", status, "error")
	}
	caddy.mu.Lock()
	defer caddy.mu.Unlock()
	found := false
	for _, c := range caddy.calls {
		if c == "AddStoppedRoute:badsvc" {
			found = true
		}
	}
	if !found {
		t.Errorf("caddy calls: want AddStoppedRoute:badsvc in %v", caddy.calls)
	}
}

func TestPoller_RecoveryRestoresRunning(t *testing.T) {
	t.Parallel()
	port := listenTCP(t)

	dir := t.TempDir()
	writeBasefile(t, dir, "recoversvc", port, "")

	database := setupDB(t)
	insertService(t, database, "recoversvc", "recoversvc.example.com", "error", dir+"/recoversvc")
	_, _ = database.ExecContext(context.Background(), "UPDATE services SET started_at=NULL WHERE name='recoversvc'")

	incus := &mockIncus{ips: map[string]string{"recoversvc": "127.0.0.1"}}
	caddy := &mockCaddy{}

	deps := healthcheck.Deps{
		DB:       database,
		Incus:    incus,
		Caddy:    caddy,
		HostPort: "8090",
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { healthcheck.Run(ctx, deps, 50*time.Millisecond); close(done) }()
	time.Sleep(150 * time.Millisecond)
	cancel()
	<-done

	var status string
	_ = database.QueryRowContext(context.Background(), "SELECT status FROM services WHERE name='recoversvc'").Scan(&status)
	if status != statusRunning {
		t.Errorf("status: got %q, want %q", status, statusRunning)
	}
	caddy.mu.Lock()
	defer caddy.mu.Unlock()
	found := false
	for _, c := range caddy.calls {
		if c == "AddRoute:recoversvc" {
			found = true
		}
	}
	if !found {
		t.Errorf("caddy calls: want AddRoute:recoversvc in %v", caddy.calls)
	}
}

func TestPoller_LocalPathServiceUsesSourcePath(t *testing.T) {
	t.Parallel()
	port := listenTCP(t)

	// Local-path installs keep their source outside the sources dir; the
	// poller must read the Basefile from the service's recorded source_path.
	sourceDir := t.TempDir()
	writeBasefile(t, sourceDir, "localsvc", port, "")

	database := setupDB(t)
	insertService(t, database, "localsvc", "localsvc.example.com", statusRunning, sourceDir+"/localsvc")

	incus := &mockIncus{ips: map[string]string{"localsvc": "127.0.0.1"}}
	caddy := &mockCaddy{}

	deps := healthcheck.Deps{
		DB:       database,
		Incus:    incus,
		Caddy:    caddy,
		HostPort: "8090",
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { healthcheck.Run(ctx, deps, 50*time.Millisecond); close(done) }()
	time.Sleep(250 * time.Millisecond)
	cancel()
	<-done

	var status string
	_ = database.QueryRowContext(context.Background(), "SELECT status FROM services WHERE name='localsvc'").Scan(&status)
	if status != statusRunning {
		t.Errorf("status: got %q, want %q (healthy local-path service must not be marked error)", status, statusRunning)
	}
	caddy.mu.Lock()
	defer caddy.mu.Unlock()
	if len(caddy.calls) != 0 {
		t.Errorf("caddy calls: got %v, want none", caddy.calls)
	}
}

func TestPoller_GracePeriodSkipsRecentlyStarted(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeBasefile(t, dir, "newsvc", 1, "/health")

	database := setupDB(t)
	ctx := context.Background()
	_, _ = database.ExecContext(ctx,
		`INSERT INTO services (name, subdomain, source_path, image, status, started_at) VALUES (?,?,?,?,?,datetime('now'))`,
		"newsvc", "newsvc.example.com", dir+"/newsvc", "ubuntu:24.04", statusRunning,
	)

	incus := &mockIncus{ips: map[string]string{"newsvc": "127.0.0.1"}}
	caddy := &mockCaddy{}

	deps := healthcheck.Deps{
		DB:       database,
		Incus:    incus,
		Caddy:    caddy,
		HostPort: "8090",
	}

	pollCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { healthcheck.Run(pollCtx, deps, 50*time.Millisecond); close(done) }()
	time.Sleep(250 * time.Millisecond)
	cancel()
	<-done

	var status string
	_ = database.QueryRowContext(context.Background(), "SELECT status FROM services WHERE name='newsvc'").Scan(&status)
	if status != statusRunning {
		t.Errorf("status: got %q, want %q (grace period should protect)", status, statusRunning)
	}
}
