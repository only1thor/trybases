package authstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"bases/internal/authstore"
)

func TestAccessTokenManager_StoreAndGet(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewAccessTokenManager(database)
	ctx := context.Background()

	tok := authstore.AccessToken{
		Token:     "at1",
		ClientID:  "client1",
		UserID:    "user1",
		Scope:     "openid",
		ExpiresAt: time.Now().Add(time.Hour).UTC(),
		CreatedAt: time.Now().UTC(),
	}
	if err := m.Store(ctx, tok); err != nil {
		t.Fatalf("Store: %v", err)
	}
	got, err := m.Get(ctx, "at1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Token != tok.Token || got.ClientID != tok.ClientID || got.UserID != tok.UserID {
		t.Errorf("got %+v", got)
	}
}

func TestAccessTokenManager_Get_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewAccessTokenManager(database)

	_, err := m.Get(context.Background(), "nonexistent")
	if !errors.Is(err, authstore.ErrAccessTokenNotFound) {
		t.Errorf("want ErrAccessTokenNotFound, got %v", err)
	}
}

func TestAccessTokenManager_Delete(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewAccessTokenManager(database)
	ctx := context.Background()

	tok := authstore.AccessToken{
		Token:     "at1",
		ClientID:  "c1",
		UserID:    "u1",
		Scope:     "openid",
		ExpiresAt: time.Now().Add(time.Hour).UTC(),
		CreatedAt: time.Now().UTC(),
	}
	if err := m.Store(ctx, tok); err != nil {
		t.Fatalf("Store: %v", err)
	}
	if err := m.Delete(ctx, "at1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, err := m.Get(ctx, "at1")
	if !errors.Is(err, authstore.ErrAccessTokenNotFound) {
		t.Errorf("want ErrAccessTokenNotFound after delete, got %v", err)
	}
}

func TestAccessTokenManager_PruneExpired(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewAccessTokenManager(database)
	ctx := context.Background()

	expired := authstore.AccessToken{Token: "exp1", ClientID: "c1", UserID: "u1", Scope: "openid", ExpiresAt: time.Now().Add(-time.Minute).UTC(), CreatedAt: time.Now().UTC()}
	active := authstore.AccessToken{Token: "act1", ClientID: "c1", UserID: "u1", Scope: "openid", ExpiresAt: time.Now().Add(time.Hour).UTC(), CreatedAt: time.Now().UTC()}

	if err := m.Store(ctx, expired); err != nil {
		t.Fatalf("Store expired: %v", err)
	}
	if err := m.Store(ctx, active); err != nil {
		t.Fatalf("Store active: %v", err)
	}
	if err := m.PruneExpired(ctx); err != nil {
		t.Fatalf("PruneExpired: %v", err)
	}
	if _, err := m.Get(ctx, "exp1"); !errors.Is(err, authstore.ErrAccessTokenNotFound) {
		t.Errorf("expired token should be pruned, got %v", err)
	}
	if _, err := m.Get(ctx, "act1"); err != nil {
		t.Errorf("active token should survive pruning, got %v", err)
	}
}

func TestRefreshTokenManager_StoreAndGet(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewRefreshTokenManager(database)
	ctx := context.Background()

	tok := authstore.RefreshToken{
		Token:     "rt1",
		ClientID:  "client1",
		UserID:    "user1",
		Scope:     "openid offline_access",
		ExpiresAt: time.Now().Add(24 * time.Hour).UTC(),
		CreatedAt: time.Now().UTC(),
	}
	if err := m.Store(ctx, tok); err != nil {
		t.Fatalf("Store: %v", err)
	}
	got, err := m.Get(ctx, "rt1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Token != tok.Token || got.Scope != tok.Scope {
		t.Errorf("got %+v", got)
	}
}

func TestRefreshTokenManager_Get_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewRefreshTokenManager(database)

	_, err := m.Get(context.Background(), "nonexistent")
	if !errors.Is(err, authstore.ErrRefreshTokenNotFound) {
		t.Errorf("want ErrRefreshTokenNotFound, got %v", err)
	}
}

func TestRefreshTokenManager_Delete(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewRefreshTokenManager(database)
	ctx := context.Background()

	tok := authstore.RefreshToken{Token: "rt1", ClientID: "c1", UserID: "u1", Scope: "openid", ExpiresAt: time.Now().Add(time.Hour).UTC(), CreatedAt: time.Now().UTC()}
	if err := m.Store(ctx, tok); err != nil {
		t.Fatalf("Store: %v", err)
	}
	if err := m.Delete(ctx, "rt1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, err := m.Get(ctx, "rt1")
	if !errors.Is(err, authstore.ErrRefreshTokenNotFound) {
		t.Errorf("want ErrRefreshTokenNotFound after delete, got %v", err)
	}
}

func TestRefreshTokenManager_PruneExpired(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	m := authstore.NewRefreshTokenManager(database)
	ctx := context.Background()

	expired := authstore.RefreshToken{Token: "exp1", ClientID: "c1", UserID: "u1", Scope: "openid", ExpiresAt: time.Now().Add(-time.Minute).UTC(), CreatedAt: time.Now().UTC()}
	active := authstore.RefreshToken{Token: "act1", ClientID: "c1", UserID: "u1", Scope: "openid", ExpiresAt: time.Now().Add(time.Hour).UTC(), CreatedAt: time.Now().UTC()}

	if err := m.Store(ctx, expired); err != nil {
		t.Fatalf("Store expired: %v", err)
	}
	if err := m.Store(ctx, active); err != nil {
		t.Fatalf("Store active: %v", err)
	}
	if err := m.PruneExpired(ctx); err != nil {
		t.Fatalf("PruneExpired: %v", err)
	}
	if _, err := m.Get(ctx, "exp1"); !errors.Is(err, authstore.ErrRefreshTokenNotFound) {
		t.Errorf("expired refresh token should be pruned, got %v", err)
	}
	if _, err := m.Get(ctx, "act1"); err != nil {
		t.Errorf("active refresh token should survive pruning, got %v", err)
	}
}
