# HTMX Consistency Pass — Design Spec

## Goal

Replace ad-hoc JavaScript with HTMX patterns in settings (passkey delete, passkey rename) and service detail (start/stop), making the server templates consistent with the design system.

## Architecture

Three targeted changes:

1. **Settings passkey delete** — replace `fetch()` + manual DOM manipulation with `hx-post` + `hx-confirm` + `hx-target`. Server returns empty 200 for HTMX; redirects for no-JS.
2. **Settings passkey rename** — replace JS-injected inline input with HTMX inline-edit: clicking Rename fetches a server-rendered edit-mode partial, Save POSTs the form, Cancel fetches the original item partial. All JS for rename removed.
3. **Service start/stop** — replace full-page-reload form POSTs with `hx-post` + `hx-target="#service-controls-wrap"`, returning a server-rendered controls partial. Full-page redirect preserved for no-JS.

## Tech Stack

Go, HTMX, `html/template`

---

## File Map

**Modified:**
- `internal/server/templates/passkey-item.html` — add HTMX attributes to Rename and Remove buttons
- `internal/server/templates/settings.html` — remove `removePasskey()`, `renamePasskey()`, and their event delegation entries
- `internal/server/templates/service-detail.html` — add `id="service-controls-wrap"` to outer div, add `hx-post` + `hx-target` to start/stop buttons
- `internal/server/server.go` — add two new routes, update `handleDeletePasskey` and `handleServiceStart`/`handleServiceStop`

**Created:**
- `internal/server/templates/passkey-item-edit.html` — passkey item in inline edit/rename mode
- `internal/server/templates/service-controls.html` — service controls partial (start/stop buttons + destroy trigger)

---

## Section 1: Settings passkey delete

### Current behaviour
`removePasskey()` in `settings.html` intercepts the remove button click via event delegation, calls `fetch('/settings/passkeys/{id}/delete', {method: 'POST'})`, fades the item out, and calls `item.remove()` manually.

### New behaviour
Remove `removePasskey()` and its `js-remove-btn` delegation entry entirely. The button in `passkey-item.html` gets native HTMX attributes:

```html
<button class="passkey-action-btn passkey-action-btn--danger"
        type="submit"
        hx-post="/settings/passkeys/{{ .IDStr }}/delete"
        hx-confirm="Remove this passkey?"
        hx-target="closest .passkey-item"
        hx-swap="outerHTML swap:200ms">Remove</button>
```

The existing `<form action="/settings/passkeys/{{ .IDStr }}/delete" method="POST" style="display:contents">` stays as the no-JS fallback.

`handleDeletePasskey` checks `HX-Request: true` and returns `204 No Content` (HTMX removes the element on empty `outerHTML` swap). Otherwise redirects to `/settings` as before.

The `hx-confirm` uses the browser's native `window.confirm()` dialog — no custom JS needed.

---

## Section 2: Settings passkey rename

### Current behaviour
`renamePasskey()` in `settings.html` injects an `<input>` element in place of the name text, swaps the action buttons to Save/Cancel, and calls `htmx.ajax()` on save. All logic is JavaScript.

### New behaviour
Remove `renamePasskey()` and its `js-rename-btn` delegation entry. The rename button in `passkey-item.html` becomes an HTMX trigger:

```html
<button class="passkey-action-btn js-rename-btn" type="button"
        hx-get="/settings/passkeys/{{ .IDStr }}/edit"
        hx-target="closest .passkey-item"
        hx-swap="outerHTML">Rename</button>
```

Two new server endpoints:

**`GET /settings/passkeys/{credid}/edit`** — returns `passkey-item-edit` partial (the item in edit mode):

```html
{{ define "passkey-item-edit" }}
<div class="passkey-item" data-credid="{{ .IDStr }}">
  <svg class="passkey-icon" .../>
  <div class="passkey-info">
    <p class="passkey-name">
      <form action="/settings/passkeys/{{ .IDStr }}/rename" method="POST" style="display:contents"
            hx-post="/settings/passkeys/{{ .IDStr }}/rename"
            hx-target="closest .passkey-item"
            hx-swap="outerHTML">
        <input class="passkey-rename-input" type="text" name="name" value="{{ .Name }}" autofocus>
        <button class="passkey-action-btn" type="submit">Save</button>
      </form>
    </p>
  </div>
  <div class="passkey-actions">
    <a class="passkey-action-btn" href="/settings"
       hx-get="/settings/passkeys/{{ .IDStr }}"
       hx-target="closest .passkey-item"
       hx-swap="outerHTML">Cancel</a>
  </div>
</div>
{{ end }}
```

