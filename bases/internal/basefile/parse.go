package basefile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// versionPattern restricts version to characters safe to pass to the git CLI.
// The first character must be alphanumeric so a version can never be
// interpreted as a command-line flag (argument injection).
var versionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// nameField is the YAML key for the service name in a Basefile.
const nameField = "name"

// constraintRequired is the constraint label used in ValidationError for missing required fields.
const constraintRequired = "required"

var validTopLevelFields = map[string]bool{
	nameField: true, "description": true, "version": true,
	"image": true, "port": true, "setup": true,
	"env": true, "tasks": true, "auth": true, "data": true, "logs": true,
	"health": true,
}

var validSetupFields = map[string]bool{
	"base_url": true, "auth": true, "data": true,
}

var validAuthFields = map[string]bool{
	"type": true, "callback_path": true, "env": true,
}

var validAuthEnvFields = map[string]bool{
	"issuer": true, "client_id": true, "client_secret": true, "callback_url": true,
}

var validDataEntryFields = map[string]bool{
	nameField: true, "path": true,
}

// checkMappingFields walks the key/value pairs of mapping, rejecting any key
// not present in valid. prefix is prepended to the offending key in the
// ValidationError (e.g. "setup.auth."). nested maps sub-mapping keys to their
// own field check, allowing recursion into known structured fields.
func checkMappingFields(mapping *yaml.Node, prefix string, valid map[string]bool, nested map[string]func(*yaml.Node) error) error {
	if mapping.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(mapping.Content)-1; i += 2 {
		key := mapping.Content[i].Value
		if !valid[key] {
			return &ValidationError{Field: prefix + key, Constraint: "unrecognised"}
		}
		if nested != nil {
			if check, ok := nested[key]; ok {
				if err := check(mapping.Content[i+1]); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// checkUnknownFields rejects unknown keys at the top level and inside the
// structured setup/auth/env/data sections. Free-form sections (env, tasks)
// are not recursed into: their keys are user-defined or validated later.
func checkUnknownFields(mapping *yaml.Node) error {
	return checkMappingFields(mapping, "", validTopLevelFields, map[string]func(*yaml.Node) error{
		"setup": checkSetupFields,
	})
}

func checkSetupFields(node *yaml.Node) error {
	return checkMappingFields(node, "setup.", validSetupFields, map[string]func(*yaml.Node) error{
		"auth": checkAuthFields,
		"data": checkDataFields,
	})
}

func checkAuthFields(node *yaml.Node) error {
	return checkMappingFields(node, "setup.auth.", validAuthFields, map[string]func(*yaml.Node) error{
		"env": checkAuthEnvFields,
	})
}

func checkAuthEnvFields(node *yaml.Node) error {
	return checkMappingFields(node, "setup.auth.env.", validAuthEnvFields, nil)
}

// checkDataFields validates the keys of long-form (mapping) data entries.
// String-shorthand entries have no keys to check.
func checkDataFields(node *yaml.Node) error {
	if node.Kind != yaml.SequenceNode {
		return nil
	}
	for _, entry := range node.Content {
		if err := checkMappingFields(entry, "setup.data.", validDataEntryFields, nil); err != nil {
			return err
		}
	}
	return nil
}

// Parse reads and validates the Basefile in the given directory.
func Parse(dir string) (*Basefile, error) {
	bfPath := filepath.Join(dir, "Basefile")
	data, err := os.ReadFile(bfPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w", ErrFileNotFound)
		}
		return nil, fmt.Errorf("reading Basefile: %w", err)
	}

	// First pass: decode into yaml.Node to detect unknown fields (top-level
	// and nested setup/auth/env/data keys) before any struct decoding,
	// preserving precise field names in errors. The struct decoders use
	// custom UnmarshalYAML implementations, which bypass yaml.Decoder's
	// KnownFields, so the node walk is the reliable place to catch typos.
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return nil, fmt.Errorf("parsing Basefile: %w", err)
	}
	if node.Kind == yaml.DocumentNode && len(node.Content) > 0 {
		if err := checkUnknownFields(node.Content[0]); err != nil {
			return nil, err
		}
	}

	// Second pass: decode into the typed struct.
	var bf Basefile
	if err := yaml.Unmarshal(data, &bf); err != nil {
		return nil, fmt.Errorf("parsing Basefile: %w", err)
	}

	if err := validate(&bf); err != nil {
		return nil, err
	}

	return &bf, nil
}

func validate(bf *Basefile) error {
	// Required fields.
	if bf.Name == "" {
		return &ValidationError{Field: nameField, Constraint: constraintRequired}
	}
	if bf.Image == "" {
		return &ValidationError{Field: "image", Constraint: constraintRequired}
	}
	if bf.Port == 0 {
		return &ValidationError{Field: "port", Constraint: constraintRequired}
	}

	// Port range: must be a valid TCP port. The value flows into the Caddy
	// reverse-proxy target, so reject anything outside 1-65535.
	if bf.Port < 1 || bf.Port > 65535 {
		return &ValidationError{Field: "port", Constraint: "range", Value: strconv.Itoa(bf.Port)}
	}

	// Name format: lowercase letters, digits, hyphens only.
	if !namePattern.MatchString(bf.Name) {
		return &ValidationError{Field: nameField, Constraint: "format", Value: bf.Name}
	}

	// Version format: must not look like a command-line flag, since the value
	// is passed to `git fetch` and `git checkout` during URL-based installs.
	if bf.Version != "" && !versionPattern.MatchString(bf.Version) {
		return &ValidationError{Field: "version", Constraint: "format", Value: bf.Version}
	}

	// Auth type enum.
	switch bf.Setup.Auth.Type {
	case "", "oidc":
		// valid
	default:
		return &ValidationError{Field: "setup.auth.type", Constraint: "enum", Value: bf.Setup.Auth.Type}
	}

	// Data entry names: same format as service name (lowercase letters,
	// digits, hyphens only), and unique — the disk device name
	// <service>-<entry> would otherwise collide and silently overwrite the
	// first mount.
	seenData := make(map[string]bool, len(bf.Setup.Data))
	for _, entry := range bf.Setup.Data {
		if !namePattern.MatchString(entry.Name) {
			return &ValidationError{Field: "setup.data.name", Constraint: "format", Value: entry.Name}
		}
		if seenData[entry.Name] {
			return &ValidationError{Field: "setup.data.name", Constraint: "duplicate", Value: entry.Name}
		}
		seenData[entry.Name] = true
	}

	// Task keys: install, start, backup:<non-empty>; each key at most once.
	seenTasks := make(map[string]bool, len(bf.Tasks))
	for _, task := range bf.Tasks {
		key := task.Key
		if seenTasks[key] {
			return &ValidationError{Field: "tasks", Constraint: "duplicate", Value: key}
		}
		seenTasks[key] = true
		if key == "install" || key == "start" {
			continue
		}
		if strings.HasPrefix(key, "backup:") && len(key) > len("backup:") {
			continue
		}
		return &ValidationError{Field: "tasks", Constraint: "unrecognised", Value: key}
	}

	return nil
}
