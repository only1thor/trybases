// Package guestrt is a small Incus-shaped container runtime for running bases
// inside a single Linux machine without Incus (the unkernel browser demo).
//
// Each container is an overlay root over a shared read-only image, its own
// network namespace on bridge br0 (10.0.3.0/24), and a persistent init process
// in fresh PID/mount/UTS/IPC namespaces. Exec enters those namespaces with
// nsenter, so processes started in the background outlive the Exec, as in an
// Incus container. It implements the IncusClient interfaces of the install,
// lifecycle and healthcheck packages.
package guestrt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/lxc/incus/v6/shared/api"

	"bases/internal/incus"
)

// Status strings match Incus' so callers comparing against them keep working.
const (
	StatusRunning = "Running"
	StatusStopped = "Stopped"
)

// Network layout.
const (
	bridgeName = "br0"
	subnetBase = "10.0.3."
	gatewayIP  = subnetBase + "1"
	firstHost  = 2
	lastHost   = 254
)

// ErrInvalidName is returned for container names that are not DNS labels.
var ErrInvalidName = errors.New("invalid container name")

// ErrRunning is returned by Destroy when the container is still running.
var ErrRunning = errors.New("container is running")

// ErrNoFreeIP is returned when the subnet is exhausted.
var ErrNoFreeIP = errors.New("no free IP address in " + subnetBase + "0/24")

// initCmdline is the container init's argv once it runs inside the container.
const initCmdline = "/.bases/init __init"

// errInitNotFound is returned when the container's init process cannot be found.
var errInitNotFound = errors.New("container init process not found")

var nameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Runner executes host commands. The real implementation is ExecRunner; tests
// use a fake.
type Runner interface {
	// Run runs a command to completion. env, if non-nil, replaces the environment.
	// A non-zero exit is reported through exitCode with a nil error; err is for
	// failures to run at all — except that Run returns an error for non-zero
	// exits too when used for setup steps via Runtime.run.
	Run(ctx context.Context, env []string, args ...string) (stdout, stderr string, exitCode int, err error)
	// Spawn starts a long-lived detached process and returns its PID.
	Spawn(args ...string) (int, error)
	// ChildOf returns the PID of a child of pid.
	ChildOf(pid int) (int, error)
	// Alive reports whether pid is a live process.
	Alive(pid int) bool
	// Signal sends sig to pid.
	Signal(pid int, sig syscall.Signal) error
	// Cmdline returns the process's argv joined with spaces ("" if gone).
	Cmdline(pid int) string
	// BootID identifies the current boot of the machine (pids do not survive one).
	BootID() string
}

// Runtime is the guest container runtime.
type Runtime struct {
	Root        string        // state directory, e.g. /var/lib/bases/rt
	Runner      Runner        // command runner
	InitBinary  string        // path of the bases binary, bind-mounted as the container init
	StopTimeout time.Duration // grace period before SIGKILL on a non-forced Stop
	// Images maps an image reference prefix to a directory under Root/images.
	// Nil means DefaultImages.
	Images map[string]string

	mu sync.Mutex
}

// DefaultImages maps the image references Basefiles use to the single baked
// Alpine rootfs of the demo image.
var DefaultImages = map[string]string{
	"alpine":        "alpine",
	"images:alpine": "alpine",
	"ubuntu":        "alpine",
	"images:ubuntu": "alpine",
	"debian":        "alpine",
	"images:debian": "alpine",
}

// New returns a Runtime using the real command runner.
func New(root, initBinary string) *Runtime {
	return &Runtime{Root: root, Runner: ExecRunner{}, InitBinary: initBinary, StopTimeout: 10 * time.Second}
}

// container is the persisted state of one container.
type container struct {
	Name    string            `json:"name"`
	Image   string            `json:"image"`    // reference given to Create
	ImageID string            `json:"image_id"` // directory under images/
	IP      string            `json:"ip"`
	Env     map[string]string `json:"env"`
	Disks   []disk            `json:"disks"`
	Created time.Time         `json:"created"`
}

type disk struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Target string `json:"target"`
}

