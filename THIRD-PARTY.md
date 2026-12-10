# Third-party software in this repository and the published site

What the demo carries that is not its own, under which terms, and where the
source is. Open questions are marked **TODO**.

| Part | Where | Terms | Source |
|---|---|---|---|
| Demo code (shell, Service Worker, router and runtime glue, scripts) | `demo/`, `spikes/`, new files under `bases/internal/{guestrt,pathrouter}`, `bases/internal/installer/local.go` | Files carry `SPDX-License-Identifier: MIT`. **TODO:** add a LICENSE file to confirm. | this repository |
| bases, modified | `bases/` (from code.bas.es/bases/bases @ b3ca6bb); built into the payload disk as `bin/bases` | No license file upstream. The bases authors are fine with this repository and the GitHub Pages demo (asked 2026-12-10; a hobby project, they do not deal in licenses). | https://code.bas.es/bases/bases, plus this repository's changes |
| unkernel SDK, kernel and page code | site: `sdk/` (from the `unkernel.tgz` release asset) | SDK MIT; kernel bundle GPL-2.0 (Linux, BusyBox and more): `sdk/THIRD-PARTY.md`, `sdk/LICENSE`, `sdk/LICENSE-MIT` ship with it | https://github.com/pithings/unkernel (tag v0.3.0-261208-e33fa0c) |
| Alpine Linux 3.24.4 base image | site: `img/alpine.erofs` (unkernel release asset) | per package, see unkernel's THIRD-PARTY.md | https://gitlab.alpinelinux.org/alpine/aports (v3.24) |
| Alpine minirootfs 3.24.4 (aarch64) | payload: `rootfs/` (container image) | per package (busybox GPL-2.0, musl MIT, ...) | as above |
| Alpine packages (aarch64) | payload: `apk/` | below, as declared in Alpine's APKINDEX | as above |
| marki v0.0.3 | payload: `apps/marki` (built from its Go module) | No license file upstream; covered by the same OK from the bases authors. | https://code.bas.es/arne/marki |
| playwright-core 1.65.2 | tests only (`demo/web`), not published | Apache-2.0 | https://github.com/microsoft/playwright |

The GPL-2.0 binaries are unmodified Alpine and unkernel builds; their
complete source is at the upstream locations above, at the pinned versions
(`demo/vendor.lock`).

## Alpine packages in the payload

