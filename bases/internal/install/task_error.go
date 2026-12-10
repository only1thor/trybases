package install

import "fmt"

// Task names used by TaskFailureError.
const (
	TaskInstall = "install"
	TaskStart   = "start"
)

// TaskFailureError carries structured information about a failed install or
// start task (the step, exit code, and captured output) so the presentation
// layer can render it with errors.As instead of parsing error strings.
type TaskFailureError struct {
	Task     string // TaskInstall or TaskStart
	ExitCode int
	Stdout   string
	Stderr   string
}

func (e *TaskFailureError) Error() string {
	return fmt.Sprintf("%s task exited %d\nstdout: %s\nstderr: %s", e.Task, e.ExitCode, e.Stdout, e.Stderr)
}

// Unwrap returns the matching sentinel error so existing
// errors.Is(err, ErrInstallTaskFailed/ErrStartTaskFailed) checks keep working.
func (e *TaskFailureError) Unwrap() error {
	if e.Task == TaskStart {
		return ErrStartTaskFailed
	}
	return ErrInstallTaskFailed
}
