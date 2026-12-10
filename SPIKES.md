# Spike results

All runs: unkernel release v0.3.0-261208-e33fa0c (Linux 7.3.8, ABI 6), Alpine
3.24.4 image, booted headless in Node 24 via `spikes/run-guest.sh` (1 CPU,
2 GiB, `--no-net`). Raw output in `spikes/out/`. Dates: 2026-12-09/10.

| # | Question | Result |
|---|---|---|
| 0 | Does the kernel give us what an Incus-shaped runtime needs? | **Yes.** netns, bridge+veth, overlay, bubblewrap, user ns, cgroup2, crun, iptables MASQUERADE all work. Native nft `masquerade` expression is missing (use iptables-nft). Overlay upperdir cannot sit on the overlay root: use tmpfs/ext4. |
| 1 | Does real bases run in the guest and install a service from a Basefile? | **Yes.** `bases serve` (runtime: guest) up in ~1 s; marki installed via the unmodified 14-step pipeline in ~2 s; served at `/s/marki/` with rewritten links and assets; stop/start via CLI works. |
| 2 | Passkeys through the SW proxy, three engines | **Chromium: yes** (headless, CDP virtual authenticator): invite -> register -> sign in -> dashboard, `demo/web/test/passkey.mjs`. Firefox, Safari and real authenticators: manual (see demo/README.md). |
| 3 | Two services on :3000 at distinct IPs | **Yes** (spike 0 and `guestrt` integration test). |
| 4 | Wisp + real network installs | Deferred by decision: offline-first image with an in-machine mirror. |
| 5 | SW relay, second tab, COOP/COEP | **Yes** (headless Chromium, `demo/web/test/e2e.mjs`, 9/9): cross-origin isolated page boots to bases ready in ~4.8 s; bases UI, marki in iframe and second tab, assets, asleep page when the shell tab is closed. WebSocket apps not tested yet. |

Boot to shell: ~0.1 s kernel time, ~0.4 s wall in Node.

## Findings that changed code

- **Install blocked on foreground start tasks** (pre-existing bases bug):
  install step 13 ran the start task with a plain `Exec`, unlike
  `lifecycle.Start`'s nohup launcher. bases' own example Basefile
  (`start: marki ...`) would hang the install on real Incus too. Fixed by
  sharing `lifecycle.LaunchStartTask`.
- **Exec raced into the host root right after Start** (our runtime): the
  container's first process runs setup in the host root before `chroot`.
  `Start` now waits until `/proc/<pid>/cmdline` is the container init.
- marki (and similar apps) have no base-path option and use root-relative
  URLs, including CSS `url('/static/...')` in inline styles: the router
  rewrites HTML attributes and CSS `url()`; JS-built URLs are not covered.

## Known gaps

- `golangci-lint` was not fetched; `go vet` + `go test` only. Upstream files
  already have gofmt drift under Go 1.27; left untouched.
- Guest-side TLS for OIDC discovery (the `/etc/hosts` + local CA trick) not
  yet tried; needed before the SSO second act.
- `bases install` CLI prompt reads stdin; the web UI install path is what
  the demo uses and has not been driven yet.

## Browser-side findings (spike 5 / 2)

- **Cookies cannot pass through a Service Worker.** Browsers ignore
  `Set-Cookie` on responses a worker builds and hide `Cookie` from it (the
  unkernel page drops them too). The shell keeps a cookie jar and the guest
  router speaks `X-Bases-Cookie` / `X-Bases-Set-Cookie` in relay mode. Side
  effect: cookies never reach `document.cookie` (HttpOnly semantics hold).
- **bases calls its own issuer from the server side** (token, userinfo).
  In the guest the public URL is the browser origin, so those calls failed
  and sign-in looped back to /login. `OIDCConfig.BackchannelURL` sends them
  to bases' own listener. Services doing OIDC discovery will hit the same
  wall: that is the guest-side TLS/hosts spike, still open.
- RP ID is the page's hostname: use `http://localhost:<port>`, not
  `127.0.0.1` (WebAuthn rejects IP addresses as RP IDs).