**`GET /settings/passkeys/{credid}`** — returns the `passkey-item` partial for the given credential (used by Cancel to restore the item). Requires the session user to own the credential.

The existing `POST /settings/passkeys/{credid}/rename` handler already checks `HX-Request` and returns the `passkey-item` partial — no change needed there.

No-JS fallback for Cancel: the `href="/settings"` link navigates to the full settings page.
No-JS fallback for Save: the `<form action=... method="POST">` submits normally and redirects to `/settings`.
No-JS fallback for Rename: clicking the button does nothing (same as current behaviour — rename is already JS-only today).

---

## Section 3: Service start/stop

### Current behaviour
Start and stop are plain `<form method="post" action="/services/{name}/start|stop">` — full page reload on submit.

### New behaviour
The outer `.service-controls-wrap` div gains an `id`:

```html
<div class="service-controls-wrap" id="service-controls-wrap">
```

Start/stop buttons get `hx-post` and `hx-target`:

```html
<form action="/services/{{ .Name }}/stop" method="post">
  <button class="btn btn--secondary btn--sm" type="submit"
          hx-post="/services/{{ .Name }}/stop"
          hx-target="#service-controls-wrap"
          hx-swap="outerHTML">Stop service</button>
</form>
```

`handleServiceStart` and `handleServiceStop` check `HX-Request: true`. If set, they re-query the service status from the DB after the lifecycle operation and render the `service-controls` partial. Otherwise they redirect to `/services/{name}` as before.

New partial template `service-controls.html`:

```html
{{ define "service-controls" }}
<div class="service-controls-wrap" id="service-controls-wrap">
  <div class="service-controls" id="service-controls">
    {{ if eq .Status "running" }}
    <form action="/services/{{ .Name }}/stop" method="post">
      <button class="btn btn--secondary btn--sm" type="submit"
              hx-post="/services/{{ .Name }}/stop"
              hx-target="#service-controls-wrap"
              hx-swap="outerHTML">Stop service</button>
    </form>
    {{ else if eq .Status "stopped" }}
    <form action="/services/{{ .Name }}/start" method="post">
      <button class="btn btn--primary btn--sm" type="submit"
              hx-post="/services/{{ .Name }}/start"
              hx-target="#service-controls-wrap"
              hx-swap="outerHTML">Start service</button>
    </form>
    {{ end }}
    <a href="/services/{{ .Name }}/destroy/confirm" class="btn btn--danger btn--sm">Destroy&hellip;</a>
  </div>
  <div class="destroy-confirm" id="destroy-confirm">
    <span class="destroy-confirm-msg">Permanently destroy <strong>{{ .Name }}</strong>?</span>
    <form action="/services/{{ .Name }}/destroy" method="post">
      <button class="btn btn--danger btn--sm">Destroy</button>
    </form>
    <button class="btn btn--ghost btn--sm" id="destroy-cancel">Cancel</button>
  </div>
</div>
{{ end }}
```

The `service-detail.html` template uses `{{ template "service-controls" . }}` in place of the inlined controls block.

The data struct passed to both the full page and the partial needs: `Name string`, `Status string`. These are already present on the existing `serviceDetailData` struct.

---

## Testing

Each changed handler needs a test covering both the HTMX path (with `HX-Request: true` header) and the no-JS path (without header):

- `handleDeletePasskey`: HTMX → 204, no-JS → 303 redirect
- `handleGetPasskeyEdit`: returns `passkey-item-edit` partial HTML
- `handleGetPasskeyItem`: returns `passkey-item` partial HTML
- `handleServiceStart` / `handleServiceStop`: HTMX → 200 with `service-controls` partial, no-JS → 303 redirect

Existing tests must continue to pass.
