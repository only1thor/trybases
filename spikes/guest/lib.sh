# Shared guest helpers.
pass() { echo "PASS: $*"; }
fail() { echo "FAIL: $*"; }
check() { local d="$1"; shift; if "$@" >/tmp/check.log 2>&1; then pass "$d"; else fail "$d"; sed 's/^/    /' /tmp/check.log | tail -5; fi; }
apk_offline() {
  # Install every cached package (deps resolved among them), no network.
  apk add -q --no-network --allow-untrusted --force-non-repository /mnt/r/vendor/alpine/cache/*.apk 2>&1 | tail -3
}
