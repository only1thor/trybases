# UX Checklist — PM Process Standard

> Managed by the PM agent. Do not edit directly.
> Added: 2026-03-18. Reason: F-011 loading-state omission (see log.md).

---

## What happened in F-011

The design decision for F-011 stated: "A loading indicator is rendered automatically by HTMX during the request."

That sentence was true at the HTMX-mechanics level but false at the user-experience level. HTMX adds `htmx-request` to the button's class list, but without a CSS rule targeting that class the button is visually identical before and after clicking. The user saw nothing for 1-2 minutes and had no way to tell whether the click had registered.

The failure path: (1) design decision assumed HTMX "handles" loading state; (2) the test discussion covered only server-side behavior; (3) no task step in T-002 required the CSS rule; (4) the verification gate only ran `go test` — no browser check was required.

---

## Process changes (mandatory from this point forward)

### 1. User-journey step in every HTMX feature's design discussion

Before writing tasks for any feature that involves a user action (button click, form submit, link follow), the PM session must answer three questions explicitly. The answers must appear in the task file's Design decisions section.

**Q1 — While waiting:** What does the user see between the moment they trigger the action and the moment the server responds?

Name the specific mechanism. "HTMX adds `htmx-request`" is not an answer. A complete answer names the CSS rule, the attribute, or the JS that makes the state visible. If nothing makes it visible, that is a design gap and must be resolved before writing tasks.

**Q2 — On error:** How is the error surfaced to the user? Where in the DOM does it appear? What does it look like? Is there a recovery path?

**Q3 — On success:** What happens immediately after success? Redirect, inline update, confirmation message — state it explicitly.

These three questions must be answered for every distinct user action in the feature, not just the primary one.

### 2. Task-file requirement: one explicit "visible state" task per HTMX interaction

When a feature includes an HTMX interaction with a waiting period (synchronous handler, POST that triggers a long-running operation, or any operation where the user must wait), T-002 (or the equivalent template/CSS task) must include an explicit bullet for the loading state:

- Name the CSS rule(s) required.
- Name any HTMX attributes required (`hx-disabled-elt`, `hx-indicator`, etc.).
- State what the user sees (opacity change, spinner, text change, disabled state).

This bullet is not optional and not implied by "add CSS." It must be written out so the developer cannot skip it.

### 3. Test discussion: client-visible states as named test cases

For every HTMX interaction, the test discussion must include at least one test that verifies the HTML attribute or CSS hook is present. These are server-side-observable facts:

- Does the Install button's HTML include `hx-disabled-elt="this"`?
- Does the response body include the correct HTMX swap attribute?
- Does style.css (embedded in the binary, served at /static/style.css) contain the `htmx-request` rule?

These are not browser tests. They are string-presence assertions in `httptest` tests or a `strings.Contains` check against the served CSS file. They are cheap to write and catch the exact class of omission that occurred in F-011.

If the PM session is unsure whether a state is testable server-side, err toward writing the test. A test that checks `button[hx-disabled-elt]` in the HTML response is one line.

### 4. Verification gate: add a browser smoke check for any feature with visible UI states

The verification gate (final task in each feature) already includes `go build / go vet / go test`. For features with user-facing HTMX interactions, add a required browser smoke check item:

> Manual browser check: [describe the specific interaction]. Verify: [list the specific visible states — loading, error, success — that must be observable before this gate passes].

This is not optional. The gate does not pass on `go test` alone if there are UI states that `go test` cannot exercise.

---

## Application to future features

F-012 (Lifecycle controls via UI) has the same risk profile as F-011: HTMX POSTs to long-running backend operations, with start/stop buttons that must communicate in-progress state. The PM session for F-012 must apply all four process changes above before writing the task file.

---

## Summary table

| Gap that caused F-011 miss | Process change that closes it |
|---|---|
| Design said "HTMX handles it" without naming CSS | Q1 (While waiting) requires naming the mechanism |
| T-002 had no explicit loading-state bullet | Task-file rule: one explicit visible-state bullet per interaction |
| Test discussion covered server behavior only | Test discussion: client-visible states as named test cases |
| Verification gate was `go test` only | Verification gate: required browser smoke check for UI features |
