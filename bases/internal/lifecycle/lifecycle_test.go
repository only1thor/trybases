package lifecycle_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bases/internal/authstore"
	"bases/internal/db"
	"bases/internal/lifecycle"
	"github.com/lxc/incus/v6/shared/api"
)

var errStopFailed = errors.New("stop failed")
var errDestroyFailed = errors.New("destroy failed")
var errCaddyError = errors.New("caddy error")
var errWaitIPTimeout = errors.New("timeout")
var errStateCheck = errors.New("state check failed")
var errExecFailed = errors.New("exec failed")

// --- mocks ---

type mockIncus struct {
	calls      []string
	execCmds   []string
	stateVal   string
	stateErr   error
	startErr   error
	stopErr    error
	destroyErr error
	waitIPVal  string
	waitIPErr  error
	execErr    error
	execExit   int
}

func (m *mockIncus) record(call string) { m.calls = append(m.calls, call) }

func (m *mockIncus) State(_ context.Context, name string) (string, error) {
	m.record(fmt.Sprintf("State(%s)", name))
	return m.stateVal, m.stateErr
}
func (m *mockIncus) Start(_ context.Context, name string) error {
	m.record(fmt.Sprintf("Start(%s)", name))
	return m.startErr
}
func (m *mockIncus) Stop(_ context.Context, name string, force bool) error {
	m.record(fmt.Sprintf("Stop(%s,%v)", name, force))
	return m.stopErr
}
func (m *mockIncus) Destroy(_ context.Context, name string) error {
	m.record(fmt.Sprintf("Destroy(%s)", name))
	return m.destroyErr
}
func (m *mockIncus) WaitForIP(_ context.Context, name string, _ time.Duration) (string, error) {
	m.record(fmt.Sprintf("WaitForIP(%s)", name))
	if m.waitIPErr != nil {
		return "", m.waitIPErr
	}
	addr := m.waitIPVal
	if addr == "" {
		addr = "10.0.0.5"
	}
	return addr, nil
}
func (m *mockIncus) Exec(_ context.Context, name string, command []string) (string, string, int, error) {
	m.record(fmt.Sprintf("Exec(%s)", name))
	m.execCmds = append(m.execCmds, strings.Join(command, " "))
	return "", "", m.execExit, m.execErr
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
	calls              []string
	addRouteErr        error
	addStoppedRouteErr error
	removeRouteErr     error
}

func (m *mockCaddy) AddRoute(_ context.Context, name, subdomain, target string) error {
	m.calls = append(m.calls, fmt.Sprintf("AddRoute(%s,%s,%s)", name, subdomain, target))
	return m.addRouteErr
}
func (m *mockCaddy) AddStoppedRoute(_ context.Context, subdomain, name, hostPort string) error {
	m.calls = append(m.calls, fmt.Sprintf("AddStoppedRoute(%s,%s,%s)", subdomain, name, hostPort))
	return m.addStoppedRouteErr
}
func (m *mockCaddy) RemoveRoute(_ context.Context, name string) error {
	m.calls = append(m.calls, fmt.Sprintf("RemoveRoute(%s)", name))
	return m.removeRouteErr
}
func (m *mockCaddy) RegisterMgmtRoute(_ context.Context, domain, listenPort string) error {
	m.calls = append(m.calls, fmt.Sprintf("RegisterMgmtRoute(%s,%s)", domain, listenPort))
	return nil
}
func (m *mockCaddy) called(prefix string) bool {
	for _, c := range m.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// --- helpers ---

const testPort = 3000

// testSourcePath is a sentinel used in tests that store a source_path in the DB
// but never actually parse the Basefile. It is not a real directory.
const testSourcePath = "/test-sentinel/no-basefile"

const statusRunning = "running"
const statusStopped = "stopped"

// makeBasefile writes a minimal Basefile to a temp directory and returns the dir path.
func makeBasefile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	content := fmt.Sprintf(`name: marki
image: ubuntu:24.04
port: %d
tasks:
  start: marki --port %d
`, testPort, testPort)
	if err := os.WriteFile(filepath.Join(dir, "Basefile"), []byte(content), 0600); err != nil {
		t.Fatalf("writing Basefile: %v", err)
	}
	return dir
}

