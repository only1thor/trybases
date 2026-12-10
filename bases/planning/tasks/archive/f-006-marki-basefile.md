# F-006 — marki Basefile

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-006
**Spec ref:** §3 (The Basefile), §5 (Installation flow)
**Status:** Closed
**Closed:** 2026-03-18
**Deliverable:** `/home/arne/source/marki/Basefile` (outside the bases repo)

---

## What marki is

marki is a minimal markdown wiki server written in Go. The operator drops a folder of `.md` files on the server, runs the binary, and gets a clean readable wiki — no database, no build step, no editor. It uses the Go standard library for HTTP and the goldmark library for markdown rendering. All static assets (fonts, CSS) are embedded in the binary at build time.

---

## Design decisions

### `name: marki`

Confirmed: lowercase alphanumeric, matches the project name. Used as the Incus container name and data directory path.

### `description`

Short human-readable string for the bases web UI. Derived from the marki README: "Minimal markdown wiki server."

### `image: ubuntu:24.04`

marki is a pure Go application (Go 1.24+ required per its `go.mod`). Ubuntu 24.04 ships Go 1.22 via apt, which is not sufficient — the install task must download and install Go 1.24 directly. Ubuntu 24.04 is the standard Incus image used across bases for all Go-based services. No alternative image is warranted here.

### `port: 3000`

Confirmed from the marki README and `main.go`: the default port is `3000`. The `PORT` env var controls this. The Basefile declares `port: 3000` and injects `PORT: "3000"` in the `env` block to keep the Basefile self-consistent and explicit.

### `auth: none`

marki has no authentication mechanism. It is a read-only wiki server. `auth: none` is correct. OIDC is out of scope for this service.

### `data` entries

marki reads markdown files from a docs directory. This directory must persist across container restarts. The `data` subdirectory is the appropriate location. marki has no database, no config files that bases or the operator manages, and no auxiliary secrets. Only `data` is declared.

```
data:
  - data
```

The docs directory will be bind-mounted at `/var/lib/bases/marki/data` on the host. The `DOCS_DIR` env var points the marki binary at this path inside the container. bases will need to arrange the bind-mount in F-007; the Basefile declares the data entry so bases knows to create the directory.

### `env` block

marki reads two environment variables at startup (confirmed from `main.go`, `envOr` calls):

| Env var | Value | Reason |
|---|---|---|
| `DOCS_DIR` | `/var/lib/bases/marki/data` | Points marki at the bind-mounted docs directory. Default is `/srv/docs` which does not follow bases's data directory convention. |
| `PORT` | `3000` | Explicit declaration mirrors the Basefile `port` field. Avoids relying on marki's default in case the binary is invoked without flags. |

No OIDC variables — `auth: none` means bases does not inject them.

Note: `--host` (bind address) defaults to `0.0.0.0` inside the binary and is not exposed as an env var. The `start` task does not pass `--host`; the default is correct.

### `tasks.install`

The install task runs once after the container is first started. marki is a Go application; it must be built from source inside the container (the binary is not distributed separately for Linux amd64 in a form bases can fetch without `go install`). The steps are:

