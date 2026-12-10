# FIX-003 — imageSource hardcodes Incus remotes, breaking non-map images

> Task file managed by the PM agent. Do not edit directly.

**Type:** Bug fix (Track A — quality)
**Feature ref:** F-003 (Incus adapter), F-007 (Install flow)
**Status:** Open
**Created:** 2026-03-21

---

## Bug description

`internal/incus/incus.go`, function `imageSource` (line ~72), maps remote names to
server URLs and protocols via a hardcoded `knownRemotes` map containing only two
entries: `"ubuntu"` and `"images"`. Any `remote:alias` reference whose remote is not
in that map falls through to a local-alias lookup, which passes the full
`remote:alias` string as a local alias. Incus cannot resolve it and returns:

```
creating container: waiting for container creation "<name>": Image not provided for instance creation
```

**Trigger:** marki's Basefile was updated to use an alpine image whose remote is not
`ubuntu` or `images`. The install flow failed with the above error.

**Root cause:** The hardcoded map cannot grow to cover all possible Incus remotes. The
correct authority for remote-to-URL mapping is the Incus client config file
(`~/.config/incus/config.yml`), which the operator populates via `incus remote add`.

---

## Fix design

Replace `knownRemotes` with dynamic lookup from the Incus client config.

The Incus Go client library (`github.com/lxc/incus/v6`) provides a config package
(exact package path TBD — see T-001 research task) for loading the client config file.

**Restructured `imageSource` flow:**

1. Parse `remote:alias` from the ref (same as now).
2. If a remote prefix is present, load the Incus client config and look up the
   remote's server URL and protocol.
3. Build `api.InstanceSource` from those values.
4. If the remote is not found in the config, return a clear typed error:
   `"unknown Incus remote %q — add it with \`incus remote add\`"`.
5. If no remote prefix, treat as local alias (same as now).

**Config loading:** Load config once per `imageSource` call (or inject a loader
function for testability — see test discussion below). Do not cache between calls;
config file changes are expected to take effect without restarting bases.

**Typed error:** Declare a sentinel `var ErrUnknownRemote = errors.New("unknown Incus remote")` at package level. The error message includes the remote name for operator
clarity.

---

## Test discussion (completed 2026-03-21)

**Behaviours to verify:**
- `imageSource` with a known remote (present in loaded config) returns the correct
  `api.InstanceSource` (server URL, protocol, alias).
- `imageSource` with an unknown remote (not in config) returns `ErrUnknownRemote`
  (wrapped with remote name).
- `imageSource` with no remote prefix (local alias) returns a local
  `api.InstanceSource` and does not invoke the config loader.
- `imageSource` when the config loader itself fails (e.g. config file missing) returns
  a wrapped error distinguishable from `ErrUnknownRemote`.

**Test type:** Unit. The config loader is injected as a function parameter or field on
the Incus client struct, so tests can supply a fake without touching the filesystem.

