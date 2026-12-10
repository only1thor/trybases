package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bases/internal/db"
)

// adminRoutes lists the four routes that must require admin access.
var adminRoutes = []struct {
	method string
	path   string
}{
	{http.MethodPost, "/install/run"},
	{http.MethodPost, "/services/marki/start"},
	{http.MethodPost, "/services/marki/stop"},
	{http.MethodDelete, "/services/marki"},
	{http.MethodGet, "/services/marki"},
	{http.MethodGet, "/services/marki/logs/stream"},
}

// T-004: admin session → handler proceeds (response is not 302 to /services).
func TestAdminRoutes_AdminSession_Proceeds(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()
	h, database := newTestOIDCServerFull(t, stub)

	insertTestServiceFull(t, database, "stopped", testSourcePath)

	adminSess := db.Session{
		ID:        "admin-gate-admin-sess",
		UserID:    "u1",
		Username:  "alice",
		Groups:    []string{"bases-admins"},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, adminSess)

	for _, route := range adminRoutes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequestWithContext(context.Background(), route.method, route.path, nil)
			req.Header.Set("X-CSRF-Token", testCSRFToken)
			req.AddCookie(sessionCookie(adminSess.ID))
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)

			if rr.Code == http.StatusFound && strings.HasSuffix(rr.Header().Get("Location"), "/services") {
				t.Errorf("%s %s: admin was redirected to /services", route.method, route.path)
			}
		})
	}
}

// T-004: non-admin session → 302 to /services.
func TestAdminRoutes_NonAdminSession_RedirectsToServices(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()
	h, database := newTestOIDCServerFull(t, stub)

	insertTestServiceFull(t, database, "stopped", testSourcePath)

	nonAdminSess := db.Session{
		ID:        "admin-gate-user-sess",
		UserID:    "u2",
		Username:  "bob",
		Groups:    []string{},
		ExpiresAt: time.Now().Add(time.Hour),
		CSRFToken: testCSRFToken,
	}
	insertSession(t, database, nonAdminSess)

	for _, route := range adminRoutes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequestWithContext(context.Background(), route.method, route.path, nil)
			req.Header.Set("X-CSRF-Token", testCSRFToken)
			req.AddCookie(sessionCookie(nonAdminSess.ID))
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)

			if rr.Code != http.StatusFound {
				t.Errorf("%s %s: got %d, want 302", route.method, route.path, rr.Code)
			}
			if !strings.HasSuffix(rr.Header().Get("Location"), "/services") {
				t.Errorf("%s %s: Location got %q, want /services", route.method, route.path, rr.Header().Get("Location"))
			}
		})
	}
}

// T-004: no session → 302 to /auth/login.
func TestAdminRoutes_NoSession_RedirectsToLogin(t *testing.T) {
	t.Parallel()

	stub := oidcStub(t)
	defer stub.Close()
	h, _ := newTestOIDCServerFull(t, stub)

	for _, route := range adminRoutes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequestWithContext(context.Background(), route.method, route.path, nil)
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)

			if rr.Code != http.StatusFound {
				t.Errorf("%s %s: got %d, want 302", route.method, route.path, rr.Code)
			}
			if !strings.HasSuffix(rr.Header().Get("Location"), "/auth/login") {
				t.Errorf("%s %s: Location got %q, want /auth/login", route.method, route.path, rr.Header().Get("Location"))
			}
		})
	}
}
