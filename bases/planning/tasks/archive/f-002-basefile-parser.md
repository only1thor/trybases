# F-002 — Basefile parser and validator

**Feature:** F-002
**Spec ref:** §3 (The Basefile)
**Status:** Closed

---

## Tasks

### T-001 · Define the Go struct for Basefile

Create `internal/basefile/basefile.go`. Define the `Basefile` struct with fields covering every field in §3.3: `Name`, `Description`, `Version`, `Image`, `Port`, `Auth`, `Data`, `Env`, `Tasks`. Use YAML struct tags. `Tasks` is a `map[string]string`.

Do not add any parsing or validation logic yet. The struct must compile.

**Done when:** `go build ./internal/basefile/...` exits 0.

**Status:** Closed

---

### T-002 · Define the ValidationError type

In `internal/basefile/errors.go`, define a `ValidationError` struct with fields: `Field string`, `Constraint string`, `Value string`. Implement the `error` interface. This is the typed error callers inspect.

Also define a sentinel `ErrFileNotFound` for the missing-file case.

**Done when:** `go build ./internal/basefile/...` exits 0.

**Status:** Closed

---

### T-003 · Write tests for valid Basefile inputs

Create `internal/basefile/basefile_test.go`. Write table-driven tests for the following valid inputs. Each test calls a `Parse` function (not yet implemented) and asserts no error is returned and the struct fields match expectations.

Cases:
1. Minimal — only `name`, `image`, `port`. All optional fields absent.
2. Fully populated — all fields present: `description`, `version`, `auth: oidc`, all four `data` entries (`data`, `db`, `config`, `etc`), multiple `env` keys, and tasks `install`, `start`, `backup:db`, `backup:files`.
3. `auth: none` declared explicitly (not absent) — must parse identically to absent.
4. `data` with a single valid entry (`db` only).
5. Multiple `backup:*` tasks — assert declaration order is preserved in the returned map (or that all are present; Go maps are unordered, so if order matters, the struct should use a slice of key-value pairs — decide during implementation and update the struct in T-001 if needed).
6. Entirely empty file (zero bytes) — expect an error (all required fields missing), not a panic.

Tests must compile but are expected to fail (no implementation yet).

**Done when:** `go test ./internal/basefile/...` compiles and the test cases are present (failures are expected).

**Status:** Closed

---

### T-004 · Write tests for each invalid input case

In `internal/basefile/basefile_test.go`, add table-driven tests for each invalid case. Each test asserts that `Parse` returns a non-nil error and that the error is or wraps a `ValidationError` with the expected `Field` and `Constraint` values.

Cases:
1. Missing `name`.
2. Missing `image`.
3. Missing `port`.
4. `name` with uppercase letters (e.g. `MyApp`).
5. `name` with underscore (e.g. `my_app`).
6. `name` with dot (e.g. `my.app`).
7. `name` with slash (e.g. `my/app`).
8. Empty `name` string (`name: ""`). Treat as a required-field violation (same error as missing `name`).
9. Unrecognised `auth` value (e.g. `auth: saml`).
10. Unrecognised `data` entry (e.g. `- logs`).
11. Unrecognised top-level field (e.g. `foo: bar`).
12. Unrecognised task name (e.g. `tasks: { deploy: "..." }`).
13. Task name `backup:` with nothing after the colon — unrecognised (the recognised pattern is `backup:<non-empty>`).
14. File not found — `Parse` is given a path that does not exist; expect `ErrFileNotFound`.
15. Invalid YAML — file exists but contains `{unclosed`.

Also add a test for: `port: 0` — document the decision inline: the parser accepts any non-zero integer and rejects zero and negative values as out of range. (If the team decides to defer port range validation, mark the test as `t.Skip` with a note and open a follow-up.)

Tests must compile but are expected to fail (no implementation yet).

**Done when:** `go test ./internal/basefile/...` compiles and all invalid-case tests are present.

**Status:** Closed

---

