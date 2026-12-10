# Basefile `setup:` Block Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the flat `auth:` and `data:` Basefile fields with a structured `setup:` block, and wire bases to actually bind-mount data directories, chown them to uid 1000000, inject `BASE_URL` and OIDC credentials as env vars before container boot.

**Architecture:** Five sequential tasks — datadir signature first (standalone), then Basefile struct (compile-fix all references immediately), then full install.go flow overhaul, then wiring Issuer into server/CLI, then migrating the actual Basefiles. Each task leaves the build green and all tests passing.

**Tech Stack:** Go 1.24, `gopkg.in/yaml.v3` (custom UnmarshalYAML), SQLite, Incus

---

## File Map

| File | What changes |
|------|-------------|
| `internal/datadir/datadir.go` | Add `chownFn` parameter; unconditional chown to 1000000:1000000 |
| `internal/datadir/datadir_test.go` | Pass `os.Lchown` (or stub) to all calls; add chown assertion test |
| `internal/basefile/basefile.go` | Remove `Auth`, `Data`; add `SetupConfig`, `AuthConfig`, `OIDCEnvNames`, `DataEntry`, `Basefile.UnmarshalYAML` |
| `internal/basefile/parse.go` | Update `validTopLevelFields`; remove `validDataEntries`; update `validate()` |
| `internal/basefile/basefile_test.go` | New tests for all YAML forms |
| `internal/basefile/marki_test.go` | Update struct field refs from `Auth`/`Data` to `Setup.Auth.Type`/`Setup.Data` |
| `docs/example/Basefile` | Migrate to `setup:` format |
| `docs/full-example/Basefile` | Migrate to `setup:` format |
| `examples/Basefile` | Migrate to `setup:` format |
| `internal/install/install.go` | Add `AddDisk` to interface; add `ErrNoIssuer`, `Issuer`; full `run()` rewrite; extend rollback |
| `internal/install/install_test.go` | Add `AddDisk` to `mockIncus`; update `testBF`; new tests |
| `internal/install/source_test.go` | Add `AddDisk` stub to `mockSourceIncus` |
| `internal/server/server.go` | Pass `cfg.EmbeddedAuth.Issuer` into `installCfg` |
| `internal/server/server_test.go` | Add `AddDisk` stub to `mockIncus` |
| `cmd/bases/main.go` | Pass `Issuer` in both `installCfg` construction sites |
| `~/source/tub/Basefile` | Migrate to `setup:` format |
| `~/source/marki/Basefile` | Migrate to `setup:` format |

---

## Task 1: datadir — chownFn parameter

**Files:**
- Modify: `internal/datadir/datadir.go`
- Modify: `internal/datadir/datadir_test.go`
- Modify: `internal/install/install.go` (call site only — add `os.Lchown` arg)

**Context:** `datadir.Ensure` currently has a `os.Getuid() == 0` guard that chowns to root. We replace this with an injected `chownFn` parameter so: (a) production callers pass `os.Lchown` and always chown to uid 1000000, (b) tests pass a stub to avoid permission errors. The install.go call site gets `os.Lchown` added as a 4th arg now; the full install.go overhaul comes in Task 3.

- [ ] **Step 1: Write a failing test for chownFn being called**

Add to `internal/datadir/datadir_test.go` (inside `package datadir`):

```go
func TestEnsure_ChownsAllDirsTo1000000(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	var chowned []struct{ path string; uid, gid int }
	stub := func(path string, uid, gid int) error {
		chowned = append(chowned, struct{ path string; uid, gid int }{path, uid, gid})
		return nil
	}
	if err := Ensure(base, "svc", []string{"data", "db"}, stub); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	// Expect 3 chown calls: root, data, db
	if len(chowned) != 3 {
		t.Fatalf("expected 3 chown calls, got %d: %v", len(chowned), chowned)
	}
	for _, c := range chowned {
		if c.uid != 1000000 || c.gid != 1000000 {
			t.Errorf("chown %s: got uid=%d gid=%d, want 1000000", c.path, c.uid, c.gid)
		}
	}
}
```

- [ ] **Step 2: Run the new test to verify it fails**

```bash
cd /home/arne/source/bases && /usr/local/go/bin/go test ./internal/datadir/... -run TestEnsure_ChownsAllDirsTo1000000 -v
```

Expected: compile error — `Ensure` takes 3 args, not 4.

- [ ] **Step 3: Update `datadir.Ensure` signature and body**

Replace the entire `internal/datadir/datadir.go` with:

```go
package datadir

import (
	"fmt"
	"os"
	"path/filepath"
)

// Ensure creates the service data directory structure under base.
// It creates base/name/ and one subdirectory for each entry in entries.
// All directories are created with mode 0750.
// chownFn is called on each directory with uid/gid 1000000 (the Incus
// unprivileged container root mapping). Pass os.Lchown in production.
// The operation is idempotent: re-running never fails or destroys existing data.
func Ensure(base, name string, entries []string, chownFn func(path string, uid, gid int) error) error {
	dirs := make([]string, 0, 1+len(entries))
	root := filepath.Join(base, name)
	dirs = append(dirs, root)
	for _, e := range entries {
		dirs = append(dirs, filepath.Join(root, e))
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0750); err != nil {
			return fmt.Errorf("creating directory %s: %w", dir, err)
		}
		if err := os.Chmod(dir, 0750); err != nil {
			return fmt.Errorf("chmod %s: %w", dir, err)
		}
		if err := chownFn(dir, 1000000, 1000000); err != nil {
			return fmt.Errorf("chowning %s to 1000000: %w", dir, err)
		}
	}
	return nil
}
```

- [ ] **Step 4: Update existing datadir tests to pass a stub chownFn**

All existing `Ensure(...)` calls in `datadir_test.go` use 3 args. Add `os.Lchown` as the 4th arg to every call. Since tests run as non-root, `os.Lchown` will fail — use a no-op stub instead:

```go
noopChown := func(string, int, int) error { return nil }
```

Replace every `Ensure(base, ...)` call in the existing tests with `Ensure(base, ..., noopChown)`.

The full updated test file:

```go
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
	if err := Ensure(base, "marki", []string{"data", "db"}, noopChown); err != nil {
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

func TestEnsure_Idempotent(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	if err := Ensure(base, "marki", []string{"data"}, noopChown); err != nil {
		t.Fatalf("first Ensure: %v", err)
	}
	sentinel := filepath.Join(base, "marki", "data", "sentinel.txt")
	if err := os.WriteFile(sentinel, []byte("keep me"), 0600); err != nil {
		t.Fatalf("writing sentinel: %v", err)
	}
	if err := Ensure(base, "marki", []string{"data"}, noopChown); err != nil {
		t.Fatalf("second Ensure: %v", err)
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Errorf("sentinel file missing after second Ensure: %v", err)
	}
}

func TestEnsure_EmptyEntries(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	if err := Ensure(base, "marki", []string{}, noopChown); err != nil {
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
	if err := Ensure(base, "marki", all, noopChown); err != nil {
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
	if err := Ensure(base, "marki", []string{"data", "db"}, noopChown); err != nil {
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

func TestEnsure_ChownsAllDirsTo1000000(t *testing.T) {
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
	if err := Ensure(base, "svc", []string{"data", "db"}, stub); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if len(chowned) != 3 {
		t.Fatalf("expected 3 chown calls (root + 2 subdirs), got %d: %v", len(chowned), chowned)
	}
	for _, c := range chowned {
		if c.uid != 1000000 || c.gid != 1000000 {
			t.Errorf("chown %s: got uid=%d gid=%d, want 1000000", c.path, c.uid, c.gid)
		}
	}
}
```

