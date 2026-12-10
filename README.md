# trybases

Try [bases](https://code.bas.es/bases/bases), a self-hosted platform for
running your own apps, without a server: the real bases binary runs in your
browser tab, inside [unkernel](https://github.com/pithings/unkernel) (Linux
compiled to WebAssembly).

**Live demo: https://trybases.schmuud.no**: create an account with a
passkey, install a small wiki (marki) and open it. Everything stays in your
browser; a reload keeps your server, "Reset server" wipes it. Needs a
recent Chrome, Edge, Firefox or Safari (WebAssembly JSPI).

## How it works

- `bases/` is bases with a small "guest" runtime in place of Incus and Caddy:
  containers are Linux namespaces in the guest, services are served under
  `/s/<name>/` instead of subdomains.
- `demo/` builds a disk image with bases, an Alpine container image and the
  bundled apps, and the static page that boots it; a Service Worker relays
  the tab's requests to bases in the guest.
- No network inside the demo: apps come from Basefiles bundled with it.

Build, run and test locally: [demo/README.md](demo/README.md). Background
and findings: [SPIKES.md](SPIKES.md). Third-party software and licenses:
[THIRD-PARTY.md](THIRD-PARTY.md).

Deployed to GitHub Pages by `.github/workflows/pages.yml` (build, headless
browser tests, deploy).
