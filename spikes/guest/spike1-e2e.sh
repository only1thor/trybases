# Spike 1 end to end: bases serve (runtime: guest) installs marki from a
# Basefile and serves it through the path router.
. /mnt/r/spikes/guest/lib.sh
apk_offline >/dev/null
mkdir -p /var/lib/bases && mount -t tmpfs -o size=768m tmpfs /var/lib/bases
mkdir -p /var/lib/bases/rt/images/alpine
tar xzf /mnt/r/vendor/alpine/alpine-minirootfs-aarch64.tar.gz -C /var/lib/bases/rt/images/alpine
cp /mnt/r/.cache/bin-arm64/bases /usr/local/bin/bases
# In-machine mirror for app binaries (stands in for release downloads).
mkdir -p /srv/mirror && ln -s /mnt/r/vendor/apps /srv/mirror/apps
busybox-extras httpd -p 0.0.0.0:8081 -h /srv/mirror
cat > /etc/bases.yaml <<Y
domain: localhost
public_url: http://localhost:18080
db: /var/lib/bases/bases.db
listen: 127.0.0.1:8090
runtime: guest
router_listen: :8080
Y
cp -r /mnt/r/demo/basefiles/marki /tmp/marki-src
check "mirror serves marki" sh -c 'curl -s -o /tmp/m -w "%{http_code}" http://127.0.0.1:8081/apps/marki | grep -q 200'
ls -la /srv/mirror/ /srv/mirror/apps/ | head
t0=$(date +%s)
bases --config /etc/bases.yaml serve > /tmp/serve.log 2>&1 &
for i in $(seq 100); do curl -s -o /dev/null http://127.0.0.1:8090/ && break; sleep 0.1; done
echo "serve up after $(( $(date +%s) - t0 ))s"
check "bases UI via router" sh -c 'curl -s -o /dev/null -w "%{http_code}" http://127.0.0.1:8080/ | grep -qE "^(200|302|303)$"'
t1=$(date +%s)
echo | bases --config /etc/bases.yaml install /tmp/marki-src 2>&1 | sed 's/^/  install| /'
echo "install took $(( $(date +%s) - t1 ))s"
sleep 1
curl -s http://127.0.0.1:8080/s/marki/ > /tmp/marki.html
check "marki via /s/marki/" grep -q "Welcome to your wiki" /tmp/marki.html
check "links rewritten" grep -q "/s/marki/static/" /tmp/marki.html
check "static asset via router" sh -c 'curl -s -o /dev/null -w "%{http_code}" http://127.0.0.1:8080/s/marki/static/fonts/LibreCaslonText-Regular.woff2 | grep -q 200'
check "BASE_URL injected" sh -c 'grep -q "\"BASE_URL\": \"http://localhost:18080/s/marki\"" /var/lib/bases/rt/c/marki/config.json'
check "service row in DB" sh -c 'bases --config /etc/bases.yaml stop marki && bases --config /etc/bases.yaml start marki'
sleep 1
check "marki after restart" sh -c 'curl -s http://127.0.0.1:8080/s/marki/ | grep -q "Welcome to your wiki"'
echo "--- serve.log (tail)"; tail -15 /tmp/serve.log
