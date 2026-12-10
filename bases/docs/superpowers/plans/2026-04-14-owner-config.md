# Owner Config Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add an `owner` config field so data directories are owned by a named system user (e.g. `arne`) instead of hardcoded UID 1000000, and containers get `raw.idmap` so the owner's files are accessible inside.

**Architecture:** The `owner` field in `bases.yaml` is resolved to UID/GID at config load time via `os/user.Lookup`. This UID/GID flows through `install.Config` into `datadir.Ensure` and a new `incus.Client.SetIDMap` method. Default when `owner` is empty: fall back to UID/GID of the process running bases (i.e. the service user).

**Tech Stack:** Go stdlib `os/user`, Incus Go client API

**Deploy safety:** The dev provisioning script (`scripts/provision-bases.sh`) writes `/etc/bases.yaml` without an `owner` field. The default (empty → current process user) resolves to root on dev VMs, which is correct since dev VMs run bases as root. The deploy script (`scripts/deploy-bases.sh`) only pushes a binary and restarts — no config or ownership changes. Neither script needs modification.

---

## File Map

| File | Action | Responsibility |
|------|--------|----------------|
| `internal/config/config.go` | Modify | Add `Owner` field, add `ResolveOwner` function |
| `internal/config/config_test.go` | Modify | Test owner field parsing and resolution |
| `internal/datadir/datadir.go` | Modify | Accept UID/GID as parameters instead of hardcoding 1000000 |
| `internal/datadir/datadir_test.go` | Modify | Update tests for parameterized UID/GID |
| `internal/incus/incus.go` | Modify | Add `SetIDMap` method |
| `internal/incus/incus_test.go` | No change | `SetIDMap` calls Incus API; tested via integration tests only |
| `internal/install/install.go` | Modify | Add `OwnerUID`/`OwnerGID` to `Config`, wire through to datadir and idmap |
| `internal/install/install_test.go` | Modify | Add `SetIDMap` to mock, verify UID/GID flows through |
| `cmd/bases/serve.go` | Modify | Resolve owner, pass UID/GID to install config |
| `cmd/bases/install.go` | Modify | Same as serve.go |

---

### Task 1: Add Owner field to config and resolve to UID/GID

**Files:**
- Modify: `internal/config/config.go`
- Modify: `internal/config/config_test.go`

- [ ] **Step 1: Write failing tests for Owner field**

Add these tests to `internal/config/config_test.go`:

```go
func TestLoad_OwnerField(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, `
domain: example.com
db: /tmp/bases.db
listen: 0.0.0.0:8080
owner: nobody
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if cfg.Owner != "nobody" {
		t.Errorf("Owner: got %q, want %q", cfg.Owner, "nobody")
	}
}

