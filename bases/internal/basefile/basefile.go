package basefile

import (
	"errors"
	"fmt"

	"gopkg.in/yaml.v3"
)

// ErrDataEntryKind is returned when a data entry YAML node is neither a
// scalar (string shorthand) nor a mapping (long form).
var ErrDataEntryKind = errors.New("data entry must be a string or a mapping")

// ErrTasksKind is returned when the tasks node is not a YAML mapping
// (e.g. tasks written as a list).
var ErrTasksKind = errors.New("tasks must be a mapping of task name to command(s)")

// ErrTaskCommandKind is returned when a task value is neither a string nor a
// list of strings.
var ErrTaskCommandKind = errors.New("task command must be a string or a list of strings")

// Task represents a single named task declared in a Basefile.
// Commands are the shell commands to run, in declaration order.
type Task struct {
	Key      string
	Commands []string
}

// TaskList is an ordered list of tasks that preserves YAML declaration order.
type TaskList []Task

func (tl *TaskList) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: %w", value.Line, ErrTasksKind)
	}
	for i := 0; i < len(value.Content)-1; i += 2 {
		keyNode := value.Content[i]
		valNode := value.Content[i+1]
		task := Task{Key: keyNode.Value}
		switch valNode.Kind {
		case yaml.ScalarNode:
			task.Commands = []string{valNode.Value}
		case yaml.SequenceNode:
			task.Commands = make([]string, 0, len(valNode.Content))
			for _, item := range valNode.Content {
				if item.Kind != yaml.ScalarNode {
					return fmt.Errorf("task %q (line %d): %w", keyNode.Value, item.Line, ErrTaskCommandKind)
				}
				task.Commands = append(task.Commands, item.Value)
			}
		default:
			return fmt.Errorf("task %q (line %d): %w", keyNode.Value, valNode.Line, ErrTaskCommandKind)
		}
		*tl = append(*tl, task)
	}
	return nil
}

// OIDCEnvNames holds the environment variable names that bases uses to inject
// OIDC credentials into the container. All fields default to standard names
// when auth.type is "oidc".
type OIDCEnvNames struct {
	Issuer       string `yaml:"issuer" json:"issuer,omitempty" jsonschema:"default=OIDC_ISSUER" jsonschema_description:"Env var name for the OIDC issuer URL. Defaults to OIDC_ISSUER."`
	ClientID     string `yaml:"client_id" json:"client_id,omitempty" jsonschema:"default=OIDC_CLIENT_ID" jsonschema_description:"Env var name for the OIDC client ID. Defaults to OIDC_CLIENT_ID."`
	ClientSecret string `yaml:"client_secret" json:"client_secret,omitempty" jsonschema:"default=OIDC_CLIENT_SECRET" jsonschema_description:"Env var name for the OIDC client secret. Defaults to OIDC_CLIENT_SECRET."`
	CallbackURL  string `yaml:"callback_url" json:"callback_url,omitempty" jsonschema:"default=OIDC_CALLBACK_URL" jsonschema_description:"Env var name for the OIDC callback URL. Defaults to OIDC_CALLBACK_URL."`
}


// AuthConfig configures bases-managed authentication for a service.
type AuthConfig struct {
	Type         string       `yaml:"type" json:"type,omitempty" jsonschema:"enum=,enum=oidc" jsonschema_description:"Authentication type. 'oidc' causes bases to register an OIDC client and inject credentials at start."`
	CallbackPath string       `yaml:"callback_path" json:"callback_path,omitempty" jsonschema:"default=/auth/callback" jsonschema_description:"OAuth2 callback path inside the container. Defaults to /auth/callback when type is oidc."`
	Env          OIDCEnvNames `yaml:"env" json:"env,omitzero"`
}

// DataEntry describes a single data directory that bases creates on the host
// and bind-mounts into the container. It supports two YAML forms:
//
//   - db                        # string shorthand: name=db, path=/data/db
//   - name: uploads             # long form
//     path: /srv/uploads
type DataEntry struct {
	Name string // subdirectory name under /var/lib/bases/<service>/
	Path string // mount path inside the container; defaults to /data/<name>
}

