package authstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"bases/internal/authstore"
)

func TestCredentialStore_Insert(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	us := authstore.NewUserStore(database)
	cs := authstore.NewCredentialStore(database)
	ctx := context.Background()

	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
		t.Fatalf("Insert user: %v", err)
	}

	cred := authstore.Credential{
		ID:         []byte("credid1"),
		UserID:     "u1",
		PublicKey:  []byte{0xde, 0xad, 0xbe, 0xef},
		SignCount:  0,
		AAGUID:     []byte{},
		Transports: []string{"usb"},
		CreatedAt:  time.Unix(1700000000, 0).UTC(),
	}
	if err := cs.Insert(ctx, cred); err != nil {
		t.Fatalf("Insert credential: %v", err)
	}
}

func TestCredentialStore_GetByUserID(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	us := authstore.NewUserStore(database)
	cs := authstore.NewCredentialStore(database)
	ctx := context.Background()

	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
		t.Fatalf("Insert user: %v", err)
	}

	creds := []authstore.Credential{
		{ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01}, SignCount: 0, AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Unix(1700000000, 0).UTC()},
		{ID: []byte("c2"), UserID: "u1", PublicKey: []byte{0x02}, SignCount: 5, AAGUID: []byte{}, Transports: []string{"nfc"}, CreatedAt: time.Unix(1700000001, 0).UTC()},
	}
	for _, c := range creds {
		if err := cs.Insert(ctx, c); err != nil {
			t.Fatalf("Insert credential: %v", err)
		}
	}

	got, err := cs.GetByUserID(ctx, "u1")
	if err != nil {
		t.Fatalf("GetByUserID: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("want 2 credentials, got %d", len(got))
	}
}

func TestCredentialStore_GetByID(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	us := authstore.NewUserStore(database)
	cs := authstore.NewCredentialStore(database)
	ctx := context.Background()

	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
		t.Fatalf("Insert user: %v", err)
	}

	cred := authstore.Credential{
		ID:         []byte("credid1"),
		UserID:     "u1",
		PublicKey:  []byte{0xde, 0xad},
		SignCount:  42,
		AAGUID:     []byte{0xaa},
		Transports: []string{"usb", "nfc"},
		CreatedAt:  time.Unix(1700000000, 0).UTC(),
	}
	if err := cs.Insert(ctx, cred); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	got, err := cs.GetByID(ctx, []byte("credid1"))
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.SignCount != 42 || got.UserID != "u1" {
		t.Errorf("got sign_count=%d userID=%q", got.SignCount, got.UserID)
	}
}

func TestCredentialStore_GetByID_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	cs := authstore.NewCredentialStore(database)

	_, err := cs.GetByID(context.Background(), []byte("nonexistent"))
	if !errors.Is(err, authstore.ErrCredentialNotFound) {
		t.Errorf("want ErrCredentialNotFound, got %v", err)
	}
}

func TestCredentialStore_UpdateSignCount(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	us := authstore.NewUserStore(database)
	cs := authstore.NewCredentialStore(database)
	ctx := context.Background()

	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
		t.Fatalf("Insert user: %v", err)
	}

	cred := authstore.Credential{
		ID:         []byte("c1"),
		UserID:     "u1",
		PublicKey:  []byte{0x01},
		SignCount:  0,
		AAGUID:     []byte{},
		Transports: []string{},
		CreatedAt:  time.Unix(1700000000, 0).UTC(),
	}
	if err := cs.Insert(ctx, cred); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	if err := cs.UpdateSignCount(ctx, []byte("c1"), 100); err != nil {
		t.Fatalf("UpdateSignCount: %v", err)
	}

	got, err := cs.GetByID(ctx, []byte("c1"))
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.SignCount != 100 {
		t.Errorf("want sign_count=100, got %d", got.SignCount)
	}
}

func TestCredentialStore_Insert_SetsNameFromAAGUID(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	us := authstore.NewUserStore(database)
	cs := authstore.NewCredentialStore(database)
	ctx := context.Background()

	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
		t.Fatalf("Insert user: %v", err)
	}

	// YubiKey 5 NFC AAGUID: fa2b99dc-9e39-4257-8f92-4a30d23c4118
	yubiAAGUID := []byte{0xfa, 0x2b, 0x99, 0xdc, 0x9e, 0x39, 0x42, 0x57, 0x8f, 0x92, 0x4a, 0x30, 0xd2, 0x3c, 0x41, 0x18}
	cred := authstore.Credential{
		ID: []byte("c-yubikey"), UserID: "u1",
		PublicKey: []byte{0x01}, AAGUID: yubiAAGUID,
		Transports: []string{}, CreatedAt: time.Unix(1700000000, 0).UTC(),
	}
	if err := cs.Insert(ctx, cred); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	got, err := cs.GetByID(ctx, []byte("c-yubikey"))
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Name != "YubiKey 5 NFC" {
		t.Errorf("Name = %q, want %q", got.Name, "YubiKey 5 NFC")
	}
}

