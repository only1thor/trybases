# Spike 1a: run unmodified bases serve in the guest; see where it stops.
mkdir -p /var/lib/bases /etc
cat > /etc/bases.yaml <<Y
domain: try.bas.es
db: /var/lib/bases/bases.db
listen: :8090
Y
cp /mnt/r/.cache/bin-arm64/bases /usr/local/bin/bases
t0=$(date +%s.%N)
timeout 20 bases --config /etc/bases.yaml serve 2>&1 | head -30
echo "rc=$? after $(echo "$(date +%s.%N) - $t0" | bc 2>/dev/null)s"