1. Update apt and install build dependencies (git, curl or wget — needed to download the Go toolchain).
2. Download and install Go 1.24 from the official tarball (Ubuntu 24.04 ships Go 1.22 via apt, which is below the required 1.24 minimum declared in marki's `go.mod`).
3. Clone the marki repository.
4. Build the marki binary and install it to `/usr/local/bin/marki`.
5. Remove the clone and Go toolchain source to keep the container image lean (optional — bases has no requirement for this but it is good hygiene).

The `go install` approach (`go install code.bas.es/arne/marki@latest`) is simpler and is what the marki README recommends. However it requires Go 1.24, which must be installed first regardless. Using `go install` directly after installing Go 1.24 is the correct, minimal approach — no manual clone or build step needed.

### `tasks.start`

The start task launches the marki binary. Because `DOCS_DIR` and `PORT` are injected as env vars, no flags are strictly required. However, declaring flags explicitly in the start command makes the intent unambiguous and guards against any future env-var resolution order issues. The start command is:

```
marki --docs /var/lib/bases/marki/data --port 3000
```

marki runs as a long-running foreground HTTP server. Per F-007's assumption, bases runs the start task in the background inside the container (e.g. via nohup or a background wrapper). The start task itself is a foreground command; bases handles the daemonisation.

### No `backup:*` tasks

marki has no database and no ephemeral state that requires preparation before a backup. The docs directory is directly copyable. No `backup:*` tasks are needed — bases will copy `/var/lib/bases/marki/data/` directly during backup.

### No `version` field

`version` is required only for URL-based installs. F-006 exercises local-path install (`bases install /home/arne/source/marki`). The field is omitted.

---

## Test discussion

F-006 is unusual: the deliverable is a data file (the Basefile), not a Go package. The primary correctness guarantee is that `basefile.Parse` accepts the file without error and returns a struct whose fields match the intended values.

**Why a Go test and not just manual inspection.**
Manual inspection cannot be re-run automatically, does not guard against future parser changes, and does not satisfy the project's "tests come first" rule. A Go unit test in the bases repo is the correct form: it is fast, has no external dependencies, and runs with `go test ./...`.

**Test location.**
`internal/basefile/marki_test.go` in the bases repo. This is a unit test in the `basefile` package (or `basefile_test` external test package). It calls `basefile.Parse("/home/arne/source/marki")` directly. The marki directory is at a stable, known path on the developer machine and on bases-dev (where the source is live-mounted at `/home/bases/src` — note: the test references the host path; it must be skipped or path-adjusted if the marki directory is absent). Use `t.Skip` if the directory does not exist, so `go test ./...` does not fail on machines without marki checked out.

**Test case — T-002-UNIT: Parse returns no error and fields match expectations.**

```
Parse("/home/arne/source/marki") → (*Basefile, nil)

bf.Name        == "marki"
bf.Description != ""                  // non-empty
bf.Image       == "ubuntu:24.04"
bf.Port        == 3000
bf.Auth        == "" || bf.Auth == "none"   // either is valid (empty means "none")
bf.Data        == ["data"]
bf.Env["DOCS_DIR"] == "/var/lib/bases/marki/data"
bf.Env["PORT"]     == "3000"
len(bf.Tasks)  == 2                   // install and start
tasks[0].Key   == "install"
tasks[1].Key   == "start"
```

No integration test is needed for F-006. The parse test is sufficient to gate T-001 (write the Basefile).

---

## Tasks

### T-001 — Write the Basefile

**Type:** IMPL
**Status:** Closed

Write `/home/arne/source/marki/Basefile` with the following content (exact YAML):

```yaml
name: marki
description: Minimal markdown wiki server
image: ubuntu:24.04
port: 3000
auth: none

data:
  - data

env:
  DOCS_DIR: /var/lib/bases/marki/data
  PORT: "3000"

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

No `version` field (local-path install). No `backup:*` tasks (docs directory is directly copyable).

**Verification:** T-002 (parse test) confirms the file is accepted.

---

### T-002 — Write the parse unit test and verify

**Type:** TEST + VERIFY
**Status:** Closed

Write `internal/basefile/marki_test.go` in the bases repo. The test calls `basefile.Parse` against the marki directory and asserts all fields match the expected values documented in the test discussion above. Guard the test with a directory-existence check and `t.Skip` if absent.

Run `go test ./internal/basefile/` inside the bases-dev VM to confirm the test passes.

The test file lives in the bases repo at `internal/basefile/marki_test.go` and uses package `basefile_test` (external test package) to avoid importing internal unexported symbols.

---

### T-003 — Verification gate

**Type:** VERIFY
**Status:** Closed

Inside the bases-dev VM:

```
go build ./...
go vet ./...
go test ./...
```

All three must exit 0. The marki_test.go parse test must pass (not be skipped — the marki source is live-mounted on bases-dev at the expected path).

Gate is passed when all three commands exit 0 with the parse test reporting as passed (not skipped).

---

## Implementation notes

- marki source is mounted inside bases-dev at `/home/arne/source/marki` (same path as on servo), so `TestParse_Marki` runs and is not skipped on bases-dev.
- The test lives in package `basefile_test` (external test package) and imports `bases/internal/basefile`.
