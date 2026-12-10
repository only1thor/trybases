package authstore_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"bases/internal/authstore"
	"bases/internal/db"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func TestUserStore_Insert(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	u := authstore.User{
		ID:        "u1",
		Username:  "alice",
		Email:     "alice@example.com",
		IsAdmin:   false,
		CreatedAt: time.Unix(1700000000, 0).UTC(),
	}
	if err := s.Insert(ctx, u); err != nil {
		t.Fatalf("Insert: %v", err)
	}
}

func TestUserStore_GetByID(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	want := authstore.User{
		ID:        "u2",
		Username:  "bob",
		Email:     "bob@example.com",
		IsAdmin:   true,
		CreatedAt: time.Unix(1700000000, 0).UTC(),
	}
	if err := s.Insert(ctx, want); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	got, err := s.GetByID(ctx, "u2")
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.ID != want.ID || got.Username != want.Username || got.Email != want.Email || got.IsAdmin != want.IsAdmin {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestUserStore_GetByID_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)

	_, err := s.GetByID(context.Background(), "nonexistent")
	if !errors.Is(err, authstore.ErrUserNotFound) {
		t.Errorf("want ErrUserNotFound, got %v", err)
	}
}

func TestUserStore_GetByUsername(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	want := authstore.User{
		ID:        "u3",
		Username:  "carol",
		Email:     "carol@example.com",
		IsAdmin:   false,
		CreatedAt: time.Unix(1700000000, 0).UTC(),
	}
	if err := s.Insert(ctx, want); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	got, err := s.GetByUsername(ctx, "carol")
	if err != nil {
		t.Fatalf("GetByUsername: %v", err)
	}
	if got.Username != want.Username {
		t.Errorf("got username %q, want %q", got.Username, want.Username)
	}
}

func TestUserStore_GetByUsername_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)

	_, err := s.GetByUsername(context.Background(), "nobody")
	if !errors.Is(err, authstore.ErrUserNotFound) {
		t.Errorf("want ErrUserNotFound, got %v", err)
	}
}

func TestUserStore_List(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	users := []authstore.User{
		{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()},
		{ID: "u2", Username: "bob", Email: "bob@example.com", IsAdmin: true, CreatedAt: time.Unix(1700000001, 0).UTC()},
		{ID: "u3", Username: "carol", Email: "carol@example.com", IsAdmin: false, CreatedAt: time.Unix(1700000002, 0).UTC()},
	}
	for _, u := range users {
		if err := s.Insert(ctx, u); err != nil {
			t.Fatalf("Insert %s: %v", u.Username, err)
		}
	}

	list, err := s.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 3 {
		t.Errorf("want 3 users, got %d", len(list))
	}
}

func TestUserStore_SetAdmin(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	u := authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}
	if err := s.Insert(ctx, u); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	if err := s.SetAdmin(ctx, "u1", true); err != nil {
		t.Fatalf("SetAdmin true: %v", err)
	}
	got, err := s.GetByID(ctx, "u1")
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if !got.IsAdmin {
		t.Error("expected IsAdmin=true after SetAdmin(true)")
	}

	if err := s.SetAdmin(ctx, "u1", false); err != nil {
		t.Fatalf("SetAdmin false: %v", err)
	}
	got, err = s.GetByID(ctx, "u1")
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.IsAdmin {
		t.Error("expected IsAdmin=false after SetAdmin(false)")
	}
}

func TestUserStore_Update(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	if err := s.Insert(ctx, authstore.User{
		ID: "u1", Username: "alice", Email: "alice@old.com",
		IsAdmin: false, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	if err := s.Update(ctx, "u1", "alice2", "alice@new.com"); err != nil {
		t.Fatalf("Update: %v", err)
	}

	got, err := s.GetByID(ctx, "u1")
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Username != "alice2" {
		t.Errorf("expected username 'alice2', got %q", got.Username)
	}
	if got.Email != "alice@new.com" {
		t.Errorf("expected email 'alice@new.com', got %q", got.Email)
	}
}

func TestUserStore_Update_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	err := s.Update(ctx, "nonexistent", "x", "x@x.com")
	if !errors.Is(err, authstore.ErrUserNotFound) {
		t.Errorf("want ErrUserNotFound, got %v", err)
	}
}

func TestUserStore_Delete(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	u := authstore.User{ID: "u1", Username: "alice", Email: "alice@example.com", IsAdmin: false, CreatedAt: time.Unix(1700000000, 0).UTC()}
	if err := s.Insert(ctx, u); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	if err := s.Delete(ctx, "u1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, err := s.GetByID(ctx, "u1")
	if !errors.Is(err, authstore.ErrUserNotFound) {
		t.Errorf("want ErrUserNotFound after delete, got %v", err)
	}
}

// TestUserStore_GetThemePref_Default verifies that a new user gets "auto" by default.
func TestUserStore_GetThemePref_Default(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	u := authstore.User{ID: "tp1", Username: "tpuser", Email: "tp@example.com", CreatedAt: time.Unix(1700000000, 0).UTC()}
	if err := s.Insert(ctx, u); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	pref, err := s.GetThemePref(ctx, "tp1")
	if err != nil {
		t.Fatalf("GetThemePref: %v", err)
	}
	if pref != "auto" {
		t.Errorf("got %q, want %q", pref, "auto")
	}
}

// TestUserStore_GetThemePref_NotFound verifies ErrUserNotFound for unknown IDs.
func TestUserStore_GetThemePref_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)

	_, err := s.GetThemePref(context.Background(), "no-such-user")
	if !errors.Is(err, authstore.ErrUserNotFound) {
		t.Errorf("want ErrUserNotFound, got %v", err)
	}
}