func testDeps(t *testing.T, incus *mockIncus, caddy *mockCaddy) (lifecycle.Deps, func()) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	return lifecycle.Deps{
		Incus:    incus,
		Caddy:    caddy,
		DB:       database,
		HostPort: "8090",
	}, func() { _ = database.Close() }
}

func insertService(t *testing.T, deps lifecycle.Deps, sourcePath, status string) {
	t.Helper()
	_, err := deps.DB.Exec(
		`INSERT INTO services (name, subdomain, source_path, image, status) VALUES (?,?,?,?,?)`,
		"marki", "marki.bases.test", sourcePath, "ubuntu:24.04", status,
	)
	if err != nil {
		t.Fatalf("insert service: %v", err)
	}
}

func dbStatus(t *testing.T, deps lifecycle.Deps) string {
	t.Helper()
	var status string
	err := deps.DB.QueryRow("SELECT status FROM services WHERE name=?", "marki").Scan(&status)
	if err != nil {
		t.Fatalf("select status: %v", err)
	}
	return status
}

func dbCount(t *testing.T, deps lifecycle.Deps) int {
	t.Helper()
	var count int
	if err := deps.DB.QueryRow("SELECT COUNT(*) FROM services WHERE name=?", "marki").Scan(&count); err != nil {
		t.Fatalf("select count: %v", err)
	}
	return count
}

func noop(_ string) {}

// --- Start tests ---

func TestStart_HappyPath(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t)
	incus := &mockIncus{stateVal: "Stopped"}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, dir, statusStopped)

	if err := lifecycle.Start(context.Background(), "marki", deps, noop); err != nil {
		t.Fatalf("Start: %v", err)
	}

	if !caddy.called("AddRoute(marki,marki.bases.test,10.0.0.5:3000)") {
		t.Errorf("AddRoute not called with correct args; calls: %v", caddy.calls)
	}
	if got := dbStatus(t, deps); got != statusRunning {
		t.Errorf("DB status: got %q, want %q", got, statusRunning)
	}
	if !incus.called("Exec") {
		t.Errorf("expected nohup start Exec call; calls: %v", incus.calls)
	}
	if len(incus.execCmds) != 1 {
		t.Fatalf("expected exactly one Exec command; got: %v", incus.execCmds)
	}
	wrapper := incus.execCmds[0]
	if !strings.Contains(wrapper, "/var/log/bases-start.log") {
		t.Errorf("start wrapper should log to /var/log/bases-start.log; got: %q", wrapper)
	}
	if !strings.Contains(wrapper, "kill -0") {
		t.Errorf("start wrapper should verify the task is still alive after launch; got: %q", wrapper)
	}
}

func TestStart_ServiceNotFound(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	err := lifecycle.Start(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if len(incus.calls) != 0 {
		t.Errorf("expected no Incus calls; got: %v", incus.calls)
	}
}

func TestStart_AlreadyRunning(t *testing.T) {
	t.Parallel()
	// DB and Incus agree it is running: skip incus.Start, reconcile route and DB.
	dir := makeBasefile(t)
	incus := &mockIncus{stateVal: "Running"}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, dir, statusRunning)

	if err := lifecycle.Start(context.Background(), "marki", deps, noop); err != nil {
		t.Fatalf("Start: expected success when container already running, got: %v", err)
	}
	if incus.called("Start(") {
		t.Errorf("incus.Start should not be called when container is already Running; calls: %v", incus.calls)
	}
	if !caddy.called("AddRoute") {
		t.Errorf("AddRoute should be called to reconcile route; calls: %v", caddy.calls)
	}
	if got := dbStatus(t, deps); got != statusRunning {
		t.Errorf("DB status: got %q, want %q", got, statusRunning)
	}
}

