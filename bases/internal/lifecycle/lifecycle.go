package lifecycle

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"bases/internal/authstore"
	"bases/internal/basefile"
	"bases/internal/incus"
)

// ErrServiceNotFound is returned when an operation targets a service that does not exist.
var ErrServiceNotFound = errors.New("service not found")

// ErrAlreadyRunning is returned when Start is called on a service that is already running.
var ErrAlreadyRunning = errors.New("service already running")

// ErrAlreadyStopped is returned when Stop is called on a service that is already stopped.
var ErrAlreadyStopped = errors.New("service already stopped")

// ErrStartTaskFailed is returned when the start task exits non-zero shortly after launch.
var ErrStartTaskFailed = errors.New("start task failed")

// StartLogPath is the file inside the container that captures start task output.
const StartLogPath = "/var/log/bases-start.log"

// IncusClient is the subset of incus.Client used by the lifecycle flow.
type IncusClient interface {
	State(ctx context.Context, name string) (string, error)
	Start(ctx context.Context, name string) error
	Stop(ctx context.Context, name string, force bool) error
	Destroy(ctx context.Context, name string) error
	WaitForIP(ctx context.Context, name string, timeout time.Duration) (string, error)
	Exec(ctx context.Context, name string, command []string) (stdout, stderr string, exitCode int, err error)
}

// CaddyClient is the subset of caddy.Client used by the lifecycle flow.
type CaddyClient interface {
	AddRoute(ctx context.Context, name, subdomain, target string) error
	AddStoppedRoute(ctx context.Context, subdomain, name, hostPort string) error
	RemoveRoute(ctx context.Context, name string) error
	RegisterMgmtRoute(ctx context.Context, domain, listenPort string) error
}

// Deps holds the adapter dependencies for lifecycle operations.
type Deps struct {
	Incus       IncusClient
	Caddy       CaddyClient
	DB          *sql.DB
	HostPort    string                     // port bases listens on, used for stopped-page routing
	SourcesDir  string                     // base path for git-cloned sources; used by Destroy to remove clone dirs
	OIDCClients *authstore.OIDCClientStore // optional; if set, client row deleted on Destroy
}

// Start starts a stopped service: parse Basefile → container start → wait for IP
// → add Caddy route → launch and verify start task → update DB status to "running".
//
// The Basefile is parsed before the container is touched so that a missing
// source directory or invalid Basefile fails cleanly with nothing changed.
// Any failure after the container start rolls back: the container is stopped,
// the stopped-page route is (re)installed, and the DB status stays "stopped",
// so route, container, and DB never diverge.
func Start(ctx context.Context, name string, deps Deps, progress func(string)) error {
	var subdomain, sourcePath, status string
	err := deps.DB.QueryRowContext(ctx,
		"SELECT subdomain, source_path, status FROM services WHERE name=?", name,
	).Scan(&subdomain, &sourcePath, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("service %q: %w", name, ErrServiceNotFound)
	}
	if err != nil {
		return fmt.Errorf("looking up service %q: %w", name, err)
	}

	// Parse the Basefile first: it needs no container, and failing here leaves
	// everything untouched.
	bf, err := basefile.Parse(sourcePath)
	if err != nil {
		return fmt.Errorf("parsing Basefile for %q: %w", name, err)
	}

	state, err := deps.Incus.State(ctx, name)
	if err != nil {
		return fmt.Errorf("getting container state for %q: %w", name, err)
	}
	if state != "Running" {
		progress(fmt.Sprintf("Starting container %q...", name))
		if err = deps.Incus.Start(ctx, name); err != nil {
			return fmt.Errorf("starting container %q: %w", name, err)
		}
	}

	// rollback restores the stopped state after a failure beyond this point:
	// stop the container and re-upsert the stopped-page route (both
	// best-effort, logged on failure) so route, container, and DB status
	// ("stopped", unchanged) agree again.
	rollback := func(cause error) error {
		progress("Start failed; rolling back...")
		if stopErr := deps.Incus.Stop(context.WithoutCancel(ctx), name, false); stopErr != nil {
			log.Printf("warning: rollback could not stop container %q: %v", name, stopErr)
		}
		if routeErr := deps.Caddy.AddStoppedRoute(context.WithoutCancel(ctx), subdomain, name, deps.HostPort); routeErr != nil {
			log.Printf("warning: rollback could not restore stopped route for %q: %v", name, routeErr)
		}
		return cause
	}

	progress("Waiting for container IP address...")
	ip, err := deps.Incus.WaitForIP(ctx, name, 60*time.Second)
	if err != nil {
		return rollback(fmt.Errorf("waiting for IP on %q: %w", name, err))
	}

	target := fmt.Sprintf("%s:%d", ip, bf.Port)
	progress(fmt.Sprintf("Adding Caddy route %s → %s...", subdomain, target))
	if err = deps.Caddy.AddRoute(ctx, name, subdomain, target); err != nil {
		return rollback(fmt.Errorf("adding Caddy route for %q: %w", name, err))
	}

	startScript := taskScript(bf, "start")
	if startScript != "" {
		progress(fmt.Sprintf("Launching start task (output: %s)...", StartLogPath))
		exitCode, execErr := LaunchStartTask(ctx, deps.Incus, name, startScript)
		if execErr != nil {
			return rollback(fmt.Errorf("start task exec for %q: %w", name, execErr))
		}
		if exitCode != 0 {
			return rollback(fmt.Errorf(
				"start task for %q exited %d shortly after launch (see %s inside the container): %w",
				name, exitCode, StartLogPath, ErrStartTaskFailed))
		}
	}

	_, err = deps.DB.ExecContext(ctx, "UPDATE services SET status='running', started_at=datetime('now') WHERE name=?", name)
	if err != nil {
		return rollback(fmt.Errorf("updating status for %q: %w", name, err))
	}

	progress(fmt.Sprintf("Service %q is running at %s.", name, subdomain))
	return nil
}