- [ ] **Step 5: Fix the call site in install.go**

Find line 179 in `internal/install/install.go` (the `datadir.Ensure` call):

```go
// OLD:
if err = datadir.Ensure(cfg.DataBase, bf.Name, bf.Data); err != nil {
    return rollback(fmt.Errorf("creating data directories: %w", err))
}
```

Change to (temporary — will be fully rewritten in Task 3):

```go
// NEW (temporary — names extraction and full flow comes in Task 3):
if err = datadir.Ensure(cfg.DataBase, bf.Name, bf.Data, os.Lchown); err != nil {
    return rollback(fmt.Errorf("creating data directories: %w", err))
}
```

Also add `"os"` to the imports in `install.go` if not already present.

- [ ] **Step 6: Run all tests**

```bash
cd /home/arne/source/bases && /usr/local/go/bin/go test ./internal/datadir/... ./internal/install/... -v 2>&1 | tail -20
```

Expected: all pass.

- [ ] **Step 7: Run linter**

```bash
cd /home/arne/source/bases && golangci-lint run ./internal/datadir/... ./internal/install/...
```

Expected: no issues.

- [ ] **Step 8: Commit**

```bash
cd /home/arne/source/bases && git add internal/datadir/datadir.go internal/datadir/datadir_test.go internal/install/install.go && git commit -m "feat: datadir.Ensure accepts chownFn; chown dirs to uid 1000000"
```

---

## Task 2: Basefile struct — new types and parse.go updates

**Files:**
- Modify: `internal/basefile/basefile.go`
- Modify: `internal/basefile/parse.go`
- Modify: `internal/basefile/basefile_test.go`
- Modify: `internal/basefile/marki_test.go`
- Modify: `docs/example/Basefile`
- Modify: `docs/full-example/Basefile`
- Modify: `examples/Basefile`
- Modify: `internal/install/install.go` (minimal: fix bf.Auth and bf.Data references)
- Modify: `internal/install/install_test.go` (fix testBF helper)

**Context:** Remove `Auth string` and `Data []string` from `Basefile`. Add `SetupConfig`, `AuthConfig`, `OIDCEnvNames`, `DataEntry`. Add custom `UnmarshalYAML` for both `Basefile` (calls `applyDefaults()`) and `DataEntry` (accepts string or map). Update `parse.go` to recognize `setup:` instead of `auth:`/`data:`, and drop the allowlist for data entry names. Fix every file that directly constructs or reads `bf.Auth` / `bf.Data`. Migrate the three example Basefiles so the docs tests keep passing.

- [ ] **Step 1: Write failing parsing tests**

Add to `internal/basefile/basefile_test.go`:

```go
func TestParse_SetupDataStringShorthand(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: svc
image: ubuntu:24.04
port: 8080
setup:
  data:
    - db
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(bf.Setup.Data) != 1 {
		t.Fatalf("Setup.Data: got %d entries, want 1", len(bf.Setup.Data))
	}
	if bf.Setup.Data[0].Name != "db" {
		t.Errorf("Data[0].Name: got %q, want %q", bf.Setup.Data[0].Name, "db")
	}
	if bf.Setup.Data[0].Path != "/data/db" {
		t.Errorf("Data[0].Path: got %q, want %q", bf.Setup.Data[0].Path, "/data/db")
	}
}

func TestParse_SetupDataLongForm(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: svc
image: ubuntu:24.04
port: 8080
setup:
  data:
    - name: uploads
      path: /srv/uploads
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(bf.Setup.Data) != 1 {
		t.Fatalf("Setup.Data: got %d entries, want 1", len(bf.Setup.Data))
	}
	if bf.Setup.Data[0].Name != "uploads" {
		t.Errorf("Data[0].Name: got %q, want %q", bf.Setup.Data[0].Name, "uploads")
	}
	if bf.Setup.Data[0].Path != "/srv/uploads" {
		t.Errorf("Data[0].Path: got %q, want %q", bf.Setup.Data[0].Path, "/srv/uploads")
	}
}

func TestParse_SetupOIDCDefaults(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: svc
image: ubuntu:24.04
port: 8080
setup:
  auth:
    type: oidc
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bf.Setup.Auth.Type != "oidc" {
		t.Errorf("Auth.Type: got %q, want %q", bf.Setup.Auth.Type, "oidc")
	}
	if bf.Setup.Auth.CallbackPath != "/auth/callback" {
		t.Errorf("CallbackPath: got %q, want %q", bf.Setup.Auth.CallbackPath, "/auth/callback")
	}
	if bf.Setup.Auth.Env.Issuer != "OIDC_ISSUER" {
		t.Errorf("Env.Issuer: got %q, want %q", bf.Setup.Auth.Env.Issuer, "OIDC_ISSUER")
	}
	if bf.Setup.Auth.Env.ClientID != "OIDC_CLIENT_ID" {
		t.Errorf("Env.ClientID: got %q", bf.Setup.Auth.Env.ClientID)
	}
	if bf.Setup.Auth.Env.ClientSecret != "OIDC_CLIENT_SECRET" {
		t.Errorf("Env.ClientSecret: got %q", bf.Setup.Auth.Env.ClientSecret)
	}
	if bf.Setup.Auth.Env.CallbackURL != "OIDC_CALLBACK_URL" {
		t.Errorf("Env.CallbackURL: got %q", bf.Setup.Auth.Env.CallbackURL)
	}
	if bf.Setup.BaseURL != "BASE_URL" {
		t.Errorf("BaseURL: got %q, want %q", bf.Setup.BaseURL, "BASE_URL")
	}
}

func TestParse_SetupOIDCPartialOverride(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: svc
image: ubuntu:24.04
port: 8080
setup:
  base_url: MY_URL
  auth:
    type: oidc
    callback_path: /oauth/callback
    env:
      issuer: MY_ISSUER
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bf.Setup.BaseURL != "MY_URL" {
		t.Errorf("BaseURL: got %q, want %q", bf.Setup.BaseURL, "MY_URL")
	}
	if bf.Setup.Auth.CallbackPath != "/oauth/callback" {
		t.Errorf("CallbackPath: got %q, want %q", bf.Setup.Auth.CallbackPath, "/oauth/callback")
	}
	if bf.Setup.Auth.Env.Issuer != "MY_ISSUER" {
		t.Errorf("Env.Issuer: got %q, want %q", bf.Setup.Auth.Env.Issuer, "MY_ISSUER")
	}
	// Non-overridden fields should still have defaults.
	if bf.Setup.Auth.Env.ClientID != "OIDC_CLIENT_ID" {
		t.Errorf("Env.ClientID: got %q, want default", bf.Setup.Auth.Env.ClientID)
	}
}

func TestParse_NoSetupBlock_BaseURLDefaultApplied(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: svc
image: ubuntu:24.04
port: 8080
`)
	bf, err := Parse(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bf.Setup.BaseURL != "BASE_URL" {
		t.Errorf("BaseURL: got %q, want %q", bf.Setup.BaseURL, "BASE_URL")
	}
	// Non-OIDC: OIDCEnvNames should be zero-value.
	if bf.Setup.Auth.Env.Issuer != "" {
		t.Errorf("Env.Issuer should be empty for non-OIDC service, got %q", bf.Setup.Auth.Env.Issuer)
	}
}