// T-L-new-1: DB says stopped but Incus says Running (diverged state) — Start must succeed.
func TestStart_ContainerRunningDBStopped_Succeeds(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t)
	incus := &mockIncus{stateVal: "Running"}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, dir, statusStopped)

	if err := lifecycle.Start(context.Background(), "marki", deps, noop); err != nil {
		t.Fatalf("Start: expected success for diverged state, got: %v", err)
	}
	if incus.called("Start(") {
		t.Errorf("incus.Start should not be called when container is already Running; calls: %v", incus.calls)
	}
	if !caddy.called("AddRoute") {
		t.Errorf("AddRoute should be called; calls: %v", caddy.calls)
	}
	if got := dbStatus(t, deps); got != statusRunning {
		t.Errorf("DB status: got %q, want %q", got, statusRunning)
	}
}

func TestStart_WaitForIPFails(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t)
	incus := &mockIncus{stateVal: "Stopped", waitIPErr: errWaitIPTimeout}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, dir, statusStopped)

	err := lifecycle.Start(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if caddy.called("AddRoute") {
		t.Errorf("AddRoute should not be called after WaitForIP failure; calls: %v", caddy.calls)
	}
	if !incus.called("Stop(") {
		t.Errorf("container should be rolled back (stopped) after WaitForIP failure; calls: %v", incus.calls)
	}
	if got := dbStatus(t, deps); got != statusStopped {
		t.Errorf("DB status should be unchanged; got %q", got)
	}
}

func TestStart_BasefileUnreadable(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{stateVal: "Stopped", waitIPVal: "10.0.0.5"}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, "/nonexistent/path/that/does/not/exist", statusStopped)

	err := lifecycle.Start(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	// The Basefile is parsed before the container is touched: no Incus calls at all.
	if len(incus.calls) != 0 {
		t.Errorf("expected no Incus calls when Basefile is unreadable; got: %v", incus.calls)
	}
	if caddy.called("AddRoute") {
		t.Errorf("AddRoute should not be called when Basefile is unreadable; calls: %v", caddy.calls)
	}
	if got := dbStatus(t, deps); got != statusStopped {
		t.Errorf("DB status should be unchanged; got %q", got)
	}
}

// Finding 1: if AddRoute fails after the container was started, Start must roll
// back — stop the container, keep the stopped route, leave DB status "stopped".
func TestStart_AddRouteFails_RollsBack(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t)
	incus := &mockIncus{stateVal: "Stopped"}
	caddy := &mockCaddy{addRouteErr: errCaddyError}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, dir, statusStopped)

	err := lifecycle.Start(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !incus.called("Stop(") {
		t.Errorf("container should be rolled back (stopped) after AddRoute failure; calls: %v", incus.calls)
	}
	if !caddy.called("AddStoppedRoute") {
		t.Errorf("stopped route should be restored on rollback; calls: %v", caddy.calls)
	}
	if incus.called("Exec") {
		t.Errorf("start task should not run after AddRoute failure; calls: %v", incus.calls)
	}
	if got := dbStatus(t, deps); got != statusStopped {
		t.Errorf("DB status should remain stopped after rollback; got %q", got)
	}
}

// Finding 2: a start task that exits non-zero must surface as an error and roll
// back instead of silently reporting "running".
func TestStart_StartTaskFails_RollsBack(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t)
	incus := &mockIncus{stateVal: "Stopped", execExit: 1}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, dir, statusStopped)

	err := lifecycle.Start(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, lifecycle.ErrStartTaskFailed) {
		t.Errorf("expected ErrStartTaskFailed, got: %v", err)
	}
	if !strings.Contains(err.Error(), "/var/log/bases-start.log") {
		t.Errorf("error should mention the start log path; got: %v", err)
	}
	if !incus.called("Stop(") {
		t.Errorf("container should be rolled back (stopped) after start task failure; calls: %v", incus.calls)
	}
	if !caddy.called("AddStoppedRoute") {
		t.Errorf("stopped route should be restored on rollback; calls: %v", caddy.calls)
	}
	if got := dbStatus(t, deps); got != statusStopped {
		t.Errorf("DB status should remain stopped after rollback; got %q", got)
	}
}

