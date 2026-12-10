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

// T-002: IsAdmin — groups contains "bases-admins" → true.
func TestIsAdmin_WithAdminGroup(t *testing.T) {
	t.Parallel()

	s := db.Session{Groups: []string{"bases-admins", "other"}}
	if !auth.IsAdmin(s) {
		t.Error("expected IsAdmin to return true for session with bases-admins")
	}
}

// T-002: IsAdmin — groups does not contain "bases-admins" → false.
func TestIsAdmin_WithoutAdminGroup(t *testing.T) {
	t.Parallel()

	s := db.Session{Groups: []string{"other"}}
	if auth.IsAdmin(s) {
		t.Error("expected IsAdmin to return false for session without bases-admins")
	}
}

// T-002: IsAdmin — empty groups → false.
func TestIsAdmin_EmptyGroups(t *testing.T) {
	t.Parallel()

	s := db.Session{Groups: []string{}}
	if auth.IsAdmin(s) {
		t.Error("expected IsAdmin to return false for session with empty groups")
	}
}

// T-002: RequireAdmin — admin session in context → next is called.
func TestRequireAdmin_AdminSession_CallsNext(t *testing.T) {
	t.Parallel()

	adminSess := db.Session{
		ID:        "admin-sess",
		UserID:    "u1",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	store := &fakeStore{session: adminSess}

	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	})

	h := auth.RequireSession(store, auth.RequireAdmin(next))
	w := httptest.NewRecorder()
	r := requestWithCookie("/services/x/start", "admin-sess")
	h.ServeHTTP(w, r)

	if !nextCalled {
		t.Error("expected next to be called for admin session")
	}
}

// T-002: RequireAdmin — non-admin session → 302 to /services.
func TestRequireAdmin_NonAdminSession_RedirectsToServices(t *testing.T) {
	t.Parallel()

	nonAdminSess := db.Session{
		ID:        "user-sess",
		UserID:    "u2",
		Groups:    []string{"other"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	store := &fakeStore{session: nonAdminSess}

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	h := auth.RequireSession(store, auth.RequireAdmin(next))
	w := httptest.NewRecorder()
	r := requestWithCookie("/services/x/start", "user-sess")
	h.ServeHTTP(w, r)

	if w.Code != http.StatusFound {
		t.Errorf("status: got %d, want 302", w.Code)
	}
	if w.Header().Get("Location") != "/services" {
		t.Errorf("Location: got %q, want /services", w.Header().Get("Location"))
	}
}

// T-002: RequireAdmin — non-admin session + HTMX request → 200 with HX-Redirect to /services.
func TestRequireAdmin_NonAdminSession_HTMX_RedirectsToServices(t *testing.T) {
	t.Parallel()

	nonAdminSess := db.Session{
		ID:        "user-sess-htmx",
		UserID:    "u3",
		Groups:    []string{"other"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	store := &fakeStore{session: nonAdminSess}

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	h := auth.RequireSession(store, auth.RequireAdmin(next))
	w := httptest.NewRecorder()
	r := requestWithCookie("/install/run", "user-sess-htmx")
	r.Header.Set("HX-Request", "true")
	h.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", w.Code)
	}
	if w.Header().Get("HX-Redirect") != "/services" {
		t.Errorf("HX-Redirect: got %q, want /services", w.Header().Get("HX-Redirect"))
	}
}

// T-002: RequireAdmin — no session in context (misconfiguration) → 302 to /auth/login.
func TestRequireAdmin_NoSession_RedirectsToLogin(t *testing.T) {
	t.Parallel()

	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
	})

	// Call RequireAdmin directly without RequireSession to simulate missing session in context.
	h := auth.RequireAdmin(next)
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/services/x/start", nil)
	h.ServeHTTP(w, r)

	if nextCalled {
		t.Error("next should not be called without a session in context")
	}
	if w.Code != http.StatusFound {
		t.Errorf("status: got %d, want 302", w.Code)
	}
	if w.Header().Get("Location") != "/auth/login" {
		t.Errorf("Location: got %q, want /auth/login", w.Header().Get("Location"))
	}
}
