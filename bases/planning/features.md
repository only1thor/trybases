# Features

> Managed by the PM agent. Do not edit directly.

## Open

### F-027 — WebAuthn browser UI

**Status:** Open
**Spec ref:** §9.7 (Auth UI)

**What it is.**
Add HTML+JavaScript pages to `internal/authui` so that `GET /login` and `GET /register` serve usable WebAuthn ceremony pages instead of raw JSON. POST /register becomes standalone (no OIDC flow during registration) and redirects to `https://<domain>/auth/login` after success.

**Scope.**

- `GET /login` renders `login.html` (Go template) with embedded WebAuthn options JSON; JS drives the assertion ceremony and POSTs the result.
- `GET /register` renders `register.html` (Go template) with embedded WebAuthn options JSON; JS drives credential creation and POSTs the result.
- `POST /register` removes the `authRequestID` field and `CompleteLogin` call; redirects to `https://<domain>/auth/login`.
- Static file serving: `GET /static/style.css` returns the management server stylesheet.
- `authui.New()` gains a `domain string` parameter.
- `server.go` updated: call site passes `s.cfg.Domain`; `GET /static/` route added to authMux.

**What it is not.**
No new auth logic. No changes to POST /login or the OIDC flow. No new dependencies.

**Test definition.**

- `GET /login?id=<id>` returns `200 text/html` containing `navigator.credentials.get`.
- `GET /register?token=<valid>` returns `200 text/html` containing `navigator.credentials.create`.
- `GET /register` missing token → 400; invalid/expired token → 400.
- `POST /register` valid submission: does NOT call `CompleteLogin`; redirects to `https://bases.test/auth/login`.
- `POST /register` already-used invite token → error.
- `GET /static/style.css` returns `200 text/css`.

---

### F-015 — Backup task runner

**Status:** Open
**Spec ref:** §4 (Data directory convention — backup), §3.3 (tasks: backup:*)

**What it is.**
bases runs all `backup:*` tasks declared in a service's Basefile, in declaration order, inside the container before copying data directories.

**Scope.**

- `bases backup <name>`: run all `backup:*` tasks for the named service in declaration order.
- If no `backup:*` tasks are declared, proceed directly to data copy (F-016).
- Capture task stdout/stderr; report non-zero exit as a backup failure (abort before copy).
- Record backup attempt in the database (timestamp, success/failure).

**What it is not.**
No scheduling. No off-host storage. No data directory copy in this feature (F-016).

**Test definition.**

- A service with a `backup:db` task: task is run; stdout appears in bases output.
- A service with no backup tasks: backup proceeds without error.
- A failing backup task: bases reports failure and does not proceed to copy.

---

### F-016 — Backup data copy

**Status:** Open
**Spec ref:** §4

**What it is.**
After backup tasks complete (F-015), bases copies the declared data directories to a backup location.

**Scope.**

- Copy the contents of each declared data subdirectory under `/var/lib/bases/<name>/` to a timestamped backup destination.
- Backup destination path is configurable (added to bases config). Default: `/var/lib/bases/backups/<name>/<timestamp>/`.
- Atomic copy: write to a temp path, then rename (avoid partial backups).
- Prune old backups: keep the last N backups (configurable, default 5).

**What it is not.**
No off-host transfer. No encryption. No scheduling.

**Test definition.**

- After `bases backup <name>`, a timestamped directory exists at the backup destination with the expected contents.
- Old backups beyond the retention count are removed.

---

### F-017 — CLI help and error UX

**Status:** Open
**Spec ref:** General

**What it is.**
Polished CLI help text, consistent error formatting, and usage guidance across all bases commands.

**Scope.**

- `bases --help` and `bases <command> --help` produce clear, accurate output for all implemented commands.
- All errors include: what went wrong, which field or resource was affected (where applicable), and a suggested remedy or next step.
- Consistent exit codes: 0 for success, 1 for user error, 2 for internal/unexpected error.
- No hidden flags or undocumented behaviour in shipped commands.

**What it is not.**
No new functionality. No man page generation.

**Test definition.**

