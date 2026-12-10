package install

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"bases/internal/authstore"
	"bases/internal/basefile"
	"bases/internal/datadir"
	"bases/internal/lifecycle"
)

// ErrSubdomainInUse is returned when the requested subdomain is already taken.
var ErrSubdomainInUse = errors.New("subdomain already in use")

// ErrInstallTaskFailed is returned when the install task exits with a non-zero code.
var ErrInstallTaskFailed = errors.New("install task failed")

// ErrStartTaskFailed is returned when the start task exits with a non-zero code.
var ErrStartTaskFailed = errors.New("start task failed")

// ErrEmptyName is returned when a name parameter is required but empty.
var ErrEmptyName = errors.New("name must not be empty")

// ErrNoIssuer is returned when a service requires OIDC auth but no issuer URL
// is configured in install.Config.
var ErrNoIssuer = errors.New("OIDC auth requires an issuer URL (embedded_auth.issuer not configured)")

// IncusClient is the subset of incus.Client used by the install flow.
type IncusClient interface {
	Create(ctx context.Context, name, image string) error
	SetEnv(ctx context.Context, name string, env map[string]string) error
	AddDisk(ctx context.Context, name, diskName, source, target string) error
	Start(ctx context.Context, name string) error
	WaitForIP(ctx context.Context, name string, timeout time.Duration) (string, error)
	Exec(ctx context.Context, name string, command []string) (stdout, stderr string, exitCode int, err error)
	Stop(ctx context.Context, name string, force bool) error
	Destroy(ctx context.Context, name string) error
	Exists(ctx context.Context, name string) (bool, error)
	ReadFile(name, path string) ([]byte, error)
	GetContainerEnv(ctx context.Context, name string) (map[string]string, error)
	GetIP(ctx context.Context, name string) (string, error)
	SetIDMap(ctx context.Context, name string, uid, gid int) error
}

// CaddyClient is the subset of caddy.Client used by the install flow.
type CaddyClient interface {
	AddRoute(ctx context.Context, name, subdomain, target string) error
	RemoveRoute(ctx context.Context, name string) error
	RegisterMgmtRoute(ctx context.Context, domain, listenPort string) error
}

// Config holds install-time configuration derived from bases' config file.
type Config struct {
	DataBase   string // base path for data directories, e.g. "/var/lib/bases"
	CaddyURL   string // Caddy admin API URL, e.g. "http://localhost:2019"
	Domain     string // root domain, e.g. "bases.fismen.no"
	SourcesDir string // base path for git-cloned service sources, e.g. "/var/lib/bases/sources"
	Issuer     string // embedded OIDC provider issuer URL, e.g. "https://bases.fismen.no"
	OwnerUID   int
	OwnerGID   int

	// ServiceURL returns the public URL of a service (BASE_URL, and the base of
	// its OIDC redirect URI). Defaults to "https://" + subdomain; the guest
	// runtime serves services under a path instead.
	ServiceURL func(name, subdomain string) string

	// ParseURL is called when the source is a git URL (permanent clone).
	// Defaults to basefile.ParseFromURL. Inject in tests to avoid real clones.
	ParseURL func(ctx context.Context, url, sourcesDir string) (*basefile.Basefile, string, error)

	// ParseURLPreview is called by the server preview step.
	// Defaults to basefile.ParseFromURLPreview. Inject in tests to avoid real clones.
	ParseURLPreview func(ctx context.Context, url, cloneRoot string) (*basefile.Basefile, error)

	// ParseLocalPath parses a Basefile from a local directory.
	// Defaults to basefile.Parse. Inject in tests to return a canned Basefile.
	ParseLocalPath func(path string) (*basefile.Basefile, error)

	// ChownFn is called to chown data directories. Defaults to os.Lchown.
	// Inject a no-op in tests to avoid requiring root privileges.
	ChownFn func(path string, uid, gid int) error

	// RunFunc overrides the install execution. Defaults to Run (this package).
	// Inject in tests to control install timing without real Incus/Caddy.
	RunFunc func(ctx context.Context, source, subdomain string, cfg Config, deps Deps, progress func(string)) error
}