// Execer is the part of the container client LaunchStartTask needs.
type Execer interface {
	Exec(ctx context.Context, name string, command []string) (stdout, stderr string, exitCode int, err error)
}

// LaunchStartTask launches the start task in the background inside the
// container and briefly watches it: if the task exits within the ~2s grace
// period, its exit code is returned; if it is still running afterwards it is
// assumed healthy and 0 is returned. Output is captured in StartLogPath.
// This keeps long-running start commands non-blocking while still surfacing
// scripts that die immediately (bad config, missing binary, ...).
func LaunchStartTask(ctx context.Context, client Execer, name, script string) (int, error) {
	wrapped := fmt.Sprintf(`nohup sh -c %s > %s 2>&1 &
pid=$!
i=0
while [ "$i" -lt 2 ]; do
	sleep 1
	if ! kill -0 "$pid" 2>/dev/null; then
		wait "$pid"
		exit $?
	fi
	i=$((i+1))
done
exit 0`, shellQuote(script), StartLogPath)
	_, _, exitCode, err := client.Exec(ctx, name, []string{"sh", "-c", wrapped})
	return exitCode, err
}

// Stop stops a running service: add stopped-page Caddy route → container stop
// → update DB status to "stopped".
//
// The route is swapped before the container is stopped so traffic never points
// at a dead container IP. If the route swap fails, nothing has changed and the
// service keeps running. If the container stop fails after the swap, the DB is
// still set to "stopped" so it matches the user-visible route; the diverged
// (still-running) container is reconciled by a later Stop or Start, both of
// which check the real container state.
func Stop(ctx context.Context, name string, deps Deps, progress func(string)) error {
	var subdomain, status string
	err := deps.DB.QueryRowContext(ctx,
		"SELECT subdomain, status FROM services WHERE name=?", name,
	).Scan(&subdomain, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("service %q: %w", name, ErrServiceNotFound)
	}
	if err != nil {
		return fmt.Errorf("looking up service %q: %w", name, err)
	}
	if status == "stopped" {
		state, stateErr := deps.Incus.State(ctx, name)
		if stateErr != nil {
			return fmt.Errorf("getting container state for %q: %w", name, stateErr)
		}
		if state != "Running" {
			return fmt.Errorf("service %q: %w", name, ErrAlreadyStopped)
		}
		// Container is running despite DB saying stopped — fall through to stop it.
	}

	progress("Adding stopped-page Caddy route...")
	if err = deps.Caddy.AddStoppedRoute(ctx, subdomain, name, deps.HostPort); err != nil {
		return fmt.Errorf("adding stopped route for %q: %w", name, err)
	}

	progress(fmt.Sprintf("Stopping container %q...", name))
	if stopErr := deps.Incus.Stop(ctx, name, false); stopErr != nil {
		// The stopped route is already in place: record "stopped" so the DB
		// matches what users see; the still-running container is reconciled by
		// a later Stop or Start.
		if _, dbErr := deps.DB.ExecContext(ctx,
			"UPDATE services SET status='stopped', started_at=NULL WHERE name=?", name); dbErr != nil {
			log.Printf("warning: could not update status for %q after stop failure: %v", name, dbErr)
		}
		return fmt.Errorf("stopping container %q (stopped route installed; container may still be running): %w", name, stopErr)
	}

	_, err = deps.DB.ExecContext(ctx, "UPDATE services SET status='stopped', started_at=NULL WHERE name=?", name)
	if err != nil {
		return fmt.Errorf("updating status for %q: %w", name, err)
	}

	progress(fmt.Sprintf("Service %q stopped.", name))
	return nil
}