- `bases --help` exits 0 and lists all commands.
- Each command's `--help` exits 0 and describes its arguments.
- `go test ./...` passes.

---

## Closed

> Closed features have been moved to `planning/features.archive.md`.

- [f-025-embedded-auth] Embedded OIDC + WebAuthn auth — all 6 phases (A–F) complete, plus management UI auth wiring and RealCeremony (go-webauthn) delivered in the same PR. Pocket ID fully removed. PR #2 merged to main 2026-03-23.
- [f-014-oidc-registration] OIDC client registration for services — superseded by F-025 Phase F. Direct DB writes via `OIDCClientStore` replace the Pocket ID API-call model. Closed 2026-03-22.

- [f-024-setup-flow] Operator setup flow — migration 3 (`bases_config`), global gate middleware, `GET`/`POST /setup` handlers, `CreateUser` on Pocket ID client, one-time-access-token via incus exec, confirmation page. All 18 tasks complete. Bug fixed: `server.go Run()` was passing `s.mux` to `http.ListenAndServe` instead of `s`, bypassing the gate in production. Verified end-to-end on bases-dev VM at http://localhost:8090.
- [f-020-user-group-management] User and group management UI — `/users` page listing all Pocket ID users; grant/revoke bases-admins membership with session invalidation; remove user; invite flow (probes endpoint, shows link or not-supported message). All 9 tasks complete. Verified in bases-dev VM. Commit 27db4d2 on `feature/f-020-user-group-management-ui`, pending merge.
- [f-019-admin-access-control] Admin role and access control — "bases-admins" group creation at bootstrap; first-login auto-add; `IsAdmin`/`RequireAdmin` middleware; welcome page for non-admins; admin gate on 5 routes. All 12 tasks complete. Verified in bases-dev VM. Commit 93e8031 on `feature/f-019-admin-access-control`, pending merge.
- [f-018-bases-oidc-rp] bases as OIDC relying party — OIDC client self-registration, login/callback/logout flow, session DB table, `RequireSession` middleware on all management routes. All 14 tasks complete. Verified end-to-end including bootstrap, login, logout, and session redirect.
- [f-013-pocket-id-bootstrap] Pocket ID bootstrap — `internal/pocketid/` package (keys, client, bootstrap); config extended with `pocket_id` section; wired into bases startup. All 10 tasks complete. Branch `feature/f-013-pocket-id-bootstrap`, ready to merge.
- [fix-005-upsert-route] upsertRoute duplicate accumulation — replaced `/id/`-based upsert with index-scan approach; all tests pass; manual smoke test clean.
- [f-023-single-caddy] Single-Caddy consolidation — bases-dev owns TLS termination, per-service routing, and management UI route via Caddy admin API. Verified end-to-end including marki subdomain routing and stopped page.
- [fix-004-stale-source-dir] Stale source dir blocks reinstall — `os.RemoveAll(dest)` added on `checkTag` error path in `ParseFromURL`; unit test added; all gates pass; manual scenario verified.
- [f-021] Basefile authoring documentation — `docs/basefile.md`, `docs/example/Basefile`, `docs/full-example/Basefile`, `TestDocs_ExampleBasefile`, `TestDocs_FullFeaturedBasefile`; all tests pass; linter clean.
- [f-022-rebuild-script] bases-dev VM rebuild script — `scripts/rebuild-bases-dev.sh` and `scripts/README.md`; clean rebuild run verified end-to-end with no manual intervention.
- [f-020-stopped-page] Service stopped page — `AddStoppedRoute` in Caddy client; lifecycle wired; stopped services serve 503 page via Caddy. All tasks complete.
- [f-019-install-from-url] Install from git URL — `ParseFromURL`/`ParseFromURLPreview` in basefile; source routing in install; server handlers updated; UI label updated. All tasks complete.
- [fix-002-caddy-double-close] caddy.go double resp.Body.Close — drain body before fall-through; defer handles close. All tasks complete.
- [fix-001-lifecycle-state-divergence] Lifecycle state divergence — Start tolerates already-running container; Stop cross-checks Incus state; 19 lifecycle tests pass. All tasks complete.