// Finding 2: an exec transport error while launching the start task also rolls back.
func TestStart_StartTaskExecError_RollsBack(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t)
	incus := &mockIncus{stateVal: "Stopped", execErr: errExecFailed}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, dir, statusStopped)

	err := lifecycle.Start(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !incus.called("Stop(") {
		t.Errorf("container should be rolled back (stopped) after exec failure; calls: %v", incus.calls)
	}
	if got := dbStatus(t, deps); got != statusStopped {
		t.Errorf("DB status should remain stopped after rollback; got %q", got)
	}
}

// --- Stop tests ---

func TestStop_HappyPath(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, testSourcePath, statusRunning)

	if err := lifecycle.Stop(context.Background(), "marki", deps, noop); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	if !incus.called("Stop(marki,false)") {
		t.Errorf("Stop(force=false) not called; calls: %v", incus.calls)
	}
	if !caddy.called("AddStoppedRoute(marki.bases.test,marki,8090)") {
		t.Errorf("AddStoppedRoute not called; calls: %v", caddy.calls)
	}
	if got := dbStatus(t, deps); got != statusStopped {
		t.Errorf("DB status: got %q, want %q", got, statusStopped)
	}
}

func TestStop_ServiceNotFound(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	err := lifecycle.Stop(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if len(incus.calls) != 0 {
		t.Errorf("expected no Incus calls; got: %v", incus.calls)
	}
}

func TestStop_AlreadyStopped(t *testing.T) {
	t.Parallel()
	// DB says stopped, Incus also says stopped — must return ErrAlreadyStopped.
	incus := &mockIncus{stateVal: "Stopped"}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, testSourcePath, statusStopped)

	err := lifecycle.Stop(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, lifecycle.ErrAlreadyStopped) {
		t.Errorf("expected ErrAlreadyStopped, got: %v", err)
	}
	if incus.called("Stop(") {
		t.Errorf("incus.Stop should not be called; calls: %v", incus.calls)
	}
}

// T-L-new-2: DB says stopped but Incus says Running — Stop must proceed.
func TestStop_DBStoppedContainerRunning_Succeeds(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{stateVal: "Running"}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, testSourcePath, statusStopped)

	if err := lifecycle.Stop(context.Background(), "marki", deps, noop); err != nil {
		t.Fatalf("Stop: expected success for diverged state, got: %v", err)
	}
	if !incus.called("Stop(marki,false)") {
		t.Errorf("incus.Stop should be called; calls: %v", incus.calls)
	}
	if !caddy.called("AddStoppedRoute") {
		t.Errorf("AddStoppedRoute should be called; calls: %v", caddy.calls)
	}
	if got := dbStatus(t, deps); got != statusStopped {
		t.Errorf("DB status: got %q, want %q", got, statusStopped)
	}
}

// T-L-new-3: DB says stopped, Incus.State returns error — propagate error.
func TestStop_DBStoppedStateCheckFails(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{stateErr: errStateCheck}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, testSourcePath, statusStopped)

	err := lifecycle.Stop(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if incus.called("Stop(") {
		t.Errorf("incus.Stop should not be called after state check failure; calls: %v", incus.calls)
	}
}

// Finding 3: the stopped route is swapped in BEFORE the container is stopped.
// If AddStoppedRoute fails, nothing has changed: live route intact, container
// running, DB still "running".
func TestStop_AddStoppedRouteFails_NothingChanged(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{addStoppedRouteErr: errCaddyError}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, testSourcePath, statusRunning)

	err := lifecycle.Stop(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if incus.called("Stop(") {
		t.Errorf("incus.Stop should not be called after AddStoppedRoute failure; calls: %v", incus.calls)
	}
	if got := dbStatus(t, deps); got != statusRunning {
		t.Errorf("DB status should be unchanged; got %q", got)
	}
}

