#!/usr/bin/env bash
# deploy-bases.sh — rebuild the bases binary on the host and hot-swap it in a running VM.
# Usage: bash scripts/deploy-bases.sh <basename>
# The VM must already exist and bases.service must be running.
set -euo pipefail

BASENAME="${1:?Usage: deploy-bases.sh <basename>}"
BINARY_TMP="/tmp/bases-${BASENAME}"
trap 'rm -f "${BINARY_TMP}"' EXIT
HEALTHZ_URL="https://${BASENAME}.dev.bas.es/healthz"

echo "[deploy] Building bases binary for ${BASENAME}..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "${BINARY_TMP}" ./cmd/bases

echo "[deploy] Stopping bases.service in VM ${BASENAME}..."
incus exec "${BASENAME}" -- systemctl stop bases

echo "[deploy] Pushing binary to VM ${BASENAME}..."
incus file push "${BINARY_TMP}" "${BASENAME}/usr/local/bin/bases"

echo "[deploy] Starting bases.service in VM ${BASENAME}..."
incus exec "${BASENAME}" -- systemctl restart bases

echo "[deploy] Waiting for ${HEALTHZ_URL}..."
for i in $(seq 1 30); do
  HTTP_STATUS=$(curl -s -o /dev/null -w "%{http_code}" "${HEALTHZ_URL}" || echo "000")
  if [[ "${HTTP_STATUS}" == "200" ]]; then
    echo "[deploy] ${HEALTHZ_URL} -> ${HTTP_STATUS} OK"
    break
  fi
  if [[ "${i}" -eq 30 ]]; then
    echo "Error: bases did not become reachable within 30s (last status: ${HTTP_STATUS})."
    echo "Diagnostics: incus exec \"${BASENAME}\" -- journalctl -u bases --no-pager -n 30"
    exit 1
  fi
  sleep 1
done

echo "[deploy] Done."
