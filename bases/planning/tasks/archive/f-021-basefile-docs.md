# F-021 — Basefile Authoring Documentation

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-021
**Spec ref:** §3 (The Basefile)
**Status:** Closed
**Created:** 2026-03-19
**Closed:** 2026-03-21
**Package:** `internal/basefile` (tests only); new `docs/` directory

---

## Background

bases can now install services from a git URL (F-019). A third-party developer who wants their application to be installable via bases needs a clear, complete reference for writing a Basefile. The README (F-018) has a brief Basefile section, but it is not the right place for a full field reference — it targets bases operators, not application developers.

This feature produces `docs/basefile.md`: the authoritative Basefile authoring guide. It also adds two Go tests that parse fixture Basefiles embedded in the docs tree, ensuring the examples in the documentation remain valid as the parser evolves.

---

## Scope decision

- New directory: `docs/`
- New file: `docs/basefile.md` — full field reference + getting started walkthrough.
- New fixture file: `docs/example/Basefile` — the minimal example from the docs, as a standalone parseable file.
- New fixture file: `docs/full-example/Basefile` — a full-featured example with all optional fields, `auth: oidc`, multiple data entries, multiple `backup:*` tasks.
- New test file: `internal/basefile/docs_test.go` — `TestDocs_ExampleBasefile` and `TestDocs_FullFeaturedBasefile`.
- No changes to any other Go source file.

---

## Design decisions

### 1. Where the docs live

`docs/basefile.md` in the repository root. The README links to it from its brief Basefile section. No web UI page in this feature.

### 2. Fixture files as separate Basefiles

The document's full example is also committed as a standalone `docs/example/Basefile`. This allows the Go test to call `basefile.Parse("docs/example/")` directly without parsing Markdown. The fixture Basefile and the example in the docs must be identical — the verification gate confirms this.

A second fixture `docs/full-example/Basefile` contains a valid Basefile using all optional fields, `auth: oidc`, multiple data entries (`data`, `db`, `config`), and multiple backup tasks (`backup:db`, `backup:config`). This exercises every validation path in the parser.

### 3. Test approach

