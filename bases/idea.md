# bases — The Idea

bases is a simple-to-install self-hosting platform. The goal is to make running your own services feel approachable and coherent, without requiring deep ops knowledge.

## Core Stack

The platform is built on three foundational pieces:

- **Caddy** — reverse proxy and automatic TLS
- **Pocket ID** — authentication and identity
- **Incus** — containerization and service isolation

## What It Covers

- **Installation** — getting services up and running
- **Authentication** — integrating services with Pocket ID
- **Monitoring** — knowing when things are broken
- **Backups** — not losing your data

## Basefiles

The central idea of bases is the **basefile** — a human-readable file format (similar in spirit to Taskfiles) that describes everything bases needs to know about a service. The likely format is YAML.

A basefile can live:
- Standalone, maintained separately for any service
- In the root of a git repository, so projects can ship their own basefile

### What a basefile describes

- **Install** — how to get the service running
- **Data** — where persistent data lives on the host (exposed directory, not buried in a container)
- **Authentication** — OIDC configuration for Pocket ID integration
- **Upgrade** — how to move to a newer version
- **Backup** — what to back up and how
- **Monitoring** — how to know the service is healthy

### The installation flow

When a user installs a service from a basefile, the interaction is minimal:

1. bases reads the basefile
2. The user is prompted for a **subdomain** (e.g. `books`)
3. bases installs the service, configured as `books.yourdomain.com`
4. Caddy is configured for TLS and reverse proxying automatically
5. OIDC is registered with Pocket ID automatically
6. A host-side data directory is created for backups
7. Upgrades are available through bases

The goal: one prompt from the user, everything else handled.

### Format philosophy

Basefiles should be easy to read and write by hand. A person unfamiliar with bases should be able to open a basefile and understand what the service does and how it's configured.

## Runtime

Services run as **native Incus app containers**. The initial approach is native containers built and maintained by bases, rather than OCI/Docker images. This keeps the runtime clean and predictable.

OCI support is acknowledged as something that will likely need to come eventually — the Docker ecosystem is large, and more projects are also distributing as plain binaries, which may be an even simpler path for some services. The right answer here is not yet certain; native containers are the starting point.

## Networking

**Caddy runs on the host**, not inside a container. It is the only first-class host citizen. This simplifies the networking model considerably: Caddy can reach Incus containers directly via the bridge network without any additional abstraction.

## Authentication

**Pocket ID is a non-negotiable choice.** The code has been evaluated and it is considered the best UX for an auth engine available. OIDC is the future of authentication — support for it is increasing, and it is the target integration model for all services on the platform.

If Pocket ID ever becomes a liability (abandonment, security issues), the path is to fork and maintain it rather than replace it.

## Data & Backups

Every service managed by bases exposes its persistent data through a **standardised host-side directory**. This convention is central to how bases handles backups and restores — if the directory layout is consistent and predictable across all services, backup and restore become mechanical operations rather than per-service knowledge.

**This is identified as the biggest open risk in the design.** The convention needs to handle:
- Services with multiple data types (files, databases, config)
- Databases that cannot be safely backed up by file copy alone
- Version migrations that change data layout
- Clean behaviour on uninstall

The exact convention (naming, location, structure, backup semantics) is a core design decision that deserves dedicated thought before speccing begins.

## Scope

The full vision is large. The approach is to define and build in phases, with a tight initial scope. A reasonable first phase:

- Basefile format
- Caddy integration
- Pocket ID / OIDC integration
- Data directory convention
- Basic install and upgrade flow

Monitoring, backup automation, and the builder are later phases.

## Installation

bases is designed to run on dedicated hardware. The roadmap, roughly:

1. **Now** — install on an existing Linux system
2. **Future** — ship as a bootable ISO for clean bare-metal installs from USB
3. **Pipe dream** — purpose-built physical hardware device

## The Real Opportunity

The number of apps bases supports is a dangerous metric to optimise for. It leads to the maintenance trap and turns the project into an app store race.

The more interesting opportunity: **AI-built apps need somewhere to live.** People are increasingly building custom software with AI assistance — internal tools, personal projects, niche services. These apps have no Docker Hub image, no Helm chart, no community package. They need a home.

If the basefile format is clean enough that an AI can generate one as a natural output of building an app, then bases becomes the platform where AI-built apps are natively deployable. The basefile is the contract between "AI builds it" and "bases runs it." The ecosystem grows from the bottom up, not from bases maintaining a catalogue.

This also means the format must be:
- **Machine-generatable** — an AI can produce a valid basefile
- **Human-readable** — the person who asked the AI to build the app can read and verify it
- **Self-contained** — everything bases needs is in the file, no tribal knowledge required

## Prior Art

Platforms evaluated and why they fall short:

- **Yunohost** — closest in philosophy. Unified auth, app package format, self-hosting focused. Falls short on OIDC (uses LDAP), aging tech stack, complex package format.
- **Coolify** — most polished modern alternative. Caddy for SSL, app catalogue. Docker-native, no coherent auth story.
- **Proxmox** — excellent infrastructure tooling, not an app platform. No auth integration.
- **Unraid** — NAS-focused, Docker-based, no OIDC story.
- **Portainer / Komodo** — container management UIs, not platforms. No auth integration.
- **ZimaOS** — good consumer UX, shallow. No OIDC, no backup story.
- **Umbrel / CasaOS** — similar to ZimaOS.
- **NixOS** — the declarative system philosophy is the closest conceptually to basefiles. Evaluated seriously (one team member is a nixpkgs maintainer, conversations held with nixpkgs leadership). Not a fit: steep learning curve, and large OSS governance makes introducing something like a basefile format extremely difficult to align on.

The gap: nothing in this space does OIDC integration + clean networking + standardised backup + a human-readable, machine-generatable service descriptor. That's what bases is.

## Distribution

bases starts as a personal platform used by a small team on real systems (fismen.no, bas.es, and personal servers). Success is defined as making self-hosting work well for this group — not adoption numbers. If the approach proves out, the basefile format is the natural distribution mechanism: projects ship a basefile, bases runs it.
