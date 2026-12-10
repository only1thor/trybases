# Design System Integration Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Integrate the `hosty-design` design system into `bases` — replacing the minimal CSS with `bases.css`, self-hosting fonts, adding dark mode via `theme.js`, and establishing a sync script + workflow to keep the two repositories in sync.

**Architecture:** A shell script (`scripts/sync-design.sh`) copies `bases.css`, `theme.js`, `no-flash.js`, and font files verbatim from `hosty-design` into `bases/internal/server/static/`. The Go server reads `no-flash.js` from the embedded static FS at startup and passes it to all page templates as `template.JS`. `base.html` is updated to use design system layout classes and inline the no-flash script. Template ports (each page) are separate plans — this plan covers infrastructure and the base layout only.

**Tech Stack:** Go `html/template`, `//go:embed`, `template.JS`, Bash, HTMX (unchanged)

---

## Prerequisite: hosty-design changes

Before Task 1 can run, two things must be true in `~/source/hosty-design`:

1. `fonts/` directory exists with `.woff2` files for Fraunces, DM Sans, DM Mono, Outfit
2. `bases.css` uses `@font-face` rules pointing at `fonts/*.woff2` — no Google Fonts `@import`
3. `no-flash.js` exists as a standalone file (the inline no-flash snippet only, no wrapping)
4. `theme.js` respects `prefers-color-scheme` as default (tracked done in `hosty-design/TODO.md`)

Verify these before proceeding. If they are not in place, do the `hosty-design` work first and commit it there.

---

## File Map

| File | Action | Purpose |
|------|--------|---------|
| `scripts/sync-design.sh` | Create | Copies design assets from `hosty-design` into `bases/internal/server/static/` |
| `internal/server/static/style.css` | Replace (via sync) | `bases.css` from `hosty-design` |
| `internal/server/static/theme.js` | Create (via sync) | Theme toggle JS from `hosty-design` |
| `internal/server/static/no-flash.js` | Create (via sync) | No-flash inline script from `hosty-design` |
| `internal/server/static/fonts/` | Create (via sync) | Self-hosted font files |
| `internal/server/static/DESIGN_VERSION` | Create (via sync) | Informational: git SHA of synced `hosty-design` commit |
| `internal/server/server.go` | Modify | Add `noFlashScript template.JS` field, `basePage` struct, update render calls |
| `internal/server/templates/base.html` | Modify | Design system layout classes, inline no-flash script, `theme.js` |
| `CLAUDE.md` | Modify | Add prototype-first and no-JS standing rules |

---

## Task 1: Write the sync script

**Files:**
- Create: `scripts/sync-design.sh`

- [ ] **Step 1: Create the script**

