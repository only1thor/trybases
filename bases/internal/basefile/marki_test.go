package basefile_test

import (
	"testing"

	"bases/internal/basefile"
)

func TestParse_Marki(t *testing.T) {
	t.Parallel()
	// Go tests run with the working directory set to the package directory.
	// internal/basefile/../../examples = repo root examples/.
	markiDir := "../../examples"

	bf, err := basefile.Parse(markiDir)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if bf.Name != "marki" {
		t.Errorf("Name: got %q, want %q", bf.Name, "marki")
	}
	if bf.Description == "" {
		t.Error("Description: expected non-empty")
	}
	if bf.Image != "ubuntu:24.04" {
		t.Errorf("Image: got %q, want %q", bf.Image, "ubuntu:24.04")
	}
	if bf.Port != 3000 {
		t.Errorf("Port: got %d, want 3000", bf.Port)
	}
	if bf.Setup.Auth.Type != "" {
		t.Errorf("Setup.Auth.Type: got %q, want empty (no auth)", bf.Setup.Auth.Type)
	}
	if len(bf.Setup.Data) != 1 || bf.Setup.Data[0].Name != "data" {
		t.Errorf("Setup.Data: got %v, want one entry with Name=data", bf.Setup.Data)
	}
	if bf.Env["DOCS_DIR"] != "/var/lib/bases/marki/data" {
		t.Errorf("Env[DOCS_DIR]: got %q, want %q", bf.Env["DOCS_DIR"], "/var/lib/bases/marki/data")
	}
	if bf.Env["PORT"] != "3000" {
		t.Errorf("Env[PORT]: got %q, want %q", bf.Env["PORT"], "3000")
	}
	if len(bf.Tasks) != 2 {
		t.Fatalf("Tasks: got %d, want 2", len(bf.Tasks))
	}
	if bf.Tasks[0].Key != "install" {
		t.Errorf("Tasks[0].Key: got %q, want \"install\"", bf.Tasks[0].Key)
	}
	if bf.Tasks[1].Key != "start" {
		t.Errorf("Tasks[1].Key: got %q, want \"start\"", bf.Tasks[1].Key)
	}
}