func TestCredentialStore_UpdateSignCount_SetsLastUsedAt(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	us := authstore.NewUserStore(database)
	cs := authstore.NewCredentialStore(database)
	ctx := context.Background()

	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
		t.Fatalf("Insert user: %v", err)
	}
	cred := authstore.Credential{
		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Unix(1700000000, 0).UTC(),
	}
	if err := cs.Insert(ctx, cred); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	before := time.Now()
	if err := cs.UpdateSignCount(ctx, []byte("c1"), 5); err != nil {
		t.Fatalf("UpdateSignCount: %v", err)
	}
	after := time.Now()

	got, err := cs.GetByID(ctx, []byte("c1"))
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.LastUsedAt.IsZero() {
		t.Fatal("LastUsedAt is zero after UpdateSignCount")
	}
	if got.LastUsedAt.Before(before.Truncate(time.Second)) || got.LastUsedAt.After(after.Add(time.Second)) {
		t.Errorf("LastUsedAt %v not in expected range [%v, %v]", got.LastUsedAt, before, after)
	}
}

func TestCredentialStore_RenameCredential(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	us := authstore.NewUserStore(database)
	cs := authstore.NewCredentialStore(database)
	ctx := context.Background()

	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
		t.Fatalf("Insert user: %v", err)
	}
	if err := us.Insert(ctx, authstore.User{ID: "u2", Username: "bob", Email: "b@b.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
		t.Fatalf("Insert user: %v", err)
	}
	cred := authstore.Credential{
		ID: []byte("c1"), UserID: "u1", PublicKey: []byte{0x01},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Unix(1700000000, 0).UTC(),
	}
	if err := cs.Insert(ctx, cred); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	// Rename own credential.
	if err := cs.RenameCredential(ctx, []byte("c1"), "u1", "My Key"); err != nil {
		t.Fatalf("RenameCredential: %v", err)
	}
	got, err := cs.GetByID(ctx, []byte("c1"))
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Name != "My Key" {
		t.Errorf("Name = %q, want %q", got.Name, "My Key")
	}

	// Rename with wrong userID should be a no-op (no error, name unchanged).
	if err := cs.RenameCredential(ctx, []byte("c1"), "u2", "Stolen Name"); err != nil {
		t.Fatalf("RenameCredential wrong user: %v", err)
	}
	got2, err := cs.GetByID(ctx, []byte("c1"))
	if err != nil {
		t.Fatalf("GetByID after wrong-user rename: %v", err)
	}
	if got2.Name != "My Key" {
		t.Errorf("Name after wrong-user rename = %q, want %q", got2.Name, "My Key")
	}
}

func TestCredentialStore_DeleteForUser_Success(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	us := authstore.NewUserStore(database)
	cs := authstore.NewCredentialStore(database)
	ctx := context.Background()

	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
		t.Fatalf("Insert user: %v", err)
	}
	for _, id := range [][]byte{[]byte("c1"), []byte("c2")} {
		if err := cs.Insert(ctx, authstore.Credential{
			ID: id, UserID: "u1", PublicKey: []byte{0x01},
			AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Unix(1700000000, 0).UTC(),
		}); err != nil {
			t.Fatalf("Insert %s: %v", id, err)
		}
	}

	if err := cs.DeleteForUser(ctx, []byte("c1"), "u1"); err != nil {
		t.Fatalf("DeleteForUser: %v", err)
	}
	_, err := cs.GetByID(ctx, []byte("c1"))
	if !errors.Is(err, authstore.ErrCredentialNotFound) {
		t.Errorf("expected ErrCredentialNotFound after delete, got %v", err)
	}
}

func TestCredentialStore_DeleteForUser_LastCredential(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	us := authstore.NewUserStore(database)
	cs := authstore.NewCredentialStore(database)
	ctx := context.Background()

	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "a@a.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
		t.Fatalf("Insert user: %v", err)
	}
	if err := cs.Insert(ctx, authstore.Credential{
		ID: []byte("only"), UserID: "u1", PublicKey: []byte{0x01},
		AAGUID: []byte{}, Transports: []string{}, CreatedAt: time.Unix(1700000000, 0).UTC(),
	}); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	err := cs.DeleteForUser(ctx, []byte("only"), "u1")
	if !errors.Is(err, authstore.ErrLastCredential) {
		t.Errorf("expected ErrLastCredential, got %v", err)
	}

	// Credential must still exist.
	if _, getErr := cs.GetByID(ctx, []byte("only")); getErr != nil {
		t.Errorf("credential should still exist after failed delete, GetByID: %v", getErr)
	}
}

func TestCredentialStore_Delete(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	us := authstore.NewUserStore(database)
	cs := authstore.NewCredentialStore(database)
	ctx := context.Background()

	if err := us.Insert(ctx, authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}); err != nil {
		t.Fatalf("Insert user: %v", err)
	}

	cred := authstore.Credential{
		ID:         []byte("c1"),
		UserID:     "u1",
		PublicKey:  []byte{0x01},
		SignCount:  0,
		AAGUID:     []byte{},
		Transports: []string{},
		CreatedAt:  time.Unix(1700000000, 0).UTC(),
	}
	if err := cs.Insert(ctx, cred); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	if err := cs.Delete(ctx, []byte("c1")); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	_, err := cs.GetByID(ctx, []byte("c1"))
	if !errors.Is(err, authstore.ErrCredentialNotFound) {
		t.Errorf("want ErrCredentialNotFound after delete, got %v", err)
	}
}
