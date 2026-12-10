package install_test

import (
	"errors"
	"strings"
	"testing"

	"bases/internal/install"
)

var errOuter = errors.New("outer")

func TestTaskFailureError_InstallMatchesSentinel(t *testing.T) {
	t.Parallel()
	var err error = &install.TaskFailureError{Task: install.TaskInstall, ExitCode: 22, Stdout: "ok", Stderr: "curl: (22) not found"}
	if !errors.Is(err, install.ErrInstallTaskFailed) {
		t.Errorf("errors.Is(err, ErrInstallTaskFailed) = false, want true")
	}
	if errors.Is(err, install.ErrStartTaskFailed) {
		t.Errorf("errors.Is(err, ErrStartTaskFailed) = true, want false")
	}
}

func TestTaskFailureError_StartMatchesSentinel(t *testing.T) {
	t.Parallel()
	var err error = &install.TaskFailureError{Task: install.TaskStart, ExitCode: 1, Stderr: "service crashed"}
	if !errors.Is(err, install.ErrStartTaskFailed) {
		t.Errorf("errors.Is(err, ErrStartTaskFailed) = false, want true")
	}
	if errors.Is(err, install.ErrInstallTaskFailed) {
		t.Errorf("errors.Is(err, ErrInstallTaskFailed) = true, want false")
	}
}

func TestTaskFailureError_AsExtractsFields(t *testing.T) {
	t.Parallel()
	wrapped := errors.Join(errOuter, &install.TaskFailureError{Task: install.TaskInstall, ExitCode: 7, Stdout: "out", Stderr: "err"})
	var taskErr *install.TaskFailureError
	if !errors.As(wrapped, &taskErr) {
		t.Fatal("errors.As failed to extract *TaskFailureError")
	}
	if taskErr.ExitCode != 7 || taskErr.Stdout != "out" || taskErr.Stderr != "err" {
		t.Errorf("unexpected fields: %+v", taskErr)
	}
}

func TestTaskFailureError_MessageIncludesExitCodeAndOutput(t *testing.T) {
	t.Parallel()
	err := &install.TaskFailureError{Task: install.TaskInstall, ExitCode: 22, Stdout: "OK", Stderr: "boom"}
	msg := err.Error()
	for _, want := range []string{"install task", "22", "OK", "boom"} {
		if !strings.Contains(msg, want) {
			t.Errorf("Error() = %q, missing %q", msg, want)
		}
	}
}
