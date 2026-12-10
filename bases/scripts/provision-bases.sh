#!/usr/bin/env bash
# provision-bases.sh — provision a new bases instance as an Incus VM.
# Usage: BASES_DEV_API_KEY=zzz bash scripts/provision-bases.sh <basename>
#
# Prerequisites on the host:
#   - incus (user in incus-admin group)
#   - go (used to build the binary)
#   - curl
set -euo pipefail

BASENAME="${1:?Usage: provision-bases.sh <basename>}"
BINARY_TMP="/tmp/bases-${BASENAME}"
CADDY_VERSION="2.9.1"
CLOUDFLARED_VERSION="2025.4.0"

# --- Preflight checks ---

echo "[provision] Checking prerequisites..."

for cmd in incus go curl jq; do
  if ! command -v "${cmd}" &>/dev/null; then
    echo "Error: '${cmd}' not found in PATH. Please install it before running this script."
    exit 1
  fi
done

for var in BASES_DEV_API_KEY; do
  if [[ -z "${!var:-}" ]]; then
    echo "Error: environment variable '${var}' is not set."
    exit 1
  fi
done

echo "[provision] Prerequisites OK."

# --- Step 1: Build binary on host ---

echo "[provision] Building bases binary..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "${BINARY_TMP}" ./cmd/bases
trap 'rm -f "${BINARY_TMP}"' EXIT
echo "[provision] Binary built at ${BINARY_TMP}."

# --- Step 2: Create Incus VM ---

echo "[provision] Creating VM ${BASENAME}..."
incus launch images:debian/13 "${BASENAME}" --vm \
  --config limits.cpu=2 \
  --config limits.memory=2GiB \
  --device root,size=20GiB

echo "[provision] Waiting for VM to become reachable (up to 60s)..."
for i in $(seq 1 60); do
  if incus exec "${BASENAME}" -- true 2>/dev/null; then
    echo "[provision] VM reachable."
    break
  fi
  if [[ "${i}" -eq 60 ]]; then
    echo "Error: VM did not become reachable within 60 seconds."
    exit 1
  fi
  sleep 1
done

# --- Step 3: Install base packages ---

echo "[provision] Installing base packages..."
incus exec "${BASENAME}" -- bash -c "
  apt-get update -qq
  apt-get install -y -qq -o Acquire::Retries=3 curl ca-certificates git
"

# --- Step 4: Install Caddy ---

echo "[provision] Installing Caddy ${CADDY_VERSION}..."
incus exec "${BASENAME}" -- bash -c "
  curl -fsSL \"https://github.com/caddyserver/caddy/releases/download/v${CADDY_VERSION}/caddy_${CADDY_VERSION}_linux_amd64.tar.gz\" \
    -o /tmp/caddy.tar.gz
  tar -C /usr/local/bin -xzf /tmp/caddy.tar.gz caddy
  rm /tmp/caddy.tar.gz
  chmod +x /usr/local/bin/caddy
  mkdir -p /etc/caddy /var/lib/caddy
"

incus exec "${BASENAME}" -- bash -c 'cat > /etc/systemd/system/caddy.service' <<'UNIT'
[Unit]
Description=Caddy
After=network.target

[Service]
ExecStart=/usr/local/bin/caddy run --config /etc/caddy/caddy.json
Restart=on-failure

[Install]
WantedBy=multi-user.target
UNIT

incus exec "${BASENAME}" -- bash -c "
  systemctl daemon-reload
  systemctl enable caddy
"

# Write initial Caddy config: admin API only, HTTP server on :80 with empty routes.
# cloudflared routes to http://localhost:80; bases registers routes via Caddy admin API.
printf '{
  "admin": {"listen": "localhost:2019"},
  "apps": {
    "http": {
      "servers": {
        "bases": {
          "listen": [":80"],
          "automatic_https": {"disable_redirects": true},
          "routes": []
        }
      }
    }
  }
}' | incus exec "${BASENAME}" -- bash -c 'cat > /etc/caddy/caddy.json'

