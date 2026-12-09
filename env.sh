# Source this: sets up repo-local toolchains and caches (sandbox-friendly).
R="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
X="$R/.cache/xdg"
export PATH="$R/.tools/bin:$PATH" GOTOOLCHAIN=local GOPATH="$R/.cache/go" GOMODCACHE="$R/.cache/go/mod" GOCACHE="$R/.cache/go/build" GOFLAGS=-mod=mod
export XDG_DATA_HOME="$X/data" XDG_CACHE_HOME="$X/cache" XDG_STATE_HOME="$X/state" XDG_CONFIG_HOME="$X/config" XDG_RUNTIME_DIR="$X/run" PNPM_HOME="$X/pnpm-home" TMPDIR="$X/tmp"
export npm_config_store_dir="$R/.cache/pnpm-store"
mkdir -p "$XDG_DATA_HOME" "$XDG_CACHE_HOME" "$XDG_STATE_HOME" "$XDG_CONFIG_HOME" "$XDG_RUNTIME_DIR" "$TMPDIR"
