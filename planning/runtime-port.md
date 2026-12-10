# Spec: running bases inside unkernel (runtime port)

Status: draft, 2026-12-10. Scope: the Go side (bases fork in `bases/`). The
browser shell, Service Worker and guest image build are separate specs.

## Evidence this rests on

- Spike 0 (`spikes/out/spike0.txt`): inside unkernel's Alpine guest, netns,
  bridge+veth, overlay (upper on tmpfs/ext4, *not* on the overlay root),
  bubblewrap, user ns, cgroup2, crun and iptables MASQUERADE work. Two
  servers on :3000 in separate netns are reachable at 10.0.3.2/.3.
- Spike 1a: the unmodified arm64 bases binary starts, writes its config and
  opens SQLite, then fails at the Incus socket.
- bases' coupling: `install.IncusClient` (13), `lifecycle.IncusClient` (6),
  `healthcheck.IncusClient` (1): 16 distinct methods; Caddy: 4 methods.
- The start task is launched via `Exec` as `nohup sh -c ... &`, so a
  container must outlive any single Exec (persistent PID namespace).
- `lifecycle.Destroy` treats `incus.IsContainerNotFound` errors as success.

## Components

### 1. `internal/guestrt` — Incus-shaped runtime

Implements every method of the three `IncusClient` interfaces.

State lives under `Root` (default `/var/lib/bases/rt`):

```
rt/images/<image>/          read-only lower rootfs (Alpine minirootfs, baked in the image)
rt/c/<name>/config.json     image, env, disks, ip, created
rt/c/<name>/{upper,work}    overlay layers (must be on ext4/tmpfs)
rt/c/<name>/root            merged root while running
rt/c/<name>/pid             host PID of the container's init while running
```

- **Create**: resolve image -> `images/<dir>` via an alias table
  (`alpine*`, `ubuntu:*`, `debian:*` all map to the one baked rootfs in the
  demo, with a progress-visible note); unknown -> `*incus.ErrImageNotFound`.
  Existing name -> `*incus.ErrNameConflict`. Allocates the lowest free IP in
  10.0.3.2–254 (persisted in config.json).
- **SetEnv / GetContainerEnv / AddDisk / SetIDMap**: edit config.json
  (SetIDMap is a no-op; everything runs as root in the guest).
- **Start**: ensure `br0` (10.0.3.1/24); create netns `bases-<name>`, veth
  pair, address, default route; mount overlay at `root`; then launch the
  container init:
  `ip netns exec bases-<name> unshare --fork --pid --mount --uts --ipc --mount-proc=<root>/proc ...`
  which, in the new mount ns, bind-mounts `/dev`, mounts tmpfs on `/tmp`,
  bind-mounts each disk, sets the hostname, and `chroot`s into `root`
  running `/.bases/init` (the bases binary itself, bind-mounted read-only,
  hidden subcommand `__init`: reaps zombies, exits on SIGTERM). Records PID.
- **Exec**: `nsenter -t <pid> -m -u -i -n -p -r -w -- env -i <base env + container env> <command>`;
  returns stdout, stderr, exit code. Not running -> `*incus.ErrNotRunning`.
- **Stop**: SIGTERM the init (whole PID ns dies), wait up to 10 s (0 if
  force) then SIGKILL; unmount; delete netns. Already stopped -> nil.
- **State**: "Running" if pid file names a live process, else "Stopped".
- **GetIP / WaitForIP**: the allocated IP once running.
- **ReadFile**: read from the merged root while running, else upper then lower.
- **Destroy**: must be stopped; remove `c/<name>`. Missing ->
  error satisfying `incus.IsContainerNotFound` (an `api.StatusError` 404).

Shell-outs go through a small `Runner` interface so the logic is unit-tested
on the host with a fake; the real thing is covered by an integration test
that only runs as root in the guest (`BASES_GUESTRT_IT=1`).

### 2. `internal/pathrouter` — Caddy-shaped router

Implements the 4 Caddy methods plus `http.Handler`, listening on `:8080`.

- `/s/<name>/...` -> reverse proxy to the service target, prefix stripped,
  `X-Forwarded-Prefix: /s/<name>` set.
- Response rewriting (only for routed services): `Location` headers and
  `Set-Cookie` (`Domain` dropped, `Path` prefixed); for `text/html`,
  root-relative `href`/`src`/`action` attribute values are prefixed.
- Stopped route -> bases' own stopped page.
- Everything else -> bases (`RegisterMgmtRoute` target).

### 3. URL strategy

`install.Config` gains `ServiceURL func(name, subdomain string) string`
(default `"https://" + subdomain`, unchanged behaviour). Used for
`BASE_URL` and the OIDC redirect URI. In demo mode:
`<public_url>/s/<name>`.

### 4. Config and wiring

New optional config keys: `runtime: incus|guest` (default incus) and
`public_url` (default `https://<domain>`). `public_url` drives the issuer,
the WebAuthn origin and the management redirect URI; `domain` stays the
WebAuthn RP ID (host part only, no port). With `runtime: guest`, serve
builds guestrt + pathrouter instead of incus + caddy; the CLI
install/start/stop/destroy commands do the same.

## Non-goals here

TLS inside the guest for OIDC discovery (separate spike), the browser shell,
image building, git-URL installs in the demo (disabled later by config).

## Test plan

Tests first, per package: guestrt with a fake Runner (command sequences,
state transitions, error types); pathrouter with httptest backends
(routing, prefix strip, Location/cookie/HTML rewriting); install with the
existing fakes asserting `ServiceURL` is used. Integration: cross-compiled
`go test -c` binaries run inside the guest via `spikes/run-guest.sh`.