// UnmarshalYAML implements yaml.Unmarshaler for DataEntry, accepting both
// string shorthand and {name, path} map forms.
func (d *DataEntry) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		d.Name = value.Value
		return nil
	case yaml.MappingNode:
		type plain DataEntry
		return value.Decode((*plain)(d))
	default:
		return fmt.Errorf("%w, got node kind %v", ErrDataEntryKind, value.Kind)
	}
}

// SetupConfig holds all bases-managed install-time wiring for a service.
type SetupConfig struct {
	BaseURL string      `yaml:"base_url" json:"base_url,omitempty" jsonschema:"default=BASE_URL" jsonschema_description:"Environment variable name for the service's public URL (https://<subdomain>). Defaults to BASE_URL."`
	Auth    AuthConfig  `yaml:"auth" json:"auth,omitzero"`
	Data    []DataEntry `yaml:"data" json:"data,omitempty" jsonschema_description:"Persistent data directories. Each entry is created under /var/lib/bases/<name>/ on the host and bind-mounted into the container."`
}

// applyDefaults fills in zero-value fields with their canonical defaults.
// OIDCEnvNames and CallbackPath defaults are applied only when Auth.Type == "oidc".
func (s *SetupConfig) applyDefaults() {
	if s.BaseURL == "" {
		s.BaseURL = "BASE_URL"
	}
	if s.Auth.Type == "oidc" {
		s.applyOIDCDefaults()
	}
	for i := range s.Data {
		if s.Data[i].Path == "" {
			s.Data[i].Path = "/data/" + s.Data[i].Name
		}
	}
}

func (s *SetupConfig) applyOIDCDefaults() {
	if s.Auth.CallbackPath == "" {
		s.Auth.CallbackPath = "/auth/callback"
	}
	if s.Auth.Env.Issuer == "" {
		s.Auth.Env.Issuer = "OIDC_ISSUER"
	}
	if s.Auth.Env.ClientID == "" {
		s.Auth.Env.ClientID = "OIDC_CLIENT_ID"
	}
	if s.Auth.Env.ClientSecret == "" {
		s.Auth.Env.ClientSecret = "OIDC_CLIENT_SECRET"
	}
	if s.Auth.Env.CallbackURL == "" {
		s.Auth.Env.CallbackURL = "OIDC_CALLBACK_URL"
	}
}

// Basefile is the parsed and validated representation of a Basefile.
type Basefile struct {
	Name        string            `yaml:"name" json:"name" jsonschema:"required,pattern=^[a-z0-9][a-z0-9-]*$" jsonschema_description:"Service name. Used as the Incus container name, subdomain prefix, and data directory name. Lowercase alphanumeric and hyphens only."`
	Description string            `yaml:"description" json:"description,omitempty" jsonschema_description:"Human-readable description displayed in the bases web UI. No effect on behaviour."`
	Version     string            `yaml:"version" json:"version,omitempty" jsonschema:"pattern=^[A-Za-z0-9][A-Za-z0-9._-]*$" jsonschema_description:"Git tag to check out during installation. Required for URL-based installs; ignored for local installs. Must start with an alphanumeric character (never a dash)."`
	Image       string            `yaml:"image" json:"image" jsonschema:"required" jsonschema_description:"Incus container image reference, e.g. ubuntu:24.04."`
	Port        int               `yaml:"port" json:"port" jsonschema:"required,minimum=1,maximum=65535" jsonschema_description:"TCP port the service listens on inside the container."`
	Env         map[string]string `yaml:"env" json:"env,omitempty" jsonschema_description:"Static environment variables injected into the container at every start."`
	Setup       SetupConfig       `yaml:"setup" json:"setup,omitzero"`
	Tasks       TaskList          `yaml:"tasks" json:"tasks,omitempty"`
	Logs        []string          `yaml:"logs" json:"logs,omitempty" jsonschema_description:"Log file paths inside the container to tail."`
	Health      string            `yaml:"health" json:"health,omitempty" jsonschema_description:"Health check URL path inside the container."`
}

// UnmarshalYAML implements yaml.Unmarshaler for Basefile. It delegates to the
// default decoder then applies setup defaults, ensuring they are applied
// regardless of which parse entry point is used.
func (bf *Basefile) UnmarshalYAML(value *yaml.Node) error {
	type plain Basefile
	if err := value.Decode((*plain)(bf)); err != nil {
		return err
	}
	bf.Setup.applyDefaults()
	return nil
}