func TestParse_UnrecognisedTopLevelField_setup_nowValid(t *testing.T) {
	t.Parallel()
	dir := makeBasefile(t, `
name: svc
image: ubuntu:24.04
port: 8080
setup:
  base_url: APP_URL
`)
	_, err := Parse(dir)
	if err != nil {
		t.Errorf("setup: should be a valid top-level field, got error: %v", err)
	}
}
```

- [ ] **Step 2: Run to confirm they fail**

```bash
cd /home/arne/source/bases && /usr/local/go/bin/go test ./internal/basefile/... -run "TestParse_Setup" -v 2>&1 | head -30
```

Expected: compile errors or test failures (struct fields don't exist yet).

- [ ] **Step 3: Rewrite `internal/basefile/basefile.go`**

```go
package basefile

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// Task represents a single named task declared in a Basefile.
// Commands are the shell commands to run, in declaration order.
type Task struct {
	Key      string
	Commands []string
}

// TaskList is an ordered list of tasks that preserves YAML declaration order.
type TaskList []Task

func (tl *TaskList) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(value.Content)-1; i += 2 {
		keyNode := value.Content[i]
		valNode := value.Content[i+1]
		task := Task{Key: keyNode.Value}
		switch valNode.Kind {
		case yaml.ScalarNode:
			task.Commands = []string{valNode.Value}
		case yaml.SequenceNode:
			for _, item := range valNode.Content {
				task.Commands = append(task.Commands, item.Value)
			}
		}
		*tl = append(*tl, task)
	}
	return nil
}

// OIDCEnvNames holds the environment variable names that bases uses to inject
// OIDC credentials into the container. All fields default to standard names
// when auth.type is "oidc".
type OIDCEnvNames struct {
	Issuer       string `yaml:"issuer"`        // defaults to "OIDC_ISSUER"
	ClientID     string `yaml:"client_id"`     // defaults to "OIDC_CLIENT_ID"
	ClientSecret string `yaml:"client_secret"` // defaults to "OIDC_CLIENT_SECRET"
	CallbackURL  string `yaml:"callback_url"`  // defaults to "OIDC_CALLBACK_URL"
}

// AuthConfig configures bases-managed authentication for a service.
type AuthConfig struct {
	Type         string       `yaml:"type"`          // "oidc" or ""
	CallbackPath string       `yaml:"callback_path"` // defaults to "/auth/callback" when type==oidc
	Env          OIDCEnvNames `yaml:"env"`
}

// DataEntry describes a single data directory that bases creates on the host
// and bind-mounts into the container. It supports two YAML forms:
//
//	- db                        # string shorthand: name=db, path=/data/db
//	- name: uploads             # long form
//	  path: /srv/uploads
type DataEntry struct {
	Name string // subdirectory name under /var/lib/bases/<service>/
	Path string // mount path inside the container; defaults to /data/<name>
}

// UnmarshalYAML implements yaml.Unmarshaler for DataEntry, accepting both
// string shorthand and {name, path} map forms.
func (d *DataEntry) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		d.Name = value.Value
		return nil
	case yaml.MappingNode:
		type plain DataEntry
		return value.Decode((*plain)(d))
	default:
		return fmt.Errorf("data entry must be a string or a mapping, got node kind %v", value.Kind)
	}
}

// SetupConfig holds all bases-managed install-time wiring for a service.
type SetupConfig struct {
	BaseURL string      `yaml:"base_url"` // env var name for https://<subdomain>; defaults to "BASE_URL"
	Auth    AuthConfig  `yaml:"auth"`
	Data    []DataEntry `yaml:"data"`
}

// applyDefaults fills in zero-value fields with their canonical defaults.
// OIDCEnvNames and CallbackPath defaults are applied only when Auth.Type == "oidc".
func (s *SetupConfig) applyDefaults() {
	if s.BaseURL == "" {
		s.BaseURL = "BASE_URL"
	}
	if s.Auth.Type == "oidc" {
		if s.Auth.CallbackPath == "" {
			s.Auth.CallbackPath = "/auth/callback"
		}
		if s.Auth.Env.Issuer == "" {
			s.Auth.Env.Issuer = "OIDC_ISSUER"
		}
		if s.Auth.Env.ClientID == "" {
			s.Auth.Env.ClientID = "OIDC_CLIENT_ID"
		}
		if s.Auth.Env.ClientSecret == "" {
			s.Auth.Env.ClientSecret = "OIDC_CLIENT_SECRET"
		}
		if s.Auth.Env.CallbackURL == "" {
			s.Auth.Env.CallbackURL = "OIDC_CALLBACK_URL"
		}
	}
	for i := range s.Data {
		if s.Data[i].Path == "" {
			s.Data[i].Path = "/data/" + s.Data[i].Name
		}
	}
}

// Basefile is the parsed and validated representation of a Basefile.
type Basefile struct {
	Name        string            `yaml:"name"`
	Description string            `yaml:"description"`
	Version     string            `yaml:"version"`
	Image       string            `yaml:"image"`
	Port        int               `yaml:"port"`
	Env         map[string]string `yaml:"env"`
	Setup       SetupConfig       `yaml:"setup"`
	Tasks       TaskList          `yaml:"tasks"`
}