incus exec "${BASENAME}" -- systemctl start caddy

echo "[provision] Verifying Caddy admin API..."
incus exec "${BASENAME}" -- bash -c "
  for i in \$(seq 1 10); do
    if curl -sf http://localhost:2019/config/ >/dev/null 2>&1; then break; fi
    sleep 1
  done
  if ! curl -sf http://localhost:2019/config/ >/dev/null 2>&1; then
    echo 'Error: Caddy admin API did not become available within 10 seconds.'
    exit 1
  fi
"
echo "[provision] Caddy OK."

# --- Step 5: Install nested Incus ---

echo "[provision] Installing and initialising nested Incus..."
incus exec "${BASENAME}" -- bash -c "
  apt-get install -y -qq -o Acquire::Retries=3 incus dnsmasq
  incus admin init --minimal
"
echo "[provision] Nested Incus OK."

# --- Step 6: Install cloudflared ---

echo "[provision] Installing cloudflared ${CLOUDFLARED_VERSION}..."
incus exec "${BASENAME}" -- bash -c "
  curl -fsSL \"https://github.com/cloudflare/cloudflared/releases/download/${CLOUDFLARED_VERSION}/cloudflared-linux-amd64\" \
    -o /usr/local/bin/cloudflared
  chmod +x /usr/local/bin/cloudflared
  /usr/local/bin/cloudflared --version
"
echo "[provision] cloudflared OK."

# --- Step 7: Push binary ---

echo "[provision] Pushing bases binary to VM..."
incus file push "${BINARY_TMP}" "${BASENAME}/usr/local/bin/bases"
incus exec "${BASENAME}" -- chmod +x /usr/local/bin/bases

# --- Step 8: Write bases config ---

echo "[provision] Writing bases config..."
incus exec "${BASENAME}" -- bash -c "
  mkdir -p /var/lib/bases/sources
  cat > /etc/bases.yaml <<EOF
domain: ${BASENAME}.dev.bas.es
db: /var/lib/bases/bases.db
listen: 0.0.0.0:8090
sources_dir: /var/lib/bases/sources
EOF
"

# --- Step 9: Create tunnel and register DNS via dev.bas.es ---

echo "[provision] Cleaning up any existing dev.bas.es record for '${BASENAME}'..."
curl -s -o /dev/null -X DELETE "https://dev.bas.es/records/${BASENAME}" \
  -H "Authorization: Bearer ${BASES_DEV_API_KEY}"

echo "[provision] Creating tunnel '${BASENAME}' via dev.bas.es..."
TUNNEL_RESPONSE=$(curl -fsSL -X POST \
  "https://dev.bas.es/tunnels" \
  -H "Authorization: Bearer ${BASES_DEV_API_KEY}" \
  -H "Content-Type: application/json" \
  --data "{\"basename\": \"${BASENAME}\"}")

TUNNEL_ID=$(printf '%s' "${TUNNEL_RESPONSE}" | jq -r '.tunnel_id')
TUNNEL_SECRET=$(printf '%s' "${TUNNEL_RESPONSE}" | jq -r '.tunnel_secret')
CF_ACCOUNT_TAG=$(printf '%s' "${TUNNEL_RESPONSE}" | jq -r '.account_tag')

if [[ -z "${TUNNEL_ID}" || "${TUNNEL_ID}" == "null" ]]; then
  echo "Error: Failed to create tunnel. Response:"
  printf '%s\n' "${TUNNEL_RESPONSE}"
  exit 1
fi

echo "[provision] Tunnel created: ${TUNNEL_ID}"
echo "[provision] DNS records registered: ${BASENAME}.dev.bas.es and *.${BASENAME}.dev.bas.es"

# --- Step 10: Write tunnel token ---

echo "[provision] Writing tunnel token to VM..."
incus exec "${BASENAME}" -- mkdir -p /etc/cloudflared
printf 'CLOUDFLARED_TOKEN=%s\n' "${TUNNEL_SECRET}" |
  incus exec "${BASENAME}" -- bash -c 'cat > /etc/cloudflared/tunnel.env'