// Finding 3: if the container stop itself fails, the route already points at
// the stopped page, so the DB is updated to "stopped" to match the
// user-visible state; the diverged (still-running) container is reconciled by
// a later Stop or Start. The error is still returned.
func TestStop_IncusStopFails(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{stopErr: errStopFailed}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, testSourcePath, statusRunning)

	err := lifecycle.Stop(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, errStopFailed) {
		t.Errorf("expected error to wrap the stop failure, got: %v", err)
	}
	if !caddy.called("AddStoppedRoute") {
		t.Errorf("AddStoppedRoute should be called before the container stop; calls: %v", caddy.calls)
	}
	if got := dbStatus(t, deps); got != statusStopped {
		t.Errorf("DB status should match the stopped route; got %q, want %q", got, statusStopped)
	}
}

// --- Destroy tests ---

func TestDestroy_HappyPath(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, testSourcePath, statusRunning)

	if err := lifecycle.Destroy(context.Background(), "marki", deps, noop); err != nil {
		t.Fatalf("Destroy: %v", err)
	}

	if !incus.called("Stop(marki,true)") {
		t.Errorf("Stop(force=true) not called; calls: %v", incus.calls)
	}
	if !incus.called("Destroy") {
		t.Errorf("Destroy not called; calls: %v", incus.calls)
	}
	if !caddy.called("RemoveRoute") {
		t.Errorf("RemoveRoute not called; calls: %v", caddy.calls)
	}
	if got := dbCount(t, deps); got != 0 {
		t.Errorf("DB record should be deleted; count: %d", got)
	}
}

func TestDestroy_ServiceNotFound(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	err := lifecycle.Destroy(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if len(incus.calls) != 0 {
		t.Errorf("expected no Incus calls; got: %v", incus.calls)
	}
}

func TestDestroy_ContainerAlreadyStopped(t *testing.T) {
	t.Parallel()
	// Stop returning nil (already stopped is swallowed) — Destroy should still run.
	incus := &mockIncus{stopErr: nil}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, testSourcePath, statusStopped)

	if err := lifecycle.Destroy(context.Background(), "marki", deps, noop); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if !incus.called("Destroy") {
		t.Errorf("Destroy not called; calls: %v", incus.calls)
	}
	if got := dbCount(t, deps); got != 0 {
		t.Errorf("DB record should be deleted; count: %d", got)
	}
}

// Finding 4: a real stop failure must be surfaced, not swallowed and replaced
// by a confusing "instance is running" error from Destroy.
func TestDestroy_StopFails(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{stopErr: errStopFailed}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, testSourcePath, statusRunning)

	err := lifecycle.Destroy(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, errStopFailed) {
		t.Errorf("expected error to wrap the stop failure, got: %v", err)
	}
	if incus.called("Destroy") {
		t.Errorf("Destroy should not be called after Stop failure; calls: %v", incus.calls)
	}
	if got := dbCount(t, deps); got != 1 {
		t.Errorf("DB record should remain after Stop failure; count: %d", got)
	}
}

// Finding 4: a "container not found" stop failure is not a real failure —
// Destroy proceeds to clean up Caddy and the DB record.
func TestDestroy_StopContainerNotFound(t *testing.T) {
	t.Parallel()
	incusMock := &mockIncus{
		stopErr: fmt.Errorf("stopping container: %w",
			api.StatusErrorf(http.StatusNotFound, "not found")),
		destroyErr: fmt.Errorf("deleting container: %w",
			api.StatusErrorf(http.StatusNotFound, "not found")),
	}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incusMock, caddy)
	defer cleanup()
	insertService(t, deps, testSourcePath, statusRunning)

	if err := lifecycle.Destroy(context.Background(), "marki", deps, noop); err != nil {
		t.Fatalf("Destroy: unexpected error: %v", err)
	}
	if !caddy.called("RemoveRoute") {
		t.Error("expected Caddy RemoveRoute to be called even when container missing")
	}
	if got := dbCount(t, deps); got != 0 {
		t.Errorf("expected service record to be deleted, count=%d", got)
	}
}

func TestDestroy_DestroyFails(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{destroyErr: errDestroyFailed}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, testSourcePath, statusRunning)

	err := lifecycle.Destroy(context.Background(), "marki", deps, noop)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if caddy.called("RemoveRoute") {
		t.Errorf("RemoveRoute should not be called after Destroy failure; calls: %v", caddy.calls)
	}
	if got := dbCount(t, deps); got != 1 {
		t.Errorf("DB record should remain after Destroy failure; count: %d", got)
	}
}

