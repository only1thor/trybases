# Basefile Reference

A Basefile is a YAML file at the root of a service repository that declares everything bases needs to install and run the service. The file is always named `Basefile` (no extension). bases reads it during installation and whenever the service is started or managed.

This document is the full field reference for third-party developers who want their application to be installable via bases.

---

## Field reference

| Field | Required | Type | Description |
|-------|----------|------|-------------|
| `name` | Yes | string | Service name — lowercase alphanumeric and hyphens only |
| `description` | No | string | Human-readable description |
| `version` | Required for URL installs | string | A git tag present in the repository |
| `image` | Yes | string | A valid Incus image reference |
| `port` | Yes | integer | A single TCP port number (1–65535) |
| `env` | No | map (string → string) | Static environment variables |
| `health` | No | string | Health check URL path inside the container |
| `logs` | No | list of strings | Log file paths inside the container to tail |
| `setup` | No | object | bases-managed wiring: auth, data directories, URL injection |
| `setup.base_url` | No | string | Env var name for the service's public URL (default: `BASE_URL`) |
| `setup.auth.type` | No | string | `oidc` to enable OIDC authentication |
| `setup.auth.callback_path` | No | string | OAuth2 callback path (default: `/auth/callback`) |
| `setup.auth.env` | No | object | Override the injected OIDC environment variable names |
| `setup.data` | No | list | Persistent data directories to bind-mount into the container |
| `tasks` | No | map (string → string or list) | `install`, `start`, `backup:*` |

### `name`

**Required.** The service name. Used as the Incus container name, the default subdomain prefix (`<name>.<domain>`), and the data directory name under `/var/lib/bases/`.

Constraints: lowercase alphanumeric characters and hyphens only. No dots, underscores, slashes, or uppercase letters. Must not be empty.

```yaml
name: myapp        # valid
name: my-app       # valid
name: my_app       # invalid — underscore not allowed
name: MyApp        # invalid — uppercase not allowed
```

### `description`

**Optional.** A human-readable description of the service. Displayed in the bases web UI. Has no effect on behaviour.

### `version`

**Required for URL-based installs; optional for local installs.** When bases installs a service from a git URL, it checks out this tag before reading the Basefile. The value must be a git tag present in the repository at install time.

For local installs (`bases install /path/to/project`), the `version` field is accepted but ignored — bases reads the Basefile directly from the filesystem.

### `image`

**Required.** The Incus container image to use for the service container. Must be a valid Incus image reference, such as `ubuntu:24.04`.

### `port`

**Required.** The TCP port the service listens on inside the container. bases configures Caddy to route the service subdomain to `<container-ip>:<port>`.

### `env`

**Optional.** Static environment variables injected into the container at every start. Keys and values are arbitrary strings.

