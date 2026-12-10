# bases — Development Guidelines

## Project

bases is a self-hosted server management tool built with Go, HTMX, and SQLite.

## Development Rules

1. **Brainstorm before implementing.** Use the `superpowers:brainstorming` skill before any new feature or significant change. Every piece of work must have a spec and a plan before a single line of code is written.
2. **Ask questions before implementing.** If anything is unclear, stop and ask. Do not infer intent.
3. **No scope expansion.** If you notice something adjacent that "should" be fixed or improved, flag it — do not do it.
4. **Tests come first.** Write tests before implementation. Do not implement a feature before its tests are defined.

## UI Development Rules

1. **Prototype first.** Any new UI feature requires a prototype in `hosty-design` before templates are written in `bases`. No exceptions.
2. **No-JS requirement.** The site must work without JavaScript. HTMX is a progressive enhancement layer — it enhances interactions but does not replace them. Every new form must include `action` and `method` attributes. Every interactive element must have a functional no-JS fallback.

## Stack

- **Backend:** Go
- **Frontend:** HTMX
- **Database:** SQLite

## Git Hosting

The repository is hosted on [code.bas.es](https://code.bas.es). Use `forge` (the unified git-forge CLI) for pull requests, issues, and comments. Do not use `gh` or `tea`.

SSH is on port 443 — ensure your SSH config routes `code.bas.es` through that port.

## Git Workflow

- **No merge commits.** All integration is done via rebase. `git pull --rebase`, always.
- **Feature branches.** Every feature or fix gets its own branch: `feature/<name>` or `fix/<name>`. Branch from `main`, target `main`.
- **Pull requests.** All work lands via PR. No direct pushes to `main` except CLAUDE.md and planning updates.
- **Rebase and merge.** PRs are merged with fast-forward only (`git rebase main` then `git merge --ff-only`). No squash, no merge commits.
- **One feature per branch.** Keep branches focused. If you notice unrelated work needed, open a separate branch.
- **Linear history is law.** If a branch is behind `main`, rebase it before merging. Never merge a branch that has diverged.

## Linting

golangci-lint is required. Configuration is in `.golangci.yml`.

**Every verification gate must include `golangci-lint run ./...` in addition to `go build`, `go vet`, and `go test`.**

Key rules enforced by the linter that you must follow proactively:

- **`t.Parallel()`** on every test function (enforced by `paralleltest`/`tparallel`)
- **Sentinel errors** — declare `var ErrFoo = errors.New(...)` at package level; do not inline `errors.New` in return statements (enforced by `err113`)
- **`http.MaxBytesReader`** on any handler that reads a request body (enforced by `gosec`)
- **Type assertion comma-ok** — always use `v, ok := x.(T)` (enforced by `forcetypeassert`)
- **Context threading** — pass `ctx` through to all DB and HTTP calls; do not use `context.Background()` inside handlers (enforced by `noctx`)
- **Pre-allocate slices** when length is known (enforced by `prealloc`)

Run `golangci-lint run ./...` locally before pushing. CI will reject PRs that fail the linter.
