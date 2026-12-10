# External Contributor Policy

> Managed by the PM agent. Do not edit directly.
> Established: 2026-03-19 following Marcus Ramberg's PR #1.

---

## Purpose

This document defines how the PM process handles pull requests from external contributors (people who are not the operator or the PM/implementation agent). The goal is to keep the process lightweight enough that contributors are not blocked, while maintaining codebase quality and the linear-history git discipline.

---

## Track Classification

Every external PR is classified into one of two tracks before review begins.

### Track A — Quality / tooling / non-functional

PRs that contain only:
- Linting configuration, linter fixes, or formatting cleanup.
- Test improvements (adding `t.Parallel()`, fixing flaky tests, improving coverage without changing behaviour).
- CI/CD or tooling configuration (`.golangci.yml`, `.gitignore`, `Makefile`, etc.).
- Documentation corrections that do not change the described behaviour.
- Refactors that are structurally neutral (renaming, error-wrapping, code organisation) with no behaviour change.

**Track A PRs do not require a feature entry, test discussion, or task file.**

### Track B — Feature / behaviour change

PRs that add new functionality, change existing behaviour, or introduce new user-visible effects. These follow the full PM process: feature entry, test discussion, task file, implementation approval.

If a PR starts as Track A and the reviewer discovers it contains Track B changes, the PR is split (or the Track B portions are removed and re-submitted separately).

---

## Track A Review Process

1. **PM assessment.** The PM reads the diff and confirms the PR is Track A. If ambiguous, it is treated as Track B.
2. **Rebase.** The branch is rebased onto `main` (fast-forward). Conflicts are resolved by the integration agent.
3. **Verification gate.** After rebase and conflict resolution, the full verification gate must pass:
   - `go build ./...`
   - `go vet ./...`
   - `go test ./...`
   - `golangci-lint run ./...`
4. **Merge.** Fast-forward merge (`git merge --ff-only`). No merge commits. No squash.
5. **Log entry.** The PM writes a log entry in `planning/log.md` recording what was merged, who authored it, what conflicts were resolved, and whether any process notes apply.

No feature entry is created. No task file is archived. The PR is considered closed once the log entry is written.

---

## Track B Review Process

Track B PRs follow the same PM process as operator-initiated features, with one addition: the PM must communicate clearly to the contributor what is needed before implementation proceeds. The contributor should not be asked to redo work — the PM engages early (on the PR description or issue) to clarify the process, not after the code is already written.

If a contributor submits a Track B PR without prior PM engagement, the PM assesses whether the work is acceptable as-is (tests present, behaviour correct, no scope issues) and may accept it with a lightweight retrospective review rather than requiring a full rewrite.

---

## Merge Criteria (both tracks)

A PR may not be merged until all of the following are true:

1. The branch is rebased onto current `main` with no divergence.
2. `go build ./...` exits 0.
3. `go vet ./...` exits 0.
4. `go test ./...` exits 0.
5. `golangci-lint run ./...` exits 0.
6. All conflicts are resolved and the resolution is correct (not just "take ours" or "take theirs" blindly).
7. For Track B: the feature entry is Closed and all task file tasks are marked complete.

---

## Communication Standards

- **Acknowledge promptly.** External PRs should receive an acknowledgement (classification and next steps) within the same session they are noticed.
- **Be specific about blockers.** If a PR cannot be merged, say exactly what needs to change (e.g. "the branch has a conflict in lifecycle.go at the Destroy function — the merge resolution needs to preserve the source_path column from main"). Do not give vague feedback.
- **Attribute correctly.** Merge commits are not used, so the contributor's authorship is preserved in their commits on main. The log entry in `planning/log.md` records the contributor's name and handle.
- **No silent rewrites.** If the integration agent resolves conflicts or adjusts code during rebase, the nature of the changes is recorded in the log entry. The contributor is not blamed for issues introduced by the rebase.

---

## Precedent: Marcus Ramberg PR #1 (2026-03-19)

The first external PR was authored by Marcus Ramberg (@marcusramberg) on branch `marcus/lint`. It was classified as **Track A** (linting configuration and quality fixes, no new features). The PM process was not fully in place at the time of the PR; the policies in this document were written in response.

The PR was rebased onto main, three conflicts were resolved (lifecycle.go, lifecycle_test.go, server.go), the verification gate passed, and the PR was merged via fast-forward. A log entry was written in `planning/log.md` (2026-03-19).

This PR is the reference case for all future Track A reviews.
