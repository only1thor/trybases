# F-018 — Repository README

> Managed by the PM agent. Do not edit directly.

**Status:** Done
**Test discussion:** N/A — documentation only, no automated tests.

---

## What the README must cover

1. **What bases is** — one paragraph: self-hosted service management tool that uses Incus containers, Caddy reverse proxy, and a per-service `Basefile` to deploy and manage services under a single root domain.
2. **Prerequisites** — Go 1.24+, Incus, Caddy (on the host that terminates TLS), SQLite (runtime dependency, no setup needed), a bases YAML config file.
3. **Config file format** — show the three required YAML fields: `domain`, `db`, `listen`. Example:
   ```yaml
   domain: example.com
   db: /var/lib/bases/bases.db
   listen: :8090
   ```
4. **Building the binary** — must be done inside the bases-dev Incus VM (source is live-mounted at `/home/bases/src`):
   ```
   go build -buildvcs=false -o /usr/local/bin/bases ./cmd/bases/
   ```
5. **Running bases serve** — start the HTTP server:
   ```
   bases /etc/bases.yaml serve
   ```
6. **Basefile** — explain what it is (a YAML file in the service's source directory), list the key fields (`name`, `image`, `port`, `auth`, `data`, `env`, `tasks`), and include a minimal working example.
7. **Installing a service** — run the install command pointing at a directory that contains a Basefile:
   ```
   bases /etc/bases.yaml install /path/to/service
   ```
8. **Start / stop / destroy** — the three post-install lifecycle commands:
   ```
   bases /etc/bases.yaml start <name>
   bases /etc/bases.yaml stop <name>
   bases /etc/bases.yaml destroy <name>
   ```
   Include a brief note on what destroy does (stops and removes the container and DB record; data directories are left in place for operator cleanup).
9. **Caddy setup** — two layers:
   - Caddy on the host (servo) proxies the bases web UI domain (`bases.fismen.no`) to the bases-dev VM's IP on port 8090.
   - Caddy on bases-dev manages per-service routes (bases drives it via the admin API at `localhost:2019`); the operator does not need to edit Caddy config manually for services.

**Tone:** welcoming, to the point, emoji-moderate — one emoji per major section heading or key callout, not every line.

---

## Tasks

### T-001 — Write README.md ✓

Write `README.md` at the repository root covering all nine content areas listed above. Requirements:

- One emoji per major section heading.
- A brief (1–2 sentence) intro paragraph before the first section heading.
- Sections in this order: What is bases → Prerequisites → Config file → Building → Running bases serve → Writing a Basefile (with minimal example) → Installing a service → Start / Stop / Destroy → Caddy setup.
- The Basefile example must be realistic: use a plausible image (`ubuntu:24.04`), a plausible port (`3000`), `auth: none`, one `data` entry, and `install` + `start` tasks as inline shell commands.
- The Caddy section must make clear that the operator only needs to configure Caddy once for the bases web UI domain — per-service routing is automatic.
- Do not include: API reference, architecture diagrams, contributor guide, generated docs.

**Complete.** README.md written at repository root covering all nine content areas.

### T-002 — Verification gate ✓

Read the finished `README.md` and confirm:

- All nine content areas are present and accurate against the implementation state described in F-018's task file.
- No broken code fences or YAML syntax errors in examples.
- Emoji count is moderate (one per section heading — not zero, not excessive).
- The document renders correctly as Markdown (headings, code blocks, lists all properly delimited).

**Complete.** All nine content areas verified present. Code fences and YAML examples clean. One emoji per section heading (9 total). Markdown structure correct.
