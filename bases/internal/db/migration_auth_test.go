package db

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// setupTestDB creates a new temporary database for testing.
// If createUser is true, it also inserts a test user for FK constraints.
func setupTestDB(t *testing.T, createUser bool) *sql.DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if createUser {
		ctx := context.Background()
		_, err = db.ExecContext(ctx, `INSERT INTO users (id, username, email, is_admin, created_at) VALUES ('u1', 'alice', 'alice@example.com', 0, 1)`)
		if err != nil {
			t.Fatalf("insert test user: %v", err)
		}
	}

	return db
}

// TestMigration_AuthTables verifies that migration 4 creates all required auth tables
// with the correct columns and constraints.
func TestMigration_AuthTables(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("users table", func(t *testing.T) {
		t.Parallel()
		db := setupTestDB(t, false)
		_, err := db.ExecContext(ctx, `INSERT INTO users (id, username, email, is_admin, created_at)
			VALUES ('u1', 'alice', 'alice@example.com', 0, 1700000000)`)
		if err != nil {
			t.Fatalf("insert into users: %v", err)
		}
		var id, username, email string
		var isAdmin, createdAt int64
		err = db.QueryRowContext(ctx, `SELECT id, username, email, is_admin, created_at FROM users WHERE id = 'u1'`).
			Scan(&id, &username, &email, &isAdmin, &createdAt)
		if err != nil {
			t.Fatalf("select from users: %v", err)
		}
		if id != "u1" || username != "alice" || email != "alice@example.com" || isAdmin != 0 || createdAt != 1700000000 {
			t.Errorf("unexpected row: id=%q username=%q email=%q isAdmin=%d createdAt=%d",
				id, username, email, isAdmin, createdAt)
		}
	})

	t.Run("users username unique constraint", func(t *testing.T) {
		t.Parallel()
		db := setupTestDB(t, false)
		_, err := db.ExecContext(ctx, `INSERT INTO users (id, username, email, is_admin, created_at) VALUES ('a', 'dup', 'a@example.com', 0, 1)`)
		if err != nil {
			t.Fatalf("first insert: %v", err)
		}
		_, err = db.ExecContext(ctx, `INSERT INTO users (id, username, email, is_admin, created_at) VALUES ('b', 'dup', 'b@example.com', 0, 1)`)
		if err == nil {
			t.Fatal("expected unique constraint violation, got nil")
		}
	})

	t.Run("webauthn_credentials table", func(t *testing.T) {
		t.Parallel()
		db := setupTestDB(t, true)
		_, err := db.ExecContext(ctx, `INSERT INTO webauthn_credentials (id, user_id, public_key, sign_count, aaguid, transports, created_at)
			VALUES ('cred1', 'u1', X'deadbeef', 0, X'', '[]', 1700000000)`)
		if err != nil {
			t.Fatalf("insert webauthn_credentials: %v", err)
		}
		var id, userID, transports string
		var signCount, createdAt int64
		err = db.QueryRowContext(ctx, `SELECT id, user_id, sign_count, transports, created_at FROM webauthn_credentials WHERE id = 'cred1'`).
			Scan(&id, &userID, &signCount, &transports, &createdAt)
		if err != nil {
			t.Fatalf("select from webauthn_credentials: %v", err)
		}
		if id != "cred1" || userID != "u1" || signCount != 0 || transports != "[]" {
			t.Errorf("unexpected row: id=%q userID=%q signCount=%d transports=%q", id, userID, signCount, transports)
		}
	})

	t.Run("webauthn_credentials cascade delete", func(t *testing.T) {
		t.Parallel()
		db := setupTestDB(t, false)
		_, _ = db.ExecContext(ctx, `INSERT INTO users (id, username, email, is_admin, created_at) VALUES ('u2', 'bob', 'bob@example.com', 0, 1)`)
		_, _ = db.ExecContext(ctx, `INSERT INTO webauthn_credentials (id, user_id, public_key, sign_count, aaguid, transports, created_at) VALUES ('c2', 'u2', X'ff', 0, X'', '[]', 1)`)
		_, err := db.ExecContext(ctx, `DELETE FROM users WHERE id = 'u2'`)
		if err != nil {
			t.Fatalf("delete user: %v", err)
		}
		var count int
		_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM webauthn_credentials WHERE user_id = 'u2'`).Scan(&count)
		if count != 0 {
			t.Errorf("expected cascade delete of credentials, got %d rows", count)
		}
	})

	t.Run("oidc_auth_codes table", func(t *testing.T) {
		t.Parallel()
		db := setupTestDB(t, true)
		_, err := db.ExecContext(ctx, `INSERT INTO oidc_auth_codes
			(code, client_id, user_id, redirect_uri, scope, nonce, code_challenge, code_challenge_method, expires_at, created_at)
			VALUES ('code1', 'client1', 'u1', 'https://example.com/cb', 'openid', 'nonce1', 'challenge1', 'S256', 9999999999, 1700000000)`)
		if err != nil {
			t.Fatalf("insert oidc_auth_codes: %v", err)
		}
		var code, clientID string
		_ = db.QueryRowContext(ctx, `SELECT code, client_id FROM oidc_auth_codes WHERE code = 'code1'`).Scan(&code, &clientID)
		if code != "code1" || clientID != "client1" {
			t.Errorf("unexpected row: code=%q clientID=%q", code, clientID)
		}
	})

	t.Run("oidc_access_tokens table", func(t *testing.T) {
		t.Parallel()
		db := setupTestDB(t, true)
		_, err := db.ExecContext(ctx, `INSERT INTO oidc_access_tokens (token, client_id, user_id, scope, expires_at, created_at)
			VALUES ('tok1', 'client1', 'u1', 'openid', 9999999999, 1700000000)`)
		if err != nil {
			t.Fatalf("insert oidc_access_tokens: %v", err)
		}
	})

	t.Run("oidc_refresh_tokens table", func(t *testing.T) {
		t.Parallel()
		db := setupTestDB(t, true)
		_, err := db.ExecContext(ctx, `INSERT INTO oidc_refresh_tokens (token, client_id, user_id, scope, expires_at, created_at)
			VALUES ('rtok1', 'client1', 'u1', 'openid offline_access', 9999999999, 1700000000)`)
		if err != nil {
			t.Fatalf("insert oidc_refresh_tokens: %v", err)
		}
	})

	t.Run("oidc_pkce table", func(t *testing.T) {
		t.Parallel()
		db := setupTestDB(t, false)
		_, err := db.ExecContext(ctx, `INSERT INTO oidc_pkce (code_challenge, client_id, code_challenge_method, expires_at)
			VALUES ('challenge1', 'client1', 'S256', 9999999999)`)
		if err != nil {
			t.Fatalf("insert oidc_pkce: %v", err)
		}
	})

	t.Run("invite_tokens table", func(t *testing.T) {
		t.Parallel()
		db := setupTestDB(t, false)
		_, err := db.ExecContext(ctx, `INSERT INTO invite_tokens (token, created_at, expires_at, used)
			VALUES ('inv1', 1700000000, 9999999999, 0)`)
		if err != nil {
			t.Fatalf("insert invite_tokens: %v", err)
		}
		var token string
		var used int
		_ = db.QueryRowContext(ctx, `SELECT token, used FROM invite_tokens WHERE token = 'inv1'`).Scan(&token, &used)
		if token != "inv1" || used != 0 {
			t.Errorf("unexpected row: token=%q used=%d", token, used)
		}
	})
}