| Package | License |
|---|---|
| agetty 2.42.3-r1 | Public-Domain |
| agetty-openrc 0.63.2-r0 | BSD-2-Clause |
| alpine-base 3.24.4-r0 | MIT |
| alpine-baselayout 3.7.2-r1 | GPL-2.0-only |
| alpine-baselayout-data 3.7.2-r1 | GPL-2.0-only |
| alpine-conf 3.22.0-r0 | MIT |
| alpine-keys 2.6-r0 | MIT |
| alpine-release 3.24.4-r0 | MIT |
| apk-tools 3.0.11-r0 | GPL-2.0-only |
| bash 5.3.9-r1 | GPL-3.0-or-later |
| blkid 2.42.3-r1 | LGPL-1.0-only |
| bridge 1.5-r5 | GPL-2.0-or-later |
| brotli-libs 1.2.1-r0 | MIT |
| bubblewrap 0.12.0-r0 | LGPL-2.1-or-later |
| busybox 1.37.0-r32 | GPL-2.0-only |
| busybox-binsh 1.37.0-r32 | GPL-2.0-only |
| busybox-extras 1.37.0-r32 | GPL-2.0-only |
| busybox-mdev-openrc 1.37.0-r32 | GPL-2.0-only |
| busybox-openrc 1.37.0-r32 | GPL-2.0-only |
| busybox-suid 1.37.0-r32 | GPL-2.0-only |
| ca-certificates 20261020-r0 | MPL-2.0 AND MIT |
| ca-certificates-bundle 20261020-r0 | MPL-2.0 AND MIT |
| c-ares 1.34.9-r0 | MIT |
| cfdisk 2.42.3-r1 | GPL-2.0-or-later |
| crun 1.31-r0 | GPL-2.0-or-later AND LGPL-2.1-or-later |
| curl 8.23.0-r0 | curl |
| dmesg 2.42.3-r1 | GPL-3.0-or-later AND GPL-2.0-or-later AND GPL-2.0-only AND GPL-1.0-only AND LGPL-2.1-or-later AND BSD-1-Clause AND BSD-3-Clause AND BSD-4-Clause-UC AND MIT AND Public-Domain |
| e2fsprogs 1.47.4-r0 | GPL-2.0-or-later AND LGPL-2.0-or-later AND BSD-3-Clause AND MIT |
| e2fsprogs-libs 1.47.4-r0 | GPL-2.0-or-later AND LGPL-2.0-or-later AND BSD-3-Clause AND MIT |
| findmnt 2.42.3-r1 | GPL-2.0-or-later |
| flock 2.42.3-r1 | MIT |
| fstrim 2.42.3-r1 | GPL-2.0-or-later |
| git 2.54.1-r0 | GPL-2.0-only |
| git-init-template 2.54.1-r0 | GPL-2.0-only |
| gmp 6.3.0-r4 | LGPL-3.0-or-later OR GPL-2.0-or-later |
| hexdump 2.42.3-r1 | BSD-4-Clause-UC |
| htop 3.5.3-r0 | GPL-2.0-or-later |
| ifupdown-ng 0.13.0-r0 | ISC |
| ifupdown-ng-iproute2 0.13.0-r0 | ISC |
| iproute2 7.0.0-r0 | GPL-2.0-or-later |
| iproute2-minimal 7.0.0-r0 | GPL-2.0-or-later |
| iproute2-ss 7.0.0-r0 | GPL-2.0-or-later |
| iproute2-tc 7.0.0-r0 | GPL-2.0-or-later |
| iptables 1.8.13-r0 | GPL-2.0-or-later |
| iptables-openrc 1.8.13-r0 | GPL-2.0-or-later |
| jansson 2.15.0-r0 | MIT |
| json-c 0.18-r1 | MIT |
| libapk 3.0.11-r0 | GPL-2.0-only |
| libblkid 2.42.3-r1 | LGPL-2.1-or-later |
| libbsd 0.12.2-r0 | BSD-3-Clause |
| libbz2 1.0.8-r6 | bzip2-1.0.6 |
| libcap2 2.78-r0 | BSD-3-Clause OR GPL-2.0-only |
| libcap-ng 0.8.5-r2 | GPL-2.0-or-later AND LGPL-2.1-or-later |
| libcom_err 1.47.4-r0 | GPL-2.0-or-later AND LGPL-2.0-or-later AND BSD-3-Clause AND MIT |
| libcrypto3 3.5.10-r0 | Apache-2.0 |
| libcurl 8.23.0-r0 | curl |
| libdw 0.195-r0 | GPL-3.0-or-later AND ( GPL-2.0-or-later OR LGPL-3.0-or-later ) |
| libeconf 0.8.3-r0 | MIT |
| libelf 0.195-r0 | GPL-3.0-or-later AND ( GPL-2.0-or-later OR LGPL-3.0-or-later ) |
| libexpat 2.11.0-r0 | MIT |
| libfdisk 2.42.3-r1 | LGPL-2.1-or-later |
| libidn2 2.3.8-r0 | GPL-2.0-or-later OR LGPL-3.0-or-later |
| libmd 1.2.0-r0 | BSD-3-Clause AND BSD-2-Clause AND ISC AND Beerware AND Public Domain |
| libmnl 1.0.5-r2 | LGPL-2.1-or-later |
| libmount 2.42.3-r1 | LGPL-2.1-or-later |
| libncursesw 6.6_p20260516-r0 | X11 |
| libnftnl 1.3.1-r0 | GPL-2.0-or-later |
| libpsl 0.21.5-r3 | MIT |
| libseccomp 2.6.2-r0 | LGPL-2.1-or-later |
| libsmartcols 2.42.3-r1 | LGPL-2.1-or-later |
| libssl3 3.5.10-r0 | Apache-2.0 |
| libunistring 1.4.2-r0 | GPL-2.0-or-later OR LGPL-3.0-or-later |
| libuuid 2.42.3-r1 | BSD-3-Clause |
| libxtables 1.8.13-r0 | GPL-2.0-or-later |
| linux-pam 1.7.1-r2 | BSD-3-Clause |
| logger 2.42.3-r1 | BSD-4-Clause-UC |
| losetup 2.42.3-r1 | GPL-2.0-or-later |
| lsblk 2.42.3-r1 | GPL-2.0-or-later |
| lscpu 2.42.3-r1 | GPL-2.0-or-later |
| lsof 4.99.6-r0 | custom |
| mcookie 2.42.3-r1 | Public-Domain |
| mdev-conf 4.10-r0 | MIT |
| mount 2.42.3-r1 | GPL-3.0-or-later AND GPL-2.0-or-later AND GPL-2.0-only AND GPL-1.0-only AND LGPL-2.1-or-later AND BSD-1-Clause AND BSD-3-Clause AND BSD-4-Clause-UC AND MIT AND Public-Domain |
| musl 1.2.6-r3 | MIT |
| musl-fts 1.2.7-r7 | BSD-3-Clause |
| musl-utils 1.2.6-r3 | MIT AND BSD-2-Clause AND GPL-2.0-or-later |
| ncurses-terminfo-base 6.6_p20260516-r0 | X11 |
| nftables 1.1.6-r1 | GPL-2.0-or-later |
| nftables-openrc 1.1.6-r1 | GPL-2.0-or-later |
| nghttp2-libs 1.70.0-r0 | MIT |
| openrc 0.63.2-r0 | BSD-2-Clause |
| openrc-user 0.63.2-r0 | BSD-2-Clause |
| openssl 3.5.10-r0 | Apache-2.0 |
| partx 2.42.3-r1 | GPL-2.0-or-later |
| pcre2 10.49-r0 | BSD-3-Clause |
| readline 8.3.3-r1 | GPL-3.0-or-later |
| runuser 2.42.3-r1 | GPL-2.0-or-later |
| scanelf 1.3.9-r1 | GPL-2.0-only |
| setarch 2.42.3-r1 | GPL-3.0-or-later AND GPL-2.0-or-later AND GPL-2.0-only AND GPL-1.0-only AND LGPL-2.1-or-later AND BSD-1-Clause AND BSD-3-Clause AND BSD-4-Clause-UC AND MIT AND Public-Domain |
| setpriv 2.42.3-r1 | GPL-2.0-or-later |
| sfdisk 2.42.3-r1 | GPL-1.0-or-later |
| shadow 4.20.4-r0 | BSD-3-Clause |
| skalibs-libs 2.15.0.0-r0 | ISC |
| socat 1.8.1.3-r0 | GPL-2.0-only WITH OpenSSL-Exception |
| sqlite 3.54.1-r0 | blessing |
| ssl_client 1.37.0-r32 | GPL-2.0-only |
| strace 6.19-r1 | BSD-3-Clause |
| su-exec 0.3-r0 | MIT |
| tini 0.19.0-r3 | MIT |
| tzdata 2026f-r0 | Public-Domain |
| umount 2.42.3-r1 | GPL-3.0-or-later AND GPL-2.0-or-later AND GPL-2.0-only AND GPL-1.0-only AND LGPL-2.1-or-later AND BSD-1-Clause AND BSD-3-Clause AND BSD-4-Clause-UC AND MIT AND Public-Domain |
| util-linux 2.42.3-r1 | GPL-3.0-or-later AND GPL-2.0-or-later AND GPL-2.0-only AND GPL-1.0-only AND LGPL-2.1-or-later AND BSD-1-Clause AND BSD-3-Clause AND BSD-4-Clause-UC AND MIT AND Public-Domain |
| util-linux-misc 2.42.3-r1 | GPL-3.0-or-later AND GPL-2.0-or-later AND GPL-2.0-only AND GPL-1.0-only AND LGPL-2.1-or-later AND BSD-1-Clause AND BSD-3-Clause AND BSD-4-Clause-UC AND MIT AND Public-Domain |
| util-linux-openrc 2.42.3-r1 | GPL-3.0-or-later AND GPL-2.0-or-later AND GPL-2.0-only AND GPL-1.0-only AND LGPL-2.1-or-later AND BSD-1-Clause AND BSD-3-Clause AND BSD-4-Clause-UC AND MIT AND Public-Domain |
| utmps-libs 0.1.3.3-r0 | ISC |
| uuidgen 2.42.3-r1 | GPL-1.0-only |
| wipefs 2.42.3-r1 | GPL-2.0-or-later |
| xz-libs 5.8.5-r0 | GPL-2.0-or-later AND 0BSD AND Public-Domain AND LGPL-2.1-or-later |
| zlib 1.4-r0 | Zlib |
| zstd-libs 1.6.0-r1 | BSD-3-Clause OR GPL-2.0-or-later |
