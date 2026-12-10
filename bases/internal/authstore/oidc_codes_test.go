package authstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"bases/internal/authstore"
)

func TestCodeManager_StoreAndGet(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewCodeManager(database)
	ctx := context.Background()

	code := authstore.AuthCode{
		Code:                "authcode1",
		ClientID:            "client1",
		UserID:              "user1",
		RedirectURI:         "https://example.com/cb",
		Scope:               "openid",
		Nonce:               "nonce1",
		CodeChallenge:       "challenge1",
		CodeChallengeMethod: "S256",
		ExpiresAt:           time.Now().Add(5 * time.Minute).UTC(),
		CreatedAt:           time.Now().UTC(),
	}
	if err := m.Store(ctx, code); err != nil {
		t.Fatalf("Store: %v", err)
	}

	got, err := m.Get(ctx, "authcode1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Code != code.Code || got.ClientID != code.ClientID || got.UserID != code.UserID {
		t.Errorf("got %+v", got)
	}
	if got.CodeChallenge != code.CodeChallenge || got.CodeChallengeMethod != code.CodeChallengeMethod {
		t.Errorf("PKCE mismatch: challenge=%q method=%q", got.CodeChallenge, got.CodeChallengeMethod)
	}
}

func TestCodeManager_Get_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewCodeManager(database)

	_, err := m.Get(context.Background(), "nonexistent")
	if !errors.Is(err, authstore.ErrCodeNotFound) {
		t.Errorf("want ErrCodeNotFound, got %v", err)
	}
}

func TestCodeManager_Delete(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewCodeManager(database)
	ctx := context.Background()

	code := authstore.AuthCode{
		Code:      "code1",
		ClientID:  "c1",
		UserID:    "u1",
		ExpiresAt: time.Now().Add(time.Minute).UTC(),
		CreatedAt: time.Now().UTC(),
	}
	if err := m.Store(ctx, code); err != nil {
		t.Fatalf("Store: %v", err)
	}
	if err := m.Delete(ctx, "code1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, err := m.Get(ctx, "code1")
	if !errors.Is(err, authstore.ErrCodeNotFound) {
		t.Errorf("want ErrCodeNotFound after delete, got %v", err)
	}
}

func TestCodeManager_PruneExpired(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewCodeManager(database)
	ctx := context.Background()

	expired := authstore.AuthCode{
		Code:      "expired1",
		ClientID:  "c1",
		UserID:    "u1",
		ExpiresAt: time.Now().Add(-time.Minute).UTC(),
		CreatedAt: time.Now().UTC(),
	}
	active := authstore.AuthCode{
		Code:      "active1",
		ClientID:  "c1",
		UserID:    "u1",
		ExpiresAt: time.Now().Add(time.Hour).UTC(),
		CreatedAt: time.Now().UTC(),
	}

	if err := m.Store(ctx, expired); err != nil {
		t.Fatalf("Store expired: %v", err)
	}
	if err := m.Store(ctx, active); err != nil {
		t.Fatalf("Store active: %v", err)
	}

	if err := m.PruneExpired(ctx); err != nil {
		t.Fatalf("PruneExpired: %v", err)
	}

	_, err := m.Get(ctx, "expired1")
	if !errors.Is(err, authstore.ErrCodeNotFound) {
		t.Errorf("expired code should be pruned, got %v", err)
	}

	_, err = m.Get(ctx, "active1")
	if err != nil {
		t.Errorf("active code should survive pruning, got %v", err)
	}
}
