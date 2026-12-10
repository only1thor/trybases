# Basefile `setup:` Block Design

## Problem

Three gaps prevent services with data directories and OIDC auth from working out of the box:

1. **Data directory bind-mounts** — `datadir.Ensure` creates host directories but never adds Incus disk devices, so containers cannot access their data.
2. **OIDC env var injection** — `auth: oidc` registers an OIDC client in the DB but never injects credentials (`OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, `OIDC_CALLBACK_URL`) into the container.
3. **Data directory UID ownership** — directories are created owned by the bases process user; Incus unprivileged containers map container root (uid 0) to host uid 1000000, so the container cannot access the directories.

Additionally, `BASE_URL` (the service's public HTTPS address) is known to bases but never injected, forcing manual setup.

The existing `auth: string` and `data: []string` top-level fields are being replaced by a structured `setup:` block that gives bases a dedicated namespace for all install-time wiring, keeping it separate from static service configuration.

## Basefile Format

### Before

```yaml
name: tub
image: images:alpine/3.21
port: 8080
auth: oidc
data:
  - db
env:
  LOG_LEVEL: info
tasks:
  install: ...
  start: ...
```

### After

```yaml
name: tub
description: Tube tracking
image: images:alpine/3.21
port: 8080

env:
  LOG_LEVEL: info          # purely static values; bases passes these through unchanged

setup:
  base_url: BASE_URL       # env var name bases injects with https://<subdomain>
                           # optional — defaults to BASE_URL

  auth:
    type: oidc
    callback_path: /auth/callback   # optional — defaults to /auth/callback
    env:
      issuer: OIDC_ISSUER           # optional — these are all defaults
      client_id: OIDC_CLIENT_ID
      client_secret: OIDC_CLIENT_SECRET
      callback_url: OIDC_CALLBACK_URL

  data:
    - db                            # shorthand: host /var/lib/bases/<name>/db → container /data/db
    - name: uploads
      path: /srv/uploads            # long form: host /var/lib/bases/<name>/uploads → container /srv/uploads

tasks:
  install: ...
  start: ...
```

### Rules

- `setup:` is optional. Services with no data directories and no auth need not include it.
- `base_url` env var is **always injected** for every service, even without a `setup:` block, using the default name `BASE_URL`. The value is `"https://" + subdomain`.
- `setup.auth.type` replaces the top-level `auth:` field. Only `"oidc"` is currently supported.
- Data entries support two forms:
  - **String shorthand:** `"db"` → `{Name: "db", Path: "/data/db"}`
  - **Long form:** `{name: "uploads", path: "/srv/uploads"}`
- `setup.base_url` (the env var name) defaults to `"BASE_URL"` if empty.
- `setup.auth.callback_path` and `setup.auth.env` defaults are applied **only when `auth.type == "oidc"`**. Non-OIDC services leave `AuthConfig` at its zero value; no defaults are filled in.

## Basefile Struct Changes

**File:** `internal/basefile/basefile.go`

Remove `Auth string` and `Data []string`. Add:

```go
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

type SetupConfig struct {
    BaseURL string      `yaml:"base_url"` // env var name; defaults to "BASE_URL"
    Auth    AuthConfig  `yaml:"auth"`
    Data    []DataEntry `yaml:"data"`
}

type AuthConfig struct {
    Type         string       `yaml:"type"`          // "oidc" or ""
    CallbackPath string       `yaml:"callback_path"` // defaults to "/auth/callback" when type==oidc
    Env          OIDCEnvNames `yaml:"env"`
}

type OIDCEnvNames struct {
    Issuer       string `yaml:"issuer"`        // defaults to "OIDC_ISSUER"
    ClientID     string `yaml:"client_id"`     // defaults to "OIDC_CLIENT_ID"
    ClientSecret string `yaml:"client_secret"` // defaults to "OIDC_CLIENT_SECRET"
    CallbackURL  string `yaml:"callback_url"`  // defaults to "OIDC_CALLBACK_URL"
}

// DataEntry is a single data directory bind-mount spec.
// It supports YAML unmarshaling from either a plain string ("db") or a
// map ({name: uploads, path: /srv/uploads}).
type DataEntry struct {
    Name string // subdirectory name under /var/lib/bases/<service>/
    Path string // mount path inside the container; defaults to /data/<name>
}
```

`DataEntry` requires a custom `UnmarshalYAML` that accepts both string and map forms. If the YAML node is neither a scalar string nor a mapping, return a descriptive error: `fmt.Errorf("data entry must be a string or a mapping, got %v", node.Kind)`.

`SetupConfig.applyDefaults()` is called from within `Basefile`'s own `UnmarshalYAML` method (not from `Parse`, `ParseFromURL`, or `ParseFromURLPreview`). Placing it in `UnmarshalYAML` ensures defaults are applied regardless of which parse entry point is used, and regardless of whether the caller uses `yaml.Unmarshal` directly or via a wrapper.

`SetupConfig.applyDefaults()` logic:

```
BaseURL = "BASE_URL" if empty                   // always

if Auth.Type == "oidc":
    CallbackPath = "/auth/callback" if empty
    Env.Issuer       = "OIDC_ISSUER"       if empty
    Env.ClientID     = "OIDC_CLIENT_ID"    if empty
    Env.ClientSecret = "OIDC_CLIENT_SECRET" if empty
    Env.CallbackURL  = "OIDC_CALLBACK_URL" if empty

for each DataEntry:
    Path = "/data/" + Name if empty
```

`CallbackPath` and `OIDCEnvNames` are **never** populated for non-OIDC services.

## Install Flow Changes

**File:** `internal/install/install.go`

### IncusClient interface

Add `AddDisk` — adds a directory bind-mount device to the container config. Must be called before `Start`; devices take effect when the container boots. If a device with the same `diskName` already exists, it is overwritten (the underlying `UpdateInstance` patches the devices map). `StaleCheck` prevents a pre-existing container from reaching this call in normal operation.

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

### Config struct

Add `Issuer string` — the embedded OIDC provider issuer URL (e.g. `"https://auth.bases.fismen.no"`). Required when any service uses `auth.type: oidc`. Must be set in every `install.Config` construction site, including the CLI `install` subcommand.

```go
type Config struct {
    DataBase   string
    CaddyURL   string
    Domain     string
    SourcesDir string
    Issuer     string
    // ...
}
```

Add sentinel error:

```go
var ErrNoIssuer = errors.New("OIDC auth requires an issuer URL (embedded_auth.issuer not configured)")
```

### `SetEnv` is additive

Each `SetEnv` call adds or overwrites only the keys it provides; it does not replace the container's entire environment. Three separate calls are made in `run()` — for static env, BASE_URL, and OIDC credentials — and all accumulate correctly.

### Revised `run()` order

```
1.  Subdomain uniqueness check
2.  Stale pre-flight (StaleCheck)
3.  If auth.type == "oidc" && cfg.Issuer == "": return ErrNoIssuer
4.  Create container                              → containerCreated = true
5.  SetEnv — static env from bf.Env (additive; unchanged from today)
6.  datadir.Ensure(cfg.DataBase, bf.Name, names) — create host directories,
      chown all of them (including base/name/) to 1000000:1000000
                                                  → dataDirsCreated = true
7.  AddDisk — for each data entry, add bind-mount to stopped container:
                 diskName = bf.Name + "-" + entry.Name
                 source   = filepath.Join(cfg.DataBase, bf.Name, entry.Name)
                 target   = entry.Path  (e.g. "/data/db")
8.  SetEnv — {baseURLVarName: "https://" + subdomain} (additive; always)
9.  If auth.type == "oidc":
        OIDCClients.Insert → oidcClient             → oidcCreated = true
        SetEnv (additive) — {issuerVar: cfg.Issuer,
                  clientIDVar: oidcClient.ClientID,
                  clientSecretVar: oidcClient.ClientSecret,
                  callbackURLVar: "https://" + subdomain + auth.CallbackPath}
10. Start container
11. WaitForIP
12. Exec install task
13. AddRoute                                      → caddyAdded = true
14. Exec start task
15. DB insert
```

Steps 3–9 all happen before Start so env vars and disk devices are available when the container first boots.

**OIDC env var values:**
- `OIDC_ISSUER` (or configured name) = `cfg.Issuer` (the auth server's base URL)
- `OIDC_CLIENT_ID` = `oidcClient.ClientID`
- `OIDC_CLIENT_SECRET` = `oidcClient.ClientSecret`
- `OIDC_CALLBACK_URL` = `"https://" + subdomain + auth.CallbackPath` — this is the **service's own** callback endpoint, not the issuer URL.

**`names` in step 6** is `[]string` extracted from `bf.Setup.Data` immediately before the call:

```go
names := make([]string, len(bf.Setup.Data))
for i, e := range bf.Setup.Data {
    names[i] = e.Name
}
if err = datadir.Ensure(cfg.DataBase, bf.Name, names, os.Lchown); err != nil {
    return rollback(fmt.Errorf("creating data directories: %w", err))
}
dataDirsCreated = true
```

`datadir.Ensure`'s signature is unchanged in its `base/name/entries` semantics; it takes `[]string`.

### Rollback

```go
rollback := func(origErr error) error {
    if caddyAdded      { _ = deps.Caddy.RemoveRoute(bf.Name) }
    if containerCreated {
        _ = deps.Incus.Stop(bf.Name, true)
        _ = deps.Incus.Destroy(bf.Name)
    }
    if oidcCreated     { _ = deps.OIDCClients.Delete(ctx, bf.Name) }
    if dataDirsCreated { _ = os.RemoveAll(filepath.Join(cfg.DataBase, bf.Name)) }
    if cloned          { _ = os.RemoveAll(sourcePath) }
    _, _ = deps.DB.ExecContext(ctx, "DELETE FROM services WHERE name=?", bf.Name)
    return origErr
}
```

`dataDirsCreated` is set to `true` after `datadir.Ensure` succeeds. On rollback, the entire `<DataBase>/<name>/` tree is removed. This is safe because a rollback means the install never completed; no successfully-running service had data there. If a prior partial install left orphaned data dirs without a Incus container or source clone, `StaleCheck` will not catch this case (it only checks source dir and container). This is an accepted known gap — the data dir cleanup is handled by uninstall, not by stale detection.

`OIDCClientStore.Delete` already exists — no new method needed.

## datadir Package Changes

**File:** `internal/datadir/datadir.go`

The `Ensure` function signature gains a `chownFn` parameter to allow test injection without a package-level variable (which is not goroutine-safe with `t.Parallel()`):

```go
func Ensure(base, name string, entries []string, chownFn func(path string, uid, gid int) error) error
```

Production callers pass `os.Lchown`. Tests pass a no-op stub.

After creating each directory (including `base/name/` root and all subdirs), call `chownFn(dir, 1000000, 1000000)`. The chown applies to all directories in the tree, including the service root. Hosty runs as root in production; the chown always succeeds.

```go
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
```

This replaces the existing `os.Getuid() == 0` guard entirely.

## Server Changes

**File:** `internal/server/server.go`

Pass `cfg.EmbeddedAuth.Issuer` into `install.Config.Issuer` when constructing the install config.

## CLI Changes

**File:** `cmd/bases/main.go`

The CLI `install` subcommand constructs its own `install.Config` independently of the server. It must also set `Issuer: cfg.EmbeddedAuth.Issuer`. Both `installCfg` construction sites in `main.go` (the `serve` path and the `install` subcommand path) must be updated.

## Files Changed

| File | Change |
|------|--------|
| `internal/basefile/basefile.go` | Remove `Auth`, `Data`; add `SetupConfig`, `AuthConfig`, `OIDCEnvNames`, `DataEntry` with custom YAML unmarshaling and defaults |
| `internal/basefile/basefile_test.go` | Parsing tests for all new forms |
| `internal/install/install.go` | Add `AddDisk` to interface; add `Issuer` + `ErrNoIssuer`; revise `run()` order; extend rollback |
| `internal/install/install_test.go` | Add `AddDisk` to `mockIncus`; tests for disk mounting, BASE_URL injection, OIDC env injection, `ErrNoIssuer` guard |
| `internal/datadir/datadir.go` | Add `chownFn` parameter; unconditional chown to 1000000:1000000 |
| `internal/datadir/datadir_test.go` | Test chown with stubbed `chownFn` |
| `internal/server/server.go` | Pass `Issuer` into install config |
| `cmd/bases/main.go` | Pass `Issuer` into both `installCfg` construction sites |
| `~/source/tub/Basefile` | Migrate to `setup:` format |
| `~/source/marki/Basefile` | Migrate to `setup:` format (no auth, no data) |

## What Does Not Change

- `StaleCheck` — unchanged; already handles both orphan conditions
- `CleanupStale` — unchanged; removes source dir and destroys container
- `basefile.SourceExistsError` — unchanged
- `OIDCClientStore.Delete` — already exists, no change needed
- Caddy integration — unchanged
- DB schema — unchanged (OIDC client table already exists)
- `install-stale.html` template — unchanged
