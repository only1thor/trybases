package installer_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bases/internal/config"
	"bases/internal/db"
	"bases/internal/install"
	"bases/internal/installer"
	"bases/internal/web"
)

// muxWithLocalBasefiles builds the installer with config.LocalBasefiles set
// to a directory holding a bundled "marki" app (the browser demo's offline
// installs).
func muxWithLocalBasefiles(t *testing.T, installCfg install.Config) (http.Handler, string) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	local := t.TempDir()
	app := filepath.Join(local, "marki")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	bf := "name: marki\nimage: alpine:3.24\nport: 3000\ntasks:\n  install: echo installed\n  start: echo started\n"
	if err := os.WriteFile(filepath.Join(app, "Basefile"), []byte(bf), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Listen: ":8080", Domain: "bases.test", LocalBasefiles: local}
	mux := http.NewServeMux()
	inst := installer.Register(web.Deps{DB: database, Config: cfg, Mux: mux, Incus: &mockIncus{}, Caddy: &mockCaddy{}, InstallCfg: installCfg})
	t.Cleanup(func() { inst.Close() })
	return mux, local
}

func TestInstallPreview_BundledName(t *testing.T) {
	t.Parallel()
	h, local := muxWithLocalBasefiles(t, install.Config{DataBase: t.TempDir(), Domain: "bases.test"})
	rr := post(t, h, "/install/preview", "source=marki")
	body := rr.Body.String()
	if !strings.Contains(body, `value="marki"`) {
		t.Fatalf("expected preview for marki; body: %s", body)
	}
	if !strings.Contains(body, filepath.Join(local, "marki")) {
		t.Errorf("expected the bundled app's directory as the source; body: %s", body)
	}
}

func TestInstallPreview_UnknownBundledName_ListsApps(t *testing.T) {
	t.Parallel()
	h, _ := muxWithLocalBasefiles(t, install.Config{DataBase: t.TempDir(), Domain: "bases.test"})
	rr := post(t, h, "/install/preview", "source=nope")
	body := rr.Body.String()
	if !strings.Contains(body, "marki") {
		t.Errorf("expected the error to list bundled apps; body: %s", body)
	}
}

func TestInstallRun_LocalSourceMustBeBundled(t *testing.T) {
	t.Parallel()
	called := ""
	cfg := install.Config{
		DataBase: t.TempDir(),
		Domain:   "bases.test",
		RunFunc: func(_ context.Context, source, _ string, _ install.Config, _ install.Deps, _ func(string)) error {
			called = source
			return nil
		},
	}
	h, local := muxWithLocalBasefiles(t, cfg)

	outside := writeTestBasefile(t)
	for _, src := range []string{outside, filepath.Join(local, "..", filepath.Base(outside)), local + "/../etc"} {
		rr := post(t, h, "/install/run", "source="+src+"&subdomain=marki")
		if rr.Code == http.StatusSeeOther || called != "" {
			t.Fatalf("source %q outside local_basefiles was accepted (status %d, run with %q)", src, rr.Code, called)
		}
	}

	inside := filepath.Join(local, "marki")
	rr := post(t, h, "/install/run", "source="+inside+"&subdomain=marki")
	if rr.Code != http.StatusSeeOther || called != inside {
		t.Fatalf("bundled source: status %d, run with %q; body: %s", rr.Code, called, rr.Body.String())
	}
}

func TestInstallPreview_SubdomainFieldOnlyWithSubdomains(t *testing.T) {
	t.Parallel()
	h, _ := muxWithLocalBasefiles(t, install.Config{DataBase: t.TempDir(), Domain: "bases.test"})
	body := post(t, h, "/install/preview", "source=marki").Body.String()
	if !strings.Contains(body, `<label for="subdomain">Subdomain</label>`) {
		t.Errorf("subdomains: expected the subdomain field; body: %s", body)
	}

	guest := install.Config{DataBase: t.TempDir(), Domain: "bases.test",
		ServiceURL: func(name, _ string) string { return "http://localhost:8000/s/" + name }}
	h, _ = muxWithLocalBasefiles(t, guest)
	body = post(t, h, "/install/preview", "source=marki").Body.String()
	if strings.Contains(body, `<label for="subdomain">`) {
		t.Errorf("path routing: subdomain field should be hidden; body: %s", body)
	}
	if !strings.Contains(body, `<input type="hidden" id="subdomain" name="subdomain" value="marki">`) {
		t.Errorf("path routing: expected the subdomain as a hidden value; body: %s", body)
	}
	if !strings.Contains(body, "localhost:8000/s/marki") {
		t.Errorf("path routing: expected the service address; body: %s", body)
	}
}