// Destroy permanently removes a service: force-stop container → destroy container →
// remove Caddy route (best-effort) → delete DB record → remove clone dir if URL-installed.
// Data directories for local-path installs are left in place for the operator to remove manually.
func Destroy(ctx context.Context, name string, deps Deps, progress func(string)) error {
	var sourcePath string
	err := deps.DB.QueryRowContext(ctx,
		"SELECT source_path FROM services WHERE name=?", name,
	).Scan(&sourcePath)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("service %q: %w", name, ErrServiceNotFound)
	}
	if err != nil {
		return fmt.Errorf("looking up service %q: %w", name, err)
	}

	// Force-stop: graceful-stop hangs must not block destruction. Already-stopped
	// is treated as success by the Incus client; a missing container is fine too
	// since Destroy tolerates it below. Any other failure is surfaced rather than
	// letting Destroy fail later with a confusing "instance is running" error.
	progress(fmt.Sprintf("Stopping container %q...", name))
	if stopErr := deps.Incus.Stop(ctx, name, true); stopErr != nil && !incus.IsContainerNotFound(stopErr) {
		return fmt.Errorf("stopping container %q before destroy: %w", name, stopErr)
	}

	progress(fmt.Sprintf("Destroying container %q...", name))
	if err = deps.Incus.Destroy(ctx, name); err != nil && !incus.IsContainerNotFound(err) {
		return fmt.Errorf("destroying container %q: %w", name, err)
	}

	progress("Removing Caddy route...")
	if err = deps.Caddy.RemoveRoute(ctx, name); err != nil {
		// Best-effort: container is gone, log warning but continue.
		progress(fmt.Sprintf("Warning: could not remove Caddy route for %q: %v", name, err))
	}

	_, err = deps.DB.ExecContext(ctx, "DELETE FROM services WHERE name=?", name)
	if err != nil {
		return fmt.Errorf("deleting DB record for %q: %w", name, err)
	}

	// Remove OIDC client credentials for auth:oidc services (best-effort).
	if deps.OIDCClients != nil {
		if delErr := deps.OIDCClients.Delete(ctx, name); delErr != nil {
			log.Printf("warning: could not delete OIDC client for %q: %v", name, delErr)
		}
	}

	// Remove the git clone directory for URL-installed services (best-effort).
	sourcesDir := deps.SourcesDir
	if sourcesDir == "" {
		sourcesDir = "/var/lib/bases/sources"
	}
	if sourcePath != "" && strings.HasPrefix(sourcePath, sourcesDir+"/") {
		progress(fmt.Sprintf("Removing source clone at %s...", sourcePath))
		if err := os.RemoveAll(sourcePath); err != nil {
			log.Printf("warning: could not remove source clone for %q at %s: %v", name, sourcePath, err)
		}
	}

	progress(fmt.Sprintf("Service %q destroyed.", name))
	return nil
}

func taskScript(bf *basefile.Basefile, key string) string {
	for _, t := range bf.Tasks {
		if t.Key == key {
			return strings.Join(t.Commands, "\n")
		}
	}
	return ""
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

// Resume starts every service recorded as running whose container is not
// running, e.g. after the machine rebooted (the guest runtime in the browser
// demo, where a page reload reboots). Failures are reported through progress
// and do not stop the others.
func Resume(ctx context.Context, deps Deps, progress func(string)) {
	rows, err := deps.DB.QueryContext(ctx, "SELECT name FROM services WHERE status='running' ORDER BY name")
	if err != nil {
		progress(fmt.Sprintf("resume: listing services: %v", err))
		return
	}
	var names []string
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil {
			names = append(names, n)
		}
	}
	if err := rows.Err(); err != nil {
		progress(fmt.Sprintf("resume: listing services: %v", err))
	}
	_ = rows.Close()
	for _, name := range names {
		state, err := deps.Incus.State(ctx, name)
		if err != nil {
			progress(fmt.Sprintf("resume %s: %v", name, err))
			continue
		}
		if state == "Running" {
			continue
		}
		progress(fmt.Sprintf("resume: starting %s", name))
		if err := Start(ctx, name, deps, progress); err != nil {
			progress(fmt.Sprintf("resume %s: %v", name, err))
		}
	}
}
