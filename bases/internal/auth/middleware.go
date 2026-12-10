package auth

import (
	"context"
	"net/http"
	"time"

	"bases/internal/db"
)

// SessionStore is the interface the middleware uses to look up sessions.
type SessionStore interface {
	GetSession(ctx context.Context, id string) (db.Session, error)
	CreateSession(ctx context.Context, s db.Session) error
	DeleteSession(ctx context.Context, id string) error
	DeleteSessionsByUserID(ctx context.Context, userID string) error
}

type contextKey struct{}

// SessionFromContext retrieves the session stored by RequireSession.
// Returns the session and true if present, or zero value and false otherwise.
func SessionFromContext(ctx context.Context) (db.Session, bool) {
	s, ok := ctx.Value(contextKey{}).(db.Session)
	return s, ok
}

// WithSession returns a new context with the given session attached.
func WithSession(ctx context.Context, s db.Session) context.Context {
	return context.WithValue(ctx, contextKey{}, s)
}

// RequireSession is a middleware that validates the session cookie.
// On success it stores the session in the request context and calls next.
// On missing cookie, unknown session, or expired session it redirects to /auth/login.
func RequireSession(store SessionStore, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(SessionCookieName)
		if err != nil {
			http.Redirect(w, r, "/auth/login", http.StatusFound)
			return
		}

		sess, err := store.GetSession(r.Context(), cookie.Value)
		if err != nil {
			http.Redirect(w, r, "/auth/login", http.StatusFound)
			return
		}

		if time.Now().After(sess.ExpiresAt) {
			http.Redirect(w, r, "/auth/login", http.StatusFound)
			return
		}

		ctx := context.WithValue(r.Context(), contextKey{}, sess)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