### T-005 · Implement Parse — file reading and YAML decoding

In `internal/basefile/parse.go`, implement `Parse(path string) (*Basefile, error)`. First step only: open the file at `<path>/Basefile`, read it, and decode YAML into the struct. Return `ErrFileNotFound` (wrapped) if the file does not exist. Return a descriptive error if YAML is invalid.

Use `gopkg.in/yaml.v3` (already in go.mod from scaffolding, or add it). Use `KnownFields` / strict decoding so that unknown top-level fields cause a decode error rather than being silently ignored.

**Done when:** T-003 cases 1, 2, 3, 4, 6 (empty file), T-004 cases 14 and 15 pass. Run `go test ./internal/basefile/...`.

**Status:** Closed

---

### T-006 · Implement validation — required fields

In `Parse` (or a `validate` helper called by `Parse`), add validation for required fields: `name`, `image`, `port`. Return a `ValidationError` with `Constraint: "required"` for each missing field.

Treat an empty string `name: ""` as missing (`Constraint: "required"`).

**Done when:** T-004 cases 1, 2, 3, 8 pass. Run `go test ./internal/basefile/...`.

**Status:** Closed

---

### T-007 · Implement validation — name format

Add name format validation to `validate`. The allowed pattern is: lowercase letters, digits, and hyphens only; no dots, slashes, underscores, or uppercase. Reject on first violation with `ValidationError{Field: "name", Constraint: "format", Value: <raw value>}`.

Use a compiled `regexp.MustCompile` at package level.

**Done when:** T-004 cases 4, 5, 6, 7 pass. Run `go test ./internal/basefile/...`.

**Status:** Closed

---

### T-008 · Implement validation — auth, data, tasks

Add validation for:

- `auth`: accept `""` (absent, treated as `none`), `"none"`, `"oidc"`. Reject anything else with `ValidationError{Field: "auth", ...}`.
- `data`: accept the set `{data, db, config, etc}`. Reject any entry not in this set with `ValidationError{Field: "data", ...}`.
- `tasks` keys: accept `install`, `start`, and any key matching `backup:<non-empty>`. Reject all other keys with `ValidationError{Field: "tasks", ...}`. The `backup:` key with nothing after the colon is rejected (it does not match `backup:<non-empty>`).

**Done when:** T-004 cases 9, 10, 12, 13 pass. Run `go test ./internal/basefile/...`.

**Status:** Closed

---

### T-009 · Confirm unknown top-level field rejection

Verify that the strict YAML decoder from T-005 already causes T-004 case 11 (unrecognised top-level field) to fail with an error. If it does not (e.g. the yaml library returns a generic error rather than a `ValidationError`), wrap the decode error in a `ValidationError{Field: "<field name>", Constraint: "unrecognised"}`.

**Done when:** T-004 case 11 passes. Run `go test ./internal/basefile/...`.

**Status:** Closed

---

### T-010 · All tests pass — verification gate

Run `go test ./internal/basefile/...`. All tests from T-003 and T-004 must pass. Run `go vet ./internal/basefile/...`. No warnings.

Confirm `go test ./...` still passes (no regressions in other packages).

**Done when:** `go test ./...` and `go vet ./...` both exit 0.

**Status:** Closed

---

## Decisions made during implementation

- **Task declaration order:** `Tasks` field uses `map[string]string`. Declaration order is not enforced by the parser; the executor is responsible for any ordering semantics.
- **Port range:** Zero and negative ports are rejected. The `port: 0` test is skipped (intentionally deferred). Upper bound (>65535) left to a follow-up.
- **Multiple validation errors:** Parser returns on the first validation error for v0.1.

## Out of scope for this task file

- Whether `version` is required for URL-based installs — enforced in F-007 (install flow).
- Validating that the `image` string refers to a real Incus image — F-003.
- Shell syntax validation of task bodies — not in scope for any v0.1 feature.
- File permissions or ownership of the Basefile on disk.
