package basefile_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"bases/internal/basefile"
)

// T-B-01
func TestIsGitURL_HTTP(t *testing.T) {
	t.Parallel()
	if !basefile.IsGitURL("https://example.com/repo") {
		t.Error("https:// URL should be detected as git URL")
	}
	if !basefile.IsGitURL("http://example.com/repo") {
		t.Error("http:// URL should be detected as git URL")
	}
}

// T-B-02
func TestIsGitURL_LocalPath(t *testing.T) {
	t.Parallel()
	if basefile.IsGitURL("/home/user/myapp") {
		t.Error("local path should not be detected as git URL")
	}
	if basefile.IsGitURL("./relative/path") {
		t.Error("relative path should not be detected as git URL")
	}
}

// T-B-03
func TestIsGitURL_GitAt(t *testing.T) {
	t.Parallel()
	if !basefile.IsGitURL("git@github.com:user/repo") {
		t.Error("git@ URL should be detected as git URL")
	}
	if !basefile.IsGitURL("git://example.com/repo.git") {
		t.Error("git:// URL should be detected as git URL")
	}
}

// makeTestRepo creates a minimal git repo with the given Basefile content
// and returns the repo directory path. The repo has one commit.
func makeTestRepo(t *testing.T, basefileContent string) string {
	t.Helper()
	dir := t.TempDir()

	env := append(os.Environ(),
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@test.com",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@test.com",
	)
	run := func(args ...string) {
		t.Helper()
		//nolint:gosec,noctx // test helper running trusted git commands without a context
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = dir
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("command %v failed: %v\n%s", args, err, out)
		}
	}

	run("git", "init")
	run("git", "checkout", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "Basefile"), []byte(basefileContent), 0600); err != nil {
		t.Fatalf("writing Basefile: %v", err)
	}
	run("git", "add", "Basefile")
	run("git", "commit", "-m", "initial commit")
	return dir
}

// T-B-04
func TestParseFromURL_MissingVersion(t *testing.T) {
	t.Parallel()
	content := "name: testapp\nimage: ubuntu:24.04\nport: 3000\n"
	repoDir := makeTestRepo(t, content)
	cloneRoot := t.TempDir()

	_, err := basefile.ParseFromURLPreview(context.Background(), "file://"+repoDir, cloneRoot)
	if err == nil {
		t.Fatal("expected error for missing version, got nil")
	}
	if !strings.Contains(err.Error(), "version is required") {
		t.Errorf("expected 'version is required' in error, got: %v", err)
	}
}

// T-B-05 — FIX-004
// TestParseFromURL_CheckTagFailure_CleansUpDest: when the declared version tag
// is absent, ParseFromURL must both return an error and remove the permanent
// clone directory so a second install attempt does not hit ErrSourceExists.
//
// This test FAILS before T-002 (os.RemoveAll on checkTag error path) is applied.
func TestParseFromURL_CheckTagFailure_CleansUpDest(t *testing.T) {
	t.Parallel()
	// Repo with a Basefile declaring a version that has no git tag.
	content := "name: testclean\nimage: ubuntu:24.04\nport: 3000\nversion: v0.0.999\n"
	repoDir := makeTestRepo(t, content)
	sourcesDir := t.TempDir()

	_, _, err := basefile.ParseFromURL(context.Background(), "file://"+repoDir, sourcesDir)
	if err == nil {
		t.Fatal("expected error when version tag is absent, got nil")
	}
	if !errors.Is(err, basefile.ErrTagNotFound) {
		t.Errorf("expected ErrTagNotFound in error chain, got: %v", err)
	}

	// dest is sourcesDir/testclean — must be absent after checkTag failure so
	// a second install attempt can proceed without hitting ErrSourceExists.
	dest := filepath.Join(sourcesDir, "testclean")
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Errorf("dest %q should have been removed after checkTag failure, but it still exists", dest)
	}
}

// T-B-07
func TestParseFromURL_TagNotFound(t *testing.T) {
	t.Parallel()
	content := "name: testapp\nimage: ubuntu:24.04\nport: 3000\nversion: v1.0.0\n"
	repoDir := makeTestRepo(t, content)
	cloneRoot := t.TempDir()

	_, err := basefile.ParseFromURLPreview(context.Background(), "file://"+repoDir, cloneRoot)
	if err == nil {
		t.Fatal("expected error for missing tag, got nil")
	}
	if !strings.Contains(err.Error(), "version tag") || !strings.Contains(err.Error(), "v1.0.0") {
		t.Errorf("expected 'version tag' and 'v1.0.0' in error, got: %v", err)
	}
}