// Deps holds the adapter dependencies for the install flow.
type Deps struct {
	Incus       IncusClient
	Caddy       CaddyClient
	DB          *sql.DB
	OIDCClients *authstore.OIDCClientStore // optional; if set, called for auth:oidc services
}

// Run executes the full install flow for the given service.
// source is either a local directory path or a git URL.
// subdomain is the full hostname (e.g. "marki.bases.fismen.no"), confirmed by the caller.
// progress is called with a human-readable status line for each step.
func Run(ctx context.Context, source, subdomain string, cfg Config, deps Deps, progress func(string)) error {
	// Check subdomain uniqueness before parsing: for git URLs, parseSource
	// creates the permanent clone, which must not happen if the install is
	// doomed to fail anyway.
	var existing int
	err := deps.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM services WHERE subdomain=?", subdomain).Scan(&existing)
	if err != nil {
		return fmt.Errorf("checking subdomain uniqueness: %w", err)
	}
	if existing > 0 {
		return fmt.Errorf("%w: %s", ErrSubdomainInUse, subdomain)
	}

	cloned := basefile.IsGitURL(source)
	bf, sourcePath, err := parseSource(ctx, source, cfg)
	if err != nil {
		return err
	}
	return run(ctx, bf, sourcePath, cloned, subdomain, cfg, deps, progress)
}

// parseSource resolves source to a Basefile and a local directory path.
func parseSource(ctx context.Context, source string, cfg Config) (*basefile.Basefile, string, error) {
	if basefile.IsGitURL(source) {
		return parseURLSource(ctx, source, cfg)
	}
	return parseLocalSource(source, cfg)
}

func parseURLSource(ctx context.Context, source string, cfg Config) (*basefile.Basefile, string, error) {
	parseURL := cfg.ParseURL
	if parseURL == nil {
		parseURL = basefile.ParseFromURL
	}
	sourcesDir := cfg.SourcesDir
	if sourcesDir == "" {
		sourcesDir = "/var/lib/bases/sources"
	}
	bf, sourcePath, err := parseURL(ctx, source, sourcesDir)
	if err != nil {
		return nil, "", fmt.Errorf("cloning %s: %w", source, err)
	}
	return bf, sourcePath, nil
}

func parseLocalSource(source string, cfg Config) (*basefile.Basefile, string, error) {
	parseLocal := cfg.ParseLocalPath
	if parseLocal == nil {
		parseLocal = basefile.Parse
	}
	bf, err := parseLocal(source)
	if err != nil {
		return nil, "", fmt.Errorf("parsing Basefile at %s: %w", source, err)
	}
	return bf, source, nil
}