# --- Step 11: Write cloudflared config ---

echo "[provision] Writing cloudflared config..."
printf 'tunnel: %s\ningress:\n  - hostname: "*.%s.dev.bas.es"\n    service: http://localhost:80\n  - hostname: "%s.dev.bas.es"\n    service: http://localhost:80\n  - service: http_status:404\n' \
  "${TUNNEL_ID}" "${BASENAME}" "${BASENAME}" |
  incus exec "${BASENAME}" -- bash -c 'cat > /etc/cloudflared/config.yml'

# --- Step 12: Write cloudflared systemd unit ---

echo "[provision] Installing cloudflared systemd unit..."
incus exec "${BASENAME}" -- bash -c 'cat > /etc/systemd/system/cloudflared.service' <<'UNIT'
[Unit]
Description=Cloudflare Tunnel
After=network.target

[Service]
EnvironmentFile=/etc/cloudflared/tunnel.env
ExecStart=/usr/local/bin/cloudflared tunnel --config /etc/cloudflared/config.yml run --token ${CLOUDFLARED_TOKEN}
Restart=on-failure

[Install]
WantedBy=multi-user.target
UNIT

incus exec "${BASENAME}" -- bash -c "
  systemctl daemon-reload
  systemctl enable cloudflared
  systemctl start cloudflared
"
echo "[provision] cloudflared service started."

# --- Step 14: Write bases systemd unit ---

echo "[provision] Installing bases systemd unit..."
incus exec "${BASENAME}" -- bash -c 'cat > /etc/systemd/system/bases.service' <<'UNIT'
[Unit]
Description=bases
After=network.target caddy.service

[Service]
ExecStart=/usr/local/bin/bases serve
Restart=on-failure
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
UNIT

incus exec "${BASENAME}" -- bash -c "
  systemctl daemon-reload
  systemctl enable bases
  systemctl start bases
"
echo "[provision] bases service started."

# --- Step 15: Verification gate ---

HEALTHZ_URL="https://${BASENAME}.dev.bas.es/healthz"

echo "[provision] Waiting for ${HEALTHZ_URL} (up to 60s)..."
echo "[provision] (DNS propagation may take a few seconds)"

for i in $(seq 1 60); do
  HTTP_STATUS=$(curl -s -o /dev/null -w "%{http_code}" "${HEALTHZ_URL}" || echo "000")
  if [[ "${HTTP_STATUS}" == "200" ]]; then
    echo "[provision] ${HEALTHZ_URL} -> ${HTTP_STATUS} OK"
    break
  fi
  if [[ "${i}" -eq 60 ]]; then
    echo ""
    echo "Error: Verification gate FAILED."
    echo "Expected HTTP 200 from ${HEALTHZ_URL}, got: ${HTTP_STATUS}"
    echo ""
    echo "Diagnostics:"
    echo "  incus exec \"${BASENAME}\" -- journalctl -u bases --no-pager -n 30"
    echo "  incus exec \"${BASENAME}\" -- journalctl -u cloudflared --no-pager -n 30"
    echo "  incus exec \"${BASENAME}\" -- journalctl -u caddy --no-pager -n 20"
    exit 1
  fi
  sleep 1
done

echo "[provision] Generating registration link..."
if ! REGISTER_URL=$(incus exec "${BASENAME}" -- /usr/local/bin/bases invite); then
  echo ""
  echo "Error: Failed to generate registration link."
  echo "The instance is provisioned and running. Generate one manually with:"
  echo "  incus exec \"${BASENAME}\" -- /usr/local/bin/bases invite"
  exit 1
fi

echo ""
echo "=========================================="
echo " ${BASENAME} provisioned successfully."
echo "=========================================="
echo ""
echo "  URL:      https://${BASENAME}.dev.bas.es"
echo "  Register: ${REGISTER_URL}"
echo "  Tunnel:   ${TUNNEL_ID}"
echo ""
echo "To iterate: bash scripts/deploy-bases.sh ${BASENAME}"
echo ""