// UnmarshalYAML implements yaml.Unmarshaler for Basefile. It delegates to the
// default decoder then applies setup defaults, ensuring they are applied
// regardless of which parse entry point is used.
func (bf *Basefile) UnmarshalYAML(value *yaml.Node) error {
	type plain Basefile
	if err := value.Decode((*plain)(bf)); err != nil {
		return err
	}
	bf.Setup.applyDefaults()
	return nil
}
```

- [ ] **Step 4: Update `internal/basefile/parse.go`**

Replace the `validTopLevelFields` map, remove `validDataEntries`, and update `validate()`:

```go
var validTopLevelFields = map[string]bool{
	"name": true, "description": true, "version": true,
	"image": true, "port": true, "setup": true,
	"env": true, "tasks": true,
}
```

Remove the `validDataEntries` map entirely.

Update `validate()` — remove the `bf.Auth` enum check and `bf.Data` entry check, add `bf.Setup.Auth.Type` enum check:

```go
func validate(bf *Basefile) error {
	// Required fields.
	if bf.Name == "" {
		return &ValidationError{Field: "name", Constraint: "required"}
	}
	if bf.Image == "" {
		return &ValidationError{Field: "image", Constraint: "required"}
	}
	if bf.Port == 0 {
		return &ValidationError{Field: "port", Constraint: "required"}
	}

	// Name format: lowercase letters, digits, hyphens only.
	if !namePattern.MatchString(bf.Name) {
		return &ValidationError{Field: "name", Constraint: "format", Value: bf.Name}
	}

	// Auth type enum.
	switch bf.Setup.Auth.Type {
	case "", "oidc":
		// valid
	default:
		return &ValidationError{Field: "setup.auth.type", Constraint: "enum", Value: bf.Setup.Auth.Type}
	}

	// Task keys: install, start, backup:<non-empty>.
	for _, task := range bf.Tasks {
		key := task.Key
		if key == "install" || key == "start" {
			continue
		}
		if strings.HasPrefix(key, "backup:") && len(key) > len("backup:") {
			continue
		}
		return &ValidationError{Field: "tasks", Constraint: "unrecognised", Value: key}
	}

	return nil
}
```

- [ ] **Step 5: Migrate the three example/docs Basefiles**

`docs/example/Basefile`:
```yaml
name: myapp
description: My example application
version: 1.0.0
image: ubuntu:24.04
port: 8080

env:
  APP_ENV: production

setup:
  data:
    - name: data
      path: /var/lib/bases/myapp/data

tasks:
  install: |
    apt-get update -y
    apt-get install -y myapp
    myapp init --data-dir /var/lib/bases/myapp/data
  start: |
    myapp serve --port 8080 --data-dir /var/lib/bases/myapp/data
```

`docs/full-example/Basefile`:
```yaml
name: fullapp
description: Full-featured example showing every Basefile field
version: 2.3.1
image: ubuntu:24.04
port: 9000

env:
  APP_ENV: production
  LOG_LEVEL: info

setup:
  auth:
    type: oidc
    callback_path: /auth/callback

  data:
    - name: data
      path: /var/lib/bases/fullapp/data
    - name: db
      path: /var/lib/bases/fullapp/db
    - name: config
      path: /var/lib/bases/fullapp/config

tasks:
  install: |
    apt-get update -y
    apt-get install -y fullapp
    fullapp migrate --db /var/lib/bases/fullapp/db
  start: |
    fullapp serve --port 9000 \
      --db /var/lib/bases/fullapp/db \
      --data /var/lib/bases/fullapp/data \
      --config /var/lib/bases/fullapp/config
  backup:db: |
    fullapp dump --output /var/lib/bases/fullapp/db/backup.sql
  backup:config: |
    cp -r /var/lib/bases/fullapp/config /var/lib/bases/fullapp/data/config-backup
```

`examples/Basefile` (the marki example used by `TestParse_Marki`):
```yaml
name: marki
description: Minimal markdown wiki server
image: ubuntu:24.04
port: 3000

env:
  DOCS_DIR: /var/lib/bases/marki/data
  PORT: "3000"

setup:
  data:
    - name: data
      path: /var/lib/bases/marki/data

tasks:
  install: |
    apt-get update -y
    apt-get install -y curl git
    curl -fsSL https://go.dev/dl/go1.24.1.linux-amd64.tar.gz -o /tmp/go.tar.gz
    rm -rf /usr/local/go
    tar -C /usr/local -xzf /tmp/go.tar.gz
    rm /tmp/go.tar.gz
    export PATH=$PATH:/usr/local/go/bin
    export HOME=/root
    go install code.bas.es/arne/marki@latest
    cp /root/go/bin/marki /usr/local/bin/marki
  start: |
    marki --docs /var/lib/bases/marki/data --port 3000
```

- [ ] **Step 6: Update `internal/basefile/marki_test.go`**

Replace the `bf.Auth` and `bf.Data` checks with the new struct fields:

```go
// Replace:
if bf.Auth != "" && bf.Auth != "none" {
    t.Errorf("Auth: got %q, want \"\" or \"none\"", bf.Auth)
}
if len(bf.Data) != 1 || bf.Data[0] != "data" {
    t.Errorf("Data: got %v, want [data]", bf.Data)
}

