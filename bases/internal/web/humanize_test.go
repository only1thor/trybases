package web_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"bases/internal/authstore"
	"bases/internal/basefile"
	"bases/internal/install"
	"bases/internal/lifecycle"
	"bases/internal/web"
)

var (
	errOpaque          = errors.New("dial tcp 10.0.0.1:8443: connect: connection refused")
	errUniqueUsername  = errors.New("UNIQUE constraint failed: users.username")
	errUniqueEmail     = errors.New("UNIQUE constraint failed: users.email")
	errUniqueSubdomain = errors.New("UNIQUE constraint failed: services.subdomain")
)

func TestHumanize_KnownErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		err         error
		wantSummary string
		wantDetail  string
	}{
		{
			name:        "nil error",
			err:         nil,
			wantSummary: "",
			wantDetail:  "",
		},
		{
			name:        "subdomain in use, wrapped",
			err:         fmt.Errorf("%w: wiki.bases.test", install.ErrSubdomainInUse),
			wantSummary: "That subdomain is already in use. Pick a different one.",
			wantDetail:  "",
		},
		{
			name:        "no issuer",
			err:         install.ErrNoIssuer,
			wantSummary: "This service requires OIDC sign-in, but no issuer URL is configured. Set embedded_auth.issuer in the bases config.",
			wantDetail:  "",
		},
		{
			name:        "install task failure with output",
			err:         fmt.Errorf("rolled back: %w", &install.TaskFailureError{Task: install.TaskInstall, ExitCode: 22, Stdout: "fetching...", Stderr: "curl: (22) not found"}),
			wantSummary: "The install task failed with exit code 22.",
			wantDetail:  "stdout:\nfetching...\n\nstderr:\ncurl: (22) not found",
		},
		{
			name:        "start task failure stderr only",
			err:         &install.TaskFailureError{Task: install.TaskStart, ExitCode: 1, Stderr: "service crashed"},
			wantSummary: "The start task failed with exit code 1.",
			wantDetail:  "stderr:\nservice crashed",
		},
		{
			name:        "bare install task sentinel",
			err:         install.ErrInstallTaskFailed,
			wantSummary: "The install task failed.",
			wantDetail:  "",
		},
		{
			name:        "bare start task sentinel",
			err:         install.ErrStartTaskFailed,
			wantSummary: "The start task failed.",
			wantDetail:  "",
		},
		{
			name:        "clone failure",
			err:         fmt.Errorf("cloning https://example.com/x: %w", &basefile.CloneError{URL: "https://example.com/x", Output: "Cloning into '/tmp/x'...\nfatal: repository not found", Err: errOpaque}),
			wantSummary: "Could not clone the repository at https://example.com/x.",
			wantDetail:  "Cloning into '/tmp/x'...\nfatal: repository not found",
		},
		{
			name:        "source exists with name",
			err:         &basefile.SourceExistsError{Name: "marki"},
			wantSummary: `Source files for "marki" already exist on this server. Destroy the existing service before reinstalling.`,
			wantDetail:  "",
		},
		{
			name:        "basefile validation error",
			err:         fmt.Errorf("parsing Basefile: %w", &basefile.ValidationError{Field: "name", Constraint: "format", Value: "Bad Name"}),
			wantSummary: `The Basefile is invalid: field "name" violates constraint "format" (value "Bad Name").`,
			wantDetail:  "",
		},
		{
			name:        "basefile validation error without value",
			err:         &basefile.ValidationError{Field: "port", Constraint: "required"},
			wantSummary: `The Basefile is invalid: field "port" violates constraint "required".`,
			wantDetail:  "",
		},
		{
			name:        "basefile not found",
			err:         fmt.Errorf("reading: %w", basefile.ErrFileNotFound),
			wantSummary: "No Basefile was found in the repository.",
			wantDetail:  "",
		},
		{
			name:        "version required",
			err:         fmt.Errorf("%w (repo: https://example.com/x)", basefile.ErrVersionRequired),
			wantSummary: "The Basefile must declare a version for URL-based installs.",
			wantDetail:  "",
		},
		{
			name:        "tag not found with git output",
			err:         fmt.Errorf("%w %q\n%s", basefile.ErrTagNotFound, "v1.2", "error: pathspec 'v1.2' did not match any file(s) known to git"),
			wantSummary: "The version tag declared in the Basefile was not found in the repository.",
			wantDetail:  "error: pathspec 'v1.2' did not match any file(s) known to git",
		},
		{
			name:        "git not found",
			err:         basefile.ErrGitNotFound,
			wantSummary: "Git is not installed on the server, so the repository could not be cloned.",
			wantDetail:  "",
		},
		{
			name:        "service not found",
			err:         fmt.Errorf("service %q: %w", "wiki", lifecycle.ErrServiceNotFound),
			wantSummary: "Service not found.",
			wantDetail:  "",
		},
		{
			name:        "already running",
			err:         lifecycle.ErrAlreadyRunning,
			wantSummary: "The service is already running.",
			wantDetail:  "",
		},
		{
			name:        "already stopped",
			err:         fmt.Errorf("service %q: %w", "wiki", lifecycle.ErrAlreadyStopped),
			wantSummary: "The service is already stopped.",
			wantDetail:  "",
		},
		{
			name:        "user not found",
			err:         fmt.Errorf("authstore: %w", authstore.ErrUserNotFound),
			wantSummary: "User not found.",
			wantDetail:  "",
		},
		{
			name:        "last credential",
			err:         authstore.ErrLastCredential,
			wantSummary: "Cannot remove the last passkey — the user would be locked out.",
			wantDetail:  "",
		},
		{
			name:        "unique username violation",
			err:         fmt.Errorf("authstore: updating user: %w", errUniqueUsername),
			wantSummary: "That username is already taken.",
			wantDetail:  "",
		},
		{
			name:        "unique email violation",
			err:         errUniqueEmail,
			wantSummary: "That email address is already in use.",
			wantDetail:  "",
		},
		{
			name:        "generic unique violation",
			err:         errUniqueSubdomain,
			wantSummary: "That value conflicts with an existing entry.",
			wantDetail:  "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			summary, detail := web.Humanize(tc.err)
			if summary != tc.wantSummary {
				t.Errorf("summary = %q, want %q", summary, tc.wantSummary)
			}
			if detail != tc.wantDetail {
				t.Errorf("detail = %q, want %q", detail, tc.wantDetail)
			}
		})
	}
}

func TestHumanize_UnknownErrorIsGeneric(t *testing.T) {
	t.Parallel()
	summary, detail := web.Humanize(fmt.Errorf("creating container: %w", errOpaque))
	if strings.Contains(summary, "dial tcp") {
		t.Errorf("summary leaks raw error: %q", summary)
	}
	if summary == "" {
		t.Error("summary is empty, want generic message")
	}
	if detail != "" {
		t.Errorf("detail = %q, want empty for unknown errors", detail)
	}
}

func TestHumanize_SummaryNeverMultiline(t *testing.T) {
	t.Parallel()
	errs := []error{
		&install.TaskFailureError{Task: install.TaskInstall, ExitCode: 1, Stdout: "a\nb", Stderr: "c\nd"},
		&basefile.CloneError{URL: "https://x", Output: "line1\nline2", Err: errOpaque},
		fmt.Errorf("%w %q\n%s", basefile.ErrTagNotFound, "v1", "multi\nline"),
		fmt.Errorf("unknown\nmultiline: %w", errOpaque),
	}
	for _, err := range errs {
		summary, _ := web.Humanize(err)
		if strings.Contains(summary, "\n") {
			t.Errorf("summary contains newline: %q", summary)
		}
	}
}
