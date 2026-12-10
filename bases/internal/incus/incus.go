package incus

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	incusclient "github.com/lxc/incus/v6/client"
	"github.com/lxc/incus/v6/shared/api"
)

// ErrImageNotFound is returned when Create is called with an image reference
// that Incus cannot resolve.
type ErrImageNotFound struct{ Image string }

func (e *ErrImageNotFound) Error() string {
	return fmt.Sprintf("incus: image not found: %q", e.Image)
}

// ErrNameConflict is returned when Create is called with a name that already exists.
type ErrNameConflict struct{ Name string }

func (e *ErrNameConflict) Error() string {
	return fmt.Sprintf("incus: container already exists: %q", e.Name)
}

// ErrNotRunning is returned when Exec is called on a stopped container.
type ErrNotRunning struct{ Name string }

func (e *ErrNotRunning) Error() string {
	return fmt.Sprintf("incus: container not running: %q", e.Name)
}

// IsContainerNotFound reports whether err represents a 404 "container not found"
// response from the Incus API.
func IsContainerNotFound(err error) bool {
	return api.StatusErrorCheck(err, http.StatusNotFound)
}

// errNoIPv4Address is returned when no non-loopback IPv4 address is found.
var errNoIPv4Address = errors.New("no IPv4 address available")

// errWaitIPTimeout is returned when WaitForIP times out before an address appears.
var errWaitIPTimeout = errors.New("timed out waiting for IP")

// errMissingExitCode is returned when an exec operation completes but Incus
// did not report a numeric exit code in the operation metadata. Treating
// this as exit 0 would silently report failed tasks as successful.
var errMissingExitCode = errors.New("exec operation metadata missing exit code")

// statusStopped is the Incus status string for a stopped instance.
const statusStopped = "Stopped"

// Incus reports several failure modes only through human-readable message
// text: operation errors arrive as plain strings with no status code or
// typed error attached. Where a status code IS available (initial API
// responses), classification prefers api.StatusErrorCheck and uses these
// substrings only as a documented fallback. The wording is pinned to
// github.com/lxc/incus/v6 and verified by TestPinnedIncusErrorMessages, so
// an Incus upgrade that rewords a message fails loudly in CI instead of
// silently breaking the typed-error contract.
const (
	msgAlreadyExists  = "already exists"    // e.g. `Instance "x" already exists`
	msgNotFound       = "not found"         // generic image lookup failures
	msgImageNotFound  = "couldn't be found" // "The requested image couldn't be found"
	msgAlreadyStopped = "already stopped"   // "The instance is already stopped"
	msgNotRunning     = "not running"       // "Instance is not running"
)

// isNameConflictErr reports whether err indicates the container name is
// already taken. Prefers the typed 409 status; falls back to message text.
func isNameConflictErr(err error) bool {
	return api.StatusErrorCheck(err, http.StatusConflict) ||
		strings.Contains(err.Error(), msgAlreadyExists)
}

// isImageNotFoundOpErr reports whether an operation error indicates the
// image could not be resolved. Operation errors carry no status code, so
// this relies on the pinned message text only.
func isImageNotFoundOpErr(err error) bool {
	return strings.Contains(err.Error(), msgNotFound) ||
		strings.Contains(err.Error(), msgImageNotFound)
}

// isNotRunningErr reports whether err indicates an exec was attempted on a
// container that is not running.
func isNotRunningErr(err error) bool {
	return api.StatusErrorCheck(err, http.StatusBadRequest) &&
		strings.Contains(err.Error(), msgNotRunning)
}

// isAlreadyStoppedMsg reports whether the error text matches the Incus
// already-stopped wording. Used only as a fallback when the explicit state
// check in Stop cannot run.
func isAlreadyStoppedMsg(err error) bool {
	return strings.Contains(err.Error(), msgAlreadyStopped)
}

// knownRemotes maps Incus remote names to their server URL and protocol.
// "ubuntu" routes through images.linuxcontainers.org with a "ubuntu/" alias prefix,
// matching what the incus CLI does when the ubuntu simplestreams remote is not configured.
var knownRemotes = map[string]struct {
	server      string
	protocol    string
	aliasPrefix string
}{
	"ubuntu": {"https://images.linuxcontainers.org", "simplestreams", "ubuntu/"},
	"images": {"https://images.linuxcontainers.org", "simplestreams", ""},
}

