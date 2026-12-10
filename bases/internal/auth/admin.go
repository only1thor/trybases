package auth

import (
	"net/http"
	"slices"

	"bases/internal/db"
)

const adminsGroup = "bases-admins"

// IsAdmin reports whether the session belongs to a member of the bases-admins group.
func IsAdmin(s db.Session) bool {
	return slices.Contains(s.Groups, adminsGroup)
}

// htmxRedirect performs a redirect that works correctly for both HTMX and
// regular browser requests. For HTMX requests it uses the HX-Redirect header
// so the whole page navigates; for regular requests it uses a standard redirect.
func htmxRedirect(w http.ResponseWriter, r *http.Request, url string, code int) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", url)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, url, code)
}

// RequireAdmin is middleware that allows only admin sessions through.
// Non-admin sessions are redirected to /services. Sessions missing from context
// (misconfiguration — RequireSession should always precede this) redirect to /auth/login.
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, ok := SessionFromContext(r.Context())
		if !ok {
			htmxRedirect(w, r, "/auth/login", http.StatusFound)
			return
		}
		if !IsAdmin(s) {
			htmxRedirect(w, r, "/services", http.StatusFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}