func (r *Runtime) dir(name string) string    { return filepath.Join(r.Root, "c", name) }
func (r *Runtime) rootfs(name string) string { return filepath.Join(r.dir(name), "root") }
func netns(name string) string               { return "bases-" + name }

// vethName is the host-side veth name; interface names are limited to 15 bytes.
func vethName(name string) string {
	n := "vb-" + name
	if len(n) > 15 {
		n = n[:15]
	}
	return n
}

func notFound(name string) error {
	return api.StatusErrorf(http.StatusNotFound, "container %q not found", name)
}

func (r *Runtime) load(name string) (*container, error) {
	if !nameRE.MatchString(name) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidName, name)
	}
	b, err := os.ReadFile(filepath.Join(r.dir(name), "config.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, notFound(name)
	}
	if err != nil {
		return nil, fmt.Errorf("reading container %q: %w", name, err)
	}
	var c container
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parsing container %q: %w", name, err)
	}
	if c.Env == nil {
		c.Env = map[string]string{}
	}
	return &c, nil
}

func (r *Runtime) save(c *container) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding container %q: %w", c.Name, err)
	}
	p := filepath.Join(r.dir(c.Name), "config.json")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("writing container %q: %w", c.Name, err)
	}
	if err := os.Rename(tmp, p); err != nil {
		return fmt.Errorf("writing container %q: %w", c.Name, err)
	}
	return nil
}

func (r *Runtime) resolveImage(ref string) (string, bool) {
	images := r.Images
	if images == nil {
		images = DefaultImages
	}
	base, _, _ := strings.Cut(ref, ":")
	if strings.HasPrefix(ref, "images:") {
		rest := strings.TrimPrefix(ref, "images:")
		b, _, _ := strings.Cut(rest, "/")
		base = "images:" + b
	}
	if id, ok := images[ref]; ok {
		return id, true
	}
	id, ok := images[base]
	return id, ok
}