// run executes the full install flow for the given service with a pre-parsed Basefile.
func run(ctx context.Context, bf *basefile.Basefile, sourcePath string, cloned bool, subdomain string, cfg Config, deps Deps, progress func(string)) error {
	// removeClone deletes the permanent git clone created by parseSource. Used
	// on failure paths so an aborted install does not leave an orphaned source
	// directory that makes the next attempt fail with SourceExistsError.
	removeClone := func() {
		if !cloned {
			return
		}
		if rmErr := os.RemoveAll(sourcePath); rmErr != nil {
			log.Printf("install: removing source clone %s: %v", sourcePath, rmErr)
			progress(fmt.Sprintf("Warning: could not remove source clone %s — remove it manually before retrying.", sourcePath))
		}
	}

	// 1. Pre-flight: detect orphaned containers/source dirs.
	// For git URL installs, ParseFromURL already verified the source dir was
	// absent before creating it; running StaleCheck here would always find the
	// just-created clone and falsely report stale state.
	if !cloned {
		stale, staleErr := StaleCheck(ctx, bf.Name, cfg.SourcesDir, deps.DB, deps.Incus)
		if staleErr != nil {
			return fmt.Errorf("pre-flight stale check: %w", staleErr)
		}
		if stale {
			return &basefile.SourceExistsError{Name: bf.Name}
		}
	}

	// 2. Guard: OIDC auth requires an issuer URL to be configured.
	if bf.Setup.Auth.Type == "oidc" && cfg.Issuer == "" {
		removeClone()
		return ErrNoIssuer
	}

	var (
		err              error
		containerCreated bool
		createdDataDirs  []string
		oidcCreated      bool
		caddyAdded       bool
	)

	rollback := func(origErr error) error {
		// The install may have failed because ctx was cancelled; cleanup calls
		// that take a context must still run.
		cleanupCtx := context.WithoutCancel(ctx)
		var leftover []string
		if caddyAdded {
			if rbErr := deps.Caddy.RemoveRoute(cleanupCtx, bf.Name); rbErr != nil {
				log.Printf("install rollback: removing Caddy route %q: %v", bf.Name, rbErr)
				leftover = append(leftover, "Caddy route")
			}
		}
		if containerCreated {
			if rbErr := deps.Incus.Stop(cleanupCtx, bf.Name, true); rbErr != nil {
				// May legitimately fail when the container never started.
				log.Printf("install rollback: stopping container %q: %v", bf.Name, rbErr)
			}
			if rbErr := deps.Incus.Destroy(cleanupCtx, bf.Name); rbErr != nil {
				log.Printf("install rollback: destroying container %q: %v", bf.Name, rbErr)
				leftover = append(leftover, "container "+bf.Name)
			}
		}
		if oidcCreated && deps.OIDCClients != nil {
			if rbErr := deps.OIDCClients.Delete(cleanupCtx, bf.Name); rbErr != nil {
				log.Printf("install rollback: deleting OIDC client %q: %v", bf.Name, rbErr)
				leftover = append(leftover, "OIDC client row")
			}
		}
		// Remove only the data directories this install created; directories
		// that pre-existed (e.g. data preserved across a destroy/reinstall
		// cycle) must survive a failed install.
		for _, dir := range createdDataDirs {
			if rbErr := os.RemoveAll(dir); rbErr != nil {
				log.Printf("install rollback: removing data directory %s: %v", dir, rbErr)
				leftover = append(leftover, "data directory "+dir)
			}
		}
		if cloned {
			if rbErr := os.RemoveAll(sourcePath); rbErr != nil {
				log.Printf("install rollback: removing source clone %s: %v", sourcePath, rbErr)
				leftover = append(leftover, "source clone "+sourcePath)
			}
		}
		if _, rbErr := deps.DB.ExecContext(cleanupCtx, "DELETE FROM services WHERE name=?", bf.Name); rbErr != nil {
			log.Printf("install rollback: deleting service row %q: %v", bf.Name, rbErr)
			leftover = append(leftover, "services DB row")
		}
		if len(leftover) > 0 {
			progress(fmt.Sprintf("Rollback incomplete — leftover state: %s. See server logs for details.", strings.Join(leftover, ", ")))
		}
		return origErr
	}

	// 3. Create container.
	progress(fmt.Sprintf("Creating container %q from %s...", bf.Name, bf.Image))
	if err = deps.Incus.Create(ctx, bf.Name, bf.Image); err != nil {
		return rollback(fmt.Errorf("creating container: %w", err))
	}
	containerCreated = true

	// 3b. Set raw.idmap so the owner's host UID maps into the container.
	if cfg.OwnerUID > 0 {
		progress("Configuring container UID mapping...")
		if err = deps.Incus.SetIDMap(ctx, bf.Name, cfg.OwnerUID, cfg.OwnerGID); err != nil {
			return rollback(fmt.Errorf("setting idmap: %w", err))
		}
	}

	// 4. Inject static environment variables.
	if len(bf.Env) > 0 {
		progress("Setting environment variables...")
		if err = deps.Incus.SetEnv(ctx, bf.Name, bf.Env); err != nil {
			return rollback(fmt.Errorf("setting env vars: %w", err))
		}
	}

	// 5. Create data directories on host and chown to Incus container root (uid 1000000).
	chownFn := cfg.ChownFn
	if chownFn == nil {
		chownFn = os.Lchown
	}
	if len(bf.Setup.Data) > 0 {
		progress("Creating data directories...")
		names := make([]string, len(bf.Setup.Data))
		for i, e := range bf.Setup.Data {
			names[i] = e.Name
		}
		// createdDataDirs is assigned even on error so rollback removes any
		// partially created directories (and nothing that pre-existed).
		createdDataDirs, err = datadir.Ensure(cfg.DataBase, bf.Name, names, cfg.OwnerUID, cfg.OwnerGID, chownFn)
		if err != nil {
			return rollback(fmt.Errorf("creating data directories: %w", err))
		}

		// 6. Bind-mount each data directory into the container (must be before Start).
		progress("Mounting data directories...")
		for _, entry := range bf.Setup.Data {
			diskName := bf.Name + "-" + entry.Name
			source := filepath.Join(cfg.DataBase, bf.Name, entry.Name)
			if err = deps.Incus.AddDisk(ctx, bf.Name, diskName, source, entry.Path); err != nil {
				return rollback(fmt.Errorf("adding disk %q: %w", diskName, err))
			}
		}
	}

	// 7. Inject BASE_URL (always — every service gets its public URL).
	serviceURL := cfg.URLFor(bf.Name, subdomain)
	baseURLVarName := bf.Setup.BaseURL
	progress("Injecting BASE_URL...")
	if err = deps.Incus.SetEnv(ctx, bf.Name, map[string]string{
		baseURLVarName: serviceURL,
	}); err != nil {
		return rollback(fmt.Errorf("setting BASE_URL: %w", err))
	}

	// 8. If OIDC auth: create client credentials and inject them before Start.
	if bf.Setup.Auth.Type == "oidc" && deps.OIDCClients != nil {
		progress("Registering OIDC client...")
		auth := bf.Setup.Auth
		redirectURI := serviceURL + auth.CallbackPath
		oidcClient, insertErr := deps.OIDCClients.Insert(ctx, bf.Name, redirectURI)
		if insertErr != nil {
			return rollback(fmt.Errorf("registering OIDC client: %w", insertErr))
		}
		oidcCreated = true
		oidcEnv := map[string]string{
			auth.Env.Issuer:       cfg.Issuer,
			auth.Env.ClientID:     oidcClient.ClientID,
			auth.Env.ClientSecret: oidcClient.ClientSecret,
			auth.Env.CallbackURL:  redirectURI,
		}
		progress("Injecting OIDC credentials...")
		if err = deps.Incus.SetEnv(ctx, bf.Name, oidcEnv); err != nil {
			return rollback(fmt.Errorf("setting OIDC env vars: %w", err))
		}
	}

	// 9. Start container.
	progress(fmt.Sprintf("Starting container %q...", bf.Name))
	if err = deps.Incus.Start(ctx, bf.Name); err != nil {
		return rollback(fmt.Errorf("starting container: %w", err))
	}

	// 10. Wait for IP.
	progress("Waiting for container IP address...")
	ip, err := deps.Incus.WaitForIP(ctx, bf.Name, 60*time.Second)
	if err != nil {
		return rollback(fmt.Errorf("waiting for IP: %w", err))
	}

	// 11. Run install task.
	installScript := taskScript(bf, "install")
	if installScript != "" {
		progress("Running install task...")
		var stdout, stderr string
		var exitCode int
		stdout, stderr, exitCode, err = deps.Incus.Exec(ctx, bf.Name, []string{"sh", "-c", installScript})
		if err != nil {
			return rollback(fmt.Errorf("install task exec: %w", err))
		}
		if exitCode != 0 {
			return rollback(&TaskFailureError{Task: TaskInstall, ExitCode: exitCode, Stdout: stdout, Stderr: stderr})
		}
	}

	// 12. Add Caddy route.
	target := fmt.Sprintf("%s:%d", ip, bf.Port)
	progress(fmt.Sprintf("Adding Caddy route %s → %s...", subdomain, target))
	if err = deps.Caddy.AddRoute(ctx, bf.Name, subdomain, target); err != nil {
		return rollback(fmt.Errorf("adding Caddy route: %w", err))
	}
	caddyAdded = true

	// 13. Run start task.
	status := "installed"
	startScript := taskScript(bf, "start")
	if startScript != "" {
		progress("Starting service...")
		var startOut, startErr string
		var startExit int
		// Launched in the background like lifecycle.Start: a start task that runs
		// the server in the foreground must not block the install.
		startExit, err = lifecycle.LaunchStartTask(ctx, deps.Incus, bf.Name, startScript)
		if err != nil {
			return rollback(fmt.Errorf("start task exec: %w", err))
		}
		if startExit != 0 {
			if log, readErr := deps.Incus.ReadFile(bf.Name, lifecycle.StartLogPath); readErr == nil {
				startOut = string(log)
			}
			return rollback(&TaskFailureError{Task: TaskStart, ExitCode: startExit, Stdout: startOut, Stderr: startErr})
		}
		status = "running"
	}

	// 14. Record in DB.
	if status == "running" {
		_, err = deps.DB.ExecContext(ctx,
			`INSERT INTO services (name, subdomain, source_path, image, status, started_at) VALUES (?,?,?,?,?,datetime('now'))`,
			bf.Name, subdomain, sourcePath, bf.Image, status)
	} else {
		_, err = deps.DB.ExecContext(ctx,
			`INSERT INTO services (name, subdomain, source_path, image, status) VALUES (?,?,?,?,?)`,
			bf.Name, subdomain, sourcePath, bf.Image, status)
	}
	if err != nil {
		return rollback(fmt.Errorf("recording service in DB: %w", err))
	}

	progress(fmt.Sprintf("Done. %s is %s at %s", bf.Name, status, subdomain))
	return nil
}