// TestUserStore_SetThemePref_Persists verifies that SetThemePref persists each valid value.
func TestUserStore_SetThemePref_Persists(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	u := authstore.User{ID: "sp1", Username: "spuser", Email: "sp@example.com", CreatedAt: time.Unix(1700000000, 0).UTC()}
	if err := s.Insert(ctx, u); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	for _, pref := range []string{"light", "dark", "auto"} {
		if err := s.SetThemePref(ctx, "sp1", pref); err != nil {
			t.Fatalf("SetThemePref(%q): %v", pref, err)
		}
		got, err := s.GetThemePref(ctx, "sp1")
		if err != nil {
			t.Fatalf("GetThemePref after SetThemePref(%q): %v", pref, err)
		}
		if got != pref {
			t.Errorf("after SetThemePref(%q): got %q", pref, got)
		}
	}
}

// TestUserStore_SetThemePref_InvalidValue verifies ErrInvalidThemePref for bad values.
func TestUserStore_SetThemePref_InvalidValue(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	u := authstore.User{ID: "sp2", Username: "spuser2", Email: "sp2@example.com", CreatedAt: time.Unix(1700000000, 0).UTC()}
	if err := s.Insert(ctx, u); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	for _, bad := range []string{"", "DARK", "system", "Auto"} {
		err := s.SetThemePref(ctx, "sp2", bad)
		if !errors.Is(err, authstore.ErrInvalidThemePref) {
			t.Errorf("SetThemePref(%q): want ErrInvalidThemePref, got %v", bad, err)
		}
	}
}

// TestUserStore_SetThemePref_NotFound verifies ErrUserNotFound for unknown user.
func TestUserStore_SetThemePref_NotFound(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)

	err := s.SetThemePref(context.Background(), "ghost", "dark")
	if !errors.Is(err, authstore.ErrUserNotFound) {
		t.Errorf("want ErrUserNotFound, got %v", err)
	}
}

func TestUserStore_HasAny_EmptyDB(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)

	got, err := s.HasAny(context.Background())
	if err != nil {
		t.Fatalf("HasAny: %v", err)
	}
	if got {
		t.Error("HasAny: want false on empty DB, got true")
	}
}

func TestUserStore_HasAny_WithUser(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	if err := s.Insert(ctx, authstore.User{
		ID:        "u-any",
		Username:  "someone",
		Email:     "s@example.com",
		CreatedAt: time.Unix(1700000000, 0).UTC(),
	}); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	got, err := s.HasAny(ctx)
	if err != nil {
		t.Fatalf("HasAny: %v", err)
	}
	if !got {
		t.Error("HasAny: want true after inserting a user, got false")
	}
}

func TestUserStore_CountAdmins(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	s := authstore.NewUserStore(database)
	ctx := context.Background()

	// Zero admins initially.
	n, err := s.CountAdmins(ctx)
	if err != nil {
		t.Fatalf("CountAdmins (empty): %v", err)
	}
	if n != 0 {
		t.Errorf("CountAdmins (empty): got %d, want 0", n)
	}

	// Insert one admin and one non-admin.
	_ = s.Insert(ctx, authstore.User{ID: "a1", Username: "alice", Email: "a@example.com", IsAdmin: true, CreatedAt: time.Now()})
	_ = s.Insert(ctx, authstore.User{ID: "b1", Username: "bob", Email: "b@example.com", IsAdmin: false, CreatedAt: time.Now()})

	n, err = s.CountAdmins(ctx)
	if err != nil {
		t.Fatalf("CountAdmins (one admin): %v", err)
	}
	if n != 1 {
		t.Errorf("CountAdmins (one admin): got %d, want 1", n)
	}
}
