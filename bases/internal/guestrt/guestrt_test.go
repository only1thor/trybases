package guestrt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"

	"bases/internal/incus"
)

// fakeRunner records commands and simulates processes.
type fakeRunner struct {
	mu       sync.Mutex
	cmds     []string
	spawned  []string
	alive    map[int]bool
	children map[int]int
	nextPID  int
	cmdlines map[int][]string // successive Cmdline answers per pid (last one sticks)
	bootID   string
	signals  []string
	// execResult is returned for Run calls whose first arg is "nsenter".
	execOut, execErr string
	execCode         int
	failOn           string // Run fails when the joined command contains this
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{alive: map[int]bool{}, children: map[int]int{}, cmdlines: map[int][]string{}, nextPID: 100}
}

var errFake = errors.New("fake failure")

func (f *fakeRunner) Run(_ context.Context, env []string, args ...string) (string, string, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	line := strings.Join(args, " ")
	if len(env) > 0 {
		line = "ENV[" + strings.Join(env, ",") + "] " + line
	}
	f.cmds = append(f.cmds, line)
	if f.failOn != "" && strings.Contains(line, f.failOn) {
		return "", "boom", 1, errFake
	}
	if args[0] == "nsenter" {
		return f.execOut, f.execErr, f.execCode, nil
	}
	return "", "", 0, nil
}

func (f *fakeRunner) Spawn(args ...string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.spawned = append(f.spawned, strings.Join(args, " "))
	pid := f.nextPID
	f.nextPID += 2
	f.alive[pid] = true
	f.alive[pid+1] = true
	f.children[pid] = pid + 1
	return pid, nil
}

func (f *fakeRunner) ChildOf(pid int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.children[pid]
	if !ok {
		return 0, errFake
	}
	return c, nil
}

func (f *fakeRunner) Alive(pid int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.alive[pid]
}

func (f *fakeRunner) Signal(pid int, sig syscall.Signal) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signals = append(f.signals, sig.String())
	// Killing the container init ends the namespace and its parent.
	for parent, child := range f.children {
		if child == pid || parent == pid {
			delete(f.alive, child)
			delete(f.alive, parent)
		}
	}
	return nil
}

func (f *fakeRunner) BootID() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bootID == "" {
		return "boot-1"
	}
	return f.bootID
}

func (f *fakeRunner) Cmdline(pid int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	q, ok := f.cmdlines[pid]
	if !ok {
		return initCmdline
	}
	c := q[0]
	if len(q) > 1 {
		f.cmdlines[pid] = q[1:]
	}
	return c
}

func (f *fakeRunner) joined() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.cmds, "\n") + "\n" + strings.Join(f.spawned, "\n")
}

func newTestRuntime(t *testing.T) (*Runtime, *fakeRunner) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "images", "alpine", "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "images", "alpine", "etc", "os-release"), []byte("lower\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := newFakeRunner()
	rt := &Runtime{Root: root, Runner: f, InitBinary: "/usr/local/bin/bases", StopTimeout: 0}
	return rt, f
}

func TestCreateAndConflict(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRuntime(t)
	ctx := context.Background()
	if err := rt.Create(ctx, "wiki", "ubuntu:24.04"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	ok, err := rt.Exists(ctx, "wiki")
	if err != nil || !ok {
		t.Fatalf("Exists = %v, %v; want true", ok, err)
	}
	var conflict *incus.ErrNameConflict
	if err := rt.Create(ctx, "wiki", "alpine"); !errors.As(err, &conflict) {
		t.Fatalf("second Create err = %v; want ErrNameConflict", err)
	}
	if st, _ := rt.State(ctx, "wiki"); st != StatusStopped {
		t.Fatalf("State = %q; want Stopped", st)
	}
}

func TestCreateUnknownImage(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRuntime(t)
	var nf *incus.ErrImageNotFound
	if err := rt.Create(context.Background(), "x", "fedora:40"); !errors.As(err, &nf) {
		t.Fatalf("err = %v; want ErrImageNotFound", err)
	}
}

func TestCreateRejectsBadName(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRuntime(t)
	for _, n := range []string{"", "../etc", "a b", "UPPER", strings.Repeat("a", 64)} {
		if err := rt.Create(context.Background(), n, "alpine"); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Create(%q) err = %v; want ErrInvalidName", n, err)
		}
	}
}

