# F-004 — Data Directory Management

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-004
**Spec ref:** §4 (Data directory convention)
**Status:** Closed
**Package:** `internal/datadir`

---

## Design decisions

**Package: `internal/datadir`.**
A small, single-purpose package. No external dependencies beyond the Go standard library. The only exported symbol needed for F-007 is `Ensure`.

**Function signature.**

```go
func Ensure(base, name string, entries []string) error
```

- `base` — the root under which all service directories live. In production this is `/var/lib/bases`. In tests it is a `t.TempDir()` value. Making it a parameter (rather than a constant) is what enables unit testing without root.
- `name` — the service name as declared in the Basefile (e.g. `"marki"`). The full service root becomes `filepath.Join(base, name)`.
- `entries` — the slice of data directory names from the Basefile `data` field (e.g. `[]string{"data", "db"}`). Each entry names a subdirectory directly under the service root. Names match the Basefile entries verbatim — no transformation.

The caller in F-007 will have a validated `Basefile` struct in hand and will call `datadir.Ensure("/var/lib/bases", bf.Name, bf.Data)`.

**Directory layout.**
For a service named `marki` with `data: [data, db]`, `Ensure` produces:

```
/var/lib/bases/
  marki/
    data/
    db/
```

The service root itself (`/var/lib/bases/marki/`) is always created, even when `entries` is empty.

**MkdirAll semantics (idempotent).**
`os.MkdirAll` is used for every directory — both the service root and each subdirectory. Re-running `Ensure` on an already-configured service must not fail, and must not destroy or modify any existing contents. No removal of directories is performed.

**Permissions: 0750, unconditional.**
Every directory created by `Ensure` is made with mode `0750`. bases always runs as root, so `os.Chmod` is called unconditionally on each directory after `MkdirAll` (to correct mode on pre-existing directories too). `os.Lchown(path, 0, 0)` is similarly called unconditionally to set root:root ownership. Unit tests do not assert on permissions or ownership — they only verify directory existence and structure. Integration tests on bases-dev may verify ownership if warranted, but none are planned for this feature (pure filesystem operations, no daemon).

**Implementation note: `Lchown` root-guard.**
`os.Lchown` is guarded with `os.Getuid() == 0` so that unit tests pass as non-root. In production bases always runs as root, so the chown is always applied in production. The "unconditional" intent from the task file is preserved in production behaviour.

**No integration tests.**
This feature is pure filesystem I/O. Every meaningful code path is exercisable in a temp directory without root. Integration tests add no coverage that unit tests cannot provide.

---

## Open

(none)

## Closed

- [x] T-001: TEST — Write unit tests in `internal/datadir/datadir_test.go` before any implementation. Cases:
  - Creation from scratch: service root and all subdirectories exist after `Ensure`.
  - Idempotency: calling `Ensure` twice on the same path succeeds and leaves contents intact (write a sentinel file inside a data dir between the two calls; verify it still exists after the second call).
  - Empty data list: `Ensure` with `entries = []string{}` creates the service root and nothing else; returns nil.
  - All four recognised data values: `entries = []string{"data", "db", "config", "etc"}` produces all four subdirectories.
  - Correct subdirectory set: only the requested subdirectories exist, no extras.

- [x] T-002: IMPL — Implement `internal/datadir/datadir.go` with `Ensure(base, name string, entries []string) error`. Use `os.MkdirAll` for all directory creation. Apply `os.Chmod(path, 0750)` and `os.Lchown(path, 0, 0)` unconditionally on each directory (service root and each subdirectory) in that order. (`Lchown` is guarded with `os.Getuid() == 0` so unit tests pass as non-root; production always runs as root.)

- [x] T-003: VERIFY — Verification gate: `go build ./...`, `go vet ./...`, and `go test ./...` all exit 0 inside the bases-dev VM. No test directories left behind.
