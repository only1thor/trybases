# Design System Integration

**Date:** 2026-03-24
**Status:** Approved

## Overview

Implement the `hosty-design` design system into `bases`, establishing a sync workflow that keeps the two repositories in sync and ensures new UI features are prototyped before they are implemented.

## Goals

- Replace the current minimal `style.css` with `bases.css` from `hosty-design`
- Self-host all fonts (Fraunces, DM Sans, DM Mono, Outfit)
- Ship dark mode with OS auto-detect as default
- Establish a sync script + drift check to prevent discrepancies
- Define and enforce a prototype-first workflow for new UI features
- Ensure the site works fully without JavaScript (HTMX is progressive enhancement)

## Out of Scope

- Color scheme user setting (server-side preference, deferred — tracked in `hosty-design/TODO.md`)
- Theme toggle button in the header (deferred — part of the settings work above)
- Destroy and logs functionality in the services UI (deferred — buttons rendered but unwired)
- CI infrastructure (no CI system exists in this repo yet — the drift check is a local script run manually or as a pre-push hook)
- `hosty-design/CONTRIBUTING.md` — tracked in `hosty-design/TODO.md`, not a bases deliverable

## Prerequisites (hosty-design changes before sync can run)

Two changes must land in `hosty-design` before Phase 1 of this spec is actionable:

1. **Self-hosted fonts.** Font files (`.woff2`) for Fraunces, DM Sans, DM Mono, and Outfit must be downloaded and committed to `hosty-design/fonts/`. The Google Fonts `@import` in `bases.css` must be replaced with `@font-face` declarations pointing at relative paths (e.g. `fonts/dm-sans.woff2`). The sync script will then copy both `bases.css` and the `fonts/` directory.

2. **Dedicated no-flash snippet.** A file `hosty-design/no-flash.js` must be created containing only the inline no-flash script (the snippet that reads `data-theme-pref`, falls back to `prefers-color-scheme`, and sets `[data-theme]` on `<html>`). The sync script copies this file verbatim; `base.html` inlines its contents inside a `<script>` tag in `<head>`. This keeps the snippet under `hosty-design` ownership and avoids drift.

3. **theme.js auto-detect.** Already tracked in `hosty-design/TODO.md` and marked done.

These are all tracked in `hosty-design/TODO.md`.

## Approach

Four phases:

1. **Infrastructure** — sync script and static assets (`bases.css`, fonts, `theme.js`, `no-flash.js`)
2. **Base template** — `base.html` updated to use design system layout classes and assets
3. **Template ports** — each page template as a separate project, each with its own plan
4. **Workflow** — standing rules in `CLAUDE.md`

## Phase 1: Sync Infrastructure

### `scripts/sync-design.sh`

A script that copies design system assets from `hosty-design` into `bases`:

- `bases.css` → `internal/server/static/style.css`
- `theme.js` → `internal/server/static/theme.js`
- `no-flash.js` → `internal/server/static/no-flash.js`
- `fonts/` directory → `internal/server/static/fonts/` (all files within, recursively)
- Writes the current `hosty-design` git commit SHA to `internal/server/static/DESIGN_VERSION` (informational only — human-readable record of which design system version is in use; not read by the Go server or any tooling)

Source path defaults to `~/source/hosty-design`, overridable via `BASES_DESIGN_DIR` env var.

### `--check` flag

Computes SHA-256 hashes of each synced file and compares against the source. For the `fonts/` directory, the sync script replaces it entirely on each run (removes all existing files, copies all source files), so leftover fonts are impossible after a sync. The `--check` flag reflects this: it fails if any file in the source is absent in `bases/static/fonts/` or if any file in `bases/static/fonts/` is absent in the source — both directions are failures. Exits non-zero if any file differs or if any font file is missing/extra. This detects manual edits to synced files in `bases`; it does not detect whether `hosty-design` has been updated upstream (running the sync after a `hosty-design` update is a manual step).

**Synced files are never modified in this repo.** Changes to `bases.css`, `theme.js`, `no-flash.js`, and fonts go to `hosty-design` first, then synced.

## Phase 2: `base.html`

- Fonts are loaded via `@font-face` rules already present in `bases.css` — no additional `<link>` tags are needed in `base.html` for fonts.
- Inline `<script>` in `<head>` containing the contents of `no-flash.js` — inlined so it executes before any stylesheet renders, preventing a flash of the wrong theme. Degrades gracefully if JS is disabled. The Go server reads `no-flash.js` at startup (via `//go:embed` or `os.ReadFile`) and passes its content to the base template as a `NoFlashScript` variable typed as `template.JS`; the template renders it as `<script>{{ .NoFlashScript }}</script>`. Using `template.JS` bypasses `html/template`'s HTML-escaping, which would otherwise break the script.
- `theme.js` loaded as `<script defer src="/static/theme.js">`
- Nav updated to use `.site-header`, `.brand`, `.site-nav`, `.site-main` classes
- No theme toggle button (deferred)

### `data-theme-pref` attribute

`theme.js` reads an optional `data-theme-pref` attribute on `<html>`. During this integration that attribute is intentionally absent from all server-rendered HTML — `theme.js` falls back to `prefers-color-scheme`. The attribute will be added when the server-side settings work ships.

### No-JS form audit

All existing templates are audited for HTMX-only forms (forms with `hx-post` but no `action`/`method`). Forms that have an existing server-side route that can handle a full-page POST get `action` and `method` added. Forms that would require a new server route to support a no-JS fallback are flagged as PM tasks for separate handling. The full audit completes before Phase 3 begins; each template port is then gated on that specific template's audit findings being filed as tasks (not necessarily resolved). The no-JS principle applies to all new work — existing HTMX-only forms are addressed incrementally via those tasks.

## Phase 3: Template Ports

Each template port is a separate project with its own plan, executed in value-first order (most-used pages first). A port is considered ready to start only when the corresponding `hosty-design` prototype has been reviewed and confirmed by the user. A port is done when the template uses design system classes throughout, all forms have fallbacks (where a server route exists), and non-functional buttons are rendered with correct classes but no `hx-*` attributes.

**Port order:**
1. `services.html` + `service-row.html`
2. `install.html` + `install-preview.html` + `install-error.html` + `install-stale.html`
3. `users.html` + `user-row.html`
4. `setup.html` + `setup-complete.html` + `setup-error.html`
5. `welcome.html`
6. `stopped.html`

## Phase 4: Workflow

### `CLAUDE.md` additions (bases)

Two standing rules:

1. **Prototype first.** Any new UI feature requires a prototype in `hosty-design` before templates are written in `bases`.
2. **No-JS requirement.** The site must work without JavaScript. HTMX is a progressive enhancement layer. Every interactive element must have a functional no-JS fallback. New forms must always include `action` and `method` attributes.

## Design Principles

- **Progressive enhancement.** Every page and form works without JavaScript. HTMX enhances, never replaces.
- **Source of truth.** `hosty-design` owns all CSS, JS, fonts, and the no-flash snippet. `bases` consumes them via the sync script.
- **Prototype first.** No new UI is implemented in `bases` without a `hosty-design` prototype confirmed by the user.
- **No regressions.** Template ports match the `hosty-design` prototype — including placeholder buttons for future functionality.
- **Verbatim sync.** Synced files are never modified in `bases`. Changes go to `hosty-design` first.
