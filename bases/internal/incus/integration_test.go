//go:build integration

package incus

import (
	"context"
	"errors"
	"testing"
	"time"
)

const testContainer = "bases-test-incus"
const testImage = "ubuntu:24.04"

func cleanup(t *testing.T, c *Client) {
	t.Helper()
	ctx := context.Background()
	exists, err := c.Exists(ctx, testContainer)
	if err != nil || !exists {
		return
	}
	_ = c.Stop(ctx, testContainer, true)
	if err := c.Destroy(ctx, testContainer); err != nil {
		t.Logf("cleanup destroy failed: %v", err)
	}
}

func newClient(t *testing.T) *Client {
	t.Helper()
	c, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

// TestLifecycle exercises the full happy path.
func TestLifecycle(t *testing.T) {
	c := newClient(t)

	// Pre-test cleanup in case of leftover from a crashed run.
	cleanup(t, c)

	// Deferred cleanup.
	defer cleanup(t, c)

	// 3. Create
	if err := c.Create(t.Context(), testContainer, testImage); err != nil {
		t.Fatalf("Create: %v", err)
	}

	// 4. Exists → true
	exists, err := c.Exists(t.Context(), testContainer)
	if err != nil {
		t.Fatalf("Exists: %v", err)
	}
	if !exists {
		t.Fatal("Exists: expected true after Create")
	}

	// 5. Start
	if err := c.Start(t.Context(), testContainer); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// 6. WaitForIP
	ip, err := c.WaitForIP(t.Context(), testContainer, 30*time.Second)
	if err != nil {
		t.Fatalf("WaitForIP: %v", err)
	}
	if ip == "" {
		t.Fatal("WaitForIP: returned empty IP")
	}
	t.Logf("container IP: %s", ip)

	// 7. Exec
	stdout, _, exitCode, err := c.Exec(t.Context(), testContainer, []string{"sh", "-c", "echo ok"})
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if exitCode != 0 {
		t.Errorf("Exec exit code: got %d, want 0", exitCode)
	}
	if stdout != "ok\n" {
		t.Errorf("Exec stdout: got %q, want %q", stdout, "ok\n")
	}

	// 8. Stop
	if err := c.Stop(t.Context(), testContainer, false); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// 9. Destroy
	if err := c.Destroy(t.Context(), testContainer); err != nil {
		t.Fatalf("Destroy: %v", err)
	}

	// 10. Exists → false
	exists, err = c.Exists(t.Context(), testContainer)
	if err != nil {
		t.Fatalf("Exists after Destroy: %v", err)
	}
	if exists {
		t.Fatal("Exists: expected false after Destroy")
	}
}

// TestSetEnv verifies environment variables are visible inside the container.
func TestSetEnv(t *testing.T) {
	c := newClient(t)
	cleanup(t, c)
	defer cleanup(t, c)

	if err := c.Create(t.Context(), testContainer, testImage); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := c.SetEnv(t.Context(), testContainer, map[string]string{"BASES_TEST_VAR": "hello123"}); err != nil {
		t.Fatalf("SetEnv: %v", err)
	}
	if err := c.Start(t.Context(), testContainer); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := c.WaitForIP(t.Context(), testContainer, 30*time.Second); err != nil {
		t.Fatalf("WaitForIP: %v", err)
	}

	stdout, _, exitCode, err := c.Exec(t.Context(), testContainer, []string{"sh", "-c", "echo $BASES_TEST_VAR"})
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if exitCode != 0 {
		t.Errorf("exit code: got %d, want 0", exitCode)
	}
	if stdout != "hello123\n" {
		t.Errorf("stdout: got %q, want %q", stdout, "hello123\n")
	}
}

// TestErrorImageNotFound verifies ErrImageNotFound is returned for a bad image.
func TestErrorImageNotFound(t *testing.T) {
	c := newClient(t)
	defer cleanup(t, c)

	err := c.Create(t.Context(), testContainer, "ubuntu:nonexistent-tag-xyz-bases")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var e *ErrImageNotFound
	if !errors.As(err, &e) {
		t.Errorf("expected *ErrImageNotFound, got: %v", err)
	}
}

// TestErrorNameConflict verifies ErrNameConflict on duplicate create.
func TestErrorNameConflict(t *testing.T) {
	c := newClient(t)
	cleanup(t, c)
	defer cleanup(t, c)

	if err := c.Create(t.Context(), testContainer, testImage); err != nil {
		t.Fatalf("first Create: %v", err)
	}

	err := c.Create(t.Context(), testContainer, testImage)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var e *ErrNameConflict
	if !errors.As(err, &e) {
		t.Errorf("expected *ErrNameConflict, got: %v", err)
	}
}

// TestErrorExecNotRunning verifies ErrNotRunning when exec on stopped container.
func TestErrorExecNotRunning(t *testing.T) {
	c := newClient(t)
	cleanup(t, c)
	defer cleanup(t, c)

	if err := c.Create(t.Context(), testContainer, testImage); err != nil {
		t.Fatalf("Create: %v", err)
	}

	_, _, _, err := c.Exec(t.Context(), testContainer, []string{"echo", "hi"})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var e *ErrNotRunning
	if !errors.As(err, &e) {
		t.Errorf("expected *ErrNotRunning, got: %v", err)
	}
}

// TestErrorNonZeroExit verifies non-zero exit code is not a Go error.
func TestErrorNonZeroExit(t *testing.T) {
	c := newClient(t)
	cleanup(t, c)
	defer cleanup(t, c)

	if err := c.Create(t.Context(), testContainer, testImage); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := c.Start(t.Context(), testContainer); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := c.WaitForIP(t.Context(), testContainer, 30*time.Second); err != nil {
		t.Fatalf("WaitForIP: %v", err)
	}

	_, _, exitCode, err := c.Exec(t.Context(), testContainer, []string{"sh", "-c", "exit 42"})
	if err != nil {
		t.Errorf("Exec: expected nil error for non-zero exit, got: %v", err)
	}
	if exitCode != 42 {
		t.Errorf("exit code: got %d, want 42", exitCode)
	}
}
