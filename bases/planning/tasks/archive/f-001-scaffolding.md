# F-001 — Project scaffolding

> Task file managed by the PM agent. Do not edit directly.

## Overview

Stand up the initial Go project structure. No application logic. Everything subsequent is built on top of this.

All work is done inside the bases-dev VM (`bases-dev` / 100.74.180.27). Source is live-mounted at `/home/bases/src`. Use Go at `/usr/local/go/bin/go`.

---

## Tasks

### T-001-01 — Initialise Go module

**Type:** Setup
**Status:** Closed

Create `go.mod` with module path `bases` and Go 1.24.1. No dependencies yet.

Acceptance: `go mod tidy` exits 0 with an empty `go.sum` or one containing only indirect dependencies pulled in by later tasks.

---

### T-001-02 — Create directory structure

**Type:** Setup
**Status:** Closed

Create the following directories (empty, with `.gitkeep` where needed):

```
cmd/bases/
internal/config/
internal/db/
internal/server/
```

Acceptance: directories exist in the repository.

---

### T-001-03 — Write unit test for config loading

**Type:** Test (write before implementation)
**Status:** Closed

File: `internal/config/config_test.go`

Tests to write:

1. Valid YAML with all required fields (`domain`, `db`, `listen`) → no error, fields populated correctly.
2. Missing `domain` field → error returned.
3. Missing `db` field → error returned.
4. Missing `listen` field → error returned.
5. File does not exist → error returned.

Use a temp file or `strings.NewReader` to feed YAML. Do not start a server or open a database in these tests.

Acceptance: `go test ./internal/config/...` fails with "not implemented" or similar until T-001-04 is done. That is expected — write the tests first.

---

### T-001-04 — Implement config loading

**Type:** Implementation
**Status:** Closed

File: `internal/config/config.go`

Define:

```go
type Config struct {
    Domain string `yaml:"domain"`
    DB     string `yaml:"db"`
    Listen string `yaml:"listen"`
}

func Load(path string) (*Config, error)
```

`Load` reads the file at `path`, parses YAML into `Config`, and returns an error if the file is missing or any required field is empty. Required fields: `Domain`, `DB`, `Listen`.

Add `gopkg.in/yaml.v3` as the YAML dependency.

Acceptance: `go test ./internal/config/...` passes.

---

### T-001-05 — Implement SQLite open and migrate-on-start

**Type:** Implementation
**Status:** Closed

File: `internal/db/db.go`

Define:

```go
func Open(path string) (*sql.DB, error)
```

`Open` opens (or creates) the SQLite file at `path` using `modernc.org/sqlite` (pure-Go driver, no CGo). After opening, it runs any pending migrations. At this stage the migration set is empty — the mechanism must exist but there is nothing to migrate yet.

Use `database/sql` with the modernc driver. Enable WAL mode after open (`PRAGMA journal_mode=WAL`).

No migration framework needed. A simple slice of SQL strings applied in order with a `schema_migrations` table tracking applied versions is sufficient.

Acceptance: `Open` returns a non-nil `*sql.DB` when given a valid path, and returns an error when given a path in a non-existent directory.

Write a test in `internal/db/db_test.go` that covers both cases using `os.TempDir()` for the valid path.

---

### T-001-06 — Implement HTTP server skeleton

**Type:** Implementation
**Status:** Closed

File: `internal/server/server.go`

Define:

```go
type Server struct { /* unexported fields */ }

func New(db *sql.DB, cfg *config.Config) *Server

func (s *Server) Run() error
```

`Run` calls `http.ListenAndServe` on `cfg.Listen`. It registers one route: `GET /healthz` returns `200 OK` with body `ok`.

Acceptance: no test required at scaffolding stage beyond `go build` succeeding. The integration test (actually starting the server) is deferred until real application logic exists.

---

### T-001-07 — Write main.go

**Type:** Implementation
**Status:** Closed

File: `cmd/bases/main.go`

Wire config → db → server:

1. Read config path from the first CLI argument (or a `--config` flag — either is fine for now).
2. Call `config.Load`.
3. Call `db.Open`.
4. Call `server.New` and then `server.Run`.
5. On any error, print the error to stderr and exit with code 1.

Acceptance: `go build ./cmd/bases/` produces a binary without error.

---

### T-001-08 — Verify scaffolding

**Type:** Verification
**Status:** Closed

Run all three checks inside the bases-dev VM:

```
/usr/local/go/bin/go build ./...
/usr/local/go/bin/go vet ./...
/usr/local/go/bin/go test ./...
```

All three must exit 0. Fix any issues before marking this task done.

This is the acceptance gate for F-001.

---

## Order

```
T-001-01 → T-001-02 → T-001-03 → T-001-04 → T-001-05 → T-001-06 → T-001-07 → T-001-08
```

T-001-03 (test) must be written before T-001-04 (implementation). Do not skip ahead.
