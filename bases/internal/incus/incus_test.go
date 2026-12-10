package incus

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lxc/incus/v6/shared/api"
)

var errNotYet = errors.New("not yet")
var errNotAvailable = errors.New("not available")

const sourceTypeImage = "image"

func TestImageSource_KnownRemote_Images(t *testing.T) {
	t.Parallel()
	src := imageSource("images:alpine/3.21")
	if src.Server != "https://images.linuxcontainers.org" {
		t.Errorf("Server: got %q, want %q", src.Server, "https://images.linuxcontainers.org")
	}
	if src.Protocol != "simplestreams" {
		t.Errorf("Protocol: got %q, want %q", src.Protocol, "simplestreams")
	}
	if src.Alias != "alpine/3.21" {
		t.Errorf("Alias: got %q, want %q", src.Alias, "alpine/3.21")
	}
	if src.Type != sourceTypeImage {
		t.Errorf("Type: got %q, want %q", src.Type, "image")
	}
}

func TestImageSource_KnownRemote_Ubuntu(t *testing.T) {
	t.Parallel()
	src := imageSource("ubuntu:24.04")
	if src.Server != "https://images.linuxcontainers.org" {
		t.Errorf("Server: got %q, want %q", src.Server, "https://images.linuxcontainers.org")
	}
	if src.Alias != "ubuntu/24.04" {
		t.Errorf("Alias: got %q, want %q", src.Alias, "ubuntu/24.04")
	}
}

// Unknown remotes fall back to a local alias lookup — no error.
func TestImageSource_UnknownRemote_FallsBackToLocalAlias(t *testing.T) {
	t.Parallel()
	src := imageSource("docker:alpine")
	if src.Type != sourceTypeImage {
		t.Errorf("Type: got %q, want %q", src.Type, "image")
	}
	// Falls back to treating the full ref as a local alias.
	if src.Alias != "docker:alpine" {
		t.Errorf("Alias: got %q, want %q", src.Alias, "docker:alpine")
	}
	if src.Server != "" {
		t.Errorf("Server should be empty for local alias fallback, got %q", src.Server)
	}
}

func TestImageSource_LocalAlias(t *testing.T) {
	t.Parallel()
	src := imageSource("my-local-alias")
	if src.Type != sourceTypeImage {
		t.Errorf("Type: got %q, want %q", src.Type, "image")
	}
	if src.Alias != "my-local-alias" {
		t.Errorf("Alias: got %q, want %q", src.Alias, "my-local-alias")
	}
	if src.Server != "" {
		t.Errorf("Server: got %q, want empty", src.Server)
	}
}

func TestWaitForIP_ImmediateSuccess(t *testing.T) {
	t.Parallel()
	calls := 0
	getIP := func(name string) (string, error) {
		calls++
		return "10.0.0.1", nil
	}

	ip, err := waitForIP(t.Context(), "test", 5*time.Second, getIP)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ip != "10.0.0.1" {
		t.Errorf("ip: got %q, want %q", ip, "10.0.0.1")
	}
	if calls != 1 {
		t.Errorf("calls: got %d, want 1", calls)
	}
}

func TestWaitForIP_RetryThenSuccess(t *testing.T) {
	t.Parallel()
	calls := 0
	getIP := func(name string) (string, error) {
		calls++
		if calls < 3 {
			return "", errNotYet
		}
		return "10.0.0.2", nil
	}

	ip, err := waitForIP(t.Context(), "test", 5*time.Second, getIP)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ip != "10.0.0.2" {
		t.Errorf("ip: got %q, want %q", ip, "10.0.0.2")
	}
	if calls < 3 {
		t.Errorf("calls: got %d, want >= 3", calls)
	}
}

func TestWaitForIP_Timeout(t *testing.T) {
	t.Parallel()
	getIP := func(name string) (string, error) {
		return "", errNotAvailable
	}

	_, err := waitForIP(t.Context(), "test", 600*time.Millisecond, getIP)
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
	if !errors.Is(err, errWaitIPTimeout) {
		t.Errorf("expected errWaitIPTimeout, got: %v", err)
	}
}