// With:
if bf.Setup.Auth.Type != "" {
    t.Errorf("Setup.Auth.Type: got %q, want empty (no auth)", bf.Setup.Auth.Type)
}
if len(bf.Setup.Data) != 1 || bf.Setup.Data[0].Name != "data" {
    t.Errorf("Setup.Data: got %v, want one entry with Name=data", bf.Setup.Data)
}
```

- [ ] **Step 7: Fix compile errors in `internal/install/install.go`**

Two references to removed fields must be updated (minimal fix — full overhaul is Task 3):

Find the `datadir.Ensure` call (around line 179) — update `bf.Data` to extract names:

```go
// Replace the temporary Task 1 fix:
if err = datadir.Ensure(cfg.DataBase, bf.Name, bf.Data, os.Lchown); err != nil {

// With:
names := make([]string, len(bf.Setup.Data))
for i, e := range bf.Setup.Data {
    names[i] = e.Name
}
if err = datadir.Ensure(cfg.DataBase, bf.Name, names, os.Lchown); err != nil {
    return rollback(fmt.Errorf("creating data directories: %w", err))
}
```

Find the OIDC check (around line 241) — update `bf.Auth` to `bf.Setup.Auth.Type`:

```go
// Replace:
if bf.Auth == "oidc" && deps.OIDCClients != nil {

// With:
if bf.Setup.Auth.Type == "oidc" && deps.OIDCClients != nil {
```

- [ ] **Step 8: Fix `testBF` helper in `internal/install/install_test.go`**

The `testBF` function constructs a `*basefile.Basefile` directly. Update it:

```go
func testBF(t *testing.T, opts ...func(*basefile.Basefile)) *basefile.Basefile {
	t.Helper()
	bf := &basefile.Basefile{
		Name:  "svc",
		Image: "ubuntu:24.04",
		Port:  8080,
		Env:   map[string]string{"FOO": "bar"},
		Setup: basefile.SetupConfig{
			BaseURL: "BASE_URL", // must set explicitly — bypasses UnmarshalYAML/applyDefaults
			Data:    []basefile.DataEntry{{Name: "data", Path: "/data/data"}},
		},
		Tasks: basefile.TaskList{
			{Key: "install", Commands: []string{"echo hi"}},
			{Key: "start", Commands: []string{"svc --port 8080"}},
		},
	}
	for _, o := range opts {
		o(bf)
	}
	return bf
}

// Also update the two existing OIDC tests that set b.Auth = "oidc" (now removed field).
// In TestInstall_AuthOIDC_CreatesOIDCClientRow, replace:
//   b.Auth = "oidc"
// with:
//   b.Setup.Auth = basefile.AuthConfig{
//       Type: "oidc", CallbackPath: "/auth/callback",
//       Env: basefile.OIDCEnvNames{Issuer: "OIDC_ISSUER", ClientID: "OIDC_CLIENT_ID",
//           ClientSecret: "OIDC_CLIENT_SECRET", CallbackURL: "OIDC_CALLBACK_URL"},
//   }
// And update testCfg call to testCfgWithIssuer (see below) since ErrNoIssuer now fires
// when auth.type==oidc and cfg.Issuer=="". Add a helper:
//
//   func testCfgWithIssuer(base string, bf *basefile.Basefile, issuer string) install.Config {
//       cfg := testCfg(base, bf)
//       cfg.Issuer = issuer
//       return cfg
//   }
//
// And change the Run call in TestInstall_AuthOIDC_CreatesOIDCClientRow to use:
//   testCfgWithIssuer(t.TempDir(), bf, "https://auth.bases.fismen.no")
//
// TestInstall_NoOIDC_NoClientRow does NOT set auth: oidc, so it just needs the
// b.Auth line removed (it was already "" in that test path — no change needed there).
```

- [ ] **Step 9: Run all tests**

```bash
cd /home/arne/source/bases && /usr/local/go/bin/go test ./... 2>&1 | tail -30
```

Expected: all pass.

- [ ] **Step 10: Run linter**

```bash
cd /home/arne/source/bases && golangci-lint run ./...
```

Expected: no issues.

- [ ] **Step 11: Commit**

```bash
cd /home/arne/source/bases && git add internal/basefile/ internal/install/install.go internal/install/install_test.go docs/example/Basefile docs/full-example/Basefile examples/Basefile && git commit -m "feat: replace Auth/Data fields with setup: block in Basefile"
```

---

## Task 3: install.go — full flow overhaul

**Files:**
- Modify: `internal/install/install.go`
- Modify: `internal/install/install_test.go`
- Modify: `internal/install/source_test.go`
- Modify: `internal/server/server_test.go`

**Context:** Add `AddDisk` to `IncusClient` interface, `ErrNoIssuer` sentinel, `Issuer` to `Config`. Rewrite `run()` to: (a) guard on OIDC+no-issuer, (b) create data dirs and AddDisk before Start, (c) inject BASE_URL always, (d) inject OIDC credentials before Start, (e) extend rollback with `dataDirsCreated` and `oidcCreated` flags. All `mockIncus` implementations across the codebase need `AddDisk` added.

- [ ] **Step 1: Write failing tests**

Add to `internal/install/install_test.go`:

First, add `addDiskCalls` tracking to `mockIncus` and an `AddDisk` method stub, and add `setEnvMaps` to record env maps passed:

```go
// Add these fields to mockIncus struct:
//   addDiskCalls []string
//   setEnvMaps   []map[string]string
//   addDiskErr   error

// Add this method:
func (m *mockIncus) AddDisk(name, diskName, source, target string) error {
	m.record(fmt.Sprintf("AddDisk(%s,%s,%s,%s)", name, diskName, source, target))
	m.addDiskCalls = append(m.addDiskCalls, fmt.Sprintf("%s|%s|%s|%s", name, diskName, source, target))
	return m.addDiskErr
}

// Update SetEnv to also record env maps:
func (m *mockIncus) SetEnv(name string, env map[string]string) error {
	m.record(fmt.Sprintf("SetEnv(%s)", name))
	m.setEnvMaps = append(m.setEnvMaps, env)
	return m.setEnvErr
}
```

Then add the new tests:

```go
func TestInstall_AddDiskCalledForDataEntries(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	base := t.TempDir()
	bf := testBF(t, func(b *basefile.Basefile) {
		b.Setup.Data = []basefile.DataEntry{
			{Name: "db", Path: "/data/db"},
			{Name: "uploads", Path: "/srv/uploads"},
		}
	})
	if err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		testCfg(base, bf), deps, noop); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(incus.addDiskCalls) != 2 {
		t.Fatalf("expected 2 AddDisk calls, got %d: %v", len(incus.addDiskCalls), incus.addDiskCalls)
	}
	// First entry: name=db, diskName=svc-db, source=<base>/svc/db, target=/data/db
	wantFirst := fmt.Sprintf("svc|svc-db|%s|/data/db", filepath.Join(base, "svc", "db"))
	if incus.addDiskCalls[0] != wantFirst {
		t.Errorf("AddDisk[0]: got %q, want %q", incus.addDiskCalls[0], wantFirst)
	}
	// Second entry: name=uploads, diskName=svc-uploads, source=<base>/svc/uploads, target=/srv/uploads
	wantSecond := fmt.Sprintf("svc|svc-uploads|%s|/srv/uploads", filepath.Join(base, "svc", "uploads"))
	if incus.addDiskCalls[1] != wantSecond {
		t.Errorf("AddDisk[1]: got %q, want %q", incus.addDiskCalls[1], wantSecond)
	}
}

func TestInstall_BaseURLAlwaysInjected(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t, func(b *basefile.Basefile) {
		// No setup.auth, no data — minimal service.
		b.Setup.Data = nil
	})
	if err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		testCfg(t.TempDir(), bf), deps, noop); err != nil {
		t.Fatalf("Run: %v", err)
	}

	found := false
	for _, env := range incus.setEnvMaps {
		if v, ok := env["BASE_URL"]; ok {
			if v != "https://svc.bases.fismen.no" {
				t.Errorf("BASE_URL: got %q, want %q", v, "https://svc.bases.fismen.no")
			}
			found = true
		}
	}
	if !found {
		t.Errorf("BASE_URL was never injected via SetEnv; setEnvMaps: %v", incus.setEnvMaps)
	}
}

