. /mnt/r/spikes/guest/lib.sh
apk_offline >/dev/null
mkdir -p /var/lib/bases && mount -t tmpfs -o size=768m tmpfs /var/lib/bases
mkdir -p /var/lib/bases/rt/images/alpine
tar xzf /mnt/r/vendor/alpine/alpine-minirootfs-aarch64.tar.gz -C /var/lib/bases/rt/images/alpine
cp /mnt/r/.cache/bin-arm64/bases /usr/local/bin/bases
mkdir -p /srv/mirror && ln -s /mnt/r/vendor/apps /srv/mirror/apps
busybox-extras httpd -p 0.0.0.0:8081 -h /srv/mirror
printf 'domain: localhost\npublic_url: http://localhost:18080\ndb: /var/lib/bases/bases.db\nlisten: 127.0.0.1:8090\nruntime: guest\n' > /etc/bases.yaml
mkdir -p /tmp/dbg && cat > /tmp/dbg/Basefile <<'B'
name: dbg
image: alpine:3.24
port: 3000
tasks:
  install: |
    echo "whoami=$(id) pwd=$(pwd)"
    cat /etc/alpine-release; ls -la /usr/local/bin
    ip addr 2>&1 | grep inet
    wget -O /usr/local/bin/marki http://10.0.3.1:8081/apps/marki; echo "wget rc=$?"
    ls -la /usr/local/bin/marki
    exit 1
B
echo | bases --config /etc/bases.yaml install /tmp/dbg 2>&1 | tail -20