**Out of scope for testing:**
- End-to-end Incus container creation (covered by manual smoke test).
- Config file parsing internals (that is the library's responsibility).

---

## Tasks

### Open

### Closed

- [x] RESEARCH: T-001 — Identify Incus Go client config package API
- [x] TEST: T-002 — Write unit tests for the new imageSource logic
- [x] IMPL: T-003 — Replace imageSource with dynamic config lookup
- [x] VERIFY: T-004 — Verification gate (automated + manual smoke test)

---

## T-001 — Research: Incus Go client config package API — DONE (2026-03-21)

**Goal:** Before any implementation, establish the exact import path, struct names,
and function signatures needed to load the Incus client config in Go.

**Findings:**

Package: `github.com/lxc/incus/v6/shared/cliconfig`

Key API:
- `cliconfig.LoadConfig(path string) (*Config, error)` — pass `""` to auto-detect
  config path (`~/.config/incus/config.yml`). Returns a config with defaults
  (including `"images"` → linuxcontainers.org via simplestreams) even if no file
  exists on disk.
- `Config.Remotes map[string]Remote` — all configured remotes (includes
  `DefaultRemotes` populated automatically).
- `Remote.Addr string` — server URL.
- `Remote.Protocol string` — `"simplestreams"`, `"oci"`, or `"incus"`.
- `Config.ParseRemote(raw string) (remoteName, alias string, err error)` — splits
  `"images:alpine/3.21"` into `("images", "alpine/3.21")`; returns
  `DefaultRemote` (`"local"`) when there is no remote prefix.

The `"images"` remote is present in `DefaultRemotes`, so it works without any
config file on disk. Any additional remotes added via `incus remote add` appear
automatically in `Config.Remotes`.

**Confirmed implementation plan:**

1. In `imageSource`, call `cliconfig.LoadConfig("")` (or accept an injected loader
   for testability).
2. Call `config.ParseRemote(ref)` → get `remoteName` and `alias`.
3. If `remoteName == "local"` (no prefix in original ref) → return
   `api.InstanceSource{Type: "image", Alias: alias}` (local alias; same as
   current fallback). Config loader NOT invoked for this path.
4. Otherwise look up `config.Remotes[remoteName]` → get `Addr` and `Protocol`.
5. If remote not found → return `ErrUnknownRemote` (wrapped with remote name).
6. Return `api.InstanceSource{Type: "image", Server: addr, Protocol: protocol, Alias: alias}`.

**Required signature change:**

```go
// Before
func imageSource(ref string) api.InstanceSource

// After
func imageSource(ref string, loadConfig func() (*cliconfig.Config, error)) (api.InstanceSource, error)
```

This supports injection in tests and propagates errors from config loading.

---

## T-002 — Write unit tests for the new imageSource logic

**Prerequisite:** T-001 complete (done).

**Confirmed signature under test:**
```go
func imageSource(ref string, loadConfig func() (*cliconfig.Config, error)) (api.InstanceSource, error)
```

**File:** `internal/incus/incus_test.go` (or a new `internal/incus/image_source_test.go`
if the existing test file is already large).

**Tests:**

| # | Name | Setup | Expected |
|---|------|-------|----------|
| T-IS-01 | `TestImageSource_KnownRemote` | Config loader returns a remote entry with URL `https://images.linuxcontainers.org` and protocol `simplestreams`; ref is `images:alpine/edge` | Returns `api.InstanceSource{Type: "image", Server: "https://images.linuxcontainers.org", Protocol: "simplestreams", Alias: "alpine/edge"}`, no error |
| T-IS-02 | `TestImageSource_UnknownRemote` | Config loader returns a map with no matching entry; ref is `myprivate:myapp/latest` | Returns `ErrUnknownRemote` (unwrapped via `errors.Is`), nil source |
| T-IS-03 | `TestImageSource_LocalAlias` | Ref has no colon (e.g. `ubuntu-22.04`) | Config loader NOT called; returns `api.InstanceSource{Type: "image", Alias: "ubuntu-22.04"}`, no error |
| T-IS-04 | `TestImageSource_ConfigLoadError` | Config loader returns an error | Returns wrapped error that is NOT `ErrUnknownRemote`; `errors.Is(err, ErrUnknownRemote)` is false |

All new tests must include `t.Parallel()` per the project linting rules.

**Verification:** `go test ./internal/incus/` fails (expected — implementation not yet changed).

---

## T-003 — Implement: replace imageSource with dynamic config lookup

**Prerequisite:** T-002 complete (tests written and failing as expected).

**File:** `internal/incus/incus.go`

**Changes:**

1. Remove the `knownRemotes` map.
2. Add import `"github.com/lxc/incus/v6/shared/cliconfig"`.
3. Declare `var ErrUnknownRemote = errors.New("unknown Incus remote")` at package
   level.
4. Change `imageSource` signature to:
   ```go
   func imageSource(ref string, loadConfig func() (*cliconfig.Config, error)) (api.InstanceSource, error)
   ```
5. Rewrite `imageSource` body using the flow in T-001 findings:
   - Call `loadConfig()` only when a remote prefix is present.
   - Use `config.ParseRemote(ref)` to split remote name and alias.
   - `remoteName == "local"` (no prefix) → return local alias source, no error.
   - Otherwise look up `config.Remotes[remoteName]`; not found → `ErrUnknownRemote`.
   - Found → return source with `Addr` and `Protocol`.
6. Update `Create` (the caller of `imageSource`) to pass
   `func() (*cliconfig.Config, error) { return cliconfig.LoadConfig("") }` as the
   loader in production, threading through any errors from `imageSource`.
7. Ensure `Create` surfaces `ErrUnknownRemote` to its caller with the remote name
   included in the message (the wrapped error from `imageSource` already does this).

**Linting checks to pass proactively:**
- Sentinel error declared at package level (`err113`).
- No `context.Background()` introduced — if the config loader needs a context, thread
  the one passed to `Create`.
- `t.Parallel()` on all tests (`paralleltest`).

**Verification:** `go test ./internal/incus/` passes all tests including T-IS-01–T-IS-04.

---

## T-004 — Verification gate

**Automated gate** (run on bases-dev):

```
go build ./...
go vet ./...
go test ./...
golangci-lint run ./...
```

All four must exit 0.

**Manual smoke test:**

1. Update marki's Basefile `image` field to use the alpine remote (whichever remote
   was failing in practice).
2. Run `bases install <marki-source>` (or trigger via the web UI).
3. Expected: install succeeds end-to-end; container is created and reachable at its
   subdomain.
4. If the remote is not in the Incus config on bases-dev, first run
   `incus remote add <name> <url>` to add it, then re-run the install. Confirm the
   `ErrUnknownRemote` error message is clear before adding the remote.

All automated gates plus the smoke test must pass before this fix closes.

---

## Verification gates summary

| Gate | Command / Action | Expected |
|------|-----------------|----------|
| Build | `go build ./...` | exit 0 |
| Vet | `go vet ./...` | exit 0 |
| Unit tests | `go test ./...` | exit 0; T-IS-01–T-IS-04 pass |
| Lint | `golangci-lint run ./...` | exit 0 |
| Smoke: alpine image install | `bases install <marki-source>` with alpine image | Install succeeds; service reachable |
| Smoke: unknown remote error | Install with unknown remote (before `incus remote add`) | Clear error: "unknown Incus remote..." |
