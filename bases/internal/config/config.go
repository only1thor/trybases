package config

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"bases/internal/auth"
	"bases/internal/oidcprovider"
)

// ErrMissingDomain is returned when the config file omits the 'domain' field.
var ErrMissingDomain = errors.New("config: missing required field 'domain'")

// ErrMissingDB is returned when the config file omits the 'db' field.
var ErrMissingDB = errors.New("config: missing required field 'db'")

// ErrMissingListen is returned when the config file omits the 'listen' field.
var ErrMissingListen = errors.New("config: missing required field 'listen'")

// ErrUnknownOwner is returned when the configured owner user does not exist.
var ErrUnknownOwner = errors.New("config: unknown owner user")

type Config struct {
	Domain       string              `yaml:"domain"`
	DB           string              `yaml:"db"`
	Listen       string              `yaml:"listen"`
	SourcesDir   string              `yaml:"sources_dir"` // base path for git-cloned sources; defaults to /var/lib/bases/sources
	Owner        string              `yaml:"owner"`
	OIDC         auth.OIDCConfig     `yaml:"oidc"`
	EmbeddedAuth oidcprovider.Config `yaml:"embedded_auth"`

	// Runtime selects the container backend: "incus" (default) or "guest" (the
	// in-machine runtime used by the unkernel browser demo, with path routing).
	Runtime string `yaml:"runtime"`
	// PublicURL is the origin users reach bases at; defaults to https://<domain>.
	PublicURL string `yaml:"public_url"`
	// RouterListen is where the guest runtime's path router listens (default :8080).
	RouterListen string `yaml:"router_listen"`
	// LocalBasefiles is a directory of bundled apps (<dir>/<name>/Basefile)
	// that the install form accepts by name, without a git clone (the offline
	// browser demo). Empty disables it.
	LocalBasefiles string `yaml:"local_basefiles"`
}

// ResolveOwner resolves a username to its UID and GID. If name is empty, it
// returns the UID/GID of the current process user.
func ResolveOwner(name string) (int, int, error) {
	var (
		u   *user.User
		err error
	)
	if name == "" {
		u, err = user.Current()
	} else {
		u, err = user.Lookup(name)
	}
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %w", ErrUnknownOwner, err)
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return 0, 0, fmt.Errorf("parsing uid %q: %w", u.Uid, err)
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return 0, 0, fmt.Errorf("parsing gid %q: %w", u.Gid, err)
	}
	return uid, gid, nil
}

// preserveEmbeddedAuthKeys copies non-empty fields from src into dst when dst is empty.
func preserveEmbeddedAuthKeys(src oidcprovider.Config, dst *oidcprovider.Config) {
	keepIfEmpty := func(src, dst *string) {
		if *src != "" && *dst == "" {
			*dst = *src
		}
	}
	keepIfEmpty(&src.SigningKey, &dst.SigningKey)
	keepIfEmpty(&src.ManagementClientID, &dst.ManagementClientID)
	keepIfEmpty(&src.ManagementClientSecret, &dst.ManagementClientSecret)
}

// Save writes cfg back to path as YAML. It performs a read-before-write check:
// if the file already contains non-empty EmbeddedAuth keys, those values in cfg
// are preserved (the caller must not pass zeroed keys intending to clear them).
func Save(path string, cfg *Config) error {
	if existing, err := Load(path); err == nil {
		preserveEmbeddedAuthKeys(existing.EmbeddedAuth, &cfg.EmbeddedAuth)
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshalling config: %w", err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("writing config: %w", err)
	}
	return nil
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}

	if cfg.Domain == "" {
		return nil, ErrMissingDomain
	}
	if cfg.DB == "" {
		return nil, ErrMissingDB
	}
	if cfg.Listen == "" {
		return nil, ErrMissingListen
	}

	return &cfg, nil
}

// RuntimeGuest selects the in-machine guest runtime (see Config.Runtime).
const RuntimeGuest = "guest"

// BaseURL returns the origin users reach bases at, without a trailing slash.
func (c *Config) BaseURL() string {
	if c.PublicURL != "" {
		return strings.TrimRight(c.PublicURL, "/")
	}
	return "https://" + c.Domain
}

// IsGuestRuntime reports whether the guest runtime is configured.
func (c *Config) IsGuestRuntime() bool { return c.Runtime == RuntimeGuest }
