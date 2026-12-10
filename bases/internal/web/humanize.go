package web

import (
	"errors"
	"fmt"
	"strings"

	"bases/internal/authstore"
	"bases/internal/basefile"
	"bases/internal/install"
	"bases/internal/lifecycle"
)

// genericErrorMessage is shown when no specific mapping exists. The caller is
// responsible for logging the full error chain server-side.
const genericErrorMessage = "Something went wrong. The full error has been logged on the server."

// Humanize converts an internal error chain into a short, single-line summary
// suitable for display in the UI and an optional multi-line detail block
// (git output, task stdout/stderr) for rendering in a <pre> element.
//
// Known typed errors and sentinels are mapped to clean human messages; raw Go
// error chains are never leaked into the summary. Unknown errors produce a
// generic message — callers must log the full chain server-side.
func Humanize(err error) (string, string) {
	if err == nil {
		return "", ""
	}

	if s, d, ok := humanizeTyped(err); ok {
		return s, d
	}
	if s, ok := humanizeSentinel(err); ok {
		return s, sentinelDetail(err)
	}
	if s, ok := humanizeSQL(err.Error()); ok {
		return s, ""
	}
	return genericErrorMessage, ""
}

// humanizeTyped maps structured error types carrying extra context.
// It returns the summary, the detail block, and whether a mapping matched.
func humanizeTyped(err error) (string, string, bool) {
	var taskErr *install.TaskFailureError
	if errors.As(err, &taskErr) {
		return fmt.Sprintf("The %s task failed with exit code %d.", taskErr.Task, taskErr.ExitCode),
			taskOutputDetail(taskErr.Stdout, taskErr.Stderr), true
	}

	var cloneErr *basefile.CloneError
	if errors.As(err, &cloneErr) {
		return fmt.Sprintf("Could not clone the repository at %s.", cloneErr.URL),
			strings.TrimSpace(cloneErr.Output), true
	}

	var srcErr *basefile.SourceExistsError
	if errors.As(err, &srcErr) {
		return fmt.Sprintf("Source files for %q already exist on this server. Destroy the existing service before reinstalling.", srcErr.Name),
			"", true
	}

	var valErr *basefile.ValidationError
	if errors.As(err, &valErr) {
		if valErr.Value != "" {
			return fmt.Sprintf("The Basefile is invalid: field %q violates constraint %q (value %q).", valErr.Field, valErr.Constraint, valErr.Value), "", true
		}
		return fmt.Sprintf("The Basefile is invalid: field %q violates constraint %q.", valErr.Field, valErr.Constraint), "", true
	}

	return "", "", false
}

// sentinelMessages maps sentinel errors to human-readable summaries.
// Checked in order; more specific sentinels are unambiguous since errors.Is
// matches exact identities.
var sentinelMessages = []struct {
	target  error
	summary string
}{
	{install.ErrSubdomainInUse, "That subdomain is already in use. Pick a different one."},
	{install.ErrNoIssuer, "This service requires OIDC sign-in, but no issuer URL is configured. Set embedded_auth.issuer in the bases config."},
	{install.ErrInstallTaskFailed, "The install task failed."},
	{install.ErrStartTaskFailed, "The start task failed."},
	{basefile.ErrSourceExists, "Source files for this service already exist on this server. Destroy the existing service before reinstalling."},
	{basefile.ErrGitNotFound, "Git is not installed on the server, so the repository could not be cloned."},
	{basefile.ErrTagNotFound, "The version tag declared in the Basefile was not found in the repository."},
	{basefile.ErrVersionRequired, "The Basefile must declare a version for URL-based installs."},
	{basefile.ErrFileNotFound, "No Basefile was found in the repository."},
	{lifecycle.ErrServiceNotFound, "Service not found."},
	{lifecycle.ErrAlreadyRunning, "The service is already running."},
	{lifecycle.ErrAlreadyStopped, "The service is already stopped."},
	{authstore.ErrUserNotFound, "User not found."},
	{authstore.ErrLastCredential, "Cannot remove the last passkey — the user would be locked out."},
}

func humanizeSentinel(err error) (string, bool) {
	for _, m := range sentinelMessages {
		if errors.Is(err, m.target) {
			return m.summary, true
		}
	}
	return "", false
}

// humanizeSQL maps well-known database constraint violations.
func humanizeSQL(msg string) (string, bool) {
	if !strings.Contains(msg, "UNIQUE constraint failed") {
		return "", false
	}
	switch {
	case strings.Contains(msg, "users.username"):
		return "That username is already taken.", true
	case strings.Contains(msg, "users.email"):
		return "That email address is already in use.", true
	default:
		return "That value conflicts with an existing entry.", true
	}
}

// sentinelDetail extracts multi-line content embedded after the first newline
// of an error chain (e.g. git output appended to ErrTagNotFound).
func sentinelDetail(err error) string {
	_, rest, found := strings.Cut(err.Error(), "\n")
	if !found {
		return ""
	}
	return strings.TrimSpace(rest)
}

// taskOutputDetail formats captured task output for display in a <pre> block,
// labelling and including only the streams that are non-empty.
func taskOutputDetail(stdout, stderr string) string {
	var parts []string
	if s := strings.TrimSpace(stdout); s != "" {
		parts = append(parts, "stdout:\n"+s)
	}
	if s := strings.TrimSpace(stderr); s != "" {
		parts = append(parts, "stderr:\n"+s)
	}
	return strings.Join(parts, "\n\n")
}
