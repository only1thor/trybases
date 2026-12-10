#!/usr/bin/env bash
# Assemble the static site (GitHub Pages) in .cache/site from the shell, the
# unkernel SDK, the Alpine image and the split payload. Run demo/fetch.sh and
# demo/build-payload.sh first. The host should send COOP/COEP (demo/README.md,
# "Hosting"); without them the Service Worker adds them after one reload.
set -euo pipefail
R="$(cd "$(dirname "$0")/.." && pwd)"
REL=v0.3.0-261208-e33fa0c
SITE="${1:-$R/.cache/site}"
IMG="$R/.cache/demo/img"
rm -rf "$SITE"; mkdir -p "$SITE/sdk" "$SITE/img"

mkdir -p "$SITE/shell" && cp "$R"/demo/web/shell/*.* "$SITE/shell/"
cp "$R/demo/web/sw.js" "$SITE/sw.js"
# The SDK's browser build (web.mjs, its chunks and the kernel wasm).
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
tar -xzf "$R/vendor/unkernel-release/$REL/unkernel.tgz" -C "$T"
cp "$T"/package/LICENSE "$T"/package/LICENSE-MIT "$T"/package/THIRD-PARTY.md "$SITE/sdk/"
for f in "$T"/package/dist/*; do
	case "$(basename "$f")" in cli.* | node.* | *.d.mts) ;; *) cp -r "$f" "$SITE/sdk/" ;; esac
done
cp "$R/vendor/unkernel-release/$REL/alpine.erofs" "$SITE/img/alpine.erofs"
cp "$IMG/payload.json" "$SITE/img/payload.json"
cp "$R/THIRD-PARTY.md" "$SITE/THIRD-PARTY.md"
cp -r "$IMG/payload" "$SITE/img/payload"

# Before the Service Worker takes over, / and unknown paths (a bookmarked
# /s/<name>/ link) land on the static host: send them to the shell.
for f in index.html 404.html; do
	cat > "$SITE/$f" <<'HTML'
<!doctype html>
<meta charset="utf-8">
<title>bases</title>
<script>location.replace("/shell/")</script>
<p>Starting your server: <a href="/shell/">open bases</a>.</p>
HTML
done

big="$(find "$SITE" -type f -size +95M)"
[ -z "$big" ] || { echo "build-site: files over GitHub Pages' 100 MB limit:" "$big" >&2; exit 1; }
echo "site: $SITE ($(du -sh "$SITE" | cut -f1), $(find "$SITE" -type f | wc -l) files)"
