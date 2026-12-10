package basefile_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"bases/internal/basefile"
)

// TestSchemaUpToDate fails when docs/basefile.schema.json is out of sync with
// the Go types. Run `go generate ./internal/basefile/...` to regenerate.
func TestSchemaUpToDate(t *testing.T) {
	t.Parallel()

	schema := basefile.GenerateSchema()
	generated, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	generated = append(generated, '\n')

	_, thisFile, _, _ := runtime.Caller(0)
	schemaPath := filepath.Join(filepath.Dir(thisFile), "..", "..", "docs", "basefile.schema.json")
	committed, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("read %s: %v", schemaPath, err)
	}

	if string(generated) != string(committed) {
		t.Errorf("docs/basefile.schema.json is out of sync with Go types.\nRun: go generate ./internal/basefile/...")
	}
}
