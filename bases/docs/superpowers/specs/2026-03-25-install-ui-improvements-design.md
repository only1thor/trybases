# Install UI Improvements Design

## Overview

Three targeted improvements to the install flow: restricting the source input to git URLs with shorthand support, clarifying the subdomain field as prefix-only, and fixing the progress screen to show all steps upfront without spinner jank.

---

## Change 1: URL input — git-only with shorthand resolution

**Problem:** The current input accepts local file paths, which should not be offered in the web UI. The placeholder and hint are vague.

**Design:**

The input accepts two forms:
- Full `https://` URL (e.g. `https://github.com/user/repo`)
- `owner/repo` shorthand, which resolves to `https://code.bas.es/owner/repo`

When the user types a matching `owner/repo` pattern, a resolve hint appears below the input showing the full URL it will expand to (e.g. `→ https://code.bas.es/arne/marki`). This is client-side only and uses the JS from the design-system prototype (`install.html`).

Placeholder: `https://github.com/user/repo`
Form hint: `A public git repository containing a Basefile — or use owner/repo shorthand for code.bas.es`

**Server change:** `handleInstallPreview` expands `owner/repo` shorthand to the full URL before the `basefile.IsGitURL` check. Shorthand pattern (Go RE2): `^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$` — matched only when the value does not already start with a URL scheme (`http://`, `https://`, `git://`, `git@`). Expansion: prepend `https://code.bas.es/`.

If the submitted value is neither a valid `https://` URL nor a valid `owner/repo` shorthand, `handleInstallPreview` returns a validation error: `"Source must be a git URL (https://…) or owner/repo shorthand"`. The local-path branch in `handleInstallPreview` is removed.

**CSS additions to `internal/server/static/style.css`:**
- `.url-resolve-hint` — flex container, hidden by default (`display: none`)
- `.url-resolve-hint.visible` — `display: flex`
- `.url-resolve-arrow` — muted accent colour
- `.url-resolve-full` — accent colour, monospace

Copy from `~/bases/design-system/install.html` `<style>` block (`.url-resolve-hint` section).

**Files:**
- `internal/server/templates/install.html` — update input placeholder, label, hint; add resolve hint `<span>` elements; add shorthand resolution JS
- `internal/server/server.go` — `handleInstallPreview`: expand shorthand, validate, remove local-path branch
- `internal/server/static/style.css` — add `.url-resolve-hint` and related rules

---

## Change 2: Split subdomain input

**Problem:** The current subdomain input shows the full `name.domain.com` string in a plain text field, making it unclear that only the prefix is being chosen.

**Design:**

The field is split into an editable prefix (`<input>`) and a fixed domain suffix (`.yourdomain.com`), styled as a single compound field. Only the prefix is editable — the domain is a visual-only label. This makes it immediately clear what the user controls.

**Data model change:** `previewData` replaces `Subdomain string` with:
- `SubdomainPrefix string` — editable part (service name, e.g. `wiki`)
- `Domain string` — fixed suffix (e.g. `bases.fismen.no`)

The form POSTs `subdomain` as just the prefix value. Both `handleInstallRun` and the no-JS path construct the full subdomain as `r.FormValue("subdomain") + "." + s.cfg.Domain` before passing to `install.Run`.

There are two places in `server.go` that construct `previewData` with a `Subdomain` field — both must be updated to use `SubdomainPrefix` and `Domain`:
1. `handleInstallPreview` (~line 455): `&previewData{..., Subdomain: subdomain, ...}`
2. The stale-detection preview path (~line 670): same pattern

**CSS additions to `internal/server/static/style.css`:**
- `.subdomain-field` — flex container with shared border and focus ring
- `.subdomain-prefix-input` — borderless input inside the field
- `.subdomain-domain-suffix` — read-only suffix label inside the field

Copy from `~/bases/design-system/install.html` `<style>` block (`.subdomain-field` section).

**Files:**
- `internal/server/server.go` — update `previewData` struct; update both `previewData` construction sites; update `handleInstallRun` (HTMX and no-JS paths) to append domain
- `internal/server/templates/install-preview.html` — replace plain subdomain `<input>` with split field
- `internal/server/static/style.css` — add `.subdomain-field` and related rules

---

## Change 3: Progress screen — all steps upfront, no spinner jank

**Problem 1 — Spinner jank:** `hx-swap="outerHTML"` on the progress wrapper replaces the entire div on every poll, destroying and recreating the spinner element and resetting its CSS animation.

**Fix:** The inner log div carries the polling attributes and uses `hx-select` to extract only itself from the response, so the outer wrapper and spinner are never touched:

```
install-progress  (static wrapper — no hx-* attributes)
  install-progress-header  (static — contains spinner)
  install-log  (id="install-log-{id}", polls with hx-select="#install-log-{id}", hx-swap="outerHTML")
```

The log div polls `hx-get="/install/progress/{id}"` every second, using `hx-select="#install-log-{id}"` and `hx-swap="outerHTML"` to replace only itself. `handleInstallProgress` continues returning the full `install-progress` partial — no new response shape needed.

When the install completes:
- **Success:** `HX-Redirect: /services` — HTMX follows the redirect, ignoring `hx-select`. Unchanged.
- **Error:** `HX-Retarget: #install-region` + `HX-Reswap: innerHTML` — HTMX replaces the install region with the error partial, ignoring `hx-select`.

**Problem 2 — Steps appear one by one:** All steps should be visible from the start, with correct states throughout.

**Fix:** `installProgress` is pre-populated with all known install steps as `log-line--pending` when the install starts (in `doInstall`, before launching `install.Run`). The progress callback advances through the pre-populated list in order:
1. Mark `Lines[currentStep]` as `log-line--done` (prefix `✓`)
2. Increment `currentStep`
3. If a next step exists, mark it `log-line--active` (prefix `›`)

`installProgress` gains a `currentStep int` field. The step text is taken from the pre-defined list (matching the messages `install.Run` currently emits). The full step list is extracted from `internal/install/install.go` progress callback call sites when writing the plan.

**Note on CSS:** `.log-line--done`, `.log-line--active`, `.log-line--pending`, and `.log-prefix` already exist in `internal/server/static/style.css`. No CSS changes needed for this section.

**Data model change:** `progressData` adds `Done bool` so the template can hide the spinner once the install finishes (before the redirect fires).

**Files:**
- `internal/server/server.go` — `installProgress`: add `currentStep int`; `doInstall`: pre-populate steps as pending, advance index in callback; `handleInstallProgress`: pass `Done` in `progressData`; on error set `HX-Retarget`/`HX-Reswap` response headers
- `internal/server/templates/install-progress.html` — remove `hx-*` from outer div; add `hx-get`/`hx-trigger`/`hx-select`/`hx-swap` to log div; conditionally hide spinner on `Done`
