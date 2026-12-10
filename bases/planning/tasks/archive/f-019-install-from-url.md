# F-019 — Install from git URL

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-019
**Spec ref:** §5.1 (Sources), §3.3 (Basefile fields)
**Status:** Done
**Created:** 2026-03-18
**Package:** `internal/basefile`, `internal/install`, `internal/server`

---

## Scope decision

F-019 adds git URL support to the install flow. Local path installs are unchanged. The change touches three layers:

1. **Basefile package** — new `ParseFromURL` function that clones, checks out the version tag, and delegates to `Parse`.
2. **Install package** — `install.Run` (and the preview step) must detect URL vs. path and call the appropriate parse path.
3. **Server package** — the install form uses a single unified input; the handlers detect URL vs. path.

Upgrade of URL-installed services (re-pull, re-checkout) is explicitly deferred to a future upgrade feature.

---

## Design decisions

### 1. URL detection

A source input is treated as a URL if it begins with one of: `http://`, `https://`, `git://`, `git@`. Everything else is treated as a local path. Detection is a simple string-prefix check in a shared helper: `isGitURL(s string) bool`.

### 2. Clone location and naming

Clone root is configurable via a new bases config field `sources_dir` (default: `/var/lib/bases/sources`). The per-service path is `<sources_dir>/<name>/`. Because the name is not known until the Basefile is read, the clone flow is:

1. Clone to a temporary directory within `sources_dir` (e.g. `<sources_dir>/.tmp-<random>/`).
2. Parse the Basefile from the temp dir to read `name`.
3. Move temp dir to `<sources_dir>/<name>/`.
4. Check out the `version` tag.
5. Return the final path and parsed Basefile.

If `<sources_dir>/<name>/` already exists, return error: "source directory already exists for service '<name>'; destroy the existing service before reinstalling".

### 3. `version` enforcement

`version` is required for URL installs. If absent: return error "version is required for URL-based installs". If the declared tag does not exist in the repo: return error "version tag '<tag>' not found in repository". These checks happen in `ParseFromURL`, not in `basefile.Parse` (parser remains permissive about `version`).

### 4. `source_path` in DB

For URL installs: `source_path` = `<sources_dir>/<name>/` (the permanent clone directory).
For local installs: `source_path` = the path submitted by the operator (unchanged).

Lifecycle operations re-read the Basefile from `source_path`. Both cases work identically from the lifecycle's perspective.

### 5. Destroy cleanup

On `bases destroy <name>`, if `source_path` is inside `sources_dir`, bases removes the clone directory (`os.RemoveAll`). If `source_path` is outside `sources_dir` (local install), bases leaves it untouched (operator owns that directory). The `destroy` function checks this by comparing the prefix of `source_path` against `sources_dir`.

### 6. `git` dependency

bases shells out to `git` (uses `os/exec`). The git binary must be installed on the bases host. bases checks for git presence at startup (or on first use) and returns a clear error if missing: "git is required for URL-based installs but was not found in PATH". No Go git library is used (avoids a heavyweight dependency for a simple clone/checkout workflow).

### 7. Preview flow for URL installs

The preview step (`POST /install/preview`) currently calls `basefile.Parse(path)` synchronously. For URL installs, the preview step calls `basefile.ParseFromURL(url, sourcesDir)`, which includes the clone. This means the preview step can take several seconds for large repos. The existing loading-state mechanism (`hx-disabled-elt="this"` + `button.htmx-request` CSS) applies. No additional feedback is needed in v0.1.

The clone performed during preview is the permanent clone — not a throw-away. If the operator cancels after preview (does not submit the run form), the clone directory is left in place. This is acceptable in v0.1: the operator can destroy it manually, or a future cleanup pass can remove orphaned clones. An orphaned clone does not cause a duplicate-name error on retry because the existence check happens before cloning.

Actually — if the clone is left from a cancelled preview, a subsequent install attempt for the same service name will fail with "source directory already exists". This is undesirable. Revised approach:

**Revised clone strategy for preview vs. run:**

- **Preview:** Clone to a temp directory (inside `sources_dir/.tmp-preview-<random>/`), parse the Basefile, return the preview data, then **delete the temp clone**. The preview is purely read — no permanent side effect.
- **Run:** Clone again (permanent), check out the version tag, proceed with install.

This is slightly slower (two clones for a full install) but correct: no orphaned state from cancelled previews. For v0.1, the extra clone is acceptable.

### 8. UI: unified input field