// taskScript returns the joined commands for the named task, or "" if absent.
func taskScript(bf *basefile.Basefile, key string) string {
	for _, t := range bf.Tasks {
		if t.Key == key {
			return strings.Join(t.Commands, "\n")
		}
	}
	return ""
}

// StaleCheck reports whether name represents a stale install: no services row
// exists for name AND at least one orphan condition is true (source directory
// exists on disk, or the Incus container already exists).
//
// sourcesDir may be empty; StaleCheck applies the "/var/lib/bases/sources"
// default internally.
func StaleCheck(ctx context.Context, name, sourcesDir string, db *sql.DB, incus IncusClient) (bool, error) {
	if sourcesDir == "" {
		sourcesDir = "/var/lib/bases/sources"
	}

	// Check whether at least one orphan condition is present.
	dirExists := false
	dest := filepath.Join(sourcesDir, name)
	if _, err := os.Stat(dest); err == nil {
		dirExists = true
	}

	containerExists, err := incus.Exists(ctx, name)
	if err != nil {
		return false, fmt.Errorf("checking container %q: %w", name, err)
	}

	if !dirExists && !containerExists {
		return false, nil
	}

	// At least one orphan exists — check whether the service is in the DB.
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM services WHERE name=?", name).Scan(&count); err != nil {
		return false, fmt.Errorf("checking stale state for %q: %w", name, err)
	}
	return count == 0, nil
}