// imageSource parses an image reference like "ubuntu:24.04" or "images:debian/13"
// into an Incus InstanceSource. Unknown remotes fall back to a local alias lookup.
func imageSource(ref string) api.InstanceSource {
	if remoteName, alias, ok := strings.Cut(ref, ":"); ok {
		if remote, found := knownRemotes[remoteName]; found {
			return api.InstanceSource{
				Type:     "image",
				Server:   remote.server,
				Protocol: remote.protocol,
				Alias:    remote.aliasPrefix + alias,
			}
		}
	}
	return api.InstanceSource{Type: "image", Alias: ref}
}

// Client wraps the Incus Go client and exposes the methods bases needs.
//
// All methods accept a context. For methods backed by Incus operations the
// context cancels the wait (the server-side operation itself keeps running);
// for plain GET/PUT calls the underlying Incus client API does not accept a
// context, so cancellation is only checked before issuing the call.
type Client struct {
	c incusclient.InstanceServer
}

// New connects to the local Incus daemon via Unix socket and returns a Client.
func New() (*Client, error) {
	c, err := incusclient.ConnectIncusUnix("", nil)
	if err != nil {
		return nil, fmt.Errorf("connecting to Incus daemon: %w", err)
	}
	return &Client{c: c}, nil
}

// Create creates a new container from the given image reference.
// The container is created but not started.
func (c *Client) Create(ctx context.Context, name, image string) error {
	op, err := c.c.CreateInstance(api.InstancesPost{
		Name:   name,
		Type:   api.InstanceTypeContainer,
		Source: imageSource(image),
	})
	if err != nil {
		if isNameConflictErr(err) {
			return &ErrNameConflict{Name: name}
		}
		if api.StatusErrorCheck(err, http.StatusNotFound) {
			return &ErrImageNotFound{Image: image}
		}
		return fmt.Errorf("creating container %q: %w", name, err)
	}
	if err := op.WaitContext(ctx); err != nil {
		if ctx.Err() == nil && isImageNotFoundOpErr(err) {
			return &ErrImageNotFound{Image: image}
		}
		return fmt.Errorf("waiting for container creation %q: %w", name, err)
	}
	return nil
}

// SetIDMap configures raw.idmap on a stopped container so that the given host
// UID/GID maps to the same UID/GID inside the container. This allows the host
// owner to write files that the container process can read.
func (c *Client) SetIDMap(ctx context.Context, name string, uid, gid int) error {
	inst, etag, err := c.c.GetInstance(name)
	if err != nil {
		return fmt.Errorf("getting instance %q: %w", name, err)
	}
	if inst.Config == nil {
		inst.Config = make(map[string]string)
	}
	inst.Config["raw.idmap"] = fmt.Sprintf("uid %d %d\ngid %d %d", uid, uid, gid, gid)
	op, err := c.c.UpdateInstance(name, inst.Writable(), etag)
	if err != nil {
		return fmt.Errorf("setting idmap on %q: %w", name, err)
	}
	if err := op.WaitContext(ctx); err != nil {
		return fmt.Errorf("waiting for idmap on %q: %w", name, err)
	}
	return nil
}

// Exists returns true if a container with the given name exists in any state.
func (c *Client) Exists(ctx context.Context, name string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("checking existence of %q: %w", name, err)
	}
	_, _, err := c.c.GetInstance(name)
	if err != nil {
		if api.StatusErrorCheck(err, http.StatusNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("checking existence of %q: %w", name, err)
	}
	return true, nil
}

// Start starts a stopped container and waits for the operation to complete.
func (c *Client) Start(ctx context.Context, name string) error {
	op, err := c.c.UpdateInstanceState(name, api.InstanceStatePut{
		Action:  "start",
		Timeout: -1,
	}, "")
	if err != nil {
		return fmt.Errorf("starting container %q: %w", name, err)
	}
	if err := op.WaitContext(ctx); err != nil {
		return fmt.Errorf("waiting for container start %q: %w", name, err)
	}
	return nil
}

