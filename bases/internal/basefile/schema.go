package basefile

//go:generate go run ../../cmd/genschema

import (
	orderedmap "github.com/pb33f/ordered-map/v2"

	"github.com/invopop/jsonschema"
)

const (
	schemaTypeString  = "string"
	schemaTypeObject  = "object"
	schemaTypeArray   = "array"
	schemaTypeInteger = "integer"
)

// GenerateSchema produces the JSON Schema for the Basefile format, derived
// from the Go types in this package. Run `go generate` to update
// docs/basefile.schema.json.
func GenerateSchema() *jsonschema.Schema {
	r := &jsonschema.Reflector{
		ExpandedStruct: true,
	}
	s := r.Reflect(&Basefile{})
	s.ID = "https://bas.es/schemas/basefile.schema.json"
	s.Title = "Basefile"
	s.Description = "Schema for a bases Basefile. Generated from internal/basefile/basefile.go."
	return s
}

// JSONSchemaExtend adds deprecated top-level compatibility fields (auth, data)
// that the YAML parser accepts but ignores — users should use setup.auth and setup.data.
func (Basefile) JSONSchemaExtend(schema *jsonschema.Schema) {
	if schema.Properties == nil {
		schema.Properties = orderedmap.New[string, *jsonschema.Schema]()
	}
	schema.Properties.Set("auth", &jsonschema.Schema{
		Type:        schemaTypeObject,
		Description: "Accepted at top level for compatibility but ignored by the struct decoder — use setup.auth instead.",
		Deprecated:  true,
	})
	schema.Properties.Set("data", &jsonschema.Schema{
		Type:        schemaTypeArray,
		Description: "Accepted at top level for compatibility but ignored by the struct decoder — use setup.data instead.",
		Deprecated:  true,
	})
}

// JSONSchema returns a custom schema for DataEntry because it accepts two YAML
// forms: a plain string (name only) or a {name, path} mapping.
func (DataEntry) JSONSchema() *jsonschema.Schema {
	props := orderedmap.New[string, *jsonschema.Schema]()
	props.Set(nameField, &jsonschema.Schema{
		Type:        schemaTypeString,
		Description: "Subdirectory name under /var/lib/bases/<service>/.",
		Pattern:     `^[a-z0-9][a-z0-9-]*$`,
	})
	props.Set("path", &jsonschema.Schema{
		Type:        schemaTypeString,
		Description: "Mount path inside the container. Defaults to /data/<name>.",
	})
	return &jsonschema.Schema{
		Description: "A data directory. String shorthand sets the name; the path defaults to /data/<name>. Long form allows an explicit container mount path.",
		OneOf: []*jsonschema.Schema{
			{
				Type:        schemaTypeString,
				Description: "Shorthand: name only. Path defaults to /data/<name>.",
				Pattern:     `^[a-z0-9][a-z0-9-]*$`,
			},
			{
				Type:                 schemaTypeObject,
				Description:          "Long form: explicit name and container mount path.",
				Required:             []string{nameField},
				Properties:           props,
				AdditionalProperties: jsonschema.FalseSchema,
			},
		},
	}
}

// JSONSchema returns a custom schema for TaskList. Tasks is an object with
// three allowed key forms: "install", "start", or "backup:<label>".
func (TaskList) JSONSchema() *jsonschema.Schema {
	taskValue := []*jsonschema.Schema{
		{Type: schemaTypeString},
		{Type: schemaTypeArray, Items: &jsonschema.Schema{Type: schemaTypeString}},
	}
	props := orderedmap.New[string, *jsonschema.Schema]()
	props.Set("install", &jsonschema.Schema{
		Description: "Run once after the container is first started during installation.",
		OneOf:       taskValue,
	})
	props.Set("start", &jsonschema.Schema{
		Description: "Run in the background each time the service starts. Must exit — do not block.",
		OneOf:       taskValue,
	})
	return &jsonschema.Schema{
		Type:        schemaTypeObject,
		Description: "Lifecycle shell scripts run as root inside the container. Unknown keys are rejected.",
		Properties:  props,
		PatternProperties: map[string]*jsonschema.Schema{
			`^backup:.+$`: {
				Description: "Run before copying data directories during a backup. Key format: backup:<label>.",
				OneOf:       taskValue,
			},
		},
		AdditionalProperties: jsonschema.FalseSchema,
	}
}
