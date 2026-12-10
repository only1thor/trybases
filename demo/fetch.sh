#!/usr/bin/env bash
# Download the demo's pinned inputs into vendor/ (demo/vendor.lock: sha256,
# path, url) and build the one app the bundled Basefiles use (marki, from its
# Go module: the Go checksum database pins it). Skips files already present
# with the right checksum; fails on any mismatch.
set -euo pipefail
R="$(cd "$(dirname "$0")/.." && pwd)"
V="${VENDOR_DIR:-$R/vendor}"
MARKI=code.bas.es/arne/marki@v0.0.3

verify() { [ -f "$2" ] && [ "$(sha256sum "$2" | cut -d' ' -f1)" = "$1" ]; }
n=0
while read -r sum path url; do
	case "$sum" in ''|'#'*) continue ;; esac
	dest="$V/$path"
	verify "$sum" "$dest" && continue
	mkdir -p "$(dirname "$dest")"
	curl -fsSL --retry 3 -o "$dest.part" "$url" || { echo "fetch: $url failed (gone upstream? re-pin demo/vendor.lock)" >&2; exit 1; }
	verify "$sum" "$dest.part" || { echo "fetch: checksum mismatch for $url" >&2; rm -f "$dest.part"; exit 1; }
	mv "$dest.part" "$dest"; n=$((n + 1))
done < "$R/demo/vendor.lock"
echo "fetch: $n downloaded, rest already present"

if [ ! -x "$V/apps/marki" ]; then
	mkdir -p "$V/apps"
	T="$(mktemp -d)"; trap 'chmod -R u+w "$T"; rm -rf "$T"' EXIT
	# Cross-compiled installs land in $GOPATH/bin/linux_arm64 (GOBIN must be unset).
	env -u GOBIN GOPATH="$T" GOMODCACHE="$(go env GOMODCACHE)" GOFLAGS= CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
		go install -trimpath -ldflags='-s -w' "$MARKI"
	install -m 0755 "$T/bin/linux_arm64/marki" "$V/apps/marki"
	echo "fetch: built marki ($MARKI)"
fi
