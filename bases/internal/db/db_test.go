package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestOpen_Valid(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	defer func() { _ = db.Close() }()

	// Verify the migrations table exists.
	var count int
	err = db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM schema_migrations").Scan(&count)
	if err != nil {
		t.Fatalf("migrations table not found: %v", err)
	}
}

func TestOpen_InvalidPath(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "nonexistent", "test.db")
	_, err := Open(path)
	if err == nil {
		t.Fatal("expected error for non-existent directory, got nil")
	}
}

func TestOpen_Idempotent(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test.db")

	db1, err := Open(path)
	if err != nil {
		t.Fatalf("first open failed: %v", err)
	}
	_ = db1.Close()

	db2, err := Open(path)
	if err != nil {
		t.Fatalf("second open failed: %v", err)
	}
	_ = db2.Close()

	// Verify migrations table still has correct state.
	db3, _ := Open(path)
	defer func() { _ = db3.Close() }()
	var count int
	_ = db3.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM schema_migrations").Scan(&count)
	if want := len(migrations); count != want {
		t.Errorf("expected %d applied migrations, got %d", want, count)
	}

	_ = os.Remove(path)
}

func TestOpen_ServicesTable(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = db.Close() }()

	// Verify all expected columns exist by inserting and reading a row.
	_, err = db.ExecContext(context.Background(), `INSERT INTO services (name, subdomain, source_path, image, status)
		VALUES ('svc', 'svc.bases.test', '/tmp/svc', 'ubuntu:24.04', 'running')`)
	if err != nil {
		t.Fatalf("insert into services: %v", err)
	}

	var name, subdomain, sourcePath, image, status string
	err = db.QueryRowContext(context.Background(), "SELECT name, subdomain, source_path, image, status FROM services WHERE name='svc'").
		Scan(&name, &subdomain, &sourcePath, &image, &status)
	if err != nil {
		t.Fatalf("select from services: %v", err)
	}
	if name != "svc" || subdomain != "svc.bases.test" || status != "running" {
		t.Errorf("unexpected row: name=%q subdomain=%q status=%q", name, subdomain, status)
	}
}

func TestMigration_OIDCClientsHasRedirectURI(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test.db")
	database, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	_, err = database.ExecContext(context.Background(),
		`INSERT INTO oidc_clients (service_name, client_id, client_secret, redirect_uri, created_at)
		 VALUES ('svc', 'cid', 'sec', 'https://svc.example.com/auth/callback', 0)`)
	if err != nil {
		t.Fatalf("insert with redirect_uri: %v", err)
	}
	var got string
	if err := database.QueryRowContext(context.Background(), `SELECT redirect_uri FROM oidc_clients WHERE service_name = 'svc'`).Scan(&got); err != nil {
		t.Fatalf("select redirect_uri: %v", err)
	}
	if got != "https://svc.example.com/auth/callback" {
		t.Errorf("redirect_uri = %q, want %q", got, "https://svc.example.com/auth/callback")
	}
}
