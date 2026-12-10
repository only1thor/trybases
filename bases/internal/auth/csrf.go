package auth

import (
	"crypto/subtle"
	"net/http"
)

// RequireCSRF validates a CSRF token on POST, PUT, PATCH, and DELETE requests.
// The token is read from the _csrf form field or the X-CSRF-Token header and
// compared against the token stored in the session context.
// GET, HEAD, and OPTIONS requests pass through without validation.
func RequireCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}

		sess, ok := SessionFromContext(r.Context())
		if !ok || sess.CSRFToken == "" {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		token := r.Header.Get("X-CSRF-Token")
		if token == "" {
			// Limit body to 64 KB to prevent memory exhaustion from
			// unauthenticated form submissions (gosec G120).
			r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
			token = r.FormValue("_csrf")
		}

		if subtle.ConstantTimeCompare([]byte(token), []byte(sess.CSRFToken)) != 1 {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}
