package authstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"bases/internal/authstore"
)

func TestPKCEManager_StoreAndGet(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewPKCEManager(database)
	ctx := context.Background()

	p := authstore.PKCEData{
		CodeChallenge:       "challenge1",
		ClientID:            "client1",
		CodeChallengeMethod: "S256",
		ExpiresAt:           time.Now().Add(10 * time.Minute).UTC(),
	}
	if err := m.Store(ctx, p); err != nil {
		t.Fatalf("Store: %v", err)
	}

	got, err := m.Get(ctx, "challenge1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.CodeChallenge != p.CodeChallenge || got.ClientID != p.ClientID || got.CodeChallengeMethod != p.CodeChallengeMethod {
		t.Errorf("got %+v", got)
	}
}

func TestPKCEManager_Get_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewPKCEManager(database)

	_, err := m.Get(context.Background(), "nonexistent")
	if !errors.Is(err, authstore.ErrPKCENotFound) {
		t.Errorf("want ErrPKCENotFound, got %v", err)
	}
}

func TestPKCEManager_Delete(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewPKCEManager(database)
	ctx := context.Background()

	p := authstore.PKCEData{
		CodeChallenge:       "ch1",
		ClientID:            "c1",
		CodeChallengeMethod: "S256",
		ExpiresAt:           time.Now().Add(time.Minute).UTC(),
	}
	if err := m.Store(ctx, p); err != nil {
		t.Fatalf("Store: %v", err)
	}
	if err := m.Delete(ctx, "ch1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, err := m.Get(ctx, "ch1")
	if !errors.Is(err, authstore.ErrPKCENotFound) {
		t.Errorf("want ErrPKCENotFound after delete, got %v", err)
	}
}

func TestPKCEManager_PruneExpired(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewPKCEManager(database)
	ctx := context.Background()

	expired := authstore.PKCEData{CodeChallenge: "exp1", ClientID: "c1", CodeChallengeMethod: "S256", ExpiresAt: time.Now().Add(-time.Minute).UTC()}
	active := authstore.PKCEData{CodeChallenge: "act1", ClientID: "c1", CodeChallengeMethod: "S256", ExpiresAt: time.Now().Add(time.Hour).UTC()}

	if err := m.Store(ctx, expired); err != nil {
		t.Fatalf("Store expired: %v", err)
	}
	if err := m.Store(ctx, active); err != nil {
		t.Fatalf("Store active: %v", err)
	}
	if err := m.PruneExpired(ctx); err != nil {
		t.Fatalf("PruneExpired: %v", err)
	}
	if _, err := m.Get(ctx, "exp1"); !errors.Is(err, authstore.ErrPKCENotFound) {
		t.Errorf("expired PKCE should be pruned, got %v", err)
	}
	if _, err := m.Get(ctx, "act1"); err != nil {
		t.Errorf("active PKCE should survive pruning, got %v", err)
	}
}
