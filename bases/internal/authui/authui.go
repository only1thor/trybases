package authui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"bases/internal/authstore"
)

// SessionCookieName is the name of the WebAuthn session cookie set by the
// login and registration handlers.
const SessionCookieName = "bases-webauthn-session"

const msgInternalError = "internal error"

// Ceremony abstracts the WebAuthn ceremony operations so they can be faked
// in tests without a live WebAuthn stack.
type Ceremony interface {
	BeginLogin(ctx context.Context) (optionsJSON []byte, sessionKey string, err error)
	FinishLogin(ctx context.Context, sessionKey string, body io.Reader) (credID []byte, signCount uint32, err error)
	BeginRegistration(ctx context.Context, userID, username string) (optionsJSON []byte, sessionKey string, err error)
	FinishRegistration(ctx context.Context, sessionKey, username, email string, body io.Reader) (authstore.Credential, error)
}

// OIDCCompleter abstracts completing an OIDC authorization request after a
// successful WebAuthn assertion.
type OIDCCompleter interface {
	CompleteLogin(ctx context.Context, authRequestID, userID string) error
	GetServiceName(ctx context.Context, authRequestID string) (string, error)
}

type handler struct {
	ceremony  Ceremony
	oidc      OIDCCompleter
	domain    string
	users     *authstore.UserStore
	creds     *authstore.CredentialStore
	invites   *authstore.InviteStore
	loginTmpl *template.Template
	regTmpl   *template.Template
}

