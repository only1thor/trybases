package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"bases/internal/auth"
	"bases/internal/db"
)

func TestRequireCSRF_ValidFormToken(t *testing.T) {
	t.Parallel()

	called := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})

	handler := auth.RequireCSRF(next)

	sess := db.Session{CSRFToken: "valid-token"}
	ctx := auth.WithSession(context.Background(), sess)

	form := url.Values{"_csrf": {"valid-token"}}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/test", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if !called {
		t.Error("next handler was not called")
	}
}

func TestRequireCSRF_ValidHeader(t *testing.T) {
	t.Parallel()

	called := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})

	handler := auth.RequireCSRF(next)

	sess := db.Session{CSRFToken: "valid-token"}
	ctx := auth.WithSession(context.Background(), sess)

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/test", nil)
	req.Header.Set("X-CSRF-Token", "valid-token")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if !called {
		t.Error("next handler was not called")
	}
}

func TestRequireCSRF_InvalidToken(t *testing.T) {
	t.Parallel()

	called := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})

	handler := auth.RequireCSRF(next)

	sess := db.Session{CSRFToken: "valid-token"}
	ctx := auth.WithSession(context.Background(), sess)

	form := url.Values{"_csrf": {"wrong-token"}}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/test", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if called {
		t.Error("next handler was called with invalid token")
	}
	if rr.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rr.Code)
	}
}

func TestRequireCSRF_MissingToken(t *testing.T) {
	t.Parallel()

	called := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})

	handler := auth.RequireCSRF(next)

	sess := db.Session{CSRFToken: "valid-token"}
	ctx := auth.WithSession(context.Background(), sess)

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/test", nil)

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if called {
		t.Error("next handler was called with missing token")
	}
	if rr.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rr.Code)
	}
}

func TestRequireCSRF_NoSession(t *testing.T) {
	t.Parallel()

	called := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})

	handler := auth.RequireCSRF(next)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/test", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if called {
		t.Error("next handler was called without session")
	}
	if rr.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rr.Code)
	}
}

func TestRequireCSRF_GETPassesThrough(t *testing.T) {
	t.Parallel()

	called := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})

	handler := auth.RequireCSRF(next)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/test", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if !called {
		t.Error("GET request was blocked")
	}
}