The install form's "Source path" input is relabelled to "Source path or git URL". Placeholder text: `e.g. /home/user/myapp or https://example.com/myapp`. No UI changes beyond the label and placeholder. The form's `name` attribute and POST body key remain `source` (or `path` — whatever the current form uses; check existing implementation).

---

## UX Checklist

**Action: Submit a git URL in the install form and click Preview**

- **Q1 — While waiting:** Clone can take several seconds. Button has `hx-disabled-elt="this"` (explicit — same as existing Preview button). HTMX adds `htmx-request` class → existing `button.htmx-request { opacity: 0.5; cursor: not-allowed; }` applies. Button is dimmed during the clone + parse. No additional feedback in v0.1.
- **Q2 — On error:** If clone fails, tag not found, Basefile missing, or parse error: render `install-error` partial inline with the specific error message. Same error partial as used for local path errors in F-011. "Start over" link returns to `GET /install`.
- **Q3 — On success:** Preview partial renders with service name, image, and editable subdomain. Same as local-path install preview. Operator confirms and clicks Install.

---

## Test discussion

Tests use `httptest.NewRecorder` in `internal/server/server_test.go` and unit tests in the relevant packages. Tests that require actual git clone operations are integration tests (tagged `integration`) or use a local fixture repo.

### Unit tests — `internal/basefile`

| # | Test | What it checks |
|---|------|----------------|
| T-B-01 | `TestIsGitURL_HTTP` | `isGitURL("https://example.com/repo")` → true |
| T-B-02 | `TestIsGitURL_LocalPath` | `isGitURL("/home/user/myapp")` → false |
| T-B-03 | `TestIsGitURL_GitAt` | `isGitURL("git@github.com:user/repo")` → true |
| T-B-04 | `TestParseFromURL_MissingVersion` | Basefile with no `version` field → error "version is required" |
| T-B-05 | `TestParseFromURL_TagNotFound` | Tag declared but absent → error "version tag '...' not found" |

T-B-04 and T-B-05 use a local bare git repo in `t.TempDir()` (created with `git init --bare` via `os/exec`) to avoid network calls.

### Unit tests — `internal/install` (new)

| # | Test | What it checks |
|---|------|----------------|
| T-I-01 | `TestSourceType_URL` | Input `https://...` routed to URL path |
| T-I-02 | `TestSourceType_LocalPath` | Input `/home/...` routed to local-path path |

These are pure logic tests with mock parse functions.

### HTTP tests — `internal/server/server_test.go`

| # | Test | What it checks |
|---|------|----------------|
| T-S-01 | `TestInstallPreview_URL_Success` | `POST /install/preview` with URL input returns preview partial containing service name |
| T-S-02 | `TestInstallPreview_URL_Error` | `POST /install/preview` with invalid URL returns error partial |
| T-S-03 | `TestInstallRun_URL_Success` | `POST /install/run` with URL input; source_path in DB is inside sources_dir |
| T-S-04 | `TestInstallPreview_UnifiedInput_Label` | `GET /install` response body contains "git URL" (label change verification) |

Tests T-S-01 through T-S-03 use an injectable `URLParser` function in the server so they can return a canned Basefile without a real git clone. The server's existing install path uses a similar injectable pattern (mock IncusClient, mock CaddyClient).

**Total new tests:** 9 (5 basefile + 2 install + 2 server). Existing tests unchanged.

---

## Tasks

### T-001 — Write tests (test-first)

Write all 9 new test cases before any implementation.

**Files to modify/create:**
- `internal/basefile/url_test.go` — T-B-01 through T-B-05 (new file)
- `internal/install/source_test.go` — T-I-01, T-I-02 (new file)
- `internal/server/server_test.go` — T-S-01 through T-S-04

Extend the server test mock/helper to support an injectable URL parse function. The server's `New` function (or install config) gains an optional `ParseURL func(url, cloneRoot string) (basefile.Basefile, string, error)` field, defaulting to the real `basefile.ParseFromURL`. Tests inject a stub that returns a canned Basefile without cloning.

**Verification:** `go test ./...` fails due to missing implementations. Expected.

---

### T-002 — Implement `isGitURL` and `ParseFromURL` in `internal/basefile`

1. `isGitURL(s string) bool` — string-prefix check for `http://`, `https://`, `git://`, `git@`.
2. `ParseFromURL(repoURL, cloneRoot string) (Basefile, string, error)` — preview mode (temp clone + parse + delete) and permanent mode. Expose as two separate exported functions or a single function with a `permanent bool` parameter.

