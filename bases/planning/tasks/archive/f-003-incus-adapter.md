# F-003 — Incus Container Management Adapter

> Task file managed by the PM agent. Do not edit directly.

**Feature:** F-003
**Spec ref:** §2 (Core stack), §5.4
**Status:** Closed
**Closed:** 2026-03-18
**Package:** `internal/incus`

---

## Design decisions

**Use the Incus Go client library directly.**
Package: `github.com/lxc/incus/v6`. Do not shell out to the `incus` CLI. The Go client exposes typed methods for instance management and exec via WebSocket. All adapter methods must go through the client.

**Integration tests against the real Incus daemon.**
There is no meaningful unit test for "create a container" without either a live daemon or a mock that just replays API call order. The bases-dev VM has a real Incus daemon. All tests that exercise the daemon are tagged with the build tag `//go:build integration` and live in `internal/incus/integration_test.go`. Run them with `go test -tags integration ./internal/incus/`.

**Test image: `ubuntu:24.04`.**
This matches the production workload. Using a different image (e.g. alpine) risks false passes — different init model, no bash, different shell behaviour. Once the image is cached in Incus, container creation is fast.

**Test container name: `bases-test-incus`.**
Deterministic name with a `bases-test-` prefix. At the start of each integration test, destroy this container if it already exists (leftover from a crashed run). This avoids accumulating random-named containers and makes cleanup auditable by name.

**Cleanup strategy.**
Two layers: (1) pre-test cleanup — if `bases-test-incus` already exists, force-stop then destroy it before the test proceeds; (2) `defer` in each test — stop if running, then destroy. This ensures the daemon is clean after both normal and interrupted test runs.

**IP address timing.**
After `Start`, the container OS boots and the network agent registers an IP. This takes 1–5 seconds. The adapter exposes `WaitForIP(name string, timeout time.Duration) (string, error)` which polls `GetIP` every 250ms until an address appears or the timeout expires. F-005 (Caddy integration) will also use this method, so it is a first-class adapter method, not a test-only helper.

**Exec invocation.**
The adapter's `Exec` method accepts a command as `[]string`. For Basefile tasks (inline shell scripts), callers pass `[]string{"sh", "-c", "<script>"}`. The method captures stdout and stderr separately, waits for completion, and returns both strings plus the exit code. A non-zero exit code does not cause `err` to be non-nil — the caller receives the exit code and decides what to do. (F-007 and F-008 will treat non-zero as a task failure.)

**Structured errors.**
The adapter returns typed errors for all named failure modes. Callers can use `errors.As` to distinguish them. Wrapping with `fmt.Errorf("... %w", err)` is acceptable; the key requirement is that callers can detect the failure category without string parsing.

---

## Implementation notes (recorded at close-out)

**`ubuntu:` remote routing.**
The `ubuntu:` simplestreams remote is not configured on this Incus install. The `ubuntu:` prefix routes through images.linuxcontainers.org using the `ubuntu/` alias prefix. `knownRemotes` in the adapter was updated to reflect this actual routing behaviour.

**ErrNameConflict and ErrImageNotFound string-matching fallback.**
Incus does not always return the expected HTTP status codes for name conflicts and image-not-found conditions. Detection falls back to string matching on the error message when the typed API error is absent. This is a known Incus API inconsistency, not a bases bug.

**Open questions carried forward (unresolved at F-003 close):**
1. **Exec stdout buffering** — current design buffers full output. If F-007 needs streaming for CLI progress display, the `Exec` API will need to change. Flag this when starting F-007.
2. **Stop idempotency** — verified that already-stopped containers return nil from `Stop`. Behaviour confirmed.
3. **Force-stop** — resolved: `force bool` parameter on `Stop` used by test cleanup helpers.

---

## Open

(none)

## Closed

- [x] T-001: IMPL — Add `github.com/lxc/incus/v6` dependency (`go get`)
- [x] T-002: IMPL — Define `Client` type, error types (`ErrImageNotFound`, `ErrNameConflict`, `ErrNotRunning`, `ErrExecFailed`), and method signatures in `internal/incus/incus.go`
- [x] T-003: TEST — Integration test `TestLifecycle` (happy path: create, exists, start, WaitForIP, exec, stop, destroy, not-exists)
- [x] T-004: TEST — Integration error path tests: T-004a (ErrImageNotFound), T-004b (ErrNameConflict), T-004c (ErrNotRunning on exec), T-004d (non-zero exit returns exitCode with err==nil)
- [x] T-005: TEST — Unit tests for `WaitForIP` timeout logic with injectable getter (immediate success, retry-then-success, timeout)
- [x] T-006: IMPL — Implement `New` and `Create`
- [x] T-007: IMPL — Implement `Exists`, `Start`, and `Stop`
- [x] T-008: IMPL — Implement `Exec`
- [x] T-009: IMPL — Implement `Destroy`, `GetIP`, and `WaitForIP`
- [x] T-010: VERIFY — Verification gate: `go build`, `go vet`, `go test`, `go test -tags integration` all exit 0; no test containers left behind
