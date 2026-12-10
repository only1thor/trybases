#!/usr/bin/env bash
# Persistence across reboots in Node: boot 1 installs marki on a data disk,
# boot 2 must find it running again without doing anything.
set -euo pipefail
R="$(cd "$(dirname "$0")/.." && pwd)"; . "$R/env.sh"
REL="$R/vendor/unkernel-release/v0.3.0-261208-e33fa0c"
DATA="$R/.cache/demo/persist-test-data.img"; rm -f "$DATA"
boot() {
  timeout 400 node "$R/upstream/unkernel/js/cli.ts" --kernel "$REL/unkernel.wasm" --distro "$REL/alpine.erofs" \
    --disk "$R/.cache/demo/payload.ext4:ro" --data "$DATA" --no-net --user root --timeout 350 \
    --input "mkdir -p /opt/bases && mount -o ro /dev/wdb /opt/bases && BASES_PUBLIC_URL=http://localhost:8000 BASES_DOMAIN=localhost sh /opt/bases/boot.sh; $1; poweroff
"
}
echo "== boot 1"
boot 'echo | bases --config /etc/bases.yaml install /srv/basefiles/marki | tail -1; curl -s http://127.0.0.1:8080/s/marki/ | grep -o "Welcome to your wiki" | head -1' 2>&1 | grep -E '\[boot\]|Done|Welcome|rror' | grep -v '^\S*mkdir'
echo "== boot 2"
boot 'for i in $(seq 100); do curl -s http://127.0.0.1:8080/s/marki/ | grep -q "Welcome to your wiki" && break; sleep 0.2; done; echo "marki after reboot: $(curl -s -o /dev/null -w %{http_code} http://127.0.0.1:8080/s/marki/)"; grep -i resume /var/log/bases.log' 2>&1 | grep -E '\[boot\]|marki after|resume|rror' | grep -v '^\S*mkdir'