func TestDestroy_RemoveRouteFails(t *testing.T) {
	t.Parallel()
	// RemoveRoute error is best-effort: record should still be deleted.
	incus := &mockIncus{}
	caddy := &mockCaddy{removeRouteErr: errCaddyError}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, testSourcePath, statusRunning)

	// Destroy succeeds despite Caddy error (warning only).
	if err := lifecycle.Destroy(context.Background(), "marki", deps, noop); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if got := dbCount(t, deps); got != 0 {
		t.Errorf("DB record should be deleted even when RemoveRoute fails; count: %d", got)
	}
}

func TestDestroy_CleansUpCloneDir(t *testing.T) {
	t.Parallel()
	// If source_path is inside SourcesDir, Destroy removes it.
	sourcesDir := t.TempDir()
	cloneDir := filepath.Join(sourcesDir, "marki")
	if err := os.MkdirAll(cloneDir, 0755); err != nil {
		t.Fatalf("mkdir cloneDir: %v", err)
	}

	incus := &mockIncus{}
	caddy := &mockCaddy{}
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	deps := lifecycle.Deps{
		Incus:      incus,
		Caddy:      caddy,
		DB:         database,
		HostPort:   "8090",
		SourcesDir: sourcesDir,
	}
	insertService(t, deps, cloneDir, statusRunning)

	if err := lifecycle.Destroy(context.Background(), "marki", deps, noop); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if _, err := os.Stat(cloneDir); !os.IsNotExist(err) {
		t.Errorf("clone dir %q should have been removed, but still exists", cloneDir)
	}
}

func TestDestroy_LeavesLocalPathUntouched(t *testing.T) {
	t.Parallel()
	// If source_path is NOT inside SourcesDir, Destroy leaves it alone.
	sourcesDir := t.TempDir()
	localDir := t.TempDir() // outside sourcesDir

	incus := &mockIncus{}
	caddy := &mockCaddy{}
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	deps := lifecycle.Deps{
		Incus:      incus,
		Caddy:      caddy,
		DB:         database,
		HostPort:   "8090",
		SourcesDir: sourcesDir,
	}
	insertService(t, deps, localDir, statusRunning)

	if err := lifecycle.Destroy(context.Background(), "marki", deps, noop); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if _, err := os.Stat(localDir); err != nil {
		t.Errorf("local source dir %q should NOT have been removed, but got: %v", localDir, err)
	}
}

// TestDestroy_DeletesOIDCClientRow verifies that Destroy removes the
// oidc_clients row for the service when OIDCClients is set.
// TestDestroy_ContainerAlreadyGone verifies that Destroy succeeds even when
// the Incus container does not exist, cleaning up Caddy and the DB record.
func TestDestroy_ContainerAlreadyGone(t *testing.T) {
	t.Parallel()
	incusMock := &mockIncus{
		destroyErr: fmt.Errorf("deleting container: %w",
			api.StatusErrorf(http.StatusNotFound, "not found")),
	}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incusMock, caddy)
	defer cleanup()
	insertService(t, deps, testSourcePath, statusRunning)

	if err := lifecycle.Destroy(context.Background(), "marki", deps, noop); err != nil {
		t.Fatalf("Destroy: unexpected error: %v", err)
	}
	if !caddy.called("RemoveRoute") {
		t.Error("expected Caddy RemoveRoute to be called even when container missing")
	}
	if !incusMock.called("Destroy") {
		t.Error("expected Destroy to be attempted")
	}
	if got := dbCount(t, deps); got != 0 {
		t.Errorf("expected service record to be deleted, count=%d", got)
	}
}