// WaitForIP must honor the caller's context: a cancelled parent context stops
// the polling loop immediately instead of waiting out the full timeout.
func TestWaitForIP_ParentContextCancelled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	getIP := func(name string) (string, error) {
		return "", errNotAvailable
	}

	start := time.Now()
	_, err := waitForIP(ctx, "test", 30*time.Second, getIP)
	if err == nil {
		t.Fatal("expected error after context cancel, got nil")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled in error chain, got: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("waitForIP took %s after cancel; should return immediately", elapsed)
	}
}

// --- Exec exit code extraction ---

// A missing "return" entry in exec operation metadata must be an error: it
// would otherwise report failed install tasks as exit 0 (success).
func TestExitCodeFromMetadata_MissingIsError(t *testing.T) {
	t.Parallel()
	_, err := exitCodeFromMetadata(map[string]any{})
	if err == nil {
		t.Fatal("expected error for missing exit code, got nil")
	}
	if !errors.Is(err, errMissingExitCode) {
		t.Errorf("expected errMissingExitCode, got: %v", err)
	}
}

func TestExitCodeFromMetadata_NilMetadataIsError(t *testing.T) {
	t.Parallel()
	_, err := exitCodeFromMetadata(nil)
	if !errors.Is(err, errMissingExitCode) {
		t.Errorf("expected errMissingExitCode for nil metadata, got: %v", err)
	}
}

func TestExitCodeFromMetadata_WrongTypeIsError(t *testing.T) {
	t.Parallel()
	_, err := exitCodeFromMetadata(map[string]any{"return": "42"})
	if !errors.Is(err, errMissingExitCode) {
		t.Errorf("expected errMissingExitCode for non-numeric exit code, got: %v", err)
	}
}

func TestExitCodeFromMetadata_Valid(t *testing.T) {
	t.Parallel()
	code, err := exitCodeFromMetadata(map[string]any{"return": float64(42)})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if code != 42 {
		t.Errorf("exit code: got %d, want 42", code)
	}
}

// --- deterministic IP selection ---

func ifaceWith(addrs ...api.InstanceStateNetworkAddress) api.InstanceStateNetwork {
	return api.InstanceStateNetwork{Addresses: addrs}
}

func inet(addr string) api.InstanceStateNetworkAddress {
	return api.InstanceStateNetworkAddress{Family: "inet", Address: addr, Scope: "global"}
}

func TestFirstIPv4_PrefersEth0(t *testing.T) {
	t.Parallel()
	network := map[string]api.InstanceStateNetwork{
		"docker0": ifaceWith(inet("172.17.0.1")),
		"eth0":    ifaceWith(inet("10.0.0.7")),
		"lo": ifaceWith(api.InstanceStateNetworkAddress{
			Family: "inet", Address: "127.0.0.1", Scope: "local",
		}),
	}
	if got := firstIPv4(network); got != "10.0.0.7" {
		t.Errorf("firstIPv4: got %q, want eth0 address %q", got, "10.0.0.7")
	}
}

func TestFirstIPv4_NoEth0_FallsBackInSortedOrder(t *testing.T) {
	t.Parallel()
	network := map[string]api.InstanceStateNetwork{
		"zzz0": ifaceWith(inet("192.168.9.9")),
		"aaa0": ifaceWith(inet("10.1.1.1")),
	}
	if got := firstIPv4(network); got != "10.1.1.1" {
		t.Errorf("firstIPv4: got %q, want first-sorted interface address %q", got, "10.1.1.1")
	}
}

func TestFirstIPv4_Eth0WithoutIPv4_FallsBack(t *testing.T) {
	t.Parallel()
	network := map[string]api.InstanceStateNetwork{
		"eth0": ifaceWith(api.InstanceStateNetworkAddress{
			Family: "inet6", Address: "fd42::1", Scope: "global",
		}),
		"eth1": ifaceWith(inet("10.2.2.2")),
	}
	if got := firstIPv4(network); got != "10.2.2.2" {
		t.Errorf("firstIPv4: got %q, want fallback address %q", got, "10.2.2.2")
	}
}