func (r *Runtime) allocIP() (string, error) {
	used := map[string]bool{}
	entries, err := os.ReadDir(filepath.Join(r.Root, "c"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("listing containers: %w", err)
	}
	for _, e := range entries {
		if c, err := r.load(e.Name()); err == nil {
			used[c.IP] = true
		}
	}
	for i := firstHost; i <= lastHost; i++ {
		ip := subnetBase + strconv.Itoa(i)
		if !used[ip] {
			return ip, nil
		}
	}
	return "", ErrNoFreeIP
}

// Create creates a stopped container from image.
func (r *Runtime) Create(_ context.Context, name, image string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !nameRE.MatchString(name) {
		return fmt.Errorf("%w: %q", ErrInvalidName, name)
	}
	if _, err := os.Stat(r.dir(name)); err == nil {
		return &incus.ErrNameConflict{Name: name}
	}
	id, ok := r.resolveImage(image)
	if !ok {
		return &incus.ErrImageNotFound{Image: image}
	}
	if st, err := os.Stat(filepath.Join(r.Root, "images", id)); err != nil || !st.IsDir() {
		return &incus.ErrImageNotFound{Image: image}
	}
	ip, err := r.allocIP()
	if err != nil {
		return err
	}
	for _, d := range []string{"upper", "work", "root"} {
		if err := os.MkdirAll(filepath.Join(r.dir(name), d), 0o755); err != nil {
			return fmt.Errorf("creating container %q: %w", name, err)
		}
	}
	return r.save(&container{Name: name, Image: image, ImageID: id, IP: ip, Env: map[string]string{}, Created: time.Now().UTC()})
}

// Exists reports whether the container exists.
func (r *Runtime) Exists(_ context.Context, name string) (bool, error) {
	_, err := r.load(name)
	if incus.IsContainerNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

// SetEnv merges env into the container's environment.
func (r *Runtime) SetEnv(_ context.Context, name string, env map[string]string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.load(name)
	if err != nil {
		return err
	}
	maps.Copy(c.Env, env)
	return r.save(c)
}

// GetContainerEnv returns the container's configured environment.
func (r *Runtime) GetContainerEnv(_ context.Context, name string) (map[string]string, error) {
	c, err := r.load(name)
	if err != nil {
		return nil, err
	}
	return c.Env, nil
}

// AddDisk records a bind mount of host source at target, applied on Start.
func (r *Runtime) AddDisk(_ context.Context, name, diskName, source, target string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.load(name)
	if err != nil {
		return err
	}
	c.Disks = slices.DeleteFunc(c.Disks, func(d disk) bool { return d.Name == diskName })
	c.Disks = append(c.Disks, disk{Name: diskName, Source: source, Target: target})
	return r.save(c)
}

// SetIDMap is a no-op: the guest runs everything as root without user namespaces.
func (r *Runtime) SetIDMap(_ context.Context, name string, _, _ int) error {
	_, err := r.load(name)
	return err
}

// initPID returns the host PID of the container's init, or 0 if not running.
func (r *Runtime) initPID(name string) int {
	b, err := os.ReadFile(filepath.Join(r.dir(name), "pid"))
	if err != nil {
		return 0
	}
	// "<pid> <boot id>": a pid from an earlier boot names nothing of ours.
	fields := strings.Fields(string(b))
	if len(fields) != 2 || fields[1] != r.Runner.BootID() {
		return 0
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil || pid <= 0 || !r.Runner.Alive(pid) {
		return 0
	}
	return pid
}

// State returns "Running" or "Stopped".
func (r *Runtime) State(_ context.Context, name string) (string, error) {
	if _, err := r.load(name); err != nil {
		return "", err
	}
	if r.initPID(name) != 0 {
		return StatusRunning, nil
	}
	return StatusStopped, nil
}

// run runs a setup command and turns a non-zero exit into an error.
func (r *Runtime) run(ctx context.Context, args ...string) error {
	_, stderr, code, err := r.Runner.Run(ctx, nil, args...)
	if err != nil {
		return fmt.Errorf("%s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(stderr))
	}
	if code != 0 {
		return fmt.Errorf("%s: exit %d: %s: %w", strings.Join(args, " "), code, strings.TrimSpace(stderr), errCommandFailed)
	}
	return nil
}

// errCommandFailed wraps non-zero exits of setup commands.
var errCommandFailed = errors.New("command failed")

// ensureBridge creates br0 with the gateway address if missing.
func (r *Runtime) ensureBridge(ctx context.Context) error {
	if _, _, code, err := r.Runner.Run(ctx, nil, "ip", "link", "show", bridgeName); err == nil && code == 0 && r.bridgeKnown() {
		return nil
	}
	_ = r.run(ctx, "ip", "link", "add", bridgeName, "type", "bridge")
	_ = r.run(ctx, "ip", "addr", "add", gatewayIP+"/24", "dev", bridgeName)
	if err := r.run(ctx, "ip", "link", "set", bridgeName, "up"); err != nil {
		return err
	}
	_ = os.WriteFile("/proc/sys/net/ipv4/ip_forward", []byte("1"), 0o644)
	_ = os.WriteFile(filepath.Join(r.Root, ".bridge"), nil, 0o644)
	return nil
}

// bridgeKnown reports whether this runtime already configured the bridge
// (the fake runner reports every link as existing).
func (r *Runtime) bridgeKnown() bool {
	_, err := os.Stat(filepath.Join(r.Root, ".bridge"))
	return err == nil
}

func (r *Runtime) teardownNet(ctx context.Context, name string) {
	_ = r.run(ctx, "ip", "link", "del", vethName(name))
	_ = r.run(ctx, "ip", "netns", "del", netns(name))
}

func (r *Runtime) setupNet(ctx context.Context, c *container) error {
	if err := r.ensureBridge(ctx); err != nil {
		return err
	}
	ns, veth := netns(c.Name), vethName(c.Name)
	r.teardownNet(ctx, c.Name) // leftovers from a crash
	steps := [][]string{
		{"ip", "netns", "add", ns},
		{"ip", "link", "add", veth, "type", "veth", "peer", "name", "eth0", "netns", ns},
		{"ip", "link", "set", veth, "master", bridgeName, "up"},
		{"ip", "-n", ns, "link", "set", "lo", "up"},
		{"ip", "-n", ns, "addr", "add", c.IP + "/24", "dev", "eth0"},
		{"ip", "-n", ns, "link", "set", "eth0", "up"},
		{"ip", "-n", ns, "route", "add", "default", "via", gatewayIP},
	}
	for _, s := range steps {
		if err := r.run(ctx, s...); err != nil {
			return err
		}
	}
	return nil
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// initScript runs in the container's new mount namespace before chroot.
func (r *Runtime) initScript(c *container) string {
	root := r.rootfs(c.Name)
	var b strings.Builder
	b.WriteString("set -e\n")
	fmt.Fprintf(&b, "R=%s\n", shQuote(root))
	b.WriteString(`mkdir -p "$R/dev" "$R/tmp" "$R/proc" "$R/.bases" "$R/etc"` + "\n")
	b.WriteString(`mount --rbind /dev "$R/dev"` + "\n")
	b.WriteString(`mount -t tmpfs -o mode=1777 tmpfs "$R/tmp"` + "\n")
	b.WriteString(`[ -e "$R/etc/resolv.conf" ] || cp /etc/resolv.conf "$R/etc/resolv.conf" 2>/dev/null || true` + "\n")
	for _, d := range c.Disks {
		fmt.Fprintf(&b, "mkdir -p %s \"$R\"%s\nmount --bind %s \"$R\"%s\n",
			shQuote(d.Source), shQuote(d.Target), shQuote(d.Source), shQuote(d.Target))
	}
	fmt.Fprintf(&b, "touch \"$R/.bases/init\"\nmount --bind %s \"$R/.bases/init\"\n", shQuote(r.InitBinary))
	fmt.Fprintf(&b, "hostname %s\n", shQuote(c.Name))
	b.WriteString(`exec chroot "$R" /.bases/init __init` + "\n")
	return b.String()
}

// Start starts the container. Starting a running container is a no-op.
func (r *Runtime) Start(ctx context.Context, name string) (err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.load(name)
	if err != nil {
		return err
	}
	if r.initPID(name) != 0 {
		return nil
	}
	root := r.rootfs(name)
	defer func() {
		if err != nil {
			_ = r.run(context.WithoutCancel(ctx), "umount", "-R", root)
			r.teardownNet(context.WithoutCancel(ctx), name)
		}
	}()
	if err = r.setupNet(ctx, c); err != nil {
		return fmt.Errorf("starting %q: network: %w", name, err)
	}
	lower := filepath.Join(r.Root, "images", c.ImageID)
	opts := fmt.Sprintf("lowerdir=%s,upperdir=%s,workdir=%s", lower, filepath.Join(r.dir(name), "upper"), filepath.Join(r.dir(name), "work"))
	if err = r.run(ctx, "mount", "-t", "overlay", "overlay", "-o", opts, root); err != nil {
		return fmt.Errorf("starting %q: rootfs: %w", name, err)
	}
	parent, err := r.Runner.Spawn("ip", "netns", "exec", netns(name),
		"unshare", "--fork", "--pid", "--mount", "--uts", "--ipc", "--kill-child",
		"--mount-proc="+filepath.Join(root, "proc"),
		"sh", "-c", r.initScript(c))
	if err != nil {
		return fmt.Errorf("starting %q: init: %w", name, err)
	}
	// The container init is unshare's forked child. It first runs the setup
	// script in the host root and only then execs chroot + init, so wait until
	// it is the init: an Exec before that would run outside the container.
	var pid int
	deadline := time.Now().Add(10 * time.Second)
	for {
		if pid, err = r.Runner.ChildOf(parent); err == nil && r.Runner.Cmdline(pid) == initCmdline {
			break
		}
		if time.Now().After(deadline) || !r.Runner.Alive(parent) {
			_ = r.Runner.Signal(parent, syscall.SIGKILL)
			return fmt.Errorf("starting %q: %w", name, errInitNotFound)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err = os.WriteFile(filepath.Join(r.dir(name), "pid"), []byte(strconv.Itoa(pid)+" "+r.Runner.BootID()), 0o600); err != nil {
		_ = r.Runner.Signal(pid, syscall.SIGKILL)
		return fmt.Errorf("starting %q: %w", name, err)
	}
	return nil
}

// Stop stops the container: SIGTERM, then SIGKILL after StopTimeout (at once
// when force). Stopping a stopped container is a no-op.
func (r *Runtime) Stop(ctx context.Context, name string, force bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.load(name); err != nil {
		return err
	}
	if pid := r.initPID(name); pid != 0 {
		wait := r.StopTimeout
		if force {
			wait = 0
		} else {
			_ = r.Runner.Signal(pid, syscall.SIGTERM)
		}
		deadline := time.Now().Add(wait)
		for r.Runner.Alive(pid) && time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return fmt.Errorf("stopping %q: %w", name, ctx.Err())
			case <-time.After(50 * time.Millisecond):
			}
		}
		if r.Runner.Alive(pid) {
			_ = r.Runner.Signal(pid, syscall.SIGKILL)
		}
		for i := 0; i < 100 && r.Runner.Alive(pid); i++ {
			time.Sleep(20 * time.Millisecond)
		}
	}
	_ = os.Remove(filepath.Join(r.dir(name), "pid"))
	_ = r.run(ctx, "umount", "-R", r.rootfs(name))
	r.teardownNet(ctx, name)
	return nil
}

// Destroy removes a stopped container and its writable layer.
func (r *Runtime) Destroy(_ context.Context, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.load(name); err != nil {
		return err
	}
	if r.initPID(name) != 0 {
		return fmt.Errorf("destroying %q: %w", name, ErrRunning)
	}
	if err := os.RemoveAll(r.dir(name)); err != nil {
		return fmt.Errorf("destroying %q: %w", name, err)
	}
	return nil
}

// baseEnv is applied to every Exec before the container's own environment.
var baseEnv = []string{
	"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
	"HOME=/root",
	"TERM=xterm",
	"LANG=C.UTF-8",
}

// Exec runs command inside the running container.
func (r *Runtime) Exec(ctx context.Context, name string, command []string) (string, string, int, error) {
	c, err := r.load(name)
	if err != nil {
		return "", "", 0, err
	}
	pid := r.initPID(name)
	if pid == 0 {
		return "", "", 0, &incus.ErrNotRunning{Name: name}
	}
	args := []string{"nsenter", "-t", strconv.Itoa(pid), "-m", "-u", "-i", "-n", "-p", "-r", "-w", "--", "env", "-i"}
	args = append(args, baseEnv...)
	for _, k := range slices.Sorted(maps.Keys(c.Env)) {
		args = append(args, k+"="+c.Env[k])
	}
	args = append(args, command...)
	stdout, stderr, code, err := r.Runner.Run(ctx, nil, args...)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", "", 0, ctxErr
		}
		return stdout, stderr, code, fmt.Errorf("exec on %q: %w", name, err)
	}
	return stdout, stderr, code, nil
}

// GetIP returns the container's IP while it is running.
func (r *Runtime) GetIP(_ context.Context, name string) (string, error) {
	c, err := r.load(name)
	if err != nil {
		return "", err
	}
	if r.initPID(name) == 0 {
		return "", &incus.ErrNotRunning{Name: name}
	}
	return c.IP, nil
}

// WaitForIP returns the IP once the container is running, polling until timeout.
func (r *Runtime) WaitForIP(ctx context.Context, name string, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	for {
		ip, err := r.GetIP(ctx, name)
		if err == nil {
			return ip, nil
		}
		if incus.IsContainerNotFound(err) || time.Now().After(deadline) {
			return "", fmt.Errorf("waiting for IP on %q: %w", name, err)
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("waiting for IP on %q: %w", name, ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// ReadFile reads path from the container's filesystem (running or not).
func (r *Runtime) ReadFile(name, path string) ([]byte, error) {
	c, err := r.load(name)
	if err != nil {
		return nil, err
	}
	rel := filepath.Clean("/" + path)
	var dirs []string
	if r.initPID(name) != 0 {
		dirs = append(dirs, r.rootfs(name))
	}
	dirs = append(dirs, filepath.Join(r.dir(name), "upper"), filepath.Join(r.Root, "images", c.ImageID))
	var lastErr error
	for _, d := range dirs {
		b, err := os.ReadFile(filepath.Join(d, rel))
		if err == nil {
			return b, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("reading %s in %q: %w", path, name, lastErr)
}
