package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"bases/internal/auth"
	"bases/internal/db"
)

type fakeStore struct {
	session db.Session
	err     error

	createCalled bool
	deleteCalled string
	deleteUserID string
}

func (f *fakeStore) GetSession(_ context.Context, _ string) (db.Session, error) {
	return f.session, f.err
}
func (f *fakeStore) CreateSession(_ context.Context, s db.Session) error {
	f.createCalled = true
	return nil
}
func (f *fakeStore) DeleteSession(_ context.Context, id string) error {
	f.deleteCalled = id
	return nil
}
func (f *fakeStore) DeleteSessionsByUserID(_ context.Context, userID string) error {
	f.deleteUserID = userID
	return nil
}

func requestWithCookie(path, value string) *http.Request {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil)
	r.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: value})
	return r
}

// T-003: valid session cookie — next is called and session is in context.
func TestRequireSession_ValidCookie(t *testing.T) {
	t.Parallel()

	sess := db.Session{
		ID:        "sess-valid",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	store := &fakeStore{session: sess}

	nextCalled := false
	var gotSession db.Session
	var gotOK bool

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		gotSession, gotOK = auth.SessionFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	h := auth.RequireSession(store, next)
	w := httptest.NewRecorder()
	r := requestWithCookie("/", "sess-valid")
	h.ServeHTTP(w, r)

	if !nextCalled {
		t.Error("expected next to be called")
	}
	if !gotOK {
		t.Error("expected session in context")
	}
	if gotSession.ID != sess.ID {
		t.Errorf("session ID: got %q, want %q", gotSession.ID, sess.ID)
	}
}

// T-003: no cookie — redirect to /auth/login.
func TestRequireSession_NoCookie(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { nextCalled = true })

	h := auth.RequireSession(store, next)
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/services", nil)
	h.ServeHTTP(w, r)

	if nextCalled {
		t.Error("next should not be called without a session cookie")
	}
	if w.Code != http.StatusFound {
		t.Errorf("expected 302, got %d", w.Code)
	}
	if w.Header().Get("Location") != "/auth/login" {
		t.Errorf("Location: got %q, want %q", w.Header().Get("Location"), "/auth/login")
	}
}

// T-003: cookie present but store returns ErrSessionNotFound — redirect.
func TestRequireSession_NotFound(t *testing.T) {
	t.Parallel()

	store := &fakeStore{err: db.ErrSessionNotFound}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})

	h := auth.RequireSession(store, next)
	w := httptest.NewRecorder()
	r := requestWithCookie("/", "bad-id")
	h.ServeHTTP(w, r)

	if w.Code != http.StatusFound {
		t.Errorf("expected 302, got %d", w.Code)
	}
}

// T-003: cookie present but session is expired — redirect.
func TestRequireSession_Expired(t *testing.T) {
	t.Parallel()

	sess := db.Session{
		ID:        "expired",
		UserID:    "u1",
		ExpiresAt: time.Now().Add(-time.Hour),
	}
	store := &fakeStore{session: sess}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})

	h := auth.RequireSession(store, next)
	w := httptest.NewRecorder()
	r := requestWithCookie("/", "expired")
	h.ServeHTTP(w, r)

	if w.Code != http.StatusFound {
		t.Errorf("expected 302 for expired session, got %d", w.Code)
	}
}
