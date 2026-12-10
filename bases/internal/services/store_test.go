package services

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"bases/internal/db"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	database.SetMaxOpenConns(1)
	t.Cleanup(func() { database.Close() })
	return database
}

func insertService(t *testing.T, database *sql.DB, name, status string) {
	t.Helper()
	_, err := database.ExecContext(context.Background(),
		`INSERT INTO services (name, subdomain, source_path, image, status) VALUES (?,?,?,?,?)`,
		name, name+".test", "/src/"+name, "ubuntu:24.04", status,
	)
	if err != nil {
		t.Fatalf("insert service: %v", err)
	}
}

func insertServiceWithStartedAt(t *testing.T, database *sql.DB, name, status, startedAt string) {
	t.Helper()
	_, err := database.ExecContext(context.Background(),
		`INSERT INTO services (name, subdomain, source_path, image, status, started_at) VALUES (?,?,?,?,?,?)`,
		name, name+".test", "/src/"+name, "ubuntu:24.04", status, startedAt,
	)
	if err != nil {
		t.Fatalf("insert service: %v", err)
	}
}

func TestListSummary_Empty(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	store := NewServiceStore(database)
	summaries, err := store.ListSummary(context.Background())
	if err != nil {
		t.Fatalf("ListSummary: %v", err)
	}
	if len(summaries) != 0 {
		t.Errorf("expected 0 summaries, got %d", len(summaries))
	}
}

func TestListSummary_WithServices(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	insertService(t, database, "alpha", "running")
	insertService(t, database, "beta", "stopped")
	store := NewServiceStore(database)
	summaries, err := store.ListSummary(context.Background())
	if err != nil {
		t.Fatalf("ListSummary: %v", err)
	}
	if len(summaries) != 2 {
		t.Fatalf("expected 2 summaries, got %d", len(summaries))
	}
	// Ordered by name
	if summaries[0].Name != "alpha" {
		t.Errorf("first service name: got %q, want alpha", summaries[0].Name)
	}
	if summaries[1].Status != "stopped" {
		t.Errorf("second service status: got %q, want stopped", summaries[1].Status)
	}
}

func TestListWithUptime_ParsesStartedAt(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	ts := time.Now().UTC().Format(time.RFC3339)
	insertServiceWithStartedAt(t, database, "svc1", "running", ts)
	store := NewServiceStore(database)
	results, err := store.ListWithUptime(context.Background())
	if err != nil {
		t.Fatalf("ListWithUptime: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].StartedAt == nil {
		t.Error("expected StartedAt to be parsed, got nil")
	}
}

func TestListWithUptime_NilStartedAt(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	insertService(t, database, "svc1", "stopped")
	store := NewServiceStore(database)
	results, err := store.ListWithUptime(context.Background())
	if err != nil {
		t.Fatalf("ListWithUptime: %v", err)
	}
	if results[0].StartedAt != nil {
		t.Error("expected nil StartedAt for stopped service")
	}
}

func TestGetStatus_Found(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	insertService(t, database, "svc1", "running")
	store := NewServiceStore(database)
	status, err := store.GetStatus(context.Background(), "svc1")
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if status != "running" {
		t.Errorf("status: got %q, want running", status)
	}
}

func TestGetStatus_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	store := NewServiceStore(database)
	_, err := store.GetStatus(context.Background(), "nope")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, ErrServiceNotFound) {
		t.Errorf("expected ErrServiceNotFound, got %v", err)
	}
}

func TestGetDetail_Found(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	insertService(t, database, "svc1", "running")
	store := NewServiceStore(database)
	detail, err := store.GetDetail(context.Background(), "svc1")
	if err != nil {
		t.Fatalf("GetDetail: %v", err)
	}
	if detail.Subdomain != "svc1.test" {
		t.Errorf("subdomain: got %q, want svc1.test", detail.Subdomain)
	}
	if detail.Status != "running" {
		t.Errorf("status: got %q, want running", detail.Status)
	}
}

func TestGetDetail_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	store := NewServiceStore(database)
	_, err := store.GetDetail(context.Background(), "nope")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, ErrServiceNotFound) {
		t.Errorf("expected ErrServiceNotFound, got %v", err)
	}
}

func TestGetDetail_ParsesStartedAt(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	ts := time.Now().UTC().Format(time.RFC3339)
	insertServiceWithStartedAt(t, database, "svc1", "running", ts)
	store := NewServiceStore(database)
	detail, err := store.GetDetail(context.Background(), "svc1")
	if err != nil {
		t.Fatalf("GetDetail: %v", err)
	}
	if detail.StartedAt == nil {
		t.Error("expected StartedAt to be parsed, got nil")
	}
}

func TestExists_True(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	insertService(t, database, "svc1", "running")
	store := NewServiceStore(database)
	exists, err := store.Exists(context.Background(), "svc1")
	if err != nil {
		t.Fatalf("Exists: %v", err)
	}
	if !exists {
		t.Error("expected true, got false")
	}
}

func TestExists_False(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	store := NewServiceStore(database)
	exists, err := store.Exists(context.Background(), "nope")
	if err != nil {
		t.Fatalf("Exists: %v", err)
	}
	if exists {
		t.Error("expected false, got true")
	}
}