func TestInstall_OIDCCredsInjectedBeforeStart(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()
	oidcClients := authstore.NewOIDCClientStore(database)
	deps := install.Deps{
		Incus:       incus,
		Caddy:       caddy,
		DB:          database,
		OIDCClients: oidcClients,
	}

	bf := testBF(t, func(b *basefile.Basefile) {
		b.Setup.Auth = basefile.AuthConfig{
			Type:         "oidc",
			CallbackPath: "/auth/callback",
			Env: basefile.OIDCEnvNames{
				Issuer:       "OIDC_ISSUER",
				ClientID:     "OIDC_CLIENT_ID",
				ClientSecret: "OIDC_CLIENT_SECRET",
				CallbackURL:  "OIDC_CALLBACK_URL",
			},
		}
		b.Setup.Data = nil
	})
	cfg := testCfg(t.TempDir(), bf)
	cfg.Issuer = "https://auth.bases.fismen.no"

	if err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		cfg, deps, noop); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Find the OIDC SetEnv call.
	var oidcEnv map[string]string
	for _, env := range incus.setEnvMaps {
		if _, ok := env["OIDC_ISSUER"]; ok {
			oidcEnv = env
			break
		}
	}
	if oidcEnv == nil {
		t.Fatalf("no SetEnv call with OIDC_ISSUER found; calls: %v", incus.setEnvMaps)
	}
	if oidcEnv["OIDC_ISSUER"] != "https://auth.bases.fismen.no" {
		t.Errorf("OIDC_ISSUER: got %q, want %q", oidcEnv["OIDC_ISSUER"], "https://auth.bases.fismen.no")
	}
	if oidcEnv["OIDC_CALLBACK_URL"] != "https://svc.bases.fismen.no/auth/callback" {
		t.Errorf("OIDC_CALLBACK_URL: got %q, want %q", oidcEnv["OIDC_CALLBACK_URL"], "https://svc.bases.fismen.no/auth/callback")
	}
	if oidcEnv["OIDC_CLIENT_ID"] == "" {
		t.Error("OIDC_CLIENT_ID should be non-empty")
	}
	if oidcEnv["OIDC_CLIENT_SECRET"] == "" {
		t.Error("OIDC_CLIENT_SECRET should be non-empty")
	}

	// Verify all SetEnv calls happen before Start.
	// No static bf.Env in this test, so we expect exactly 2 SetEnv calls before Start:
	// one for BASE_URL, one for OIDC credentials.
	setEnvBeforeStart := 0
	startSeen := false
	for _, call := range incus.calls {
		if strings.HasPrefix(call, "Start") {
			startSeen = true
			break
		}
		if strings.HasPrefix(call, "SetEnv") {
			setEnvBeforeStart++
		}
	}
	if !startSeen {
		t.Error("Start was never called")
	}
	if setEnvBeforeStart < 2 {
		t.Errorf("expected at least 2 SetEnv calls before Start (BASE_URL + OIDC), got %d; calls: %v", setEnvBeforeStart, incus.calls)
	}
}