// Stop stops a running container. If force is true, sends SIGKILL immediately.
// If the container is already stopped, returns nil. The already-stopped case
// is detected by checking the container state explicitly rather than relying
// on Incus error wording; the message match is kept only as a fallback for
// when the state lookup itself fails.
func (c *Client) Stop(ctx context.Context, name string, force bool) error {
	op, err := c.c.UpdateInstanceState(name, api.InstanceStatePut{
		Action:  "stop",
		Timeout: -1,
		Force:   force,
	}, "")
	if err != nil {
		if c.isStopped(name) || isAlreadyStoppedMsg(err) {
			return nil
		}
		return fmt.Errorf("stopping container %q: %w", name, err)
	}
	if err := op.WaitContext(ctx); err != nil {
		// Don't mask cancellation as success: the container may still be running.
		if ctx.Err() == nil && (c.isStopped(name) || isAlreadyStoppedMsg(err)) {
			return nil
		}
		return fmt.Errorf("waiting for container stop %q: %w", name, err)
	}
	return nil
}

// isStopped reports whether the container is currently in the Stopped state.
// Returns false on any state lookup failure.
func (c *Client) isStopped(name string) bool {
	state, _, err := c.c.GetInstanceState(name)
	return err == nil && state.Status == statusStopped
}

// Destroy deletes a container. The container must be stopped first.
func (c *Client) Destroy(ctx context.Context, name string) error {
	op, err := c.c.DeleteInstance(name)
	if err != nil {
		return fmt.Errorf("deleting container %q: %w", name, err)
	}
	if err := op.WaitContext(ctx); err != nil {
		return fmt.Errorf("waiting for container deletion %q: %w", name, err)
	}
	return nil
}

// SetEnv patches the container's environment variable config keys.
// It must be called after Create and before Start.
func (c *Client) SetEnv(ctx context.Context, name string, env map[string]string) error {
	inst, etag, err := c.c.GetInstance(name)
	if err != nil {
		return fmt.Errorf("getting instance %q: %w", name, err)
	}
	if inst.Config == nil {
		inst.Config = make(map[string]string)
	}
	for k, v := range env {
		inst.Config["environment."+k] = v
	}
	op, err := c.c.UpdateInstance(name, inst.Writable(), etag)
	if err != nil {
		return fmt.Errorf("updating instance %q config: %w", name, err)
	}
	if err := op.WaitContext(ctx); err != nil {
		return fmt.Errorf("waiting for instance %q config update: %w", name, err)
	}
	return nil
}

// AddDisk adds a directory bind-mount disk device to a stopped container.
// diskName is the device name (e.g. "pocket-id-data"), source is the host path,
// target is the path inside the container.
func (c *Client) AddDisk(ctx context.Context, name, diskName, source, target string) error {
	inst, etag, err := c.c.GetInstance(name)
	if err != nil {
		return fmt.Errorf("getting instance %q: %w", name, err)
	}
	if inst.Devices == nil {
		inst.Devices = make(map[string]map[string]string)
	}
	inst.Devices[diskName] = map[string]string{
		"type":   "disk",
		"source": source,
		"path":   target,
	}
	op, err := c.c.UpdateInstance(name, inst.Writable(), etag)
	if err != nil {
		return fmt.Errorf("adding disk %q to instance %q: %w", diskName, name, err)
	}
	if err := op.WaitContext(ctx); err != nil {
		return fmt.Errorf("waiting for disk add on %q: %w", name, err)
	}
	return nil
}

// Exec runs a command inside a running container. If ctx is cancelled before
// the process exits, Exec returns ctx.Err() immediately. The underlying Incus
// operation continues server-side until the container is stopped.
func (c *Client) Exec(ctx context.Context, name string, command []string) (string, string, int, error) {
	var stdoutBuf, stderrBuf bytes.Buffer

	op, err := c.c.ExecInstance(name, api.InstanceExecPost{
		Command:     command,
		WaitForWS:   true,
		Interactive: false,
	}, &incusclient.InstanceExecArgs{
		Stdout: &stdoutBuf,
		Stderr: &stderrBuf,
	})
	if err != nil {
		if isNotRunningErr(err) {
			return "", "", 0, &ErrNotRunning{Name: name}
		}
		return "", "", 0, fmt.Errorf("exec on %q: %w", name, err)
	}

	if err := op.WaitContext(ctx); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", "", 0, ctxErr
		}
		return "", "", 0, fmt.Errorf("waiting for exec on %q: %w", name, err)
	}

	// Extract exit code from operation metadata. A missing exit code is an
	// error — defaulting to 0 would report failed tasks as successful.
	exitCode, err := exitCodeFromMetadata(op.Get().Metadata)
	if err != nil {
		return stdoutBuf.String(), stderrBuf.String(), 0, fmt.Errorf("exec on %q: %w", name, err)
	}

	return stdoutBuf.String(), stderrBuf.String(), exitCode, nil
}

