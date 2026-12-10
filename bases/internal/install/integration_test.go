//go:build integration

package install_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"bases/internal/basefile"
	"bases/internal/caddy"
	"bases/internal/db"
	"bases/internal/incus"
	"bases/internal/install"
)

const (
	markiSourcePath = "/home/arne/source/marki"
	markiSubdomain  = "marki.bases.fismen.no"
	markiDataBase   = "/tmp/bases-integration-test"
)

func TestInstall_Marki_Integration(t *testing.T) {
	bf, err := basefile.Parse(markiSourcePath)
	if err != nil {
		t.Fatalf("Parse marki Basefile: %v", err)
	}

	incusClient, err := incus.New()
	if err != nil {
		t.Fatalf("incus.New: %v", err)
	}

	caddyClient := caddy.New("http://localhost:2019")

	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	ctx := context.Background()

	// Pre-cleanup in case of leftover from a crashed run.
	_ = incusClient.Stop(ctx, "marki", true)
	_ = incusClient.Destroy(ctx, "marki")
	_ = caddyClient.RemoveRoute(ctx, "marki")

	defer func() {
		_ = incusClient.Stop(ctx, "marki", true)
		_ = incusClient.Destroy(ctx, "marki")
		_ = caddyClient.RemoveRoute(ctx, "marki")
	}()

	cfg := install.Config{
		DataBase: markiDataBase,
		CaddyURL: "http://localhost:2019",
		Domain:   "bases.fismen.no",
	}
	deps := install.Deps{
		Incus: incusClient,
		Caddy: caddyClient,
		DB:    database,
	}

	if err := install.Run(ctx, markiSourcePath, markiSubdomain, cfg, deps, func(s string) {
		t.Log(s)
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Verify DB row.
	var status string
	err = database.QueryRow("SELECT status FROM services WHERE name='marki'").Scan(&status)
	if err != nil {
		t.Fatalf("services row: %v", err)
	}
	if status != "running" {
		t.Errorf("status: got %q, want %q", status, "running")
	}

	// Wait for marki to respond on its container IP.
	var ip string
	err = database.QueryRow("SELECT subdomain FROM services WHERE name='marki'").Scan(&ip)
	// Get the IP via incus state instead.
	containerIP, err := waitForHTTP(ctx, incusClient, "marki", bf.Port, 30*time.Second)
	if err != nil {
		t.Fatalf("marki not reachable: %v", err)
	}
	t.Logf("marki reachable at http://%s:%d/", containerIP, bf.Port)
}

func waitForHTTP(ctx context.Context, ic *incus.Client, name string, port int, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		ip, err := ic.GetIP(ctx, name)
		if err == nil && ip != "" {
			url := fmt.Sprintf("http://%s:%d/", ip, port)
			resp, err := http.Get(url)
			if err == nil {
				resp.Body.Close()
				if resp.StatusCode < 500 {
					return ip, nil
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return "", fmt.Errorf("timed out after %s", timeout)
}
