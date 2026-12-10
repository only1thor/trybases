// Command genschema writes docs/basefile.schema.json from the Go types in
// internal/basefile. Run via `go generate ./internal/basefile/...` or directly.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"bases/internal/basefile"
)

func main() {
	_, thisFile, _, _ := runtime.Caller(0)
	repoRoot := filepath.Join(filepath.Dir(thisFile), "..", "..")
	outPath := filepath.Join(repoRoot, "docs", "basefile.schema.json")

	schema := basefile.GenerateSchema()

	out, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "genschema: marshal: %v\n", err)
		os.Exit(1)
	}
	out = append(out, '\n')

	if err := os.WriteFile(outPath, out, 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "genschema: write %s: %v\n", outPath, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s\n", outPath)
}