func TestInstall_ErrNoIssuerWhenOIDCAndNoIssuer(t *testing.T) {
	t.Parallel()
	incus := &mockIncus{}
	caddy := &mockCaddy{}
	deps, cleanup := testDeps(t, incus, caddy)
	defer cleanup()

	bf := testBF(t, func(b *basefile.Basefile) {
		b.Setup.Auth = basefile.AuthConfig{
			Type:         "oidc",
			CallbackPath: "/auth/callback",
			Env: basefile.OIDCEnvNames{
				Issuer: "OIDC_ISSUER", ClientID: "OIDC_CLIENT_ID",
				ClientSecret: "OIDC_CLIENT_SECRET", CallbackURL: "OIDC_CALLBACK_URL",
			},
		}
		b.Setup.Data = nil
	})
	cfg := testCfg(t.TempDir(), bf)
	// cfg.Issuer is "" — no issuer configured.

	err := install.Run(context.Background(), "/src/svc", "svc.bases.fismen.no",
		cfg, deps, noop)
	if !errors.Is(err, install.ErrNoIssuer) {
		t.Errorf("expected ErrNoIssuer, got: %v", err)
	}
	// Container must not have been created.
	if incus.called("Create") {
		t.Error("Create should not be called when ErrNoIssuer")
	}
}
```

- [ ] **Step 2: Run to confirm they fail**

```bash
cd /home/arne/source/bases && /usr/local/go/bin/go test ./internal/install/... -run "TestInstall_AddDisk|TestInstall_BaseURL|TestInstall_OIDC|TestInstall_ErrNoIssuer" -v 2>&1 | head -30
```

Expected: compile errors (AddDisk not in interface, ErrNoIssuer doesn't exist, Issuer not in Config).

- [ ] **Step 3: Add `AddDisk` stub to `mockSourceIncus` in `source_test.go`**

Add one line to `internal/install/source_test.go`:

```go
func (m *mockSourceIncus) AddDisk(name, diskName, source, target string) error { return nil }
```

- [ ] **Step 4: Add `AddDisk` stub to `mockIncus` in `server_test.go`**

Add one line to `internal/server/server_test.go`:

```go
func (m *mockIncus) AddDisk(name, diskName, source, target string) error { return nil }
```

- [ ] **Step 5: Rewrite `internal/install/install.go`**

Key changes (implement in place — do not lose existing logic):

**Add to imports:** `"path/filepath"` (if not already there).

**Add sentinel error** (at package level near other sentinels):

```go
// ErrNoIssuer is returned when a service requires OIDC auth but no issuer URL
// is configured in install.Config.
var ErrNoIssuer = errors.New("OIDC auth requires an issuer URL (embedded_auth.issuer not configured)")
```

**Add `AddDisk` to `IncusClient` interface:**

```go
type IncusClient interface {
    Create(name, image string) error
    SetEnv(name string, env map[string]string) error
    AddDisk(name, diskName, source, target string) error
    Start(name string) error
    WaitForIP(name string, timeout time.Duration) (string, error)
    Exec(name string, command []string) (stdout, stderr string, exitCode int, err error)
    Stop(name string, force bool) error
    Destroy(name string) error
    Exists(name string) (bool, error)
}
```

**Add `Issuer string` to `Config`:**

```go
type Config struct {
    DataBase   string
    CaddyURL   string
    Domain     string
    SourcesDir string
    Issuer     string // embedded OIDC provider issuer URL, e.g. "https://auth.bases.fismen.no"
    ParseURL         func(ctx context.Context, url, sourcesDir string) (*basefile.Basefile, string, error)
    ParseURLPreview  func(ctx context.Context, url, cloneRoot string) (*basefile.Basefile, error)
    ParseLocalPath   func(path string) (*basefile.Basefile, error)
}
```

**Rewrite `run()` — replace the body from the subdomain check onward:**

```go
func run(ctx context.Context, bf *basefile.Basefile, sourcePath string, cloned bool, subdomain string, cfg Config, deps Deps, progress func(string)) error {
	// 1. Check subdomain uniqueness before touching anything.
	var existing int
	err := deps.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM services WHERE subdomain=?", subdomain).Scan(&existing)
	if err != nil {
		return fmt.Errorf("checking subdomain uniqueness: %w", err)
	}
	if existing > 0 {
		return fmt.Errorf("subdomain %q: %w", subdomain, ErrSubdomainInUse)
	}

	// 2. Pre-flight: detect orphaned containers/source dirs.
	if stale, _ := StaleCheck(ctx, bf.Name, cfg.SourcesDir, deps.DB, deps.Incus); stale {
		return &basefile.SourceExistsError{Name: bf.Name}
	}

	// 3. Guard: OIDC auth requires an issuer URL to be configured.
	if bf.Setup.Auth.Type == "oidc" && cfg.Issuer == "" {
		return ErrNoIssuer
	}

	var (
		containerCreated bool
		dataDirsCreated  bool
		oidcCreated      bool
		caddyAdded       bool
	)

	rollback := func(origErr error) error {
		if caddyAdded {
			_ = deps.Caddy.RemoveRoute(bf.Name)
		}
		if containerCreated {
			_ = deps.Incus.Stop(bf.Name, true)
			_ = deps.Incus.Destroy(bf.Name)
		}
		if oidcCreated && deps.OIDCClients != nil {
			_ = deps.OIDCClients.Delete(ctx, bf.Name)
		}
		if dataDirsCreated {
			_ = os.RemoveAll(filepath.Join(cfg.DataBase, bf.Name))
		}
		if cloned {
			_ = os.RemoveAll(sourcePath)
		}
		_, _ = deps.DB.ExecContext(ctx, "DELETE FROM services WHERE name=?", bf.Name)
		return origErr
	}

	// 4. Create container.
	progress(fmt.Sprintf("Creating container %q from %s...", bf.Name, bf.Image))
	if err = deps.Incus.Create(bf.Name, bf.Image); err != nil {
		return fmt.Errorf("creating container: %w", err)
	}
	containerCreated = true

	// 5. Inject static environment variables.
	if len(bf.Env) > 0 {
		progress("Setting environment variables...")
		if err = deps.Incus.SetEnv(bf.Name, bf.Env); err != nil {
			return rollback(fmt.Errorf("setting env vars: %w", err))
		}
	}

	// 6. Create data directories on host and chown to Incus container root (uid 1000000).
	if len(bf.Setup.Data) > 0 {
		progress("Creating data directories...")
		names := make([]string, len(bf.Setup.Data))
		for i, e := range bf.Setup.Data {
			names[i] = e.Name
		}
		if err = datadir.Ensure(cfg.DataBase, bf.Name, names, os.Lchown); err != nil {
			return rollback(fmt.Errorf("creating data directories: %w", err))
		}
		dataDirsCreated = true

		// 7. Bind-mount each data directory into the container (must be before Start).
		progress("Mounting data directories...")
		for _, entry := range bf.Setup.Data {
			diskName := bf.Name + "-" + entry.Name
			source := filepath.Join(cfg.DataBase, bf.Name, entry.Name)
			if err = deps.Incus.AddDisk(bf.Name, diskName, source, entry.Path); err != nil {
				return rollback(fmt.Errorf("adding disk %q: %w", diskName, err))
			}
		}
	}

	// 8. Inject BASE_URL (always — every service gets its public URL).
	baseURLVarName := bf.Setup.BaseURL
	progress("Injecting BASE_URL...")
	if err = deps.Incus.SetEnv(bf.Name, map[string]string{
		baseURLVarName: "https://" + subdomain,
	}); err != nil {
		return rollback(fmt.Errorf("setting BASE_URL: %w", err))
	}

	// 9. If OIDC auth: create client credentials and inject them before Start.
	if bf.Setup.Auth.Type == "oidc" && deps.OIDCClients != nil {
		progress("Registering OIDC client...")
		oidcClient, insertErr := deps.OIDCClients.Insert(ctx, bf.Name)
		if insertErr != nil {
			return rollback(fmt.Errorf("registering OIDC client: %w", insertErr))
		}
		oidcCreated = true

		auth := bf.Setup.Auth
		oidcEnv := map[string]string{
			auth.Env.Issuer:       cfg.Issuer,
			auth.Env.ClientID:     oidcClient.ClientID,
			auth.Env.ClientSecret: oidcClient.ClientSecret,
			auth.Env.CallbackURL:  "https://" + subdomain + auth.CallbackPath,
		}
		progress("Injecting OIDC credentials...")
		if err = deps.Incus.SetEnv(bf.Name, oidcEnv); err != nil {
			return rollback(fmt.Errorf("setting OIDC env vars: %w", err))
		}
	}

	// 10. Start container.
	progress(fmt.Sprintf("Starting container %q...", bf.Name))
	if err = deps.Incus.Start(bf.Name); err != nil {
		return rollback(fmt.Errorf("starting container: %w", err))
	}

	// 11. Wait for IP.
	progress("Waiting for container IP address...")
	ip, err := deps.Incus.WaitForIP(bf.Name, 60*time.Second)
	if err != nil {
		return rollback(fmt.Errorf("waiting for IP: %w", err))
	}

	// 12. Run install task.
	installScript := taskScript(bf, "install")
	if installScript != "" {
		progress("Running install task...")
		var stdout, stderr string
		var exitCode int
		stdout, stderr, exitCode, err = deps.Incus.Exec(bf.Name, []string{"sh", "-c", installScript})
		if err != nil {
			return rollback(fmt.Errorf("install task exec: %w", err))
		}
		if exitCode != 0 {
			return rollback(fmt.Errorf("install task exited %d\nstdout: %s\nstderr: %s: %w", exitCode, stdout, stderr, ErrInstallTaskFailed))
		}
	}

	// 13. Add Caddy route.
	target := fmt.Sprintf("%s:%d", ip, bf.Port)
	progress(fmt.Sprintf("Adding Caddy route %s → %s...", subdomain, target))
	if err = deps.Caddy.AddRoute(bf.Name, subdomain, target); err != nil {
		return rollback(fmt.Errorf("adding Caddy route: %w", err))
	}
	caddyAdded = true

	// 14. Run start task (fire-and-forget via nohup).
	status := "installed"
	startScript := taskScript(bf, "start")
	if startScript != "" {
		progress("Starting service...")
		wrapped := fmt.Sprintf("nohup sh -c %s > /var/log/bases-start.log 2>&1 &", shellQuote(startScript))
		_, _, _, err = deps.Incus.Exec(bf.Name, []string{"sh", "-c", wrapped})
		if err != nil {
			return rollback(fmt.Errorf("start task exec: %w", err))
		}
		status = "running"
	}

	// 15. Record in DB.
	_, err = deps.DB.ExecContext(ctx,
		`INSERT INTO services (name, subdomain, source_path, image, status) VALUES (?,?,?,?,?)`,
		bf.Name, subdomain, sourcePath, bf.Image, status)
	if err != nil {
		return rollback(fmt.Errorf("recording service in DB: %w", err))
	}

	progress(fmt.Sprintf("Done. %s is %s at %s", bf.Name, status, subdomain))
	return nil
}
```

- [ ] **Step 6: Update `mockIncus` in `install_test.go`**

Add the new fields and methods to `mockIncus`:

```go
type mockIncus struct {
	calls        []string
	createErr    error
	setEnvErr    error
	startErr     error
	waitIPErr    error
	waitIPAddr   string
	execErr      error
	execExit     int
	stopErr      error
	destroyErr   error
	existsResult bool
	addDiskErr   error
	addDiskCalls []string
	setEnvMaps   []map[string]string
}