Do not declare OIDC variables here when `setup.auth.type: oidc` — bases injects them automatically. See [Environment variables](#environment-variables).

```yaml
env:
  APP_ENV: production
  LOG_LEVEL: info
```

### `health`

**Optional.** A URL path inside the container that bases polls to determine whether the service is healthy, e.g. `/healthz`. When omitted, no health checking is performed.

```yaml
health: /healthz
```

### `logs`

**Optional.** A list of absolute log file paths inside the container that bases tails and exposes in the web UI.

```yaml
logs:
  - /var/log/myapp/app.log
  - /var/log/myapp/error.log
```

### `setup`

**Optional.** Declares bases-managed install-time wiring: authentication, persistent data directories, and the public URL environment variable. All sub-fields are optional.

```yaml
setup:
  base_url: APP_URL       # optional — defaults to BASE_URL
  auth:
    type: oidc
  data:
    - db                  # string shorthand
    - name: uploads       # long form with explicit mount path
      path: /srv/uploads
```

#### `setup.base_url`

The name of the environment variable bases injects with the service's public URL (`https://<subdomain>`). Defaults to `BASE_URL`.

#### `setup.auth`

Configures bases-managed authentication.

- `type` — `oidc` to enable OIDC. When set, bases registers an OIDC client in Pocket ID and injects credentials into the container at every start. Any other value (or omitting the field) disables managed auth.
- `callback_path` — the OAuth2 callback path bases uses when constructing the callback URL. Defaults to `/auth/callback`. Only used when `type: oidc`.
- `env` — overrides the environment variable names used to inject OIDC credentials. See [OIDC variables](#oidc-variables-injected-automatically) for defaults.

#### `setup.data`

A list of persistent data directories. For each entry, bases:
1. Creates the directory `/var/lib/bases/<name>/<entry-name>/` on the host (if it does not exist).
2. Bind-mounts it into the container at the entry's `path`.

Data directories persist across restarts, upgrades, and reinstalls. They are not removed when a service is destroyed.

Each entry is declared in one of two forms:

**String shorthand** — just the directory name. The container mount path defaults to `/data/<name>`.

```yaml
setup:
  data:
    - db
    - config
```

**Long form** — explicit name and container mount path.

```yaml
setup:
  data:
    - name: db
      path: /var/lib/bases/myapp/db
    - name: uploads
      path: /srv/uploads
```

The `name` field follows the same format constraints as the top-level `name` field (lowercase alphanumeric and hyphens only).

### `tasks`

**Optional.** Lifecycle commands. Each value is a shell script — either a single string or a list of strings — run as root inside the container using `sh -c`. See [The tasks section](#the-tasks-section) for details.

---

## The tasks section

Tasks are shell scripts declared under the `tasks` key. bases runs them inside the container as root using `sh -c`.

**Recognised task keys:**

| Key | When bases runs it |
|-----|--------------------|
| `install` | Once, immediately after the container is first started during installation. Use this to install packages, run database migrations, and perform any one-time setup. |
| `start` | Each time the service is started or restarted. bases runs this in the background (`nohup`); it does not wait for it to exit. Use this to launch the service process. **The start task must exit.** If your service is a long-running daemon, use `systemctl enable --now` rather than invoking the binary directly. A hanging start task will block installation until cancelled. |
| `backup:*` | Any key beginning with `backup:` followed by a non-empty label (e.g. `backup:db`, `backup:config`). bases runs all backup tasks in declaration order before copying data directories during a backup operation. |

Unknown task keys are rejected at parse time.

**Task body syntax.** A task value is either a multiline string (YAML block scalar `|`) or a YAML list of strings. Both forms run each line with `sh -c`.

```yaml
tasks:
  # Multiline string form (block scalar)
  install: |
    apt-get update -y
    apt-get install -y myapp
    myapp init --data-dir /var/lib/bases/myapp/db

  # List form
  start:
    - systemctl enable --now myapp

  backup:db: |
    myapp dump --output /var/lib/bases/myapp/db/backup.sql
```

---

## Environment variables

### Static variables (`env` block)

Static environment variables declared in the `env` block are injected into the container at every start:

```yaml
env:
  APP_ENV: production
  LOG_LEVEL: info
```

### `BASE_URL` (injected automatically)

bases always injects the service's public URL into the container as an environment variable. The variable name defaults to `BASE_URL` and can be changed with `setup.base_url`:

```yaml
setup:
  base_url: APP_URL   # injected as APP_URL instead of BASE_URL
```

### OIDC variables (injected automatically)

When `setup.auth.type: oidc`, bases registers an OIDC client in Pocket ID and injects the following environment variables into the container automatically. Do not declare these in the `env` block.

| Variable | Default name | Override via |
|----------|-------------|--------------|
| Issuer URL | `OIDC_ISSUER` | `setup.auth.env.issuer` |
| Client ID | `OIDC_CLIENT_ID` | `setup.auth.env.client_id` |
| Client secret | `OIDC_CLIENT_SECRET` | `setup.auth.env.client_secret` |
| Callback URL | `OIDC_CALLBACK_URL` | `setup.auth.env.callback_url` |

To use non-standard variable names expected by your application:

```yaml
setup:
  auth:
    type: oidc
    callback_path: /oauth/callback
    env:
      issuer: MY_ISSUER_URL
      client_id: MY_CLIENT_ID
      client_secret: MY_CLIENT_SECRET
      callback_url: MY_CALLBACK_URL
```

---

## Complete example

The following Basefile uses all required fields and one instance of each optional field. It is also available as a standalone parseable file at [`docs/example/Basefile`](example/Basefile).

```yaml
name: myapp
description: My example application
version: 1.0.0
image: ubuntu:24.04
port: 8080

env:
  APP_ENV: production

setup:
  data:
    - name: data
      path: /var/lib/bases/myapp/data

tasks:
  install: |
    apt-get update -y
    apt-get install -y myapp
    myapp init --data-dir /var/lib/bases/myapp/data
  start: |
    myapp serve --port 8080 --data-dir /var/lib/bases/myapp/data
```

A full-featured example using every field — `setup.auth`, multiple data entries, backup tasks, custom OIDC variable names, `health`, and `logs` — is available at [`docs/full-example/Basefile`](full-example/Basefile).

---

## Getting started

### 1. Create a Basefile

Create a file named `Basefile` (no extension) at the root of your project repository.

### 2. Add the required fields

Every Basefile must declare `name`, `image`, and `port`:

```yaml
name: myapp
image: ubuntu:24.04
port: 8080
```

### 3. Add optional fields

Add `description`, `version`, `env`, `health`, `logs`, `setup`, and `tasks` as needed:

```yaml
name: myapp
description: My example application
version: 1.0.0
image: ubuntu:24.04
port: 8080

health: /healthz

setup:
  auth:
    type: oidc
  data:
    - db

tasks:
  install: |
    apt-get update -y
    apt-get install -y myapp
  start: |
    myapp serve --port 8080
```

### 4. Install locally

Run the bases install command, pointing it at your project directory:

```
bases /path/to/bases.yaml install /path/to/your/project
```

bases will read the Basefile, prompt you to confirm the subdomain (defaulting to `<name>.<domain>`), create the container, run the `install` task, and register the service.

### 5. Verify the service is reachable

Once installation completes, the service is available at:

```
https://<name>.<domain>
```

where `<domain>` is the root domain configured in your bases config file.

For URL-based installs (installing directly from a git repository), the `version` field is required and must match a git tag in the repository. See the [`version` field reference](#version) for details.
