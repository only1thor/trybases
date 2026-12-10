package db

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// T-001
func TestCreateSession(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)

	s := Session{
		ID:        "sess-abc",
		UserID:    "user-1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		CreatedAt: time.Now().UTC().Truncate(time.Second),
		ExpiresAt: time.Now().UTC().Add(8 * time.Hour).Truncate(time.Second),
	}
	if err := CreateSession(t.Context(), db, s); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// Duplicate primary key must return an error.
	if err := CreateSession(t.Context(), db, s); err == nil {
		t.Error("expected error on duplicate session ID, got nil")
	}
}

// T-001
func TestGetSession(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)

	s := Session{
		ID:        "sess-get",
		UserID:    "user-2",
		Username:  "bob",
		Groups:    []string{"bases-admins", "readers"},
		CreatedAt: time.Now().UTC().Truncate(time.Second),
		ExpiresAt: time.Now().UTC().Add(8 * time.Hour).Truncate(time.Second),
	}
	if err := CreateSession(t.Context(), db, s); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	got, err := GetSession(t.Context(), db, s.ID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if got.ID != s.ID {
		t.Errorf("ID: got %q, want %q", got.ID, s.ID)
	}
	if got.UserID != s.UserID {
		t.Errorf("UserID: got %q, want %q", got.UserID, s.UserID)
	}
	if got.Username != s.Username {
		t.Errorf("Username: got %q, want %q", got.Username, s.Username)
	}
	if len(got.Groups) != len(s.Groups) {
		t.Errorf("Groups len: got %d, want %d", len(got.Groups), len(s.Groups))
	} else {
		for i := range s.Groups {
			if got.Groups[i] != s.Groups[i] {
				t.Errorf("Groups[%d]: got %q, want %q", i, got.Groups[i], s.Groups[i])
			}
		}
	}
	if !got.ExpiresAt.Equal(s.ExpiresAt) {
		t.Errorf("ExpiresAt: got %v, want %v", got.ExpiresAt, s.ExpiresAt)
	}

	// Unknown ID must return ErrSessionNotFound.
	_, err = GetSession(t.Context(), db, "no-such-session")
	if !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

// T-001
func TestDeleteSession(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)

	s := Session{
		ID:        "sess-del",
		UserID:    "user-3",
		Username:  "carol",
		Groups:    nil,
		CreatedAt: time.Now().UTC().Truncate(time.Second),
		ExpiresAt: time.Now().UTC().Add(time.Hour).Truncate(time.Second),
	}
	if err := CreateSession(t.Context(), db, s); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := DeleteSession(t.Context(), db, s.ID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	_, err := GetSession(t.Context(), db, s.ID)
	if !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound after delete, got %v", err)
	}

	// Delete of non-existent ID is a no-op (no error).
	if err := DeleteSession(t.Context(), db, "never-existed"); err != nil {
		t.Errorf("expected no error for missing ID, got %v", err)
	}
}

// T-001
func TestDeleteSessionsByUserID(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)

	now := time.Now().UTC().Truncate(time.Second)
	exp := now.Add(time.Hour)

	s1 := Session{ID: "s1", UserID: "shared-user", Username: "u", Groups: nil, CreatedAt: now, ExpiresAt: exp}
	s2 := Session{ID: "s2", UserID: "shared-user", Username: "u", Groups: nil, CreatedAt: now, ExpiresAt: exp}
	s3 := Session{ID: "s3", UserID: "other-user", Username: "v", Groups: nil, CreatedAt: now, ExpiresAt: exp}

	for _, s := range []Session{s1, s2, s3} {
		if err := CreateSession(t.Context(), db, s); err != nil {
			t.Fatalf("CreateSession %s: %v", s.ID, err)
		}
	}

	if err := DeleteSessionsByUserID(t.Context(), db, "shared-user"); err != nil {
		t.Fatalf("DeleteSessionsByUserID: %v", err)
	}

	// Both shared-user sessions must be gone.
	for _, id := range []string{"s1", "s2"} {
		_, err := GetSession(t.Context(), db, id)
		if !errors.Is(err, ErrSessionNotFound) {
			t.Errorf("session %s: expected ErrSessionNotFound, got %v", id, err)
		}
	}
	// Unrelated session must survive.
	if _, err := GetSession(t.Context(), db, "s3"); err != nil {
		t.Errorf("session s3 should survive, got %v", err)
	}

	// No-op when user ID matches nothing.
	if err := DeleteSessionsByUserID(t.Context(), db, "nobody"); err != nil {
		t.Errorf("expected no error for unmatched user ID, got %v", err)
	}
}

// T-001
func TestPruneExpiredSessions(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)

	now := time.Now().UTC().Truncate(time.Second)
	past := Session{
		ID:        "expired",
		UserID:    "u1",
		Username:  "old",
		Groups:    nil,
		CreatedAt: now.Add(-2 * time.Hour),
		ExpiresAt: now.Add(-time.Hour),
	}
	future := Session{
		ID:        "valid",
		UserID:    "u2",
		Username:  "new",
		Groups:    nil,
		CreatedAt: now,
		ExpiresAt: now.Add(time.Hour),
	}
	for _, s := range []Session{past, future} {
		if err := CreateSession(t.Context(), db, s); err != nil {
			t.Fatalf("CreateSession %s: %v", s.ID, err)
		}
	}

	if err := PruneExpiredSessions(t.Context(), db); err != nil {
		t.Fatalf("PruneExpiredSessions: %v", err)
	}

	_, err := GetSession(t.Context(), db, "expired")
	if !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("expired session should be pruned, got %v", err)
	}
	if _, err := GetSession(t.Context(), db, "valid"); err != nil {
		t.Errorf("valid session should survive, got %v", err)
	}
}

func TestSession_CSRFToken_RoundTrip(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)

	sess := Session{
		ID:        "csrf-round-trip",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"g1"},
		CSRFToken: "abc123tokenvalue",
		CreatedAt: time.Now().UTC().Truncate(time.Second),
		ExpiresAt: time.Now().UTC().Add(2 * time.Hour).Truncate(time.Second),
	}
	if err := CreateSession(t.Context(), db, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	got, err := GetSession(t.Context(), db, sess.ID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if got.CSRFToken != "abc123tokenvalue" {
		t.Errorf("CSRFToken = %q, want %q", got.CSRFToken, "abc123tokenvalue")
	}
}

func TestSession_CredentialID_RoundTrip(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)

	s := Session{
		ID:           "sess-cred",
		UserID:       "user-cred",
		Username:     "alice",
		Groups:       []string{},
		CredentialID: "abc123",
		CreatedAt:    time.Now().UTC().Truncate(time.Second),
		ExpiresAt:    time.Now().UTC().Add(8 * time.Hour).Truncate(time.Second),
	}
	if err := CreateSession(context.Background(), db, s); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	got, err := GetSession(context.Background(), db, "sess-cred")
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if got.CredentialID != "abc123" {
		t.Errorf("CredentialID = %q, want %q", got.CredentialID, "abc123")
	}
}
