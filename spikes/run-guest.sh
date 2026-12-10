#!/usr/bin/env bash
# Boot the release kernel + Alpine in Node, mount the repo at /mnt/r (ro) and
# spikes/out at /mnt/out (rw), run a guest script, power off.
# Usage: spikes/run-guest.sh spikes/guest/<script>.sh [extra cli args...]
set -euo pipefail
R="$(cd "$(dirname "$0")/.." && pwd)"; . "$R/env.sh"
REL="$R/vendor/unkernel-release/v0.3.0-261208-e33fa0c"
S="$1"; shift
mkdir -p "$R/spikes/out"
exec node "$R/upstream/unkernel/js/cli.ts" --kernel "$REL/unkernel.wasm" --distro "$REL/alpine.erofs" \
  --no-net --user root --timeout "${TIMEOUT:-600}" --mem "${MEM:-2048}" \
  --mount "$R:/mnt/r:ro" --mount "$R/spikes/out:/mnt/out" "$@" \
  --input "for i in \$(seq 100); do [ -f /mnt/r/env.sh ] && [ -d /mnt/out ] && break; sleep 0.1; done; sh /mnt/r/$S; echo EXIT=\$?; poweroff -f
"