// CleanupStale removes the source directory for name inside sourcesDir, then
// stops and destroys the Incus container if it exists. If the container does
// not exist, the stop+destroy step is skipped. If the container's existence
// cannot be determined, or it exists but cannot be destroyed, an error is
// returned so cleanup never reports success while the container survives.
func CleanupStale(ctx context.Context, name, sourcesDir string, incus IncusClient) error {
	if name == "" {
		return fmt.Errorf("CleanupStale: %w", ErrEmptyName)
	}
	dest := filepath.Join(sourcesDir, name)
	if err := os.RemoveAll(dest); err != nil {
		return fmt.Errorf("removing stale source dir %s: %w", dest, err)
	}
	exists, err := incus.Exists(ctx, name)
	if err != nil {
		return fmt.Errorf("checking stale container %q: %w", name, err)
	}
	if exists {
		if stopErr := incus.Stop(ctx, name, true); stopErr != nil {
			// May legitimately fail when the container is not running.
			log.Printf("install: cleanup stale: stopping container %q: %v", name, stopErr)
		}
		if err := incus.Destroy(ctx, name); err != nil {
			return fmt.Errorf("destroying stale container %q: %w", name, err)
		}
	}
	return nil
}

// URLFor is the public URL of a service: ServiceURL when set, else
// "https://" + subdomain.
func (c Config) URLFor(name, subdomain string) string {
	if c.ServiceURL != nil {
		return c.ServiceURL(name, subdomain)
	}
	return "https://" + subdomain
}