```bash
#!/usr/bin/env bash
# sync-design.sh — copies design system assets from hosty-design into bases.
# Usage:
#   sync-design.sh          sync assets
#   sync-design.sh --check  verify no drift (exits non-zero if files differ)
#
# Source directory defaults to ~/source/hosty-design.
# Override with: BASES_DESIGN_DIR=/path/to/hosty-design sync-design.sh

set -euo pipefail

DESIGN_DIR="${BASES_DESIGN_DIR:-$HOME/source/hosty-design}"
STATIC_DIR="$(cd "$(dirname "$0")/.." && pwd)/internal/server/static"
CHECK=false

if [[ "${1:-}" == "--check" ]]; then
  CHECK=true
fi

if [[ ! -d "$DESIGN_DIR" ]]; then
  echo "Error: design system directory not found: $DESIGN_DIR" >&2
  echo "Set BASES_DESIGN_DIR to point to your hosty-design checkout." >&2
  exit 1
fi

# Files to sync (source path relative to DESIGN_DIR → dest path relative to STATIC_DIR)
declare -A FILES=(
  ["bases.css"]="style.css"
  ["theme.js"]="theme.js"
  ["no-flash.js"]="no-flash.js"
)

fail=false

sync_file() {
  local src="$DESIGN_DIR/$1"
  local dst="$STATIC_DIR/$2"
  if [[ ! -f "$src" ]]; then
    echo "Error: source file not found: $src" >&2
    exit 1
  fi
  if "$CHECK"; then
    if ! cmp -s "$src" "$dst" 2>/dev/null; then
      echo "DRIFT: $2 differs from source $1"
      fail=true
    fi
  else
    cp "$src" "$dst"
    echo "Synced: $1 -> internal/server/static/$2"
  fi
}

sync_fonts() {
  local src_dir="$DESIGN_DIR/fonts"
  local dst_dir="$STATIC_DIR/fonts"
  if [[ ! -d "$src_dir" ]]; then
    echo "Error: fonts directory not found: $src_dir" >&2
    exit 1
  fi
  if "$CHECK"; then
    # Check every source font exists and matches
    while IFS= read -r -d '' src_file; do
      rel="${src_file#$src_dir/}"
      dst_file="$dst_dir/$rel"
      if [[ ! -f "$dst_file" ]]; then
        echo "DRIFT: fonts/$rel missing from static/fonts/"
        fail=true
      elif ! cmp -s "$src_file" "$dst_file"; then
        echo "DRIFT: fonts/$rel differs from source"
        fail=true
      fi
    done < <(find "$src_dir" -type f -print0)
    # Check no extra fonts in dst
    if [[ -d "$dst_dir" ]]; then
      while IFS= read -r -d '' dst_file; do
        rel="${dst_file#$dst_dir/}"
        src_file="$src_dir/$rel"
        if [[ ! -f "$src_file" ]]; then
          echo "DRIFT: fonts/$rel exists in static/fonts/ but not in source"
          fail=true
        fi
      done < <(find "$dst_dir" -type f -print0)
    fi
  else
    rm -rf "$dst_dir"
    mkdir -p "$dst_dir"
    cp -r "$src_dir/." "$dst_dir/"
    echo "Synced: fonts/ -> internal/server/static/fonts/"
  fi
}

sync_version() {
  local sha
  sha=$(git -C "$DESIGN_DIR" rev-parse HEAD 2>/dev/null || echo "unknown")
  if "$CHECK"; then
    local recorded
    recorded=$(cat "$STATIC_DIR/DESIGN_VERSION" 2>/dev/null || echo "")
    if [[ "$sha" != "$recorded" ]]; then
      echo "INFO: DESIGN_VERSION ($recorded) does not match hosty-design HEAD ($sha) — run sync-design.sh to update"
    fi
  else
    echo "$sha" > "$STATIC_DIR/DESIGN_VERSION"
    echo "Synced: DESIGN_VERSION -> $sha"
  fi
}

# Run syncs
for src in "${!FILES[@]}"; do
  sync_file "$src" "${FILES[$src]}"
done
sync_fonts
sync_version

if "$CHECK" && "$fail"; then
  echo ""
  echo "Drift detected. Run scripts/sync-design.sh to fix."
  exit 1
fi

if ! "$CHECK"; then
  echo ""
  echo "Done. Run 'go build ./...' to pick up the updated embedded assets."
fi
```

Save to `scripts/sync-design.sh`.

- [ ] **Step 2: Make it executable**

```bash
chmod +x scripts/sync-design.sh
```

- [ ] **Step 3: Run it and verify**

```bash
BASES_DESIGN_DIR=~/source/hosty-design bash scripts/sync-design.sh
```

Expected output: lines for each synced file plus font directory and DESIGN_VERSION. Verify the files exist:

```bash
ls internal/server/static/
ls internal/server/static/fonts/
cat internal/server/static/DESIGN_VERSION
head -5 internal/server/static/style.css   # should start with /* bases.css or similar
head -3 internal/server/static/no-flash.js # should be the no-flash snippet
```

- [ ] **Step 4: Run --check to verify it passes on a clean sync**

```bash
BASES_DESIGN_DIR=~/source/hosty-design bash scripts/sync-design.sh --check
```

Expected: exits 0 with no DRIFT lines.

- [ ] **Step 5: Commit synced assets and script**

```bash
git add scripts/sync-design.sh internal/server/static/
git commit -m "feat: add sync-design script and initial design system assets"
```

---

## Task 2: Add `basePage` and `noFlashScript` to the server

The Go server embeds `internal/server/static/` at compile time. `no-flash.js` is now in that directory and available via `staticFS`. Every page that uses `base.html` needs a `NoFlashScript template.JS` value in its template data.

**Files:**
- Modify: `internal/server/server.go`
- Test: `internal/server/server_test.go`

- [ ] **Step 1: Write the failing test**

Add to `internal/server/server_test.go`:

```go
// T-DS-01: base.html contains an inline <script> tag with the no-flash snippet.
func TestBaseHTML_ContainsNoFlashScript(t *testing.T) {
    t.Parallel()
    rr := get(t, newTestServer(t), "/")
    body := rr.Body.String()
    // no-flash.js content is inlined between <script> tags before the stylesheet
    scriptIdx := strings.Index(body, "<script>")
    styleIdx := strings.Index(body, "<link rel=\"stylesheet\"")
    if scriptIdx == -1 {
        t.Fatal("expected inline <script> in <head>; none found")
    }
    if styleIdx != -1 && scriptIdx > styleIdx {
        t.Error("no-flash <script> must appear before <link rel=\"stylesheet\"> in <head>")
    }
}
```

