package db

import (
	"context"
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

var migrations = []string{
	// Migration 1: services table
	`CREATE TABLE IF NOT EXISTS services (
		name        TEXT PRIMARY KEY,
		subdomain   TEXT NOT NULL UNIQUE,
		source_path TEXT NOT NULL,
		image       TEXT NOT NULL,
		status      TEXT NOT NULL DEFAULT 'installed'
	)`,
	// Migration 2: sessions table
	`CREATE TABLE IF NOT EXISTS sessions (
		id         TEXT    PRIMARY KEY,
		user_id    TEXT    NOT NULL,
		username   TEXT    NOT NULL,
		groups     TEXT    NOT NULL,
		created_at INTEGER NOT NULL,
		expires_at INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS sessions_user_id   ON sessions(user_id);
	CREATE INDEX IF NOT EXISTS sessions_expires_at ON sessions(expires_at)`,
	// Migration 3: bases_config key/value table; seed setup_complete = false.
	`CREATE TABLE IF NOT EXISTS bases_config (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);
	INSERT OR IGNORE INTO bases_config (key, value) VALUES ('setup_complete', 'false')`,
	// Migration 4: embedded auth tables — users, webauthn credentials, OIDC token stores, invite tokens.
	`PRAGMA foreign_keys = ON;
	CREATE TABLE IF NOT EXISTS users (
		id         TEXT    PRIMARY KEY,
		username   TEXT    NOT NULL UNIQUE,
		email      TEXT    NOT NULL,
		is_admin   INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS webauthn_credentials (
		id          TEXT    PRIMARY KEY,
		user_id     TEXT    NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		public_key  BLOB    NOT NULL,
		sign_count  INTEGER NOT NULL DEFAULT 0,
		aaguid      BLOB    NOT NULL DEFAULT X'',
		transports  TEXT    NOT NULL DEFAULT '[]',
		created_at  INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS webauthn_credentials_user_id ON webauthn_credentials(user_id);
	CREATE TABLE IF NOT EXISTS oidc_auth_codes (
		code                   TEXT    PRIMARY KEY,
		client_id              TEXT    NOT NULL,
		user_id                TEXT    NOT NULL,
		redirect_uri           TEXT    NOT NULL DEFAULT '',
		scope                  TEXT    NOT NULL DEFAULT '',
		nonce                  TEXT    NOT NULL DEFAULT '',
		code_challenge         TEXT    NOT NULL DEFAULT '',
		code_challenge_method  TEXT    NOT NULL DEFAULT '',
		expires_at             INTEGER NOT NULL,
		created_at             INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS oidc_auth_codes_expires_at ON oidc_auth_codes(expires_at);
	CREATE TABLE IF NOT EXISTS oidc_access_tokens (
		token      TEXT    PRIMARY KEY,
		client_id  TEXT    NOT NULL,
		user_id    TEXT    NOT NULL,
		scope      TEXT    NOT NULL DEFAULT '',
		expires_at INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS oidc_access_tokens_expires_at ON oidc_access_tokens(expires_at);
	CREATE TABLE IF NOT EXISTS oidc_refresh_tokens (
		token      TEXT    PRIMARY KEY,
		client_id  TEXT    NOT NULL,
		user_id    TEXT    NOT NULL,
		scope      TEXT    NOT NULL DEFAULT '',
		expires_at INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS oidc_refresh_tokens_expires_at ON oidc_refresh_tokens(expires_at);
	CREATE TABLE IF NOT EXISTS oidc_pkce (
		code_challenge        TEXT    PRIMARY KEY,
		client_id             TEXT    NOT NULL,
		code_challenge_method TEXT    NOT NULL DEFAULT '',
		expires_at            INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS oidc_pkce_expires_at ON oidc_pkce(expires_at);
	CREATE TABLE IF NOT EXISTS invite_tokens (
		token      TEXT    PRIMARY KEY,
		created_at INTEGER NOT NULL,
		expires_at INTEGER NOT NULL,
		used       INTEGER NOT NULL DEFAULT 0
	)`,
	// Migration 5: per-service OIDC client credentials.
	`CREATE TABLE IF NOT EXISTS oidc_clients (
		service_name  TEXT PRIMARY KEY,
		client_id     TEXT NOT NULL UNIQUE,
		client_secret TEXT NOT NULL,
		created_at    INTEGER NOT NULL
	)`,
	// Migration 6: add user_id to invite_tokens for credential re-registration invites.
	`ALTER TABLE invite_tokens ADD COLUMN user_id TEXT NOT NULL DEFAULT ''`,
	// Migration 7: store backup-eligibility flags on WebAuthn credentials so
	// login validation can verify flag consistency (go-webauthn requirement).
	`ALTER TABLE webauthn_credentials ADD COLUMN backup_eligible INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE webauthn_credentials ADD COLUMN backup_state INTEGER NOT NULL DEFAULT 0`,
	// Migration 8: add redirect_uri to oidc_clients for per-service OIDC validation.
	`ALTER TABLE oidc_clients ADD COLUMN redirect_uri TEXT NOT NULL DEFAULT ''`,
	// Migration 9: per-user theme preference for the colour scheme picker.
	`ALTER TABLE users ADD COLUMN theme_pref TEXT NOT NULL DEFAULT 'auto'`,
	// Migration 10: track when a service was last started.
	`ALTER TABLE services ADD COLUMN started_at DATETIME`,
	// Migration 11: passkey name and last-used tracking.
	`ALTER TABLE webauthn_credentials ADD COLUMN name TEXT NOT NULL DEFAULT '';
ALTER TABLE webauthn_credentials ADD COLUMN last_used_at INTEGER NOT NULL DEFAULT 0`,
	// Migration 12: track which credential was used to authenticate a session.
	`ALTER TABLE sessions ADD COLUMN credential_id TEXT NOT NULL DEFAULT ''`,
	// Migration 13: drop the setup_complete config table (setup flow removed).
	`DROP TABLE IF EXISTS bases_config`,
	// Migration 14: per-session CSRF token for form protection.
	`ALTER TABLE sessions ADD COLUMN csrf_token TEXT NOT NULL DEFAULT ''`,
}

func Open(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}

	if _, err := db.ExecContext(context.Background(), "PRAGMA journal_mode=WAL"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("setting WAL mode: %w", err)
	}

	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("running migrations: %w", err)
	}

	return db, nil
}

func migrate(db *sql.DB) error {
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`)
	if err != nil {
		return fmt.Errorf("creating migrations table: %w", err)
	}

	for i, sql := range migrations {
		version := i + 1
		var exists int
		err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations WHERE version = ?", version).Scan(&exists)
		if err != nil {
			return fmt.Errorf("checking migration %d: %w", version, err)
		}
		if exists > 0 {
			continue
		}
		if _, err := db.ExecContext(ctx, sql); err != nil {
			return fmt.Errorf("applying migration %d: %w", version, err)
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO schema_migrations (version) VALUES (?)", version); err != nil {
			return fmt.Errorf("recording migration %d: %w", version, err)
		}
	}

	return nil
}
