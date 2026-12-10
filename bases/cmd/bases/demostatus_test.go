package main

import (
	"path/filepath"
	"testing"

	"bases/internal/db"
)

func TestDemoStatus(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database, err := db.Open(filepath.Join(t.TempDir(), "bases.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	st, err := demoStatus(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	if st.Users != 0 || len(st.Services) != 0 {
		t.Fatalf("empty db: got %+v", st)
	}

	if _, err := database.ExecContext(ctx, `INSERT INTO users (id, username, email, is_admin, created_at) VALUES ('u1', 'demo', 'd@example.com', 1, 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO services (name, subdomain, source_path, image, status) VALUES ('marki', 'marki', '/srv/basefiles/marki', 'alpine:3.24', 'running')`); err != nil {
		t.Fatal(err)
	}
	st, err = demoStatus(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	if st.Users != 1 || len(st.Services) != 1 || st.Services[0].Name != "marki" || st.Services[0].Status != "running" {
		t.Fatalf("got %+v", st)
	}
}
