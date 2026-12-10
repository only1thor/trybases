package installer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"bases/internal/basefile"
)

// Bundled apps: with config.LocalBasefiles set (the offline browser demo),
// the install form takes an app's name and installs from
// <LocalBasefiles>/<name>, and /install/run accepts no other local path.

var bundledNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// errNotBundled is returned for a local source outside LocalBasefiles.
var errNotBundled = errors.New("source is neither a git URL nor a bundled app")

func (inst *Installer) localBasefiles() string {
	if inst.deps.Config == nil {
		return ""
	}
	return inst.deps.Config.LocalBasefiles
}

// bundledApps lists the names of bundled apps, sorted.
func (inst *Installer) bundledApps() []string {
	dir := inst.localBasefiles()
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "Basefile")); err == nil && bundledNameRE.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// bundledPath reports whether source is a bundled app's directory, returning
// it cleaned.
func (inst *Installer) bundledPath(source string) (string, bool) {
	dir := inst.localBasefiles()
	if dir == "" || !filepath.IsAbs(source) {
		return "", false
	}
	root := filepath.Clean(dir)
	p := filepath.Clean(source)
	if filepath.Dir(p) != root || !bundledNameRE.MatchString(filepath.Base(p)) {
		return "", false
	}
	if _, err := os.Stat(filepath.Join(p, "Basefile")); err != nil {
		return "", false
	}
	return p, true
}

// bundledHint is appended to source errors when bundled apps exist.
func (inst *Installer) bundledHint() string {
	apps := inst.bundledApps()
	if len(apps) == 0 {
		return ""
	}
	return " Bundled apps you can install by name: " + strings.Join(apps, ", ") + "."
}

// previewSource resolves the form's source (a bundled app name or directory,
// a git URL, or owner/repo shorthand) and parses its Basefile. It returns the
// source to install from.
func (inst *Installer) previewSource(ctx context.Context, source string) (*basefile.Basefile, string, error) {
	source = strings.TrimSpace(source)
	if inst.localBasefiles() != "" {
		if bundledNameRE.MatchString(source) {
			source = filepath.Join(inst.localBasefiles(), source)
		}
		if p, ok := inst.bundledPath(source); ok {
			parse := inst.deps.InstallCfg.ParseLocalPath
			if parse == nil {
				parse = basefile.Parse
			}
			bf, err := parse(p)
			if err != nil {
				return nil, "", fmt.Errorf("parsing bundled app %s: %w", filepath.Base(p), err)
			}
			return bf, p, nil
		}
	}
	source = expandShorthand(source)
	if !basefile.IsGitURL(source) {
		return nil, "", errNotBundled
	}
	parsePreview := inst.deps.InstallCfg.ParseURLPreview
	if parsePreview == nil {
		parsePreview = basefile.ParseFromURLPreview
	}
	cloneRoot := inst.deps.InstallCfg.SourcesDir
	if cloneRoot == "" {
		cloneRoot = defaultSourcesDir
	}
	bf, err := parsePreview(ctx, source, cloneRoot)
	if err != nil {
		return nil, "", err
	}
	return bf, source, nil
}
