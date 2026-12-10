package authstore_test

import (
	"context"
	"errors"
	"testing"

	"bases/internal/authstore"
)

func TestOIDCClientStore_Insert_ReturnsClient(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewOIDCClientStore(database)
	ctx := context.Background()

	client, err := s.Insert(ctx, "marki", "https://marki.example.com/auth/callback")
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}
	if client.ServiceName != "marki" {
		t.Errorf("ServiceName: got %q, want %q", client.ServiceName, "marki")
	}
	if client.ClientID == "" {
		t.Error("expected non-empty ClientID")
	}
	if client.ClientSecret == "" {
		t.Error("expected non-empty ClientSecret")
	}
	if client.RedirectURI != "https://marki.example.com/auth/callback" {
		t.Errorf("RedirectURI: got %q, want %q", client.RedirectURI, "https://marki.example.com/auth/callback")
	}
}

func TestOIDCClientStore_Insert_UniqueClientIDs(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewOIDCClientStore(database)
	ctx := context.Background()

	a, err := s.Insert(ctx, "svc-a", "https://svc-a.example.com/auth/callback")
	if err != nil {
		t.Fatalf("Insert svc-a: %v", err)
	}
	b, err := s.Insert(ctx, "svc-b", "https://svc-b.example.com/auth/callback")
	if err != nil {
		t.Fatalf("Insert svc-b: %v", err)
	}
	if a.ClientID == b.ClientID {
		t.Error("expected unique ClientIDs for different services")
	}
	if a.ClientSecret == b.ClientSecret {
		t.Error("expected unique ClientSecrets for different services")
	}
}

func TestOIDCClientStore_GetByServiceName_Found(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewOIDCClientStore(database)
	ctx := context.Background()

	inserted, err := s.Insert(ctx, "marki", "https://marki.example.com/auth/callback")
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}

	got, err := s.GetByServiceName(ctx, "marki")
	if err != nil {
		t.Fatalf("GetByServiceName: %v", err)
	}
	if got.ClientID != inserted.ClientID {
		t.Errorf("ClientID: got %q, want %q", got.ClientID, inserted.ClientID)
	}
	if got.ClientSecret != inserted.ClientSecret {
		t.Errorf("ClientSecret: got %q, want %q", got.ClientSecret, inserted.ClientSecret)
	}
	if got.RedirectURI != "https://marki.example.com/auth/callback" {
		t.Errorf("RedirectURI: got %q, want %q", got.RedirectURI, "https://marki.example.com/auth/callback")
	}
}

func TestOIDCClientStore_GetByServiceName_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewOIDCClientStore(database)

	_, err := s.GetByServiceName(context.Background(), "nonexistent")
	if !errors.Is(err, authstore.ErrOIDCClientNotFound) {
		t.Errorf("want ErrOIDCClientNotFound, got %v", err)
	}
}

func TestOIDCClientStore_InsertAndGetByClientID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openTestDB(t)
	store := authstore.NewOIDCClientStore(database)

	inserted, err := store.Insert(ctx, "tub", "https://tub.example.com/auth/callback")
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}
	if inserted.ClientID == "" {
		t.Fatal("ClientID is empty")
	}
	if inserted.RedirectURI != "https://tub.example.com/auth/callback" {
		t.Errorf("RedirectURI = %q, want %q", inserted.RedirectURI, "https://tub.example.com/auth/callback")
	}

	got, err := store.GetByClientID(ctx, inserted.ClientID)
	if err != nil {
		t.Fatalf("GetByClientID: %v", err)
	}
	if got.ServiceName != "tub" {
		t.Errorf("ServiceName = %q, want %q", got.ServiceName, "tub")
	}
	if got.ClientSecret != inserted.ClientSecret {
		t.Error("ClientSecret mismatch")
	}
	if got.RedirectURI != "https://tub.example.com/auth/callback" {
		t.Errorf("RedirectURI = %q, want %q", got.RedirectURI, "https://tub.example.com/auth/callback")
	}
}

func TestOIDCClientStore_GetByClientID_NotFound(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openTestDB(t)
	store := authstore.NewOIDCClientStore(database)

	_, err := store.GetByClientID(ctx, "no-such-id")
	if !errors.Is(err, authstore.ErrOIDCClientNotFound) {
		t.Errorf("want ErrOIDCClientNotFound, got %v", err)
	}
}

func TestOIDCClientStore_Delete_RemovesClient(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewOIDCClientStore(database)
	ctx := context.Background()

	if _, err := s.Insert(ctx, "marki", "https://marki.example.com/auth/callback"); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	if err := s.Delete(ctx, "marki"); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	_, err := s.GetByServiceName(ctx, "marki")
	if !errors.Is(err, authstore.ErrOIDCClientNotFound) {
		t.Errorf("after Delete, want ErrOIDCClientNotFound, got %v", err)
	}
}

func TestOIDCClientStore_Delete_NonexistentIsNoop(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewOIDCClientStore(database)

	if err := s.Delete(context.Background(), "nonexistent"); err != nil {
		t.Errorf("Delete of nonexistent service: want nil, got %v", err)
	}
}