Actually, given the preview-vs-run distinction (design decision §7): expose two functions:
- `ParseFromURLPreview(repoURL, cloneRoot string) (Basefile, error)` — temp clone, parse, delete clone, return Basefile only.
- `ParseFromURL(repoURL, cloneRoot string) (Basefile, string, error)` — permanent clone, return Basefile + final clone path.

Both check for git binary presence, clone, read name, check for existing dir (permanent only), move, checkout version.

Use `exec.Command("git", "clone", "--depth", "1", repoURL, dest)` for clone.
Use `exec.Command("git", "checkout", version)` with `Dir: dest` for tag checkout.

**Files to create:**
- `internal/basefile/url.go`

---

### T-003 — Implement source routing in `internal/install`

1. Export `IsGitURL(s string) bool` (or re-export from basefile) for use by callers.
2. In `install.Run` (or its preview equivalent): detect URL vs. path and call `basefile.ParseFromURL` or `basefile.Parse` accordingly.
3. Add `SourcesDir string` field to `install.Config`. Default to `/var/lib/bases/sources` if empty.
4. In `install.Run`: pass `cfg.SourcesDir` to `basefile.ParseFromURL`.
5. Set `source_path` in the DB insert to the clone path (URL case) or the submitted path (local case).

**Files to modify:**
- `internal/install/install.go`

---

### T-004 — Update destroy to clean up URL-installed source directories

In `lifecycle.Destroy`:
1. After deleting the DB record, check if `source_path` has prefix `<sourcesDir>/` (where `sourcesDir` is available via `lifecycle.Deps` — add `SourcesDir string` to `Deps`).
2. If yes: `os.RemoveAll(source_path)`. Log a warning if removal fails (do not return error — destroy is best-effort for cleanup).
3. If no: leave `source_path` untouched.

**Files to modify:**
- `internal/lifecycle/lifecycle.go`

---

### T-005 — Update server install handlers and install form

1. In `handleInstallPreview`: detect URL vs. path (`isGitURL(source)`). Call `basefile.ParseFromURLPreview` or `basefile.Parse` accordingly.
2. In `handleInstallRun`: detect URL vs. path. Pass to `install.Run` which already handles the routing (T-003).
3. Update `internal/server/templates/install.html`: change label from "Source path" to "Source path or git URL". Update placeholder text.
4. Add `ParseURLPreview func(url, cloneRoot string) (basefile.Basefile, error)` to the server's install config struct, defaulting to the real function. Injected in tests.
5. Update `main.go`: add `SourcesDir` to `install.Config` from bases config.
6. Update bases config struct (`internal/config/config.go`): add `SourcesDir string` field (YAML: `sources_dir`). Default to `/var/lib/bases/sources` if empty.

**Files to modify:**
- `internal/server/server.go`
- `internal/server/templates/install.html`
- `internal/config/config.go`
- `cmd/bases/main.go`

---

### T-006 — Verification gate

Run on bases-dev:

```
go build ./...
go vet ./...
go test ./...
```

All three must exit 0. No regressions.

**Manual smoke check:**

1. Navigate to `https://bases.fismen.no/install`. Verify input label says "Source path or git URL".
2. Enter a valid git URL (e.g. `https://code.bas.es/arne/marki` — assuming this is a public repo with a Basefile and version tag). Click Preview. Verify: preview partial appears with service name and subdomain.
3. Confirm install. Verify: service appears in the services list at `/services`. Container is running.
4. Verify `source_path` in the `services` DB table is `/var/lib/bases/sources/marki/` (or equivalent).
5. Run `bases destroy marki`. Verify: `/var/lib/bases/sources/marki/` is removed.

---

## Verification gates summary

| Gate | Command / Action | Expected |
|------|-----------------|----------|
| Build | `go build ./...` | exit 0 |
| Vet | `go vet ./...` | exit 0 |
| Unit tests | `go test ./...` | exit 0, all tests pass |
| Browser: URL install preview | Enter git URL, click Preview | Preview partial renders with service name |
| Browser: URL install run | Confirm install | Service appears in list; container running |
| Browser: DB source_path | Check DB record | `source_path` is inside sources_dir |
| Browser: destroy cleanup | `bases destroy <name>` | Sources dir for service removed |
| Browser: label change | `GET /install` | Input label contains "git URL" |

---

## Open questions

None. All design decisions resolved above.

- **Two clones for preview + run:** Accepted in v0.1 for correctness (no orphaned state from cancelled previews).
- **Private repos:** Explicitly out of scope for v0.1 (public URLs only).
- **git binary dependency:** Checked at first use; clear error if absent.
- **Upgrade of URL-installed services:** Deferred to a future upgrade feature. `source_path` pointing to the clone makes this straightforward to implement later.
