package basefile

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Sentinel errors for URL-based install operations.
var (
	ErrSourceExists    = errors.New("source directory already exists for service; destroy the existing service before reinstalling")
	ErrGitNotFound     = errors.New("git is required for URL-based installs but was not found in PATH")
	ErrTagNotFound     = errors.New("version tag not found in repository")
	ErrVersionRequired = errors.New("version is required for URL-based installs")
)

// SourceExistsError is returned by ParseFromURL when the permanent clone
// directory already exists. It carries the service name so callers can
// perform stale-state checks.
type SourceExistsError struct {
	Name string
}

func (e *SourceExistsError) Error() string {
	return fmt.Sprintf("service %q: source directory already exists; destroy the existing service before reinstalling", e.Name)
}

// Unwrap allows errors.Is(err, ErrSourceExists) to match.
func (e *SourceExistsError) Unwrap() error { return ErrSourceExists }

// CloneError is returned when git clone fails. It carries the repository URL
// and the combined git output as structured fields so the presentation layer
// can render the multi-line output separately from the summary.
type CloneError struct {
	URL    string
	Output string // combined stdout/stderr from git
	Err    error  // underlying exec error
}

func (e *CloneError) Error() string {
	return fmt.Sprintf("git clone %s: %v\n%s", e.URL, e.Err, e.Output)
}

func (e *CloneError) Unwrap() error { return e.Err }

// IsGitURL reports whether s looks like a git remote URL.
// Recognised prefixes: http://, https://, git://, git@.
func IsGitURL(s string) bool {
	for _, prefix := range []string{"http://", "https://", "git://", "git@"} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

// ParseFromURLPreview clones repoURL into a temporary directory inside
// cloneRoot, parses the Basefile, then removes the clone. It is used by the
// install preview step so that cancelled previews leave no orphaned state.
func ParseFromURLPreview(ctx context.Context, repoURL, cloneRoot string) (*Basefile, error) {
	tmpDir, err := os.MkdirTemp(cloneRoot, ".tmp-preview-")
	if err != nil {
		return nil, fmt.Errorf("creating temp dir: %w", err)
	}
	if cloneErr := gitClone(ctx, repoURL, tmpDir); cloneErr != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, cloneErr
	}
	defer os.RemoveAll(tmpDir)

	bf, err := Parse(tmpDir)
	if err != nil {
		return nil, fmt.Errorf("parsing Basefile from %s: %w", repoURL, err)
	}
	if err := requireVersion(bf, repoURL); err != nil {
		return nil, err
	}
	if err := checkTag(ctx, tmpDir, bf.Version); err != nil {
		return nil, err
	}
	return bf, nil
}

// ParseFromURL clones repoURL permanently to <sourcesDir>/<name>/ and checks
// out the declared version tag. It returns the parsed Basefile and the clone
// directory path. Returns an error if the clone directory already exists.
func ParseFromURL(ctx context.Context, repoURL, sourcesDir string) (*Basefile, string, error) {
	// Step 1: clone to a temp dir so we can read the name.
	tmpDir, err := os.MkdirTemp(sourcesDir, ".tmp-")
	if err != nil {
		return nil, "", fmt.Errorf("creating temp dir: %w", err)
	}
	if cloneErr := gitClone(ctx, repoURL, tmpDir); cloneErr != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, "", cloneErr
	}

	bf, err := Parse(tmpDir)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, "", fmt.Errorf("parsing Basefile from %s: %w", repoURL, err)
	}
	if err := requireVersion(bf, repoURL); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, "", err
	}

	// Step 2: move to permanent location.
	dest := filepath.Join(sourcesDir, bf.Name)
	if _, statErr := os.Stat(dest); statErr == nil {
		_ = os.RemoveAll(tmpDir)
		return nil, "", &SourceExistsError{Name: bf.Name}
	}
	if err := os.Rename(tmpDir, dest); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, "", fmt.Errorf("moving clone to %s: %w", dest, err)
	}

	// Step 3: check out the declared version tag.
	if err := checkTag(ctx, dest, bf.Version); err != nil {
		_ = os.RemoveAll(dest)
		return nil, "", err
	}
	return bf, dest, nil
}

// gitClone runs git clone --depth 1 repoURL dest.
func gitClone(ctx context.Context, repoURL, dest string) error {
	if _, err := exec.LookPath("git"); err != nil {
		return ErrGitNotFound
	}
	cmd := exec.CommandContext(ctx, "git", "clone", "--depth", "1", repoURL, dest)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return &CloneError{URL: repoURL, Output: string(out), Err: err}
	}
	return nil
}

// checkTag verifies that tag exists in the repo at dir and checks it out.
func checkTag(ctx context.Context, dir, tag string) error {
	// Fetch the tag (shallow clone may not have it); best-effort.
	fetch := exec.CommandContext(ctx, "git", "fetch", "--depth", "1", "origin", "tag", tag)
	fetch.Dir = dir
	_ = fetch.Run()

	cmd := exec.CommandContext(ctx, "git", "checkout", tag)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w %q\n%s", ErrTagNotFound, tag, out)
	}
	return nil
}

// requireVersion returns an error if the Basefile has no version declared.
func requireVersion(bf *Basefile, repoURL string) error {
	if bf.Version == "" {
		return fmt.Errorf("%w (repo: %s)", ErrVersionRequired, repoURL)
	}
	return nil
}
