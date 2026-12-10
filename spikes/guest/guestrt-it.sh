# guestrt integration test inside the guest (root).
. /mnt/r/spikes/guest/lib.sh
apk_offline >/dev/null
mkdir -p /var/lib/bases && mount -t tmpfs -o size=768m tmpfs /var/lib/bases
mkdir -p /var/lib/bases/rt/images/alpine
tar xzf /mnt/r/vendor/alpine/alpine-minirootfs-aarch64.tar.gz -C /var/lib/bases/rt/images/alpine
cp /mnt/r/.cache/bin-arm64/bases /usr/local/bin/bases
cp /mnt/r/.cache/bin-arm64/guestrt.test /tmp/guestrt.test
cd /tmp && BASES_GUESTRT_IT=1 BASES_GUESTRT_ROOT=/var/lib/bases/rt BASES_GUESTRT_INIT=/usr/local/bin/bases BASES_GUESTRT_APPS=/mnt/r/vendor/apps \
  ./guestrt.test -test.v -test.run Integration -test.timeout 300s 2>&1
