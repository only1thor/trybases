package installer

import (
	"errors"
	"fmt"
	"testing"

	"bases/internal/install"
)

var errSomethingBroke = errors.New("something broke")

func TestProgressTracker_Update_MatchesStep(t *testing.T) {
	t.Parallel()
	pt := newProgressTracker()
	pt.update(`Creating container "wiki" from ubuntu:24.04...`)
	lines := pt.snapshot()
	if lines[0].Class != classActive {
		t.Errorf("step 0 class = %q, want log-line--active", lines[0].Class)
	}
}

func TestProgressTracker_Update_MarksPreviousDone(t *testing.T) {
	t.Parallel()
	pt := newProgressTracker()
	pt.update(`Creating container "wiki" from ubuntu:24.04...`)
	pt.update("Injecting BASE_URL...")
	lines := pt.snapshot()
	if lines[0].Class != "log-line--done" {
		t.Errorf("step 0 class = %q, want log-line--done", lines[0].Class)
	}
}

func TestProgressTracker_MarkError_SetsErrorClassOnCurrentStep(t *testing.T) {
	t.Parallel()
	pt := newProgressTracker()
	pt.update(`Creating container "wiki" from ubuntu:24.04...`)
	pt.update("Running install task...")
	pt.markError(&install.TaskFailureError{Task: install.TaskInstall, ExitCode: 22, Stdout: "ok", Stderr: "fail"})
	lines := pt.snapshot()
	// "Running install task" matches installStepKeys index 9.
	idx := 9
	if lines[idx].Class != "log-line--error" {
		t.Errorf("step %d class = %q, want log-line--error", idx, lines[idx].Class)
	}
	if lines[idx].Error != "The install task failed with exit code 22." {
		t.Errorf("step %d error = %q", idx, lines[idx].Error)
	}
	if lines[idx].ErrorDetail == "" {
		t.Error("step error detail is empty, want stdout/stderr")
	}
}

// A failure before any progress step has started (subdomain in use, clone
// failure, missing issuer) must not be painted onto the first install step.
func TestProgressTracker_MarkError_BeforeAnyStep_AddsPreflightLine(t *testing.T) {
	t.Parallel()
	pt := newProgressTracker()
	pt.markError(fmt.Errorf("%w: wiki.bases.test", install.ErrSubdomainInUse))
	lines := pt.snapshot()
	if len(lines) != len(installStepKeys)+1 {
		t.Fatalf("len(lines) = %d, want %d (pre-flight line prepended)", len(lines), len(installStepKeys)+1)
	}
	if lines[0].Class != classError {
		t.Errorf("pre-flight line class = %q, want %q", lines[0].Class, classError)
	}
	if lines[0].Text != preflightStepText {
		t.Errorf("pre-flight line text = %q, want %q", lines[0].Text, preflightStepText)
	}
	if lines[0].Error != "That subdomain is already in use. Pick a different one." {
		t.Errorf("pre-flight error = %q", lines[0].Error)
	}
	// The first real step must remain pending, not error.
	if lines[1].Class != classPending {
		t.Errorf("step %q class = %q, want %q", lines[1].Text, lines[1].Class, classPending)
	}
}

func TestProgressTracker_MarkError_AfterStepStarted_NoPreflightLine(t *testing.T) {
	t.Parallel()
	pt := newProgressTracker()
	pt.update(`Creating container "wiki" from ubuntu:24.04...`)
	pt.markError(fmt.Errorf("creating container: %w", errSomethingBroke))
	lines := pt.snapshot()
	if len(lines) != len(installStepKeys) {
		t.Fatalf("len(lines) = %d, want %d (no pre-flight line)", len(lines), len(installStepKeys))
	}
	if lines[0].Class != classError {
		t.Errorf("step 0 class = %q, want %q", lines[0].Class, classError)
	}
}

func TestProgressTracker_MarkDone(t *testing.T) {
	t.Parallel()
	pt := newProgressTracker()
	pt.update(`Creating container "wiki" from ubuntu:24.04...`)
	pt.markDone()
	lines := pt.snapshot()
	if lines[0].Class != "log-line--done" {
		t.Errorf("step 0 class = %q, want log-line--done", lines[0].Class)
	}
}