- [ ] **Step 2: Run test to confirm it fails**

Run inside the `bases-dev` VM (see CLAUDE.md — build and test inside the VM, not on the host):

```bash
ssh bases-dev "cd /home/bases/src && go test ./internal/server/ -run TestBaseHTML_ContainsNoFlashScript -v"
```

Expected: FAIL — `expected inline <script> in <head>; none found`

- [ ] **Step 3: Add `basePage` struct and `noFlashScript` field**

In `internal/server/server.go`, add `basePage` and update the `Server` struct and `New()`:

```go
// basePage is embedded in every page data struct to provide fields
// shared across all pages that use base.html.
type basePage struct {
    NoFlashScript template.JS
}

type Server struct {
    // ... existing fields unchanged ...
    noFlashScript template.JS
}
```

In `New()`, before `s := &Server{...}`, load the script:

```go
noFlashRaw, err := staticFS.ReadFile("static/no-flash.js")
if err != nil {
    // Graceful degradation: server starts without the no-flash optimisation.
    // This happens when sync-design.sh has not been run. Run it and rebuild.
    log.Printf("warning: no-flash.js not found in static assets; dark mode may flash on load")
    noFlashRaw = []byte{}
}
```

Add `noFlashScript: template.JS(noFlashRaw)` to the `&Server{...}` literal.

Add a helper method:

```go
func (s *Server) basePage() basePage {
    return basePage{NoFlashScript: s.noFlashScript}
}
```

- [ ] **Step 4: Embed `basePage` in page data structs and update render calls**

Update each struct that is passed to `ExecuteTemplate(w, "base.html", ...)`:

```go
type servicesData struct {
    basePage
    Services []serviceRow
}

type usersData struct {
    basePage
    Users []userRow
}
```

Update every `ExecuteTemplate(w, "base.html", ...)` call:

```go
// index (server.go ~line 205) — was: nil
s.pages["index"].ExecuteTemplate(w, "base.html", s.basePage())

// services (server.go ~line 235)
s.pages["services"].ExecuteTemplate(w, "base.html", servicesData{basePage: s.basePage(), Services: services})

// install (server.go ~line 242) — was: nil
s.pages["install"].ExecuteTemplate(w, "base.html", s.basePage())

// users (server.go ~line 492)
s.pages["users"].ExecuteTemplate(w, "base.html", usersData{basePage: s.basePage(), Users: rows})
```

Note: `setup`, `setup-complete`, and `setup-error` use `parseStandalone` and `Execute` (not `ExecuteTemplate("base.html", ...)`). They are standalone pages that do not use `base.html`. Do not modify their render calls.

- [ ] **Step 5: Run the failing test again — it should now pass**

```bash
ssh bases-dev "cd /home/bases/src && go test ./internal/server/ -run TestBaseHTML_ContainsNoFlashScript -v"
```

Expected: PASS

- [ ] **Step 6: Run the full test suite**

```bash
ssh bases-dev "cd /home/bases/src && go test ./... && golangci-lint run ./..."
```

Expected: all pass, no lint errors.

- [ ] **Step 7: Commit**

```bash
git add internal/server/server.go internal/server/server_test.go
git commit -m "feat: add basePage/NoFlashScript to server template data"
```

---

## Task 3: Update `base.html`

**Files:**
- Modify: `internal/server/templates/base.html`
- Test: `internal/server/server_test.go`

- [ ] **Step 1: Write failing tests**

Add to `internal/server/server_test.go`:

```go
// T-DS-02: base.html loads theme.js as a deferred script.
func TestBaseHTML_LoadsThemeJS(t *testing.T) {
    t.Parallel()
    rr := get(t, newTestServer(t), "/")
    if !strings.Contains(rr.Body.String(), `src="/static/theme.js"`) {
        t.Error("expected <script src=\"/static/theme.js\"> in base.html")
    }
}

// T-DS-03: base.html uses site-header class on <header>.
func TestBaseHTML_UsesSiteHeaderClass(t *testing.T) {
    t.Parallel()
    rr := get(t, newTestServer(t), "/")
    if !strings.Contains(rr.Body.String(), `class="site-header"`) {
        t.Error("expected class=\"site-header\" on <header> element")
    }
}
```

- [ ] **Step 2: Run tests to confirm they fail**

