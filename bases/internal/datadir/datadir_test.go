package datadir

import (
	"os"
	"path/filepath"
	"testing"
)

var noopChown = func(string, int, int) error { return nil }

func TestEnsure_CreatesServiceRootAndSubdirs(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	if _, err := Ensure(base, "marki", []string{"data", "db"}, 1000000, 1000000, noopChown); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	for _, dir := range []string{
		filepath.Join(base, "marki"),
		filepath.Join(base, "marki", "data"),
		filepath.Join(base, "marki", "db"),
	} {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			t.Errorf("expected directory at %s", dir)
		}
	}
}

func TestEnsure_ReportsAllDirsCreatedOnFreshInstall(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	created, err := Ensure(base, "marki", []string{"data", "db"}, 1000000, 1000000, noopChown)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	want := []string{
		filepath.Join(base, "marki"),
		filepath.Join(base, "marki", "data"),
		filepath.Join(base, "marki", "db"),
	}
	if len(created) != len(want) {
		t.Fatalf("created: got %v, want %v", created, want)
	}
	for i, dir := range want {
		if created[i] != dir {
			t.Errorf("created[%d]: got %q, want %q", i, created[i], dir)
		}
	}
}

func TestEnsure_ReportsNothingCreatedWhenAllExist(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	if _, err := Ensure(base, "marki", []string{"data"}, 1000000, 1000000, noopChown); err != nil {
		t.Fatalf("first Ensure: %v", err)
	}
	created, err := Ensure(base, "marki", []string{"data"}, 1000000, 1000000, noopChown)
	if err != nil {
		t.Fatalf("second Ensure: %v", err)
	}
	if len(created) != 0 {
		t.Errorf("expected no dirs reported as created on second run, got %v", created)
	}
}

func TestEnsure_ReportsOnlyNewSubdirs(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	// Pre-existing root and "data" subdir, e.g. preserved across a
	// destroy/reinstall cycle.
	if err := os.MkdirAll(filepath.Join(base, "marki", "data"), 0750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	created, err := Ensure(base, "marki", []string{"data", "db"}, 1000000, 1000000, noopChown)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	want := filepath.Join(base, "marki", "db")
	if len(created) != 1 || created[0] != want {
		t.Errorf("created: got %v, want [%s]", created, want)
	}
}

func TestEnsure_Idempotent(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	if _, err := Ensure(base, "marki", []string{"data"}, 1000000, 1000000, noopChown); err != nil {
		t.Fatalf("first Ensure: %v", err)
	}
	sentinel := filepath.Join(base, "marki", "data", "sentinel.txt")
	if err := os.WriteFile(sentinel, []byte("keep me"), 0600); err != nil {
		t.Fatalf("writing sentinel: %v", err)
	}
	if _, err := Ensure(base, "marki", []string{"data"}, 1000000, 1000000, noopChown); err != nil {
		t.Fatalf("second Ensure: %v", err)
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Errorf("sentinel file missing after second Ensure: %v", err)
	}
}

func TestEnsure_EmptyEntries(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	if _, err := Ensure(base, "marki", []string{}, 1000000, 1000000, noopChown); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(base, "marki")); err != nil || !fi.IsDir() {
		t.Error("expected service root directory")
	}
	entries, err := os.ReadDir(filepath.Join(base, "marki"))
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("expected no subdirectories, got %d", len(entries))
	}
}

func TestEnsure_AllFourDataValues(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	all := []string{"data", "db", "config", "etc"}
	if _, err := Ensure(base, "marki", all, 1000000, 1000000, noopChown); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	for _, name := range all {
		dir := filepath.Join(base, "marki", name)
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			t.Errorf("expected directory at %s", dir)
		}
	}
}

func TestEnsure_OnlyRequestedSubdirs(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	if _, err := Ensure(base, "marki", []string{"data", "db"}, 1000000, 1000000, noopChown); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(base, "marki"))
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 2 {
		t.Errorf("expected 2 subdirectories, got %d", len(entries))
	}
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name()] = true
	}
	if !names["data"] || !names["db"] {
		t.Errorf("unexpected subdirectory set: %v", names)
	}
}

func TestEnsure_CreatesSubdirsBeforeChown(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	// Simulate a chownFn that removes write access (as would happen when
	// chowning a directory to a uid the current process doesn't own).
	restrictive := func(path string, _ int, _ int) error {
		return os.Chmod(path, 0500)
	}
	// Restore write permissions before the test framework removes the temp dir.
	t.Cleanup(func() {
		_ = filepath.WalkDir(base, func(p string, _ os.DirEntry, _ error) error {
			return os.Chmod(p, 0700)
		})
	})
	if _, err := Ensure(base, "svc", []string{"db"}, 1000000, 1000000, restrictive); err != nil {
		t.Fatalf("Ensure failed: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(base, "svc", "db")); err != nil || !fi.IsDir() {
		t.Error("expected db subdir to exist after chown")
	}
}

func TestEnsure_ChownsAllDirsToGivenUID(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	var chowned []struct {
		path     string
		uid, gid int
	}
	stub := func(path string, uid, gid int) error {
		chowned = append(chowned, struct {
			path     string
			uid, gid int
		}{path, uid, gid})
		return nil
	}
	if _, err := Ensure(base, "svc", []string{"data", "db"}, 5000, 5000, stub); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if len(chowned) != 3 {
		t.Fatalf("expected 3 chown calls (root + 2 subdirs), got %d: %v", len(chowned), chowned)
	}
	for _, c := range chowned {
		if c.uid != 5000 || c.gid != 5000 {
			t.Errorf("chown %s: got uid=%d gid=%d, want 5000", c.path, c.uid, c.gid)
		}
	}
}
