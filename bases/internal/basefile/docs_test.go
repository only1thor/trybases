package basefile_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"bases/internal/basefile"
)

func TestDocs_ExampleBasefile(t *testing.T) {
	t.Parallel()
	_, thisFile, _, _ := runtime.Caller(0)
	repoRoot := filepath.Join(filepath.Dir(thisFile), "..", "..")
	dir := filepath.Join(repoRoot, "docs", "example")

	_, err := basefile.Parse(dir)
	if err != nil {
		t.Fatalf("docs/example/Basefile failed to parse: %v", err)
	}
}

func TestDocs_FullFeaturedBasefile(t *testing.T) {
	t.Parallel()
	_, thisFile, _, _ := runtime.Caller(0)
	repoRoot := filepath.Join(filepath.Dir(thisFile), "..", "..")
	dir := filepath.Join(repoRoot, "docs", "full-example")

	_, err := basefile.Parse(dir)
	if err != nil {
		t.Fatalf("docs/full-example/Basefile failed to parse: %v", err)
	}
}