func TestFirstIPv4_SkipsLoopbackOnly(t *testing.T) {
	t.Parallel()
	network := map[string]api.InstanceStateNetwork{
		"lo": ifaceWith(api.InstanceStateNetworkAddress{
			Family: "inet", Address: "127.0.0.1", Scope: "local",
		}),
	}
	if got := firstIPv4(network); got != "" {
		t.Errorf("firstIPv4: got %q, want empty for loopback-only network", got)
	}
}

// --- error classification ---

func TestIsNameConflictErr(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"status conflict", api.StatusErrorf(http.StatusConflict, "boom"), true},
		{"message fallback", errors.New(`Instance "svc" already exists`), true},
		{"unrelated", errors.New("boom"), false},
	}
	for _, tc := range cases {
		if got := isNameConflictErr(tc.err); got != tc.want {
			t.Errorf("%s: isNameConflictErr(%v) = %v, want %v", tc.name, tc.err, got, tc.want)
		}
	}
}

func TestIsImageNotFoundOpErr(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"simplestreams wording", errors.New("The requested image couldn't be found"), true},
		{"generic not found", errors.New("Image not found"), true},
		{"unrelated", errors.New("boom"), false},
	}
	for _, tc := range cases {
		if got := isImageNotFoundOpErr(tc.err); got != tc.want {
			t.Errorf("%s: isImageNotFoundOpErr(%v) = %v, want %v", tc.name, tc.err, got, tc.want)
		}
	}
}

func TestIsNotRunningErr(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"bad request with message", api.StatusErrorf(http.StatusBadRequest, "Instance is not running"), true},
		{"message without status", errors.New("Instance is not running"), false},
		{"status without message", api.StatusErrorf(http.StatusBadRequest, "boom"), false},
	}
	for _, tc := range cases {
		if got := isNotRunningErr(tc.err); got != tc.want {
			t.Errorf("%s: isNotRunningErr(%v) = %v, want %v", tc.name, tc.err, got, tc.want)
		}
	}
}

func TestIsAlreadyStoppedMsg(t *testing.T) {
	t.Parallel()
	if !isAlreadyStoppedMsg(errors.New("The instance is already stopped")) {
		t.Error("expected match for Incus already-stopped wording")
	}
	if isAlreadyStoppedMsg(errors.New("boom")) {
		t.Error("unexpected match for unrelated error")
	}
}

// TestPinnedIncusErrorMessages verifies that the message substrings this
// package matches against still appear in the Incus dependency source. Error
// classification falls back to these strings where Incus reports failures
// only as text (operation errors carry no status code), so an Incus upgrade
// that rewords them must fail loudly here instead of silently breaking the
// typed-error contract.
func TestPinnedIncusErrorMessages(t *testing.T) {
	t.Parallel()
	out, err := exec.CommandContext(t.Context(),
		"go", "list", "-m", "-f", "{{.Dir}}", "github.com/lxc/incus/v6").Output()
	if err != nil {
		t.Skipf("cannot locate incus module dir via go list: %v", err)
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		t.Skip("go list reported no module dir for github.com/lxc/incus/v6")
	}

	missing := map[string]bool{
		msgAlreadyExists:  true,
		msgImageNotFound:  true,
		msgAlreadyStopped: true,
		msgNotRunning:     true,
		msgNotFound:       true,
	}
	walkErr := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if len(missing) == 0 {
			return fs.SkipAll
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		content, readErr := os.ReadFile(path) //nolint:gosec // path comes from the Go module cache walk
		if readErr != nil {
			return readErr
		}
		src := string(content)
		for msg := range missing {
			if strings.Contains(src, msg) {
				delete(missing, msg)
			}
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("walking incus module source: %v", walkErr)
	}
	for msg := range missing {
		t.Errorf("pinned error message %q no longer appears in the incus dependency source; "+
			"its wording may have changed — update the matching in internal/incus", msg)
	}
}