Both tests call the real `basefile.Parse` function. They use a relative path from the repository root (resolved via `runtime.Caller(0)` to get the test file's directory, then walking up to the repo root). No mocking. No build tags — both run with `go test ./...`.

The tests assert `err == nil` only. They do not assert field values; that is the job of the existing parser tests.

### 4. Document structure

`docs/basefile.md` sections (in order):

1. **What is a Basefile?** — one paragraph: a YAML file at the root of a service repository that declares everything bases needs to install and run the service. Filename is always `Basefile` (no extension).
2. **Field reference** — a table and per-field prose covering each field: name, required/optional, accepted values, constraints, effect.
3. **The `tasks` section** — deeper explanation of task semantics: inline shell, run as root inside the container, `backup:*` naming convention, declaration order for backup tasks.
4. **The `data` section** — what the recognised values mean, where they are bind-mounted (`/var/lib/bases/<name>/<entry>/`), and that only declared entries are created.
5. **Environment variables** — `env` block usage, and the four OIDC variables that bases injects automatically when `auth: oidc`.
6. **Complete example** — a fully annotated Basefile (same content as `docs/example/Basefile`), with inline comments explaining each field.
7. **Getting started** — a step-by-step walkthrough:
   a. Create a `Basefile` at the root of your project.
   b. Add required fields: `name`, `image`, `port`.
   c. Add optional fields as needed.
   d. Install locally: `bases /path/to/bases.yaml install /path/to/your/project`.
   e. Verify the service is reachable at `https://<name>.<domain>`.

### 5. Tone

Technical and precise. No emojis (this is a reference document, not an introductory README). Third-person or imperative mood throughout. Examples use `ubuntu:24.04` and port `8080` (avoids conflating with the marki example on port 3000).

---

## Field reference content (authoritative — doc must match)

This section is the canonical content for `docs/basefile.md`'s field reference. The developer writing the doc must cover every row.

| Field | Required | Type | Constraint | Effect |
|-------|----------|------|------------|--------|
| `name` | Yes | string | Lowercase alphanumeric and hyphens only. No dots, underscores, slashes. Must not be empty. | Used as the Incus container name, the default subdomain prefix, and the data directory name under `/var/lib/bases/`. |
| `description` | No | string | Any string. | Displayed in the bases web UI. Has no effect on behaviour. |
| `version` | Required for URL installs | string | Must be a git tag present in the repository. Ignored (but accepted) for local installs. | bases checks out this tag when cloning the repository for a URL-based install. |
| `image` | Yes | string | Must be a valid Incus image reference (e.g. `ubuntu:24.04`). | The Incus container image. bases creates the service container from this image. |
| `port` | Yes | integer | A single TCP port number. | The port the service listens on inside the container. bases's Caddy routes the service subdomain to `<container-ip>:<port>`. |
| `auth` | No | `oidc` or `none` | Default `none` if absent. | `oidc`: bases registers an OIDC client in Pocket ID and injects credentials (see env vars below). `none`: no authentication is managed by bases. |
| `data` | No | list | Each entry must be one of: `data`, `db`, `config`, `etc`. | bases creates each declared subdirectory under `/var/lib/bases/<name>/` and bind-mounts it into the container. Only declared entries are created. |
| `env` | No | map (string → string) | Keys and values are arbitrary strings. Do not declare OIDC variables here — bases injects them automatically when `auth: oidc`. | Static environment variables injected into the container at every start. |
| `tasks` | No | map (string → multiline string) | Keys must be from the recognised set: `install`, `start`, `backup:*`. Unknown keys are rejected. Values are inline shell scripts run as root inside the container. | Lifecycle commands. See tasks section below. |

**OIDC variables injected by bases when `auth: oidc`:**

| Variable | Value |
|----------|-------|
| `OIDC_CLIENT_ID` | Client ID registered in Pocket ID |
| `OIDC_CLIENT_SECRET` | Client secret registered in Pocket ID |
| `OIDC_ISSUER` | Pocket ID issuer URL |
| `OIDC_CALLBACK_URL` | `https://<subdomain>/auth/callback` |

**Recognised task names:**

| Task key | When bases runs it |
|----------|--------------------|
| `install` | Once, after the container is first started during installation. |
| `start` | Each time the service is started or restarted. bases runs this in the background (`nohup`); it does not wait for it to exit. |
| `backup:*` | All tasks whose key begins with `backup:` are run in declaration order before bases copies the data directories during a backup operation. |

---

## Tests

### T-001 — Write tests (test-first)

Write `internal/basefile/docs_test.go` with two test functions. The fixture files at `docs/example/Basefile` and `docs/full-example/Basefile` do not need to exist yet — the tests will fail to compile (or fail at runtime with "no such file") until T-002 creates them. That is acceptable and expected at this stage.

**Test 1: `TestDocs_ExampleBasefile`**

```
func TestDocs_ExampleBasefile(t *testing.T) {
    t.Parallel()
    // resolve path to docs/example/ relative to this test file
    _, thisFile, _, _ := runtime.Caller(0)
    repoRoot := filepath.Join(filepath.Dir(thisFile), "..", "..")
    dir := filepath.Join(repoRoot, "docs", "example")

    _, err := Parse(dir)
    if err != nil {
        t.Fatalf("docs/example/Basefile failed to parse: %v", err)
    }
}
```

**Test 2: `TestDocs_FullFeaturedBasefile`**

Same pattern but `dir` points to `docs/full-example/`.

Both tests must compile and be present in the file. Expected state after this task: `go test ./internal/basefile/...` fails because `docs/example/` and `docs/full-example/` do not exist yet.

**File to create:** `internal/basefile/docs_test.go`

---

### T-002 — Create fixture Basefiles

Create the two fixture Basefiles. Both must parse without error.

**`docs/example/Basefile` — minimal working example (all required fields, one optional of each kind):**

```yaml
name: myapp
description: My example application
version: 1.0.0
image: ubuntu:24.04
port: 8080
auth: none

data:
  - data

env:
  APP_ENV: production

tasks:
  install: |
    apt-get update -y
    apt-get install -y myapp
    myapp init --data-dir /var/lib/bases/myapp/data
  start: |
    myapp serve --port 8080 --data-dir /var/lib/bases/myapp/data
```

**`docs/full-example/Basefile` — all optional fields, `auth: oidc`, multiple data entries, multiple backup tasks:**

```yaml
name: fullapp
description: Full-featured example showing every Basefile field
version: 2.3.1
image: ubuntu:24.04
port: 9000
auth: oidc

data:
  - data
  - db
  - config

env:
  APP_ENV: production
  LOG_LEVEL: info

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

After creating both files, confirm `go test ./internal/basefile/...` passes (both new tests now pass; no regressions).

**Files to create:** `docs/example/Basefile`, `docs/full-example/Basefile`

---

### T-003 — Write `docs/basefile.md`

Write the full documentation file. It must cover all seven sections defined in the design decisions above. The complete example in the document must be byte-for-byte identical to `docs/example/Basefile` (the fixture file created in T-002).

**Content requirements (verification gate will check these):**

1. Section: What is a Basefile? — explains the file name (`Basefile`, no extension), its location (root of the repository), and its purpose.
2. Section: Field reference — covers all nine fields from the field reference table in the design decisions. Each field entry states: whether it is required, accepted values and constraints, and what bases does with it.
3. Section: The `tasks` section — explains inline shell semantics (run as root inside the container), the three recognised task names and when each is run, the `backup:*` naming convention and declaration order.
4. Section: The `data` section — lists the four recognised entries, explains what each is for, explains bind-mount location (`/var/lib/bases/<name>/<entry>/`), and notes that only declared entries are created.
5. Section: Environment variables — explains the `env` block, lists the four OIDC variables bases injects automatically when `auth: oidc`, and explicitly states that OIDC variables must not be declared in `env`.
6. Section: Complete example — the full annotated `docs/example/Basefile` content in a fenced code block, with inline YAML comments.
7. Section: Getting started — step-by-step: create Basefile → add required fields → add optional fields → run `bases install` → verify reachability.

**File to create:** `docs/basefile.md`

---

### T-004 — Verification gate

Run on bases-dev:

```
go build ./...
go vet ./...
go test ./...
golangci-lint run ./...
```

All four must exit 0. No regressions.

**Content check (manual):**

Read `docs/basefile.md` and confirm:

1. All nine Basefile fields are present in the field reference section with correct required/optional status matching the spec (§3.3 and §3.4).
2. The `name` naming constraint is stated explicitly: lowercase alphanumeric and hyphens only, no dots/underscores/slashes.
3. The `version` field section states clearly that it is required for URL-based installs and optional for local installs.
4. The `auth: oidc` section lists all four OIDC environment variables by name.
5. The `tasks` section names all three recognised task key patterns: `install`, `start`, `backup:*`.
6. The `data` section names all four recognised entries: `data`, `db`, `config`, `etc`.
7. The complete example in the doc is identical to `docs/example/Basefile`.
8. The getting started section includes the `bases install` command.
9. No fields are referenced that do not exist in the v0.1 spec (no forward-looking fields).

---

## Verification gates summary

| Gate | Command / Action | Expected |
|------|-----------------|----------|
| Build | `go build ./...` | exit 0 |
| Vet | `go vet ./...` | exit 0 |
| Unit tests | `go test ./...` | exit 0; `TestDocs_ExampleBasefile` and `TestDocs_FullFeaturedBasefile` both pass |
| Lint | `golangci-lint run ./...` | exit 0 |
| Content: all fields present | Read docs/basefile.md | All 9 fields documented with correct required/optional status |
| Content: constraints | Read docs/basefile.md | `name` format rule, `version`-for-URL rule, OIDC var list all present |
| Content: example matches fixture | Diff doc example vs `docs/example/Basefile` | Identical |
| Content: getting started | Read docs/basefile.md | `bases install` command present; step-by-step walkthrough complete |

---

## Open questions

None. All decisions resolved above.

- **Location of docs:** `docs/basefile.md` in the repo. Not in README (already has a brief section). Not in web UI (out of scope for v0.1).
- **Fixture files vs. inline parsing:** Fixture files in `docs/example/` and `docs/full-example/` are the cleaner approach — tests call `basefile.Parse` on a real directory, not on extracted Markdown content.
- **Tone:** Technical reference, no emojis, imperative/third-person.
- **README link:** The README's existing Basefile section should gain a "See `docs/basefile.md` for the full field reference." sentence. This is a one-line README edit authorized as part of T-003 (not a scope expansion — it is the natural pointer from an existing stub).
