#!/usr/bin/env bash
# Build the guest payload disk (ext4, label basespayload): bases, apps, the
# container rootfs, the apk cache, curated Basefiles and boot.sh.
set -euo pipefail
R="$(cd "$(dirname "$0")/.." && pwd)"; . "$R/env.sh"
OUT="$R/.cache/demo"; STAGE="$OUT/payload-stage"
rm -rf "$STAGE"; mkdir -p "$STAGE"/{bin,apps,rootfs,apk,basefiles}
(cd "$R/bases" && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o "$STAGE/bin/bases" ./cmd/bases)
# Only the apps the bundled Basefiles download (demo/basefiles/*).
cp "$R/vendor/apps/marki" "$STAGE/apps/"
cp "$R/vendor/alpine/alpine-minirootfs-aarch64.tar.gz" "$STAGE/rootfs/alpine-minirootfs.tar.gz"
cp "$R"/vendor/alpine/cache/*.apk "$STAGE/apk/"
cp -r "$R"/demo/basefiles/. "$STAGE/basefiles/"
install -m 0755 "$R/demo/payload/boot.sh" "$STAGE/boot.sh"
SIZE_MB=$(( $(du -sm "$STAGE" | cut -f1) * 13 / 10 + 32 ))
rm -f "$OUT/payload.ext4"
# Reproducible image (fixed times, UUID and hash seed): an unchanged payload
# keeps its chunk URLs, so browser and CDN caches survive a redeploy.
find "$STAGE" -exec touch -h -d @1 {} +
E2FSPROGS_FAKE_TIME=1 SOURCE_DATE_EPOCH=1 mke2fs -q -t ext4 -L basespayload -O ^has_journal \
	-U 6261732d-6573-4465-ad6f-7061796c6f61 -E root_owner=0:0,hash_seed=6261732d-6573-4465-ad6f-7061796c6f61 \
	-d "$STAGE" "$OUT/payload.ext4" "${SIZE_MB}M"
echo "payload: $OUT/payload.ext4 (${SIZE_MB} MiB)"
# Static hosts cap file sizes (GitHub Pages: 100 MB): publish the image as
# chunk files; the shell reassembles ranges (demo/web/shell/splitdisk.js).
node "$R/demo/split-image.mjs" "$OUT/payload.ext4" "$OUT/img" payload 32
