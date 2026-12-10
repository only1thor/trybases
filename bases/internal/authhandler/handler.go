// Package authhandler registers the OIDC auth routes (login, callback, logout).
package authhandler

import (
	"crypto/subtle"
	"encoding/base64"
	"log"
	"net/http"
	"time"

	"bases/internal/auth"
	dbpkg "bases/internal/db"
	"bases/internal/web"
)

type handlers struct{ deps web.Deps }

// Register wires the auth routes onto deps.Mux.
func Register(deps web.Deps) {
	h := &handlers{deps: deps}
	wrap := web.Wrap(deps.Config, deps.DB)
	deps.Mux.HandleFunc("GET /auth/login", h.handleAuthLogin)
	deps.Mux.HandleFunc("GET /auth/callback", h.handleAuthCallback)
	deps.Mux.Handle("POST /auth/logout", wrap(h.handleAuthLogout))
}

// handleAuthLogin generates a state token, stores it in a cookie, and redirects
// the user to the OIDC provider authorization endpoint.
func (h *handlers) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	state, err := auth.NewStateToken()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     auth.StateCookieName,
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   300, // 5 minutes to complete the login flow
	})

	http.Redirect(w, r, auth.BuildAuthURL(h.deps.Config.OIDC, state), http.StatusFound)
}

// handleAuthCallback exchanges the authorization code for a session.
func (h *handlers) handleAuthCallback(w http.ResponseWriter, r *http.Request) {
	// Reject if the provider returned an error.
	if r.URL.Query().Get("error") != "" {
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}

	// Verify state to prevent CSRF.
	stateCookie, err := r.Cookie(auth.StateCookieName)
	if err != nil {
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("state")), []byte(stateCookie.Value)) != 1 {
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}

	// Clear the state cookie.
	http.SetCookie(w, &http.Cookie{
		Name:   auth.StateCookieName,
		Value:  "",
		Path:   "/",
		MaxAge: -1,
	})

	code := r.URL.Query().Get("code")
	token, err := auth.ExchangeCode(r.Context(), h.deps.Config.OIDC, code)
	if err != nil {
		log.Printf("auth: token exchange failed: %v", err)
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}

	info, err := auth.FetchUserinfo(r.Context(), h.deps.Config.OIDC.Backchannel(), token)
	if err != nil {
		log.Printf("auth: userinfo fetch failed: %v", err)
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}

	sessionID, err := auth.NewSessionID()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	csrfToken, err := auth.NewCSRFToken()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	now := time.Now().UTC()
	credentialID := ""
	if h.deps.CredStore != nil {
		if creds, lookupErr := h.deps.CredStore.GetByUserID(r.Context(), info.Sub); lookupErr == nil {
			const recentWindow = 2 * time.Minute
			for _, c := range creds {
				if !c.LastUsedAt.IsZero() && time.Since(c.LastUsedAt) < recentWindow {
					credentialID = base64.RawURLEncoding.EncodeToString(c.ID)
					break
				}
			}
		}
	}
	sess := dbpkg.Session{
		ID:           sessionID,
		UserID:       info.Sub,
		Username:     info.Username,
		Groups:       info.Groups,
		CredentialID: credentialID,
		CSRFToken:    csrfToken,
		CreatedAt:    now,
		ExpiresAt:    now.Add(2 * time.Hour),
	}
	store := &web.DBStore{DB: h.deps.DB}
	if err := store.CreateSession(r.Context(), sess); err != nil {
		log.Printf("auth: creating session: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    sessionID,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((2 * time.Hour).Seconds()),
	})

	http.Redirect(w, r, "/", http.StatusFound)
}

// handleAuthLogout deletes the current session and redirects to /auth/login.
func (h *handlers) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	sess, ok := auth.SessionFromContext(r.Context())
	if ok {
		store := &web.DBStore{DB: h.deps.DB}
		if delErr := store.DeleteSession(r.Context(), sess.ID); delErr != nil {
			log.Printf("auth: deleting session: %v", delErr)
		}
	}

	http.SetCookie(w, &http.Cookie{
		Name:   auth.SessionCookieName,
		Value:  "",
		Path:   "/",
		MaxAge: -1,
	})

	http.Redirect(w, r, "/auth/login", http.StatusFound)
}
