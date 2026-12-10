package datadir

import (
	"fmt"
	"os"
	"path/filepath"
)

// Ensure creates the service data directory structure under base.
// It creates base/name/ and one subdirectory for each entry in entries.
// All directories are created with mode 0750.
// chownFn is called on each directory with the given uid and gid.
// Pass os.Lchown in production.
// The operation is idempotent: re-running never fails or destroys existing data.
//
// It returns the directories it actually created (absolute paths, parents
// before children). Directories that already existed are not included, so a
// caller rolling back a failed install can remove exactly what this call
// created without destroying pre-existing data. The returned slice is valid
// even when an error is returned, covering partial creation.
func Ensure(base, name string, entries []string, uid, gid int, chownFn func(path string, uid, gid int) error) ([]string, error) {
	dirs := make([]string, 0, 1+len(entries))
	root := filepath.Join(base, name)
	dirs = append(dirs, root)
	for _, e := range entries {
		dirs = append(dirs, filepath.Join(root, e))
	}
	created := make([]string, 0, len(dirs))
	// Create all directories before applying ownership. Chowning the root to a
	// different uid removes write access from the current process, which would
	// prevent creating subdirectories inside it.
	for _, dir := range dirs {
		existed, err := dirExists(dir)
		if err != nil {
			return created, err
		}
		if err := os.MkdirAll(dir, 0750); err != nil {
			return created, fmt.Errorf("creating directory %s: %w", dir, err)
		}
		if !existed {
			created = append(created, dir)
		}
	}
	for _, dir := range dirs {
		if err := os.Chmod(dir, 0750); err != nil {
			return created, fmt.Errorf("chmod %s: %w", dir, err)
		}
		if err := chownFn(dir, uid, gid); err != nil {
			return created, fmt.Errorf("chowning %s to %d:%d: %w", dir, uid, gid, err)
		}
	}
	return created, nil
}

// dirExists reports whether dir exists, distinguishing "not found" from other
// stat failures.
func dirExists(dir string) (bool, error) {
	if _, err := os.Stat(dir); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("checking directory %s: %w", dir, err)
	}
	return true, nil
}
