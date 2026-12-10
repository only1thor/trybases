# Vendored inputs (fetched 2026-12-09, all gitignored)

The demo build needs only what `demo/fetch.sh` downloads (pinned with
sha256 in `demo/vendor.lock`, marki built from its Go module): that is what
CI uses. The rest below was fetched for the spikes and local work.

Source `env.sh` first: repo-local Go/Node/pnpm/Zig and caches (sandbox has no network by default, Nix daemon unusable).

| Path | What |
|---|---|
| `upstream/bases` | code.bas.es/bases/bases @ b3ca6bb |
| `upstream/unkernel` | github.com/pithings/unkernel, pinned to e33fa0c (= release v0.3.0-261208-e33fa0c, ABI 6); node_modules installed |
| `upstream/marki` | code.bas.es/arne/marki (example Basefile's app) |
| `vendor/unkernel-release/v0.3.0-261208-e33fa0c/` | prebuilt kernels (UP/SMP/bundle), alpine.erofs (3.24.4), debian.erofs (13.7), SDK tgz, page.json |
| `vendor/apps/` | linux/arm64 static binaries: marki, gatus, filebrowser 2.63.23, oauth2-proxy |
| `vendor/alpine/` | apk.static (x86_64), aarch64 keys, APKINDEX main/community, minirootfs, `cache/` = 120 aarch64 .apk (bubblewrap, crun, iproute2, nftables, iptables, util-linux, ...) |
| `.cache/go/mod` | bases Go modules (bases builds for linux/arm64 with CGO_ENABLED=0) |
| `.tools/` | go1.27.5, node 24.24.0 + pnpm 12.14.0 (wrapped with a Nix glibc loader), zig 0.16.0 |

Host extras available: qemu-aarch64 (run arm64 binaries on host), chromium, mke2fs/debugfs.

## Headless browser (never the user's browser)

- `.tools/bin/chrome-headless`: Chrome for Testing headless shell 159 (`.cache/ms-playwright/`), ELF-patched with patchelf to a Nix glibc + library path; JSPI works.
- `.tools/pw/`: playwright-core (npm). Launch with `executablePath: .tools/bin/chrome-headless`, `--no-sandbox`. `.tools/pw/smoke.mjs` is a smoke test.
- node and pnpm are patched the same way (no loader wrapper), so `process.execPath` is correct.
