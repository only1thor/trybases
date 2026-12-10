# Service Upgrades Design

## Problem

bases has no upgrade path. When a service releases a new version — a new commit or tag in the Basefile git repo — there is no way to detect it or apply it. Operators must manually reinstall to get updates.

## Background: How Services Are Installed

The `image:` field in a Basefile is a base Linux container (e.g. `ubuntu:22.04`), not a pre-built application image. The `install` task does the actual software installation inside that container. This means an upgrade is not a simple image swap — it requires re-running `install` inside a fresh container.

Because all persistent data lives in bind-mounted directories outside the container (`/var/lib/bases/<service>/`), destroying and recreating the container is safe. Data is never inside the container.

## Design

### Version tracking

At install time, bases stores two version identifiers alongside the service record:

- **`source_commit`** (`TEXT`) — the git commit hash of the Basefile repo at install time. If the repo uses tags, the tag name is stored instead.
- **`source_version`** (`TEXT`) — the `version:` field from the Basefile. This is a fallback for repos that do not use git tags or maintain meaningful commit history.

The git commit hash is the primary source of truth. `source_version` is used when a meaningful git version identifier is not available.

### Update detection

A background goroutine in the server polls each installed service's git repo every **6 hours**. For each service installed from a git source:

1. Run `git fetch --tags origin` on the locally cloned repo (already on disk from install).
2. List remote tags and compare the latest tag against `source_commit`.
3. If a newer tag exists, set `update_available = true` on the service record.
4. If the repo has no tags, compare the `version:` field from the fetched Basefile against `source_version` as a fallback.

Polling runs entirely in the background. No network call is made on page load — the UI reads `update_available` from the database.

### Upgrade execution flow

The upgrade is a clean re-install with existing data preserved. When the user triggers an upgrade:

1. Stop the running container.
2. Destroy the container (ephemeral; data directories are unaffected).
3. Fetch the new tag and check it out: `git fetch --depth 1 origin tag <new-tag>` then `git checkout <new-tag>`. This is consistent with how the initial clone works (shallow clone, detached HEAD at a tag).
4. Parse the new Basefile.
5. Apply Basefile changes:
   - Create any new data directories declared in `setup.data`.
   - Update env vars.
   - Re-register OIDC client if `setup.auth` changed.
6. Recreate the container using the (possibly updated) `image:`.
7. Re-run the `install` task.
8. Re-run the `start` task.
9. Store the new `source_commit` and `source_version` in the database. Clear `update_available`.

**Error handling:** if any step fails, the service is left in a stopped state and the error is surfaced in the UI. There is no automatic rollback. The operator can retry or investigate.

**Skipped versions:** because `install` is re-run from scratch on a fresh container, the upgrade is always from zero — there is no version-to-version migration path. Services are expected to handle any internal data migrations on startup.

### Basefile format changes

None. The `version:` field already exists and is used as a fallback. No new fields are required.

### Database changes

Add to the `services` table (new migration):

```sql
ALTER TABLE services ADD COLUMN source_commit    TEXT NOT NULL DEFAULT '';
ALTER TABLE services ADD COLUMN source_version   TEXT NOT NULL DEFAULT '';
ALTER TABLE services ADD COLUMN update_available INTEGER NOT NULL DEFAULT 0;
```

### UI changes

The following UI elements are required. Visual design is deferred to the design system.

- **Service row** (`internal/server/templates/service-row.html`): show an "update available" indicator when `update_available = true`. Show an "Upgrade" button alongside the existing Stop/Start/Destroy buttons. The button triggers `POST /services/{name}/upgrade`.
- **During upgrade**: the service status cycles through existing states (`stopping` → `stopped` → `starting` → `running`). No new status states are needed.

## Files Affected

| File | Change |
|------|--------|
| `internal/db/db.go` | Add migration: `source_commit`, `source_version`, `update_available` columns on `services` |
| `internal/install/install.go` | Store `source_commit` and `source_version` after successful install; add `Upgrade()` function reusing install logic |
| `internal/server/server.go` | Add `POST /services/{name}/upgrade` handler; add background polling goroutine (6-hour interval); surface `update_available` to service list and detail templates |
| `internal/server/templates/service-row.html` | Add update available indicator and Upgrade button to existing service row template |
