package guestrt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// errNoChild is returned by ChildOf when pid has no child yet.
var errNoChild = errors.New("no child process")

// ExecRunner runs real host commands.
type ExecRunner struct{}

// Run runs a command and waits for it.
func (ExecRunner) Run(ctx context.Context, env []string, args ...string) (string, string, int, error) {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...) //nolint:gosec // commands are built by this package
	if env != nil {
		cmd.Env = env
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ctx.Err() == nil {
		return out.String(), errb.String(), ee.ExitCode(), nil
	}
	if err != nil {
		return out.String(), errb.String(), -1, fmt.Errorf("running %s: %w", args[0], err)
	}
	return out.String(), errb.String(), 0, nil
}

// Spawn starts a detached process in its own session, output discarded, and
// reaps it in the background.
func (ExecRunner) Spawn(args ...string) (int, error) {
	cmd := exec.Command(args[0], args[1:]...) //nolint:gosec,noctx // long-lived by design
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	devnull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return 0, fmt.Errorf("opening %s: %w", os.DevNull, err)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devnull, devnull, devnull
	if err := cmd.Start(); err != nil {
		_ = devnull.Close()
		return 0, fmt.Errorf("spawning %s: %w", args[0], err)
	}
	go func() { _ = cmd.Wait(); _ = devnull.Close() }()
	return cmd.Process.Pid, nil
}

// ChildOf scans /proc for a process whose parent is pid.
func (ExecRunner) ChildOf(pid int) (int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, fmt.Errorf("reading /proc: %w", err)
	}
	want := strconv.Itoa(pid)
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}
		// stat: pid (comm) state ppid ...; comm may contain spaces.
		s := string(b)
		i := strings.LastIndexByte(s, ')')
		if i < 0 {
			continue
		}
		f := strings.Fields(s[i+1:])
		if len(f) >= 2 && f[1] == want {
			c, _ := strconv.Atoi(e.Name())
			return c, nil
		}
	}
	return 0, errNoChild
}

// Alive reports whether pid exists and is not a zombie.
func (ExecRunner) Alive(pid int) bool {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return false
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 || i+2 >= len(s) {
		return false
	}
	return s[i+2] != 'Z'
}

// Signal sends sig to pid.
func (ExecRunner) Signal(pid int, sig syscall.Signal) error {
	if err := syscall.Kill(pid, sig); err != nil {
		return fmt.Errorf("signalling %d: %w", pid, err)
	}
	return nil
}

// Cmdline returns pid's argv joined with spaces.
func (ExecRunner) Cmdline(pid int) string {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", " "))
}

// BootID returns the kernel's boot id.
func (ExecRunner) BootID() string {
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(b))
}