func (m *mockIncus) AddDisk(name, diskName, source, target string) error {
	m.record(fmt.Sprintf("AddDisk(%s,%s,%s,%s)", name, diskName, source, target))
	m.addDiskCalls = append(m.addDiskCalls, fmt.Sprintf("%s|%s|%s|%s", name, diskName, source, target))
	return m.addDiskErr
}
```

Update `SetEnv` to record the map:

```go
func (m *mockIncus) SetEnv(name string, env map[string]string) error {
	m.record(fmt.Sprintf("SetEnv(%s)", name))
	m.setEnvMaps = append(m.setEnvMaps, env)
	return m.setEnvErr
}
```

Also add `"path/filepath"` to imports in `install_test.go`.

- [ ] **Step 7: Add `filepath` to install_test.go imports and `authstore` import**

The new OIDC test uses `authstore.NewOIDCClientStore`. Add to imports:

```go
import (
    // existing imports...
    "path/filepath"
    "bases/internal/authstore"
)
```

- [ ] **Step 8: Run all tests**

```bash
cd /home/arne/source/bases && /usr/local/go/bin/go test ./... 2>&1 | tail -30
```

Expected: all pass.

- [ ] **Step 9: Run linter**

```bash
cd /home/arne/source/bases && golangci-lint run ./...
```

Expected: no issues.

- [ ] **Step 10: Commit**

```bash
cd /home/arne/source/bases && git add internal/install/ internal/server/server_test.go && git commit -m "feat: install flow — bind-mount data dirs, inject BASE_URL and OIDC creds"
```

---

## Task 4: Wire Issuer into server.go and main.go

**Files:**
- Modify: `internal/server/server.go`
- Modify: `cmd/bases/main.go`

**Context:** `install.Config.Issuer` was added in Task 3 but is not yet populated anywhere. Two construction sites in `main.go` and one effective site via server.go need `Issuer: cfg.EmbeddedAuth.Issuer` added. The field is read from `cfg.EmbeddedAuth.Issuer` which is already loaded from the config file.

- [ ] **Step 1: Find and update the `installCfg` in `server.go`**

Search `internal/server/server.go` for where `install.Config{` is constructed. Add `Issuer: s.cfg.EmbeddedAuth.Issuer` (or however the server accesses config — it stores `cfg *config.Config`).

The server's `installCfg` is stored as a field (`s.installCfg`). Find where it is passed in from `New(...)` and trace back to `main.go` where it's constructed.

In `cmd/bases/main.go`, the `serve` case constructs `installCfg` around line 97. Add `Issuer`:

```go
installCfg := install.Config{
    DataBase:   "/var/lib/bases",
    CaddyURL:   "http://localhost:2019",
    Domain:     cfg.Domain,
    SourcesDir: sourcesDir,
    Issuer:     cfg.EmbeddedAuth.Issuer,
}
```

- [ ] **Step 2: Update the `install` subcommand in `main.go`**

Around line 185, the `install` case also constructs `installCfg`. Add `Issuer`:

```go
installCfg := install.Config{
    DataBase:   "/var/lib/bases",
    CaddyURL:   "http://localhost:2019",
    Domain:     cfg.Domain,
    SourcesDir: cfg.SourcesDir,
    Issuer:     cfg.EmbeddedAuth.Issuer,
}
```

- [ ] **Step 3: Build and verify**

```bash
cd /home/arne/source/bases && /usr/local/go/bin/go build ./... && /usr/local/go/bin/go test ./... 2>&1 | tail -10
```

Expected: clean build, all tests pass.

- [ ] **Step 4: Run linter**

```bash
cd /home/arne/source/bases && golangci-lint run ./...
```

- [ ] **Step 5: Commit**

```bash
cd /home/arne/source/bases && git add internal/server/server.go cmd/bases/main.go && git commit -m "feat: wire EmbeddedAuth.Issuer into install.Config"
```

---

## Task 5: Migrate tub and marki Basefiles

**Files:**
- Modify: `~/source/tub/Basefile`
- Modify: `~/source/marki/Basefile`

**Context:** The actual service Basefiles on disk still use the old `auth:` / `data:` format. They need migrating to `setup:`. These are external repos — commit to each one separately.

- [ ] **Step 1: Update `~/source/tub/Basefile`**

```yaml
name: tub
description: Personal YouTube video feed manager
version: v0.1.0
image: images:alpine/3.21
port: 8080

setup:
  auth:
    type: oidc
    callback_path: /auth/callback

  data:
    - name: db
      path: /var/lib/bases/tub/db

tasks:
  install: |
    set -e
    apk add --no-cache curl
    case $(uname -m) in
      x86_64)  GOARCH=amd64 ;;
      aarch64) GOARCH=arm64 ;;
      *)       echo "unsupported arch: $(uname -m)"; exit 1 ;;
    esac
    curl -fsSL https://go.dev/dl/go1.25.0.linux-${GOARCH}.tar.gz -o /tmp/go.tar.gz
    rm -rf /usr/local/go
    tar -C /usr/local -xzf /tmp/go.tar.gz
    rm /tmp/go.tar.gz
    export PATH=$PATH:/usr/local/go/bin
    export HOME=/root
    go install code.bas.es/arne/tub@v0.1.0
    cp /root/go/bin/tub /usr/local/bin/tub
  start: |
    DB_PATH=/var/lib/bases/tub/db/tub.db /usr/local/bin/tub
```

- [ ] **Step 2: Commit tub Basefile**

```bash
cd ~/source/tub && git add Basefile && git commit -m "chore: migrate Basefile to setup: block format"
```

- [ ] **Step 3: Update `~/source/marki/Basefile`**

```yaml
name: marki
description: Minimal markdown wiki server
version: 0.0.2
image: images:alpine/3.21
port: 3000

env:
  DOCS_DIR: /var/lib/bases/marki/data
  PORT: "3000"

setup:
  data:
    - name: data
      path: /var/lib/bases/marki/data

tasks:
  install: |
    set -e
    apk add --no-cache curl git
    curl -fsSL https://go.dev/dl/go1.25.0.linux-amd64.tar.gz -o /tmp/go.tar.gz
    rm -rf /usr/local/go
    tar -C /usr/local -xzf /tmp/go.tar.gz
    rm /tmp/go.tar.gz
    export PATH=$PATH:/usr/local/go/bin
    export HOME=/root
    go install code.bas.es/arne/marki@latest
    cp /root/go/bin/marki /usr/local/bin/marki
    mkdir -p /var/lib/bases/marki/data
    printf '# Marki is installed!\n\nCongratulations — marki is up and running.\n\nYou can delete this file and start adding your own pages.\n' > /var/lib/bases/marki/data/success.md
  start: |
    marki --docs /var/lib/bases/marki/data --port 3000
```

- [ ] **Step 4: Commit marki Basefile**

```bash
cd ~/source/marki && git add Basefile && git commit -m "chore: migrate Basefile to setup: block format"
```

- [ ] **Step 5: Run full bases test suite one final time**

```bash
cd /home/arne/source/bases && /usr/local/go/bin/go test ./... && golangci-lint run ./...
```

Expected: all pass, no lint issues.
