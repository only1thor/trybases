package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "config-*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	return f.Name()
}

func TestLoad_Valid(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, `
domain: example.com
db: /tmp/bases.db
listen: 0.0.0.0:8080
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if cfg.Domain != "example.com" {
		t.Errorf("Domain: got %q, want %q", cfg.Domain, "example.com")
	}
	if cfg.DB != "/tmp/bases.db" {
		t.Errorf("DB: got %q, want %q", cfg.DB, "/tmp/bases.db")
	}
	if cfg.Listen != "0.0.0.0:8080" {
		t.Errorf("Listen: got %q, want %q", cfg.Listen, "0.0.0.0:8080")
	}
}

func TestLoad_MissingDomain(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, `
db: /tmp/bases.db
listen: 0.0.0.0:8080
`)
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for missing domain, got nil")
	}
}

func TestLoad_MissingDB(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, `
domain: example.com
listen: 0.0.0.0:8080
`)
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for missing db, got nil")
	}
}

func TestLoad_MissingListen(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, `
domain: example.com
db: /tmp/bases.db
`)
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for missing listen, got nil")
	}
}

func TestLoad_FileNotExist(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "nonexistent.yaml")
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for missing file, got nil")
	}
}

func TestLoad_OwnerField(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, `
domain: example.com
db: /tmp/bases.db
listen: 0.0.0.0:8080
owner: nobody
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if cfg.Owner != "nobody" {
		t.Errorf("Owner: got %q, want %q", cfg.Owner, "nobody")
	}
}

func TestLoad_OwnerFieldEmpty(t *testing.T) {
	t.Parallel()
	path := writeTemp(t, `
domain: example.com
db: /tmp/bases.db
listen: 0.0.0.0:8080
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if cfg.Owner != "" {
		t.Errorf("Owner: got %q, want empty", cfg.Owner)
	}
}

func TestResolveOwner_CurrentUser(t *testing.T) {
	t.Parallel()
	uid, gid, err := ResolveOwner("")
	if err != nil {
		t.Fatalf("ResolveOwner empty: %v", err)
	}
	if uid == 0 && gid == 0 {
		t.Skip("running as root, skip uid check")
	}
	if uid < 0 || gid < 0 {
		t.Errorf("expected non-negative uid/gid, got %d/%d", uid, gid)
	}
}

func TestResolveOwner_NonexistentUser(t *testing.T) {
	t.Parallel()
	_, _, err := ResolveOwner("nonexistent_user_xyzzy_12345")
	if err == nil {
		t.Fatal("expected error for nonexistent user, got nil")
	}
}

func TestBaseURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		cfg  Config
		want string
	}{
		{Config{Domain: "bases.example"}, "https://bases.example"},
		{Config{Domain: "try.bas.es", PublicURL: "http://localhost:8080/"}, "http://localhost:8080"},
	}
	for _, c := range cases {
		if got := c.cfg.BaseURL(); got != c.want {
			t.Errorf("BaseURL() = %q; want %q", got, c.want)
		}
	}
	if (&Config{}).IsGuestRuntime() || !(&Config{Runtime: RuntimeGuest}).IsGuestRuntime() {
		t.Error("IsGuestRuntime wrong")
	}
}
