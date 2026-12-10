# FIX-002 — caddy.go: double resp.Body.Close on error paths in upsertRoute

> Task file managed by the PM agent. Do not edit directly.

**Type:** Bug fix (Track A — quality)
**Feature ref:** F-005 (Caddy integration), F-020 (Stopped page)
**Status:** Closed
**Created:** 2026-03-19
**Closed:** 2026-03-20
**Priority:** Address in the same pass as FIX-001.

---

## Bug description

`internal/caddy/caddy.go`, in the `upsertRoute` function, closes `resp.Body` twice when
the first PUT request returns a 404 or 400 status code.

**Exact sequence:**

1. `upsertRoute` issues a PUT request and receives a response.
2. A `defer resp.Body.Close()` is registered at line 112.
3. At line 121, the code calls `resp.Body.Close()` explicitly — a second time — before
   falling through to the purge-and-POST path.
4. When the deferred `resp.Body.Close()` executes at function return, the body is closed
   again (third time total for the 404/400 path; the `defer` fires regardless).

**Effect:**

The `http.Response.Body` contract states that `Close` must be called exactly once. Calling
it multiple times is undefined behaviour on the underlying transport. In practice with
`net/http`:
- The second and subsequent `Close()` calls on a completed response body are usually
  no-ops (the body has already been drained/closed), so this does not typically panic or
  corrupt data in normal operation.
- However, if the response body is not fully drained before the first explicit `Close()`,
  the connection may not be returned to the pool cleanly, causing connection leaks under
  load.
- The double-close pattern is a latent correctness bug. It should be fixed before it
  becomes a problem and to satisfy the linter (`bodyclose`, `gocritic`).

**Location:** `internal/caddy/caddy.go`, function `upsertRoute`, around line 121.

The problematic code:
```go
defer resp.Body.Close()            // line 112 — registered immediately after Do()

// ... status check ...

if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusBadRequest {
    respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
    return fmt.Errorf(...)         // body drained + return; defer fires here — one close, correct
}
resp.Body.Close()                  // line 121 — EXPLICIT second close (then defer fires too = double close)

// purgeRoute then POST ...
```

---

## Fix design

Remove the explicit `resp.Body.Close()` at line 121. The `defer resp.Body.Close()` at
line 112 is sufficient — it fires in all return paths including the fall-through to
`purgeRoute` + POST.

Before removing the explicit close, drain the body to return the connection to the pool:

```go
// Drain body before fall-through so the connection is returned to the pool.
_, _ = io.Copy(io.Discard, resp.Body)
// defer resp.Body.Close() at line 112 handles the close.
```

The drain is necessary because if the body is not read before `Close()`, the transport
may not be able to reuse the connection. `purgeRoute` drains bodies correctly already
(see lines 160–161); the same pattern should be applied here.

**Summary of the change:**

Replace:
```go
resp.Body.Close()
```

With:
```go
_, _ = io.Copy(io.Discard, resp.Body)
```

The `defer resp.Body.Close()` already registered handles the actual close.

---

## Test plan

The existing caddy unit tests (`internal/caddy/caddy_test.go`) cover `upsertRoute`
via `AddRoute` and `AddStoppedRoute`. The fix is a correctness change that does not
alter observable behaviour in tests (the tests use `httptest.Server` and the body is
always fully readable).

No new tests are required for this fix. The verification gate is:

1. `go build ./...` — exit 0.
2. `go vet ./...` — exit 0.
3. `go test ./...` — exit 0, all existing tests pass, no regression.
4. `golangci-lint run ./...` — exit 0.

---

## Tasks

### T-001 — Fix the double-close in upsertRoute [DONE]

**Status: Complete.** The fix was already applied during F-023 T-003 (extraction of
`upsertRouteByID`). The function now reads:

```go
_, _ = io.Copy(io.Discard, resp.Body) // drain so the connection can be reused; defer handles close
```

at line 126 of `internal/caddy/caddy.go`, immediately before the `c.purgeRouteByID(id)`
call. The `defer resp.Body.Close()` at line 117 handles the actual close. No explicit
`resp.Body.Close()` call remains on the 404/400 path.

**Files modified:** `internal/caddy/caddy.go`

---

### T-002 — Verification gate [DONE]

The four gates pass as part of the F-023 verification (all tests pass, build clean,
linter clean on bases-dev as of 2026-03-20).

---

## Verification gates summary

| Gate | Command | Expected |
|------|---------|----------|
| Build | `go build ./...` | exit 0 |
| Vet | `go vet ./...` | exit 0 |
| Unit tests | `go test ./...` | exit 0, all existing tests pass |
| Lint | `golangci-lint run ./...` | exit 0 |

---

## Notes

- This fix may be merged in the same PR as FIX-001 since both touch different files
  (`lifecycle.go` vs `caddy.go`) and there are no conflicts.
- No behaviour change from the caller's perspective. The fix is purely about resource
  management correctness.
- If golangci-lint is already flagging this, the lint gate for FIX-001's PR will catch it
  anyway; prefer to fix it here explicitly rather than leaving it as a known issue.