func TestDestroy_DeletesOIDCClientRow(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	oidcClients := authstore.NewOIDCClientStore(database)
	deps := lifecycle.Deps{
		Incus:       incus,
		Caddy:       caddy,
		DB:          database,
		HostPort:    "8090",
		OIDCClients: oidcClients,
	}
	insertService(t, deps, testSourcePath, statusRunning)

	// Pre-insert an OIDC client row for the service.
	if _, err := oidcClients.Insert(context.Background(), "marki", "https://marki.example.com/auth/callback"); err != nil {
		t.Fatalf("Insert OIDC client: %v", err)
	}

	if err := lifecycle.Destroy(context.Background(), "marki", deps, noop); err != nil {
		t.Fatalf("Destroy: %v", err)
	}

	_, err = oidcClients.GetByServiceName(context.Background(), "marki")
	if err == nil {
		t.Error("expected ErrOIDCClientNotFound after Destroy, got nil")
	}
}

func TestStart_SetsStartedAt(t *testing.T) {
	t.Parallel()
	inc := &mockIncus{stateVal: "Stopped"}
	caddy := &mockCaddy{}
	dir := makeBasefile(t)
	deps, cleanup := testDeps(t, inc, caddy)
	defer cleanup()
	insertService(t, deps, dir, statusStopped)

	if err := lifecycle.Start(context.Background(), "marki", deps, func(string) {}); err != nil {
		t.Fatalf("Start: %v", err)
	}

	var startedAt *string
	err := deps.DB.QueryRow("SELECT started_at FROM services WHERE name='marki'").Scan(&startedAt)
	if err != nil {
		t.Fatalf("query started_at: %v", err)
	}
	if startedAt == nil {
		t.Error("started_at: got NULL, want non-null after Start")
	}
}

func TestStop_ClearsStartedAt(t *testing.T) {
	t.Parallel()
	inc := &mockIncus{stateVal: "Running"}
	caddy := &mockCaddy{}
	dir := makeBasefile(t)
	deps, cleanup := testDeps(t, inc, caddy)
	defer cleanup()
	// Insert with started_at set
	_, err := deps.DB.Exec(
		`INSERT INTO services (name, subdomain, source_path, image, status, started_at) VALUES (?,?,?,?,?,datetime('now'))`,
		"marki", "marki.bases.test", dir, "ubuntu:24.04", statusRunning,
	)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}

	if err := lifecycle.Stop(context.Background(), "marki", deps, func(string) {}); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	var startedAt *string
	err = deps.DB.QueryRow("SELECT started_at FROM services WHERE name='marki'").Scan(&startedAt)
	if err != nil {
		t.Fatalf("query started_at: %v", err)
	}
	if startedAt != nil {
		t.Errorf("started_at: got %q, want NULL after Stop", *startedAt)
	}
}

// Resume brings back services marked running whose containers are not (the
// guest runtime after the browser tab reloads: the machine rebooted).
func TestResume_StartsRunningServicesWithStoppedContainers(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{stateVal: "Stopped", waitIPVal: "10.0.3.2"}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()
	insertService(t, deps, makeBasefile(t), statusRunning)
	if _, err := deps.DB.Exec(`INSERT INTO services (name, subdomain, source_path, image, status) VALUES ('files','files.bases.test','/x','alpine','stopped')`); err != nil {
		t.Fatal(err)
	}
	lifecycle.Resume(context.Background(), deps, func(string) {})
	got := strings.Join(incus.calls, " ")
	if !strings.Contains(got, "Start(marki)") {
		t.Errorf("marki not started: %s", got)
	}
	if strings.Contains(got, "files") {
		t.Errorf("stopped service touched: %s", got)
	}
	if dbStatus(t, deps) != statusRunning {
		t.Errorf("status = %q", dbStatus(t, deps))
	}
}

func TestResume_LeavesRunningContainersAlone(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{stateVal: "Running"}
	deps, cleanup := testDeps(t, incus, &mockCaddy{})
	defer cleanup()
	insertService(t, deps, makeBasefile(t), statusRunning)
	lifecycle.Resume(context.Background(), deps, func(string) {})
	if got := strings.Join(incus.calls, " "); strings.Contains(got, "Start(") || strings.Contains(got, "Exec(") {
		t.Errorf("running container was restarted: %s", got)
	}
}
