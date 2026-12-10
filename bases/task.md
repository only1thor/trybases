# Codebase Review — Tasks

Review date: 2026-06-11. Part 1 is a deep dive into basefile parsing and container
handling (install/lifecycle/incus), which was the area of concern. Part 2 records
the broader codebase findings.

**Status 2026-06-11:** fixes implemented and submitted as PRs #53–#60 (see
annotations). Suggested merge order: behavioral PRs first (#56, #58), then the
mechanical signature changes (#59, #57) rebased on top; #53, #54, #55, #60 are
mostly independent. All PRs await review — none merged.

---

## Part 1 — Basefile & container handling

The overall shape is good: typed errors, injectable dependencies, a deliberate
rollback closure in the install flow, and self-healing touches (e.g. `lifecycle.Stop`
recovering from a DB/container state mismatch). But the failure paths are
significantly weaker than the happy path, and there is one data-loss bug.

### Critical

- [x] **Install rollback can delete pre-existing user data** — *(PR #56)*
  `internal/install/install.go:191-192`. `lifecycle.Destroy` deliberately preserves
  data directories, and `datadir.Ensure` is idempotent over existing dirs. So:
  install → destroy (data preserved) → reinstall → any failure after step 6 →
  rollback runs `os.RemoveAll(...)` and wipes the preserved data.
  Fixed: `Ensure` reports which directories it actually created; rollback removes
  only those.

- [x] **Exec exit code defaults to 0 when operation metadata is missing** — *(PR #59)*
  `internal/incus/incus.go:291-295`. Missing/non-numeric `return` metadata now
  returns an error instead of reporting success.

### High

- [x] **Early install failures orphan the permanent git clone** — *(PR #56)*
  Subdomain check moved before cloning; `ErrNoIssuer` and `Incus.Create` failure
  paths now clean up the clone (Create routes through rollback).

- [x] **Incus operations cannot be cancelled or time out** — *(PR #59)*
  All `incus.Client` methods now take ctx and use `op.WaitContext`; interfaces
  and fakes updated across install/lifecycle/healthcheck/services/installer;
  rollback runs on `context.WithoutCancel` so cancel-triggered rollbacks complete.

- [x] **Error classification by substring matching on Incus error text** — *(PR #59)*
  `Stop`'s already-stopped case now checks container state explicitly; substrings
  are pinned constants with a test that greps the vendored Incus source so a
  dependency upgrade that rewords a message fails loudly.

- [x] **`lifecycle.Start` has no rollback and does work in a fragile order** — *(PR #58)*
  Basefile parsed first; failures after container start roll back (stop + restore
  stopped-page route), preserving the "stopped" invariant.

- [x] **Start task failures are silently swallowed on restart** — *(PR #58)*
  The nohup wrapper now watches the child for a ~2s grace period; early non-zero
  exit surfaces as `ErrStartTaskFailed` (naming the in-container log path) and
  triggers rollback. Deaths after the grace window remain out of scope (needs
  real health-check integration).

### Medium

- [x] **`GetIP` picks a nondeterministic interface** — *(PR #59)*
  Prefers `eth0`, falls back to sorted interface names.

- [x] **Rollback failures are invisible** — *(PR #56)*
  Each failed rollback step is logged and a "Rollback incomplete — leftover
  state: …" progress note is emitted.

- [ ] **Crash mid-install orphans state that `StaleCheck` can't see** —
  `internal/install/install.go:369-396`. OIDC client rows and Caddy routes are
  still not covered by `CleanupStale` (deliberately skipped in PR #56 to keep the
  diff focused — would require threading the Caddy client and OIDC store into
  cleanup). Follow-up candidate; alternatively write the services row first with
  `status='installing'` and reconcile on startup.

- [x] **`lifecycle.Stop` failure ordering leaves a dead route** — *(PR #58)*
  Stopped-page route is swapped in before the container is stopped.

- [x] **Repo-supplied `version` goes straight to the git CLI** — *(PR #54)*
  `version` validated against `^[A-Za-z0-9][A-Za-z0-9._-]*$`; schema regenerated
  to match.

- [x] **Silent losses in Basefile YAML parsing** — *(PR #54)*
  List-form `tasks:` and non-scalar task values are now hard errors with line
  numbers; unknown-field detection recurses into `setup`/`auth`/`env`/`data`
  (node-walk approach — `KnownFields` is bypassed by custom unmarshalers).

- [x] **Validation gaps in `validate()`** — *(PR #54)*
  Port range 1–65535 enforced; duplicate `setup.data` names and duplicate task
  keys rejected.

### Low

- [x] **`WaitForIP` ignores the caller's context** — *(PR #59)*
- [x] **`Destroy` swallows the stop error** — *(PR #58)* Now force-stops and
  surfaces real stop errors while tolerating not-found.
- [x] **`CleanupStale` / `StaleCheck` swallow Incus errors** — *(PR #56)*

### Error presentation in the web UI

Symptom: error messages in the UI look garbled/weird. Root cause: raw Go error
wrap chains passed to templates verbatim, no boundary layer converting typed
errors to human messages. **All fixed in PR #60** except the last item:

- [x] **Install/preview errors dump the full wrap chain into a notice div** —
  *(PR #60)* `Humanize` used; detail rendered in `<pre>` in install-error.html.
- [x] **`parseInstallError` string-cutting** — *(PR #60)* replaced by structured
  `install.TaskFailureError{Task, ExitCode, Stdout, Stderr}` and
  `basefile.CloneError`; sentinel `errors.Is` preserved.
- [x] **Errors before the first progress step painted on the wrong step** —
  *(PR #60)* tracker records whether a step started; pre-flight failures get
  their own line; doubled sentinel phrasing de-duplicated.
- [x] **Service start/stop/destroy return raw chains as plain-text 500s** —
  *(PR #60)* HTMX re-renders service-controls with an error notice; no-JS
  redirects back with an in-layout notice; full chain logged.
- [x] **Users page partials render `err.Error()` verbatim** — *(PR #60)*
  Common cases (duplicate username, last passkey) mapped to human messages.
- [x] **Error-presentation helper** — *(PR #60)* `web.Humanize(err) (summary,
  detail)` switching on existing typed errors/sentinels + SQLite UNIQUE
  violations; unknown → generic message, chain logged.
- [ ] **Step display is coupled to progress-string prefixes** —
  `internal/installer/progress.go:110-124`. Deferred from PR #60: emitting
  structured step IDs from `install.Run` touches the progress func signature.

---

## Part 2 — Broader codebase findings

Overall verdict: solid B+. Disciplined, well-tested where it's hard
(caddy/incus/oidcprovider/installer), security posture is genuinely good after
the hardening pass. The gaps below are mostly enforcement and edges.

### Process / tooling

- [x] **No CI exists** — *(PR #55)* `.gitea/workflows/ci.yml`: build, vet,
  golangci-lint v2 (pinned v2.11.4 — the version the config was written against;
  v2.12.2 reports 57 version-drift findings, flagged as deliberate follow-up),
  test. Runner labels unknown until the first real run.
- [x] **Live lint violations** — *(PR #55)* storage.go comma-ok and poller.go
  `RowsAffected()` fixed. (Note: golangci-lint itself accepts the two-value `_`
  forms — these were CLAUDE.md style violations rather than linter failures.)

### Code quality

- [x] **`caddy` package uses `context.Background()` in 9 HTTP calls** — *(PR #57)*
  ctx threaded through all methods and callers; 30s backstop timeout added to
  the HTTP client (previously `http.DefaultClient`, no timeout).
- [ ] **`web.Deps` god struct** (13 fields, `internal/web/web.go:20-34`) — handlers
  receive everything; consider per-handler dependency structs before it grows.
- [ ] **`log.Printf` everywhere** while `slog` is already imported in main — adopt
  structured logging consistently.
- [ ] **Healthcheck goroutine is unsupervised** — fire-and-forget from serve; a
  panic kills health polling silently.

### Testing gaps

- [ ] `internal/web` is nearly untested (~60 test lines) — partially improved by
  PR #60 (Humanize suite), but `NewBasePage`, flash handling, template
  registration still lack coverage.
- [ ] `internal/services/handler_test.go` tests only `formatUptime` — handler
  coverage still mostly via server integration tests (PR #60 deferred dedicated
  start/stop handler tests).
- [ ] `cmd/bases` has zero tests (CLI dispatch, flags, exit codes).
- [ ] Sleep-based synchronization in tests (`healthcheck/poller_test.go:145, 183`;
  installer tests up to 5s) will flake on slow CI runners — now relevant, since
  CI exists (PR #55).

### Security (minor; posture otherwise good)

- [x] **OIDC state cookie compared with `!=`** — *(PR #53)* now
  `subtle.ConstantTimeCompare`, with table-driven mismatch tests.
- [ ] **CSP allows `'unsafe-inline'` for scripts/styles** (`internal/web/middleware.go:43`)
  — acceptable trade-off for an internal tool, but document it; consider nonces
  if exposure grows.

---

## Known cross-PR conflicts

- #59 (incus ctx) and #57 (caddy ctx) change interfaces used by #56 (install)
  and #58 (lifecycle): merge #56/#58 first, then rebase #59/#57.
- #54 (basefile validation) and #60 (error presentation) both touch
  `internal/basefile` errors — small, mechanical overlap.
- Both integration-test files were already broken on main (stale `install.Run`
  arity, ctx-less `Exec`); PR #59 fixes them as a side effect.