func TestLoad_OwnerFieldEmpty(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, `
domain: example.com
db: /tmp/bases.db
listen: 0.0.0.0:8080
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if cfg.Owner != "" {
		t.Errorf("Owner: got %q, want empty", cfg.Owner)
	}
}

func TestResolveOwner_CurrentUser(t *testing.T) {
	t.Parallel()
	uid, gid, err := ResolveOwner("")
	if err != nil {
		t.Fatalf("ResolveOwner empty: %v", err)
	}
	if uid == 0 && gid == 0 {
		t.Skip("running as root, skip uid check")
	}
	if uid < 0 || gid < 0 {
		t.Errorf("expected non-negative uid/gid, got %d/%d", uid, gid)
	}
}

func TestResolveOwner_NonexistentUser(t *testing.T) {
	t.Parallel()
	_, _, err := ResolveOwner("nonexistent_user_xyzzy_12345")
	if err == nil {
		t.Fatal("expected error for nonexistent user, got nil")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/config/ -run 'TestLoad_Owner|TestResolveOwner' -v`
Expected: compilation errors (Owner field and ResolveOwner don't exist)

- [ ] **Step 3: Implement Owner field and ResolveOwner**

Add to `internal/config/config.go`:

```go
import (
	"os/user"
	"strconv"
)
```

Add `Owner` field to `Config` struct:

```go
type Config struct {
	Domain       string              `yaml:"domain"`
	DB           string              `yaml:"db"`
	Listen       string              `yaml:"listen"`
	SourcesDir   string              `yaml:"sources_dir"`
	Owner        string              `yaml:"owner"`
	OIDC         auth.OIDCConfig     `yaml:"oidc"`
	EmbeddedAuth oidcprovider.Config `yaml:"embedded_auth"`
}
```

Add sentinel error and function:

```go
// ErrUnknownOwner is returned when the configured owner user does not exist.
var ErrUnknownOwner = errors.New("config: unknown owner user")

// ResolveOwner resolves a username to its UID and GID. If name is empty, it
// returns the UID/GID of the current process user.
func ResolveOwner(name string) (uid, gid int, err error) {
	var u *user.User
	if name == "" {
		u, err = user.Current()
	} else {
		u, err = user.Lookup(name)
	}
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %s", ErrUnknownOwner, err)
	}
	uid, err = strconv.Atoi(u.Uid)
	if err != nil {
		return 0, 0, fmt.Errorf("parsing uid %q: %w", u.Uid, err)
	}
	gid, err = strconv.Atoi(u.Gid)
	if err != nil {
		return 0, 0, fmt.Errorf("parsing gid %q: %w", u.Gid, err)
	}
	return uid, gid, nil
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/config/ -v`
Expected: all PASS

- [ ] **Step 5: Run linter**

Run: `golangci-lint run ./internal/config/`
Expected: no errors

- [ ] **Step 6: Commit**

```bash
git add internal/config/config.go internal/config/config_test.go
git commit -m "feat: add owner config field with user lookup"
```

---

### Task 2: Parameterize datadir UID/GID

**Files:**
- Modify: `internal/datadir/datadir.go`
- Modify: `internal/datadir/datadir_test.go`

- [ ] **Step 1: Update test for parameterized UID/GID**

Replace `TestEnsure_ChownsAllDirsTo1000000` in `internal/datadir/datadir_test.go`:

```go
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
	if err := Ensure(base, "svc", []string{"data", "db"}, 5000, 5000, stub); err != nil {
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
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/datadir/ -run TestEnsure_ChownsAllDirsToGivenUID -v`
Expected: compilation error (wrong number of arguments to Ensure)

- [ ] **Step 3: Update Ensure signature**

Change `internal/datadir/datadir.go`:

```go
// Ensure creates the service data directory structure under base.
// It creates base/name/ and one subdirectory for each entry in entries.
// All directories are created with mode 0750.
// chownFn is called on each directory with the given uid and gid.
// Pass os.Lchown in production.
// The operation is idempotent: re-running never fails or destroys existing data.
func Ensure(base, name string, entries []string, uid, gid int, chownFn func(path string, uid, gid int) error) error {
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
	}
	for _, dir := range dirs {
		if err := os.Chmod(dir, 0750); err != nil {
			return fmt.Errorf("chmod %s: %w", dir, err)
		}
		if err := chownFn(dir, uid, gid); err != nil {
			return fmt.Errorf("chowning %s to %d:%d: %w", dir, uid, gid, err)
		}
	}
	return nil
}
```

- [ ] **Step 4: Fix all other callers in tests**

Update every `Ensure` call in `internal/datadir/datadir_test.go` to pass `1000000, 1000000` as UID/GID (preserving existing behavior for those tests). The affected tests and their calls:

- `TestEnsure_CreatesServiceRootAndSubdirs`: `Ensure(base, "marki", []string{"data", "db"}, 1000000, 1000000, noopChown)`
- `TestEnsure_Idempotent`: both calls → `Ensure(base, "marki", []string{"data"}, 1000000, 1000000, noopChown)`
- `TestEnsure_EmptyEntries`: `Ensure(base, "marki", []string{}, 1000000, 1000000, noopChown)`
- `TestEnsure_AllFourDataValues`: `Ensure(base, "marki", all, 1000000, 1000000, noopChown)`
- `TestEnsure_OnlyRequestedSubdirs`: `Ensure(base, "marki", []string{"data", "db"}, 1000000, 1000000, noopChown)`
- `TestEnsure_CreatesSubdirsBeforeChown`: `Ensure(base, "svc", []string{"db"}, 1000000, 1000000, restrictive)`

- [ ] **Step 5: Run all datadir tests**

Run: `go test ./internal/datadir/ -v`
Expected: all PASS

- [ ] **Step 6: Run linter**

Run: `golangci-lint run ./internal/datadir/`
Expected: no errors

- [ ] **Step 7: Commit**

```bash
git add internal/datadir/datadir.go internal/datadir/datadir_test.go
git commit -m "feat: parameterize datadir UID/GID instead of hardcoding 1000000"
```

---

### Task 3: Add SetIDMap to Incus client

**Files:**
- Modify: `internal/incus/incus.go`

- [ ] **Step 1: Add SetIDMap method**

Add to `internal/incus/incus.go` after the `Create` method:

```go
// SetIDMap configures raw.idmap on a stopped container so that the given host
// UID/GID maps to the same UID/GID inside the container. This allows the host
// owner to write files that the container process can read.
func (c *Client) SetIDMap(name string, uid, gid int) error {
	inst, etag, err := c.c.GetInstance(name)
	if err != nil {
		return fmt.Errorf("getting instance %q: %w", name, err)
	}
	if inst.Config == nil {
		inst.Config = make(map[string]string)
	}
	inst.Config["raw.idmap"] = fmt.Sprintf("both %d %d 1", uid, uid)
	op, err := c.c.UpdateInstance(name, inst.Writable(), etag)
	if err != nil {
		return fmt.Errorf("setting idmap on %q: %w", name, err)
	}
	if err := op.Wait(); err != nil {
		return fmt.Errorf("waiting for idmap on %q: %w", name, err)
	}
	return nil
}
```

Note: `both <hostid> <nsid> <range>` maps both UID and GID. We map host UID to the same UID inside the container (e.g. `both 1000 1000 1`).

- [ ] **Step 2: Verify it compiles**

Run: `go build ./internal/incus/`
Expected: success

- [ ] **Step 3: Run linter**

Run: `golangci-lint run ./internal/incus/`
Expected: no errors

- [ ] **Step 4: Commit**

```bash
git add internal/incus/incus.go
git commit -m "feat: add SetIDMap method to Incus client"
```

---

### Task 4: Wire owner UID/GID through install flow

**Files:**
- Modify: `internal/install/install.go`
- Modify: `internal/install/install_test.go`

- [ ] **Step 1: Add SetIDMap to IncusClient interface and mock**

In `internal/install/install.go`, add to `IncusClient` interface:

```go
SetIDMap(name string, uid, gid int) error
```

In `internal/install/install_test.go`, add to `mockIncus` struct:

```go
setIDMapErr error
```

Add mock method:

```go
func (m *mockIncus) SetIDMap(name string, uid, gid int) error {
	m.record(fmt.Sprintf("SetIDMap(%s,%d,%d)", name, uid, gid))
	return m.setIDMapErr
}
```

- [ ] **Step 2: Add OwnerUID/OwnerGID to install.Config**

In `internal/install/install.go`, add fields to `Config`:

```go
type Config struct {
	DataBase   string
	CaddyURL   string
	Domain     string
	SourcesDir string
	Issuer     string
	OwnerUID   int
	OwnerGID   int

	ParseURL        func(ctx context.Context, url, sourcesDir string) (*basefile.Basefile, string, error)
	ParseURLPreview func(ctx context.Context, url, cloneRoot string) (*basefile.Basefile, error)
	ParseLocalPath  func(path string) (*basefile.Basefile, error)
	ChownFn         func(path string, uid, gid int) error
	RunFunc         func(ctx context.Context, source, subdomain string, cfg Config, deps Deps, progress func(string)) error
}
```

- [ ] **Step 3: Write failing test for owner UID flow**

Add to `internal/install/install_test.go`:

```go
func TestRun_SetsIDMapWithOwnerUID(t *testing.T) {
	t.Parallel()
	database := db.TestDB(t)
	incusMock := &mockIncus{waitIPAddr: "10.0.0.5"}
	caddyMock := &mockCaddy{}
	bf := minimalBasefile()
	bf.Setup.Data = []basefile.DataEntry{{Name: "data", Path: "/srv/data"}}
	src := writeBasefile(t, bf)

	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "example.com",
		OwnerUID: 5000,
		OwnerGID: 5000,
	}
	deps := install.Deps{
		Incus: incusMock,
		Caddy: caddyMock,
		DB:    database,
	}

	err := install.Run(context.Background(), src, "test.example.com", cfg, deps, func(string) {})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if !incusMock.called("SetIDMap") {
		t.Error("expected SetIDMap to be called")
	}
}
```

- [ ] **Step 4: Run test to verify it fails**

Run: `go test ./internal/install/ -run TestRun_SetsIDMapWithOwnerUID -v`
Expected: FAIL (SetIDMap not called in run())

- [ ] **Step 5: Wire UID/GID into run()**

In the `run` function in `internal/install/install.go`, update step 6 (data directory creation) to pass UID/GID:

```go
if err = datadir.Ensure(cfg.DataBase, bf.Name, names, cfg.OwnerUID, cfg.OwnerGID, chownFn); err != nil {
```

Add a new step between container creation (step 4) and env vars (step 5) to set the idmap:

```go
// 4b. Set raw.idmap so the owner's host UID maps into the container.
if cfg.OwnerUID > 0 {
	progress("Configuring container UID mapping...")
	if err = deps.Incus.SetIDMap(bf.Name, cfg.OwnerUID, cfg.OwnerGID); err != nil {
		return rollback(fmt.Errorf("setting idmap: %w", err))
	}
}
```

- [ ] **Step 6: Run all install tests**

Run: `go test ./internal/install/ -v`
Expected: all PASS

- [ ] **Step 7: Run linter**

Run: `golangci-lint run ./internal/install/`
Expected: no errors

- [ ] **Step 8: Commit**

```bash
git add internal/install/install.go internal/install/install_test.go
git commit -m "feat: wire owner UID/GID through install flow with idmap"
```

---

### Task 5: Wire owner resolution into CLI entry points

**Files:**
- Modify: `cmd/bases/serve.go`
- Modify: `cmd/bases/install.go`

- [ ] **Step 1: Update serve.go**

In `cmd/bases/serve.go`, after loading config and before building `installCfg`, resolve the owner:

```go
ownerUID, ownerGID, err := config.ResolveOwner(cfg.Owner)
if err != nil {
	return fmt.Errorf("resolving owner: %w", err)
}
```

Then add to the `installCfg` struct literal:

```go
installCfg := install.Config{
	DataBase:   "/var/lib/bases",
	CaddyURL:   "http://localhost:2019",
	Domain:     cfg.Domain,
	SourcesDir: sourcesDir,
	Issuer:     cfg.EmbeddedAuth.Issuer,
	OwnerUID:   ownerUID,
	OwnerGID:   ownerGID,
}
```

- [ ] **Step 2: Update install.go**

Same pattern in `cmd/bases/install.go` — resolve owner before building installCfg, add OwnerUID/OwnerGID fields.

- [ ] **Step 3: Verify it compiles and lints**

Run: `go build ./cmd/bases/ && golangci-lint run ./cmd/bases/`
Expected: success

- [ ] **Step 4: Run full test suite**

Run: `go test ./... && golangci-lint run ./...`
Expected: all PASS, no lint errors

- [ ] **Step 5: Commit**

```bash
git add cmd/bases/serve.go cmd/bases/install.go
git commit -m "feat: resolve owner config and pass UID/GID to install flow"
```

---

### Task 6: Fix existing deployment on abase

This task is manual ops work on the abase VM, not code changes.

- [ ] **Step 1: Fix bases user subuid/subgid**

```bash
ssh abase 'sudo sh -c "echo bases:1000:1 >> /etc/subuid && echo bases:1000:1 >> /etc/subgid"'
```

This allows the `bases` user's Incus to map host UID 1000 into containers.

Note: keep the existing `bases:1000000:1` line — it's needed for the default Incus unprivileged mapping. The new line adds UID 1000 (arne) as an additional allowed mapping.

- [ ] **Step 2: Add owner to bases.yaml**

```bash
ssh abase 'sudo sh -c "echo \"owner: arne\" >> /etc/bases.yaml"'
```

- [ ] **Step 3: Chown existing data dirs**

```bash
ssh abase 'sudo chown -R 1000:1000 /var/lib/bases/blog /var/lib/bases/tub'
```

- [ ] **Step 4: Add raw.idmap to existing containers and restart**

```bash
ssh abase 'sudo incus stop blog && sudo incus config set blog raw.idmap="both 1000 1000 1" && sudo incus start blog'
ssh abase 'sudo incus stop tub && sudo incus config set tub raw.idmap="both 1000 1000 1" && sudo incus start tub'
```

- [ ] **Step 5: Deploy new binary**

Build and deploy using the deploy script, then restart the bases service.

- [ ] **Step 6: Verify arne can write to blog data dir**

```bash
ssh abase 'touch /var/lib/bases/blog/data/test.md && rm /var/lib/bases/blog/data/test.md'
```

Expected: success, no permission denied.
