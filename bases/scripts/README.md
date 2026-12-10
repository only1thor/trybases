# scripts/

Operational scripts for managing the bases development environment.

---

## provision-bases.sh

Provisions a new bases instance as an Incus VM accessible at `<basename>.dev.bas.es` via Cloudflare Tunnel.

### What it does

1. Pre-flight checks — verifies `incus`, `go`, `curl`, `jq` are on PATH and required env vars are set
2. Builds the bases binary on the host (`GOOS=linux GOARCH=amd64`)
3. Creates a Debian 13 Incus VM (`<basename>`) with 2 CPU / 2 GiB RAM / 20 GiB disk
4. Installs base packages, Caddy (JSON config, `:80`), nested Incus, and cloudflared
5. Pushes the binary to `/usr/local/bin/bases`; writes `/etc/bases.yaml`
6. Creates a Cloudflare Tunnel and writes credentials to the VM
7. Registers `<basename>.dev.bas.es` and `*.<basename>.dev.bas.es` via the `dev.bas.es` DNS API
8. Installs and starts `cloudflared.service` and `bases.service` via systemd
9. Polls `https://<basename>.dev.bas.es/healthz` until HTTP 200 (verification gate)

### Prerequisites

- `incus` on the host; invoking user in `incus-admin` group
- `go` on the host (binary built on host, not inside VM)
- `curl` and `jq` on the host

### Environment variables

| Variable            | Purpose                                                      |
| ------------------- | ------------------------------------------------------------ |
| `BASES_DEV_API_KEY` | Bearer token for the `dev.bas.es` API (creates tunnel + DNS) |

### How to run

```bash
BASES_DEV_API_KEY=zzz bash scripts/provision-bases.sh myinstance
```

Run from the root of the bases repository.

---

## deploy-bases.sh

Fast dev iteration — rebuilds the bases binary on the host and hot-swaps it in a running VM.

### How to run

```bash
bash scripts/deploy-bases.sh <basename>
```

Run from the root of the bases repository. The VM must already exist and `bases.service` must be running.

---

## bases.yaml config reference

bases defaults to reading config from /etc/bases.yaml to specify a different
path pass -c/--config to the bases binary

```
bases -c /tmp/bases.yaml serve
```

The file is YAML. The provisioning script writes a template to `/etc/bases.yaml` inside the VM.

| Field         | Required | Description                                                     |
| ------------- | -------- | --------------------------------------------------------------- |
| `domain`      | Yes      | Root domain; bases builds subdomains as `<name>.<domain>`       |
| `db`          | Yes      | Absolute path to the SQLite database file; created on first run |
| `listen`      | Yes      | `host:port` the bases UI binds to                               |
| `sources_dir` | No       | Base path for git-cloned repos from URL-based installs          |

**Example `/etc/bases.yaml`:**

```yaml
domain: your.bas.es
db: /var/lib/bases/bases.db
listen: 0.0.0.0:8090
sources_dir: /var/lib/bases/sources
```
