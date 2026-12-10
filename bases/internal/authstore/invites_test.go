package authstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"bases/internal/authstore"
)

func TestInviteStore_Generate(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewInviteStore(database)
	ctx := context.Background()

	inv, err := s.Generate(ctx, 24*time.Hour)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if inv.Token == "" {
		t.Error("expected non-empty token")
	}
	if inv.Used {
		t.Error("new invite should not be marked used")
	}
	if inv.ExpiresAt.Before(time.Now()) {
		t.Error("expected expires_at in the future")
	}
}

func TestInviteStore_Generate_TokenIsURLSafe(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewInviteStore(database)
	ctx := context.Background()

	inv, err := s.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	for _, ch := range inv.Token {
		if !isURLSafe(ch) {
			t.Errorf("token contains non-URL-safe character: %q", ch)
		}
	}
}

func isURLSafe(r rune) bool {
	return (r >= 'A' && r <= 'Z') ||
		(r >= 'a' && r <= 'z') ||
		(r >= '0' && r <= '9') ||
		r == '-' || r == '_'
}

func TestInviteStore_Get(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewInviteStore(database)
	ctx := context.Background()

	inv, err := s.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	got, err := s.Get(ctx, inv.Token)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Token != inv.Token {
		t.Errorf("got token %q, want %q", got.Token, inv.Token)
	}
}

func TestInviteStore_Get_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewInviteStore(database)

	_, err := s.Get(context.Background(), "nonexistent")
	if !errors.Is(err, authstore.ErrInviteNotFound) {
		t.Errorf("want ErrInviteNotFound, got %v", err)
	}
}

func TestInviteStore_MarkUsed(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewInviteStore(database)
	ctx := context.Background()

	inv, err := s.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if err := s.MarkUsed(ctx, inv.Token); err != nil {
		t.Fatalf("MarkUsed: %v", err)
	}

	got, err := s.Get(ctx, inv.Token)
	if err != nil {
		t.Fatalf("Get after MarkUsed: %v", err)
	}
	if !got.Used {
		t.Error("expected Used=true after MarkUsed")
	}
}

func TestInviteStore_ExpiredTokenRejected(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewInviteStore(database)
	ctx := context.Background()

	// Generate with negative TTL to force expiry in the past.
	inv, err := s.Generate(ctx, -time.Minute)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	_, err = s.Get(ctx, inv.Token)
	if !errors.Is(err, authstore.ErrInviteExpired) {
		t.Errorf("want ErrInviteExpired for expired token, got %v", err)
	}
}

func TestInviteStore_UniquenessAcrossGenerations(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewInviteStore(database)
	ctx := context.Background()

	seen := make(map[string]bool)
	for i := range 10 {
		inv, err := s.Generate(ctx, time.Hour)
		if err != nil {
			t.Fatalf("Generate[%d]: %v", i, err)
		}
		if seen[inv.Token] {
			t.Errorf("duplicate token generated: %q", inv.Token)
		}
		seen[inv.Token] = true
	}
}

func TestInviteStore_GenerateForUser_StoresUserID(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewInviteStore(database)
	ctx := context.Background()

	inv, err := s.GenerateForUser(ctx, time.Hour, "user-abc")
	if err != nil {
		t.Fatalf("GenerateForUser: %v", err)
	}
	if inv.UserID != "user-abc" {
		t.Errorf("UserID: got %q, want %q", inv.UserID, "user-abc")
	}

	// Get should return UserID too.
	got, err := s.Get(ctx, inv.Token)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.UserID != "user-abc" {
		t.Errorf("Get UserID: got %q, want %q", got.UserID, "user-abc")
	}
}

func TestInviteStore_Generate_UserIDIsEmpty(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewInviteStore(database)
	ctx := context.Background()

	inv, err := s.Generate(ctx, time.Hour)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if inv.UserID != "" {
		t.Errorf("Generate UserID: got %q, want empty", inv.UserID)
	}
}
