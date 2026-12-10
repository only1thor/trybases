# bases

bases is a self-hosted service management tool. It runs each service inside an
[Incus](https://linuxcontainers.org/incus/) container, routes traffic through
[Caddy](https://caddyserver.com/), and describes everything about a service —
its image, ports, environment, and lifecycle scripts — in a single `Basefile`.

---

## Prerequisites

- **Go 1.24+** — for building the binary inside bases-dev
- **Incus** — bases-dev must have Incus installed and running
- **Caddy** — two instances: one on the host (terminates TLS, proxies the bases
  UI), one on bases-dev (managed automatically by bases for per-service routing)
- **SQLite** — no setup needed; bases creates the database file on first run

---

## Config file

bases reads a YAML config file on startup. Three fields are required:

```yaml
domain: example.com
db: /var/lib/bases/bases.db
listen: :8090
```

- `domain` — root domain for services (e.g. a service named `wiki` gets
  subdomain `wiki.example.com`)
- `db` — path to the SQLite database file (created automatically)
- `listen` — address bases's HTTP server binds to

---

## Building

bases must be built **inside the bases-dev Incus VM**, where the source is
live-mounted at `/home/bases/src`:
See [dev setup instructions](scripts/README.md) for getting the dev environment
up and running.

```sh
cd /home/bases/src
go build -buildvcs=false -o /usr/local/bin/bases ./cmd/bases/
```

---

## Running bases

Start the web server:

```sh
bases /etc/bases.yaml serve
```

bases binds to the `listen` address from the config and serves the management
UI. Keep it running in the background (e.g. with `nohup` or a service manager).

---

## Writing a Basefile

A `Basefile` is a YAML file that lives in your service's source directory. It
tells bases everything it needs to deploy and run the service.

```yaml
name: wiki
description: A simple markdown wiki
image: ubuntu:24.04
port: 3000
auth: none
data:
  - data
env:
  DOCS_DIR: /var/lib/bases/wiki/data
  PORT: "3000"
tasks:
  install: |
    apt-get update -y && apt-get install -y curl
    curl -fsSL https://example.com/wiki-install.sh | sh
  start: |
    wiki --docs /var/lib/bases/wiki/data --port 3000
```

**Key fields:**

| Field           | Description                                                                |
| --------------- | -------------------------------------------------------------------------- |
| `name`          | Unique service name. Also used as the container name and subdomain prefix. |
| `image`         | Incus image reference (e.g. `ubuntu:24.04`).                               |
| `port`          | Port the service listens on inside the container.                          |
| `auth`          | Authentication mode. `none` means publicly accessible.                     |
| `data`          | List of data subdirectories created under `/var/lib/bases/<name>/`.        |
| `env`           | Environment variables injected into the container.                         |
| `tasks.install` | Shell commands run once at install time.                                   |
| `tasks.start`   | Shell commands run at start time (fire-and-forget via `nohup`).            |

See [`docs/basefile.md`](docs/basefile.md) for the full field reference,
including the `version`, `data`, and `backup:*` task fields.

---

## Installing a service

Point bases at a directory that contains a `Basefile`:

```sh
bases /etc/bases.yaml install /path/to/service
```

bases will prompt you to confirm the subdomain (defaulting to
`<name>.<domain>`), then:

1. Create an Incus container from the specified image
2. Inject environment variables
3. Create data directories
4. Run the `install` task
5. Add a Caddy route so the service is immediately reachable
6. Run the `start` task in the background

You can also do installation through the web ui.

---

## Start, stop, destroy

After a service is installed, use these commands to manage its lifecycle:

```sh
bases /etc/bases.yaml start <name>
bases /etc/bases.yaml stop <name>
bases /etc/bases.yaml destroy <name>
```

- **start** — starts the container, waits for an IP, re-adds the Caddy route,
  and runs the `start` task
- **stop** — gracefully stops the container and removes the Caddy route
- **destroy** — stops and deletes the container, removes the Caddy route, and
  deletes the DB record

> `destroy` does **not** remove data directories under `/var/lib/bases/<name>/`.
> Clean those up manually when you're sure you no longer need them.

---

## Caddy setup

bases uses two Caddy instances:

**On the host (e.g. servo)** — add two entries to your Caddyfile: one for the
bases management UI and one wildcard entry to forward all service subdomain
traffic to bases-dev's Caddy:

```
bases.example.com {
    reverse_proxy <bases-dev-ip>:8090
}

*.bases.example.com {
    reverse_proxy <bases-dev-ip>:8080
}
```

Replace `<bases-dev-ip>` with bases-dev's IP on your network. Port `8090` should
match your bases `listen` config. Port `8080` is where bases-dev's Caddy
instance listens for per-service routing.

> Both entries are required. Without the `*.bases.example.com` wildcard, service
> subdomain requests (e.g. `https://marki.bases.example.com`) will not reach
> bases-dev's Caddy and will show the wrong page.

**On bases-dev** — you don't need to touch this. bases drives Caddy's admin API
(`localhost:2019`) automatically when services are installed, started, stopped,
or destroyed. Per-service routing is fully managed.