```bash
ssh bases-dev "cd /home/bases/src && go test ./internal/server/ -run 'TestBaseHTML_LoadsThemeJS|TestBaseHTML_UsesSiteHeaderClass' -v"
```

Expected: FAIL

- [ ] **Step 3: Rewrite `base.html`**

Replace the entire contents of `internal/server/templates/base.html`:

```html
<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>bases</title>
  <script>{{ .NoFlashScript }}</script>
  <link rel="stylesheet" href="/static/style.css">
  <script src="/static/theme.js" defer></script>
  <script src="/static/htmx.min.js" defer></script>
</head>
<body>
  <header class="site-header">
    <div class="container">
      <a href="/" class="brand">bases</a>
      <nav class="site-nav">
        <a href="/services">Services</a>
        <a href="/install">Install</a>
        <a href="/users">Users</a>
      </nav>
    </div>
  </header>
  <main class="site-main">
    <div class="container">
      {{ template "content" . }}
    </div>
  </main>
</body>
</html>
```

- [ ] **Step 4: Run failing tests to confirm they pass**

```bash
ssh bases-dev "cd /home/bases/src && go test ./internal/server/ -run 'TestBaseHTML_LoadsThemeJS|TestBaseHTML_UsesSiteHeaderClass|TestBaseHTML_ContainsNoFlashScript' -v"
```

Expected: all PASS

- [ ] **Step 5: Run full test suite**

```bash
ssh bases-dev "cd /home/bases/src && go test ./... && golangci-lint run ./..."
```

Expected: all pass.

- [ ] **Step 6: Smoke-test visually**

Build and run `bases` inside the VM, open `https://bases.fismen.no` in a browser. Verify:
- Page renders with the design system typography and colours
- Header shows `.site-header` layout with brand and nav
- Dark mode follows OS preference (toggle OS dark mode, reload — page should switch)

- [ ] **Step 7: Commit**

```bash
git add internal/server/templates/base.html internal/server/server_test.go
git commit -m "feat: update base.html to use design system layout and no-flash script"
```

---

## Task 4: No-JS form audit

Read every template file and note any form that uses `hx-post` or `hx-get` without a corresponding `action` and `method` attribute. For each such form, determine whether a server-side route already exists that could handle a full-page POST/GET fallback.

**Files:**
- Read: all files in `internal/server/templates/`

- [ ] **Step 1: Audit every template for HTMX-only forms**

```bash
grep -rn "hx-post\|hx-get" internal/server/templates/
```

For each match, check whether the same element (or its parent `<form>`) has `action=` and `method=`.

- [ ] **Step 2: For each form with an existing route — add fallback attributes**

If a form POSTs to an endpoint that already handles a full-page response (not just an HTMX partial), add `action="/path"` and `method="POST"` to the form. Make the change directly.

- [ ] **Step 3: For each form that would need a new route — file a PM task**

For forms where no no-JS fallback exists without new server code, create a brief description of what's needed. File this through the PM agent (or note it in a planning document) so it enters the task queue. Do not implement the routes as part of this plan.

- [ ] **Step 4: Run full test suite**

```bash
ssh bases-dev "cd /home/bases/src && go test ./... && golangci-lint run ./..."
```

- [ ] **Step 5: Commit any form changes made in Step 2**

If Step 2 produced no changes (all forms already have fallbacks, or none have existing routes), skip this step. Otherwise:

```bash
git add internal/server/templates/
git commit -m "fix: add no-JS form fallbacks where server routes exist"
```

---

## Task 5: Add workflow rules to `CLAUDE.md`

**Files:**
- Modify: `CLAUDE.md`

- [ ] **Step 1: Add the two standing rules to `CLAUDE.md`**

Add a new section after the existing Development Rules:

```markdown
## UI Development Rules

1. **Prototype first.** Any new UI feature requires a prototype in `hosty-design` before templates are written in `bases`. No exceptions.
2. **No-JS requirement.** The site must work without JavaScript. HTMX is a progressive enhancement layer — it enhances interactions but does not replace them. Every new form must include `action` and `method` attributes. Every interactive element must have a functional no-JS fallback.
```

- [ ] **Step 2: Commit**

```bash
git add CLAUDE.md
git commit -m "docs: add UI prototype-first and no-JS rules to CLAUDE.md"
```

---

## Verification

After all tasks are complete:

```bash
ssh bases-dev "cd /home/bases/src && go build ./... && go test ./... && golangci-lint run ./..."
```

And verify end-to-end:
- `https://bases.fismen.no` loads with design system styles
- Dark mode auto-detects OS preference with no flash
- Page is readable and functional with JavaScript disabled in the browser