// exitCodeFromMetadata extracts the process exit code from exec operation
// metadata. Returns errMissingExitCode when the "return" entry is absent or
// not a number.
func exitCodeFromMetadata(metadata map[string]any) (int, error) {
	rc, ok := metadata["return"].(float64)
	if !ok {
		return 0, errMissingExitCode
	}
	return int(rc), nil
}

// State returns the Incus status string for the container (e.g. "Running", "Stopped").
func (c *Client) State(ctx context.Context, name string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("getting state of %q: %w", name, err)
	}
	state, _, err := c.c.GetInstanceState(name)
	if err != nil {
		return "", fmt.Errorf("getting state of %q: %w", name, err)
	}
	return state.Status, nil
}

// GetIP returns a non-loopback IPv4 address of the container, or an error if
// no address is available yet. It prefers eth0 (the standard Incus interface);
// otherwise it falls back to the remaining interfaces in sorted name order so
// the result is deterministic for containers with multiple interfaces (e.g.
// docker0 created by Docker inside the container).
func (c *Client) GetIP(ctx context.Context, name string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("getting IP of %q: %w", name, err)
	}
	state, _, err := c.c.GetInstanceState(name)
	if err != nil {
		return "", fmt.Errorf("getting state of %q: %w", name, err)
	}
	if ip := firstIPv4(state.Network); ip != "" {
		return ip, nil
	}
	return "", fmt.Errorf("container %q: %w", name, errNoIPv4Address)
}

// firstIPv4 returns the container's IPv4 address, preferring eth0 and
// falling back to the remaining interfaces in sorted name order. Returns ""
// when no non-loopback IPv4 address exists.
func firstIPv4(network map[string]api.InstanceStateNetwork) string {
	if eth0, ok := network["eth0"]; ok {
		if ip := ipv4Address(eth0); ip != "" {
			return ip
		}
	}
	names := make([]string, 0, len(network))
	for name := range network {
		if name == "eth0" {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if ip := ipv4Address(network[name]); ip != "" {
			return ip
		}
	}
	return ""
}

// ipv4Address returns the first non-loopback IPv4 address on the interface, or "".
func ipv4Address(iface api.InstanceStateNetwork) string {
	for _, addr := range iface.Addresses {
		if addr.Family == "inet" && addr.Scope != "local" && addr.Address != "127.0.0.1" {
			return addr.Address
		}
	}
	return ""
}

// WaitForIP polls GetIP every 250ms until an address is available, the
// timeout elapses, or ctx is cancelled. Uses an injectable getter for testability.
func (c *Client) WaitForIP(ctx context.Context, name string, timeout time.Duration) (string, error) {
	return waitForIP(ctx, name, timeout, func(n string) (string, error) {
		return c.GetIP(ctx, n)
	})
}

func waitForIP(ctx context.Context, name string, timeout time.Duration, getIP func(string) (string, error)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		ip, err := getIP(name)
		if err == nil && ip != "" {
			return ip, nil
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", fmt.Errorf("container %q after %s: %w", name, timeout, errWaitIPTimeout)
			}
			return "", fmt.Errorf("waiting for IP on %q: %w", name, ctx.Err())
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// ReadFile reads the contents of a file from a running container.
// The underlying Incus API does not accept a context, so none is threaded through here.
func (c *Client) ReadFile(name, path string) ([]byte, error) {
	content, _, err := c.c.GetInstanceFile(name, path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = content.Close() }()
	return io.ReadAll(content)
}

// GetContainerEnv returns the environment variables configured on the container,
// read from Incus config keys prefixed with "environment.".
func (c *Client) GetContainerEnv(ctx context.Context, name string) (map[string]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("getting env of %q: %w", name, err)
	}
	inst, _, err := c.c.GetInstance(name)
	if err != nil {
		return nil, err
	}
	env := make(map[string]string)
	for k, v := range inst.Config {
		after, ok := strings.CutPrefix(k, "environment.")
		if !ok {
			continue
		}
		env[after] = v
	}
	return env, nil
}
