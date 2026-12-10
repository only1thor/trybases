package install_test

import (
	"context"
	"testing"
	"time"

	"bases/internal/basefile"
	"bases/internal/db"
	"bases/internal/install"
)

const mockSourceIP = "10.0.0.5"

// --- mocks for install source tests ---

type mockSourceIncus struct{}

func (m *mockSourceIncus) Create(_ context.Context, name, image string) error             { return nil }
func (m *mockSourceIncus) SetEnv(_ context.Context, name string, env map[string]string) error {
	return nil
}
func (m *mockSourceIncus) Start(_ context.Context, name string) error                     { return nil }
func (m *mockSourceIncus) WaitForIP(_ context.Context, name string, _ time.Duration) (string, error) {
	return "10.0.0.1", nil
}
func (m *mockSourceIncus) Exec(_ context.Context, name string, cmd []string) (string, string, int, error) {
	return "", "", 0, nil
}
func (m *mockSourceIncus) Stop(_ context.Context, name string, force bool) error          { return nil }
func (m *mockSourceIncus) Destroy(_ context.Context, name string) error                   { return nil }
func (m *mockSourceIncus) AddDisk(_ context.Context, name, diskName, source, target string) error {
	return nil
}
func (m *mockSourceIncus) Exists(_ context.Context, name string) (bool, error)            { return false, nil }
func (m *mockSourceIncus) ReadFile(name, path string) ([]byte, error)          { return nil, nil }
func (m *mockSourceIncus) GetContainerEnv(_ context.Context, name string) (map[string]string, error) {
	return map[string]string{}, nil
}
func (m *mockSourceIncus) GetIP(_ context.Context, name string) (string, error)           { return mockSourceIP, nil }
func (m *mockSourceIncus) SetIDMap(_ context.Context, name string, uid, gid int) error    { return nil }

type mockSourceCaddy struct{}

func (m *mockSourceCaddy) AddRoute(_ context.Context, name, subdomain, target string) error {
	return nil
}
func (m *mockSourceCaddy) RemoveRoute(_ context.Context, name string) error { return nil }
func (m *mockSourceCaddy) RegisterMgmtRoute(_ context.Context, domain, listenPort string) error {
	return nil
}

func canned() *basefile.Basefile {
	return &basefile.Basefile{Name: "testapp", Image: "ubuntu:24.04", Port: 3000}
}

// T-I-01: URL source is routed through the ParseURL injectable.
func TestSourceType_URL(t *testing.T) {
	t.Parallel()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	parsedURL := ""
	cfg := install.Config{
		DataBase:   t.TempDir(),
		SourcesDir: t.TempDir(),
		ParseURL: func(ctx context.Context, url, sourcesDir string) (*basefile.Basefile, string, error) {
			parsedURL = url
			return canned(), sourcesDir + "/testapp", nil
		},
	}
	deps := install.Deps{
		Incus: &mockSourceIncus{},
		Caddy: &mockSourceCaddy{},
		DB:    database,
	}

	_ = install.Run(context.Background(), "https://example.com/repo", "testapp.bases.test", cfg, deps, func(string) {})

	if parsedURL != "https://example.com/repo" {
		t.Errorf("expected ParseURL to be called with the URL; got: %q", parsedURL)
	}
}

// T-I-02: Local path source does NOT go through ParseURL.
func TestSourceType_LocalPath(t *testing.T) {
	t.Parallel()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	urlParseCalled := false
	cfg := install.Config{
		DataBase:   t.TempDir(),
		SourcesDir: t.TempDir(),
		ParseURL: func(ctx context.Context, url, sourcesDir string) (*basefile.Basefile, string, error) {
			urlParseCalled = true
			return nil, "", nil
		},
	}
	deps := install.Deps{
		Incus: &mockSourceIncus{},
		Caddy: &mockSourceCaddy{},
		DB:    database,
	}

	// /nonexistent path will fail to parse, but that's fine — we only care that
	// ParseURL was not called.
	_ = install.Run(context.Background(), "/nonexistent/local/path", "testapp.bases.test", cfg, deps, func(string) {})

	if urlParseCalled {
		t.Error("ParseURL should not be called for local paths")
	}
}