// New returns an http.Handler that serves the WebAuthn login and registration
// UI. domain is the management server hostname (e.g. "bases.fismen.no") used
// to build the post-registration redirect URL.
func New(ceremony Ceremony, oidc OIDCCompleter, domain string, users *authstore.UserStore, creds *authstore.CredentialStore, invites *authstore.InviteStore) http.Handler {
	loginTmpl := template.Must(template.ParseFS(templateFS, "templates/auth-base.html", "templates/login.html"))
	regTmpl := template.Must(template.ParseFS(templateFS, "templates/auth-base.html", "templates/register.html"))

	h := &handler{
		ceremony:  ceremony,
		oidc:      oidc,
		domain:    domain,
		users:     users,
		creds:     creds,
		invites:   invites,
		loginTmpl: loginTmpl,
		regTmpl:   regTmpl,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", h.getLogin)
	mux.HandleFunc("GET /login/begin", h.getLoginBegin)
	mux.HandleFunc("POST /login", h.postLogin)
	mux.HandleFunc("GET /register", h.getRegister)
	mux.HandleFunc("GET /register/begin", h.getRegisterBegin)
	mux.HandleFunc("POST /register", h.postRegister)
	mux.HandleFunc("POST /client-error", h.postClientError)
	return mux
}

// getLogin renders the login page. It does not start the WebAuthn ceremony;
// that is deferred to getLoginBegin so that page renders are side-effect-free.
func (h *handler) getLogin(w http.ResponseWriter, r *http.Request) {
	authRequestID := r.URL.Query().Get("id")
	if authRequestID == "" {
		http.Error(w, "missing id parameter", http.StatusBadRequest)
		return
	}

	data := struct {
		AuthRequestID string
		ServiceName   string
		Title         string
	}{
		AuthRequestID: authRequestID,
	}

	serviceName, err := h.oidc.GetServiceName(r.Context(), authRequestID)
	if err != nil {
		log.Printf("authui: GetServiceName: %v", err)
		serviceName = strings.SplitN(h.domain, ".", 2)[0]
	}
	data.ServiceName = serviceName
	data.Title = serviceName + " — sign in · bases"

	var buf bytes.Buffer
	if err := h.loginTmpl.ExecuteTemplate(&buf, "auth-base.html", data); err != nil {
		log.Printf("authui: login template: %v", err)
		http.Error(w, msgInternalError, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

// getLoginBegin starts a WebAuthn login ceremony: it calls BeginLogin, sets
// the session cookie, and returns the options JSON. The browser calls this
// endpoint when the user clicks the passkey button.
func (h *handler) getLoginBegin(w http.ResponseWriter, r *http.Request) {
	optionsJSON, sessionKey, err := h.ceremony.BeginLogin(r.Context())
	if err != nil {
		http.Error(w, "failed to begin login", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    sessionKey,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(optionsJSON)
}

func (h *handler) postLogin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	cookie, err := r.Cookie(SessionCookieName)
	if err != nil {
		log.Printf("authui: postLogin: no session cookie present")
		http.Error(w, "missing session cookie", http.StatusUnauthorized)
		return
	}
	sessionKey := cookie.Value

	var req struct {
		AuthRequestID string          `json:"authRequestID"`
		Credential    json.RawMessage `json:"credential"`
	}
	if decErr := json.NewDecoder(r.Body).Decode(&req); decErr != nil {
		log.Printf("authui: postLogin: body decode error: %v", decErr)
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	credID, signCount, err := h.ceremony.FinishLogin(r.Context(), sessionKey, bytes.NewReader(req.Credential))
	if err != nil {
		log.Printf("authui: FinishLogin: %v", err)
		http.Error(w, "authentication failed", http.StatusUnauthorized)
		return
	}

	cred, err := h.creds.GetByID(r.Context(), credID)
	if errors.Is(err, authstore.ErrCredentialNotFound) {
		http.Error(w, "credential not found", http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, msgInternalError, http.StatusInternalServerError)
		return
	}

	if updateErr := h.creds.UpdateSignCount(r.Context(), credID, signCount); updateErr != nil {
		http.Error(w, msgInternalError, http.StatusInternalServerError)
		return
	}

	if completeErr := h.oidc.CompleteLogin(r.Context(), req.AuthRequestID, cred.UserID); completeErr != nil {
		log.Printf("authui: postLogin: OIDC CompleteLogin failed (authRequestID=%s): %v", req.AuthRequestID, completeErr)
		http.Error(w, "failed to complete login", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/authorize/callback?id="+url.QueryEscape(req.AuthRequestID), http.StatusSeeOther)
}

// getRegister renders the registration page. It does not start the WebAuthn
// ceremony; that is deferred to getRegisterBegin so that page renders are
// side-effect-free.
func (h *handler) getRegister(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		http.Error(w, "missing token parameter", http.StatusBadRequest)
		return
	}

	inv, err := h.invites.Get(r.Context(), token)
	if err != nil {
		http.Error(w, "invalid or expired invite token", http.StatusBadRequest)
		return
	}
	if inv.Used {
		http.Error(w, "invite token already used", http.StatusBadRequest)
		return
	}

	newUser := inv.UserID == ""
	serviceName := strings.SplitN(h.domain, ".", 2)[0]
	title := serviceName + " — new passkey · bases"
	if newUser {
		title = serviceName + " — create account · bases"
	}
	data := struct {
		LoginURL    string
		NewUser     bool
		ServiceName string
		Title       string
	}{
		LoginURL:    "/auth/login",
		NewUser:     newUser,
		ServiceName: serviceName,
		Title:       title,
	}

	var buf bytes.Buffer
	if err := h.regTmpl.ExecuteTemplate(&buf, "auth-base.html", data); err != nil {
		log.Printf("authui: register template: %v", err)
		http.Error(w, msgInternalError, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

// getRegisterBegin starts a WebAuthn registration ceremony: it validates the
// invite token, resolves the user identity, calls BeginRegistration, sets the
// session cookie, and returns the options JSON. The browser calls this endpoint
// when the user clicks the passkey button.
func (h *handler) getRegisterBegin(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		http.Error(w, "missing token parameter", http.StatusBadRequest)
		return
	}

	inv, err := h.invites.Get(r.Context(), token)
	if err != nil {
		http.Error(w, "invalid or expired invite token", http.StatusBadRequest)
		return
	}
	if inv.Used {
		http.Error(w, "invite token already used", http.StatusBadRequest)
		return
	}

	userID := inv.UserID
	username := ""
	if userID == "" {
		userID = uuid.New().String()
	} else {
		u, uErr := h.users.GetByID(r.Context(), inv.UserID)
		if uErr != nil {
			http.Error(w, "user not found", http.StatusBadRequest)
			return
		}
		username = u.Username
	}

	optionsJSON, sessionKey, err := h.ceremony.BeginRegistration(r.Context(), userID, username)
	if err != nil {
		http.Error(w, "failed to begin registration", http.StatusInternalServerError)
		return
	}

	// Session cookie: sessionKey|inviteToken|userID
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    sessionKey + "|" + token + "|" + userID,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(optionsJSON)
}

func (h *handler) postRegister(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	cookie, err := r.Cookie(SessionCookieName)
	if err != nil {
		http.Error(w, "missing session cookie", http.StatusUnauthorized)
		return
	}
	// Cookie format: sessionKey|inviteToken|userID
	parts := strings.SplitN(cookie.Value, "|", 3)
	if len(parts) != 3 {
		log.Printf("authui: postRegister: invalid session cookie format (parts=%d)", len(parts))
		http.Error(w, "invalid session cookie", http.StatusUnauthorized)
		return
	}
	sessionKey, inviteToken, userID := parts[0], parts[1], parts[2]

	// Re-fetch the invite to determine whether this is an existing-user or new-user flow.
	inv, err := h.invites.Get(r.Context(), inviteToken)
	if err != nil {
		log.Printf("authui: postRegister: invite invalid on finish (token=%s...)", truncateToken(inviteToken))
		http.Error(w, "invalid or expired invite token", http.StatusUnauthorized)
		return
	}
	if inv.Used {
		http.Error(w, "invite token already used", http.StatusUnauthorized)
		return
	}

	var req struct {
		Username   string          `json:"username"`
		Email      string          `json:"email"`
		Credential json.RawMessage `json:"credential"`
	}
	if decErr := json.NewDecoder(r.Body).Decode(&req); decErr != nil {
		log.Printf("authui: postRegister: decoding body: %v", decErr)
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if inv.UserID != "" {
		// Existing-user flow: look up the user to get username/email for FinishRegistration.
		existingUser, uErr := h.users.GetByID(r.Context(), inv.UserID)
		if uErr != nil {
			http.Error(w, "user not found", http.StatusInternalServerError)
			return
		}
		req.Username = existingUser.Username
		req.Email = existingUser.Email
	}

	cred, err := h.ceremony.FinishRegistration(r.Context(), sessionKey, req.Username, req.Email, bytes.NewReader(req.Credential))
	if err != nil {
		log.Printf("authui: postRegister: FinishRegistration failed: %v", err)
		http.Error(w, "registration failed", http.StatusBadRequest)
		return
	}

	if inv.UserID == "" {
		// New-user flow: create the user account now.
		// The first user ever registered becomes admin.
		hasUsers, countErr := h.users.HasAny(r.Context())
		if countErr != nil {
			http.Error(w, msgInternalError, http.StatusInternalServerError)
			return
		}
		user := authstore.User{
			ID:        userID,
			Username:  req.Username,
			Email:     req.Email,
			IsAdmin:   !hasUsers,
			CreatedAt: time.Now().UTC().Truncate(time.Second),
		}
		if insertErr := h.users.Insert(r.Context(), user); insertErr != nil {
			if strings.Contains(insertErr.Error(), "UNIQUE constraint") {
				http.Error(w, "username already taken", http.StatusConflict)
				return
			}
			log.Printf("authui: postRegister: user insert failed: %v", insertErr)
			http.Error(w, msgInternalError, http.StatusInternalServerError)
			return
		}
	}

	cred.UserID = userID
	if insertErr := h.creds.Insert(r.Context(), cred); insertErr != nil {
		log.Printf("authui: postRegister: credential insert failed: %v", insertErr)
		http.Error(w, msgInternalError, http.StatusInternalServerError)
		return
	}

	if markErr := h.invites.MarkUsed(r.Context(), inviteToken); markErr != nil {
		http.Error(w, msgInternalError, http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/auth/login", http.StatusSeeOther)
}

func truncateToken(token string) string {
	if len(token) > 8 {
		return token[:8]
	}
	return token
}

func (h *handler) postClientError(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var req struct {
		Message string `json:"message"`
		Context string `json:"context"`
		Name    string `json:"name"`
		UA      string `json:"ua"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if len(req.Context) > 64 {
		req.Context = req.Context[:64]
	}
	if len(req.Message) > 512 {
		req.Message = req.Message[:512]
	}
	if len(req.Name) > 64 {
		req.Name = req.Name[:64]
	}
	if len(req.UA) > 256 {
		req.UA = req.UA[:256]
	}
	log.Printf("authui: client error [%q] name=%q msg=%q ua=%q", req.Context, req.Name, req.Message, req.UA)
	w.WriteHeader(http.StatusNoContent)
}
