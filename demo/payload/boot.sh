#!/bin/sh
# Runs as root in the unkernel guest (vm.exec from the page) with the payload
# disk mounted at /opt/bases. Brings up the guest runtime and bases.
set -e
P=/opt/bases
log() { echo "[boot] $*"; }
if ! command -v unshare >/dev/null || ! command -v nsenter >/dev/null || ! ip -V >/dev/null 2>&1; then
  log "installing runtime packages (offline)"
  apk add -q --no-network --allow-untrusted --force-non-repository $P/apk/*.apk >/dev/null 2>&1 || true
fi
mkdir -p /var/lib/bases
if ! mountpoint -q /var/lib/bases; then
  if mountpoint -q /data; then
    # The persistent data disk (ext4, kept in the browser): bases' database,
    # containers and service data survive a reload. Container layers need a
    # real filesystem, not the overlay root.
    mkdir -p /data/bases && mount --bind /data/bases /var/lib/bases
    log "state on the persistent disk"
  else
    mount -t tmpfs -o size=1g tmpfs /var/lib/bases
    log "state in memory (no data disk)"
  fi
fi
if [ ! -d /var/lib/bases/rt/images/alpine/etc ]; then
  log "unpacking container image"
  mkdir -p /var/lib/bases/rt/images/alpine
  tar xzf $P/rootfs/alpine-minirootfs.tar.gz -C /var/lib/bases/rt/images/alpine
fi
install -m 0755 $P/bin/bases /usr/local/bin/bases
# In-machine mirror: stands in for release downloads in Basefiles.
if ! pgrep -f 'httpd -p 0.0.0.0:8081' >/dev/null; then
  mkdir -p /srv/mirror && ln -sfn $P/apps /srv/mirror/apps
  busybox-extras httpd -p 0.0.0.0:8081 -h /srv/mirror
fi
mkdir -p /srv/basefiles && cp -r $P/basefiles/. /srv/basefiles/
if [ ! -f /etc/bases.yaml ]; then
  cat > /etc/bases.yaml <<Y
domain: ${BASES_DOMAIN:-localhost}
public_url: ${BASES_PUBLIC_URL:-http://localhost}
db: /var/lib/bases/bases.db
listen: 127.0.0.1:8090
runtime: guest
router_listen: 127.0.0.1:8080
local_basefiles: /srv/basefiles
Y
fi
if ! pgrep -f 'bases --config /etc/bases.yaml serve' >/dev/null; then
  log "starting bases"
  nohup bases --config /etc/bases.yaml serve > /var/log/bases.log 2>&1 &
fi
for i in $(seq 200); do
  wget -q -O /dev/null http://127.0.0.1:8080/ 2>/dev/null && { log "ready"; exit 0; }
  # A redirect or 4xx still means the router answered.
  wget -S -O /dev/null http://127.0.0.1:8080/ 2>&1 | grep -q 'HTTP/' && { log "ready"; exit 0; }
  sleep 0.1
done
log "bases did not come up"; tail -20 /var/log/bases.log; exit 1
