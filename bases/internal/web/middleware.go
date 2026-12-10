package web

import (
	"context"
	"database/sql"
	"net/http"

	"bases/internal/auth"
	"bases/internal/config"
	dbpkg "bases/internal/db"
)

// DBStore adapts *sql.DB to auth.SessionStore.
type DBStore struct{ DB *sql.DB }

// GetSession retrieves a session by ID.
func (s *DBStore) GetSession(ctx context.Context, id string) (dbpkg.Session, error) {
	return dbpkg.GetSession(ctx, s.DB, id)
}

// CreateSession persists a new session.
func (s *DBStore) CreateSession(ctx context.Context, sess dbpkg.Session) error {
	return dbpkg.CreateSession(ctx, s.DB, sess)
}

// DeleteSession removes a session by ID.
func (s *DBStore) DeleteSession(ctx context.Context, id string) error {
	return dbpkg.DeleteSession(ctx, s.DB, id)
}

// DeleteSessionsByUserID removes all sessions for a given user.
func (s *DBStore) DeleteSessionsByUserID(ctx context.Context, userID string) error {
	return dbpkg.DeleteSessionsByUserID(ctx, s.DB, userID)
}

// SecurityHeaders wraps a handler to set security-related HTTP headers
// on every response. HSTS is intentionally omitted — Caddy handles TLS.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'")
		next.ServeHTTP(w, r)
	})
}

// Wrap returns a middleware factory that applies RequireSession + RequireCSRF
// when OIDC is configured, otherwise passes the handler through unchanged.
func Wrap(cfg *config.Config, db *sql.DB) func(http.HandlerFunc) http.Handler {
	return func(h http.HandlerFunc) http.Handler {
		if cfg.OIDC.Issuer == "" {
			return h
		}
		store := &DBStore{DB: db}
		return auth.RequireSession(store, auth.RequireCSRF(h))
	}
}

// WrapAdmin returns a middleware factory that applies RequireSession +
// RequireCSRF + RequireAdmin when OIDC is configured.
func WrapAdmin(cfg *config.Config, db *sql.DB) func(http.HandlerFunc) http.Handler {
	return func(h http.HandlerFunc) http.Handler {
		if cfg.OIDC.Issuer == "" {
			return h
		}
		store := &DBStore{DB: db}
		return auth.RequireSession(store, auth.RequireCSRF(auth.RequireAdmin(h)))
	}
}