func TestIPAllocationIsUniqueAndReused(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRuntime(t)
	ctx := context.Background()
	for _, n := range []string{"a", "b", "c"} {
		if err := rt.Create(ctx, n, "alpine"); err != nil {
			t.Fatal(err)
		}
	}
	ips := map[string]string{}
	for _, n := range []string{"a", "b", "c"} {
		c, err := rt.load(n)
		if err != nil {
			t.Fatal(err)
		}
		ips[n] = c.IP
	}
	if ips["a"] != "10.0.3.2" || ips["b"] != "10.0.3.3" || ips["c"] != "10.0.3.4" {
		t.Fatalf("ips = %v", ips)
	}
	if err := rt.Destroy(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if err := rt.Create(ctx, "d", "alpine"); err != nil {
		t.Fatal(err)
	}
	c, _ := rt.load("d")
	if c.IP != "10.0.3.3" {
		t.Fatalf("d IP = %s; want reused 10.0.3.3", c.IP)
	}
}

func TestEnvMerges(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRuntime(t)
	ctx := context.Background()
	_ = rt.Create(ctx, "w", "alpine")
	_ = rt.SetEnv(ctx, "w", map[string]string{"A": "1", "B": "2"})
	_ = rt.SetEnv(ctx, "w", map[string]string{"B": "3"})
	env, err := rt.GetContainerEnv(ctx, "w")
	if err != nil {
		t.Fatal(err)
	}
	if env["A"] != "1" || env["B"] != "3" || len(env) != 2 {
		t.Fatalf("env = %v", env)
	}
}

func TestStartBuildsNetworkOverlayAndInit(t *testing.T) {
	t.Parallel()
	rt, f := newTestRuntime(t)
	ctx := context.Background()
	_ = rt.Create(ctx, "wiki", "alpine")
	_ = rt.AddDisk(ctx, "wiki", "wiki-data", "/var/lib/bases/wiki/data", "/var/lib/bases/wiki/data")
	if err := rt.Start(ctx, "wiki"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	all := f.joined()
	for _, want := range []string{
		"ip link add br0 type bridge",
		"ip netns add bases-wiki",
		"ip link add vb-wiki type veth peer name eth0 netns bases-wiki",
		"ip -n bases-wiki addr add 10.0.3.2/24 dev eth0",
		"ip -n bases-wiki route add default via 10.0.3.1",
		"mount -t overlay overlay -o lowerdir=" + filepath.Join(rt.Root, "images", "alpine"),
		"ip netns exec bases-wiki unshare --fork --pid --mount --uts --ipc --kill-child",
		"/var/lib/bases/wiki/data",
		"/.bases/init",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if st, _ := rt.State(ctx, "wiki"); st != StatusRunning {
		t.Fatalf("State = %q; want Running", st)
	}
	ip, err := rt.WaitForIP(ctx, "wiki", 0)
	if err != nil || ip != "10.0.3.2" {
		t.Fatalf("WaitForIP = %q, %v", ip, err)
	}
	// Starting again is a no-op.
	n := len(f.spawned)
	if err := rt.Start(ctx, "wiki"); err != nil || len(f.spawned) != n {
		t.Fatalf("second Start err=%v spawned=%d->%d", err, n, len(f.spawned))
	}
}

func TestExecPassesEnvAndResult(t *testing.T) {
	t.Parallel()
	rt, f := newTestRuntime(t)
	ctx := context.Background()
	_ = rt.Create(ctx, "w", "alpine")
	_ = rt.SetEnv(ctx, "w", map[string]string{"PORT": "3000"})
	f.execOut, f.execErr, f.execCode = "out", "err", 7
	var nr *incus.ErrNotRunning
	if _, _, _, err := rt.Exec(ctx, "w", []string{"true"}); !errors.As(err, &nr) {
		t.Fatalf("Exec stopped err = %v; want ErrNotRunning", err)
	}
	_ = rt.Start(ctx, "w")
	out, errOut, code, err := rt.Exec(ctx, "w", []string{"sh", "-c", "echo hi"})
	if err != nil || out != "out" || errOut != "err" || code != 7 {
		t.Fatalf("Exec = %q %q %d %v", out, errOut, code, err)
	}
	last := f.cmds[len(f.cmds)-1]
	for _, want := range []string{"nsenter -t 101 -m -u -i -n -p -r -w", "env -i", "PORT=3000", "HOME=/root", "sh -c echo hi"} {
		if !strings.Contains(last, want) {
			t.Errorf("exec cmd %q missing %q", last, want)
		}
	}
}

func TestStopAndDestroy(t *testing.T) {
	t.Parallel()
	rt, f := newTestRuntime(t)
	ctx := context.Background()
	_ = rt.Create(ctx, "w", "alpine")
	if err := rt.Stop(ctx, "w", false); err != nil {
		t.Fatalf("Stop on stopped: %v", err)
	}
	_ = rt.Start(ctx, "w")
	if err := rt.Destroy(ctx, "w"); !errors.Is(err, ErrRunning) {
		t.Fatalf("Destroy running err = %v; want ErrRunning", err)
	}
	if err := rt.Stop(ctx, "w", true); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if st, _ := rt.State(ctx, "w"); st != StatusStopped {
		t.Fatalf("State after stop = %q", st)
	}
	all := f.joined()
	for _, want := range []string{"umount -R " + filepath.Join(rt.Root, "c", "w", "root"), "ip netns del bases-w"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if err := rt.Destroy(ctx, "w"); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if ok, _ := rt.Exists(ctx, "w"); ok {
		t.Fatal("still exists after Destroy")
	}
	err := rt.Destroy(ctx, "w")
	if !incus.IsContainerNotFound(err) {
		t.Fatalf("Destroy missing err = %v; want IsContainerNotFound", err)
	}
	if err := rt.Stop(ctx, "w", true); !incus.IsContainerNotFound(err) {
		t.Fatalf("Stop missing err = %v; want IsContainerNotFound", err)
	}
}

func TestStartFailureRollsBack(t *testing.T) {
	t.Parallel()
	rt, f := newTestRuntime(t)
	ctx := context.Background()
	_ = rt.Create(ctx, "w", "alpine")
	f.failOn = "mount -t overlay"
	if err := rt.Start(ctx, "w"); err == nil {
		t.Fatal("Start succeeded; want error")
	}
	if !strings.Contains(f.joined(), "ip netns del bases-w") {
		t.Fatalf("netns not cleaned up:\n%s", f.joined())
	}
	if st, _ := rt.State(ctx, "w"); st != StatusStopped {
		t.Fatalf("State = %q", st)
	}
}

func TestReadFileFallsBackToLayers(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRuntime(t)
	ctx := context.Background()
	_ = rt.Create(ctx, "w", "alpine")
	b, err := rt.ReadFile("w", "/etc/os-release")
	if err != nil || string(b) != "lower\n" {
		t.Fatalf("lower read = %q, %v", b, err)
	}
	up := filepath.Join(rt.Root, "c", "w", "upper", "etc")
	_ = os.MkdirAll(up, 0o755)
	_ = os.WriteFile(filepath.Join(up, "os-release"), []byte("upper\n"), 0o644)
	b, err = rt.ReadFile("w", "/etc/os-release")
	if err != nil || string(b) != "upper\n" {
		t.Fatalf("upper read = %q, %v", b, err)
	}
	if _, err := rt.ReadFile("w", "/../../../etc/passwd"); err == nil {
		t.Fatal("path escape allowed")
	}
}

func TestSetIDMapIsNoop(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRuntime(t)
	ctx := context.Background()
	_ = rt.Create(ctx, "w", "alpine")
	if err := rt.SetIDMap(ctx, "w", 1000, 1000); err != nil {
		t.Fatal(err)
	}
}

// TestStartWaitsForInit guards the race where Start returned while the
// container's first process was still the setup shell in the host root.
func TestStartWaitsForInit(t *testing.T) {
	t.Parallel()
	rt, f := newTestRuntime(t)
	ctx := context.Background()
	_ = rt.Create(ctx, "w", "alpine")
	// Spawn will hand out parent 100, child 101.
	f.cmdlines[101] = []string{"sh -c set -e", "chroot /x /.bases/init __init", initCmdline}
	if err := rt.Start(ctx, "w"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	f.mu.Lock()
	left := f.cmdlines[101]
	f.mu.Unlock()
	if len(left) != 1 || left[0] != initCmdline {
		t.Fatalf("Start returned before init was running; remaining answers %v", left)
	}
}

// After a reboot a stale pid file may name an unrelated live process: the
// pid file carries the boot id, and a different boot id means stopped.
func TestStalePIDFromEarlierBootIsStopped(t *testing.T) {
	t.Parallel()
	rt, f := newTestRuntime(t)
	ctx := context.Background()
	_ = rt.Create(ctx, "w", "alpine")
	_ = rt.Start(ctx, "w")
	if st, _ := rt.State(ctx, "w"); st != StatusRunning {
		t.Fatalf("State = %q; want Running", st)
	}
	f.mu.Lock()
	f.bootID = "another-boot"
	f.mu.Unlock()
	if st, _ := rt.State(ctx, "w"); st != StatusStopped {
		t.Fatalf("State after reboot = %q; want Stopped", st)
	}
	n := len(f.spawned)
	if err := rt.Start(ctx, "w"); err != nil || len(f.spawned) != n+1 {
		t.Fatalf("Start after reboot: err=%v spawned %d->%d", err, n, len(f.spawned))
	}
}
