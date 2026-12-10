// Package settings registers the settings page and passkey CRUD handlers.
package settings

import (
	"bytes"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"strings"
	"time"

	"bases/internal/auth"
	"bases/internal/authstore"
	"bases/internal/web"
)

//go:embed templates
var templateFS embed.FS

// passkeyRow is a view model for a single passkey in the settings template.
type passkeyRow struct {
	IDStr     string    // base64url-encoded credential ID, safe for use in URLs and forms
	Name      string
	CreatedAt time.Time
	IsCurrent bool
	CSRFToken string
}

type settingsData struct {
	web.BasePage
	Passkeys []passkeyRow
	ErrorMsg string
}

type handlers struct {
	deps     web.Deps
	pages    map[string]*template.Template
	partials *template.Template
}

// Register wires the settings routes onto deps.Mux.
func Register(deps web.Deps) {
	h := &handlers{
		deps: deps,
		pages: map[string]*template.Template{
			"settings": web.ParsePage("settings", templateFS, "passkey-item", "passkey-icon"),
		},
		partials: web.ParsePartials(templateFS, "passkey-item", "passkey-item-edit", "passkey-icon"),
	}
	wrap := web.Wrap(deps.Config, deps.DB)
	deps.Mux.Handle("GET /settings", wrap(h.handleSettings))
	deps.Mux.Handle("POST /settings", wrap(h.handleUpdateSettings))
	deps.Mux.Handle("GET /settings/passkeys/begin-add", wrap(h.handleBeginAddPasskey))
	deps.Mux.Handle("POST /settings/passkeys/finish-add", wrap(h.handleFinishAddPasskey))
	deps.Mux.Handle("GET /settings/passkeys/{credid}/edit", wrap(h.handleGetPasskeyEdit))
	deps.Mux.Handle("GET /settings/passkeys/{credid}", wrap(h.handleGetPasskeyItem))
	deps.Mux.Handle("POST /settings/passkeys/{credid}/rename", wrap(h.handleRenamePasskey))
	deps.Mux.Handle("POST /settings/passkeys/{credid}/delete", wrap(h.handleDeletePasskey))
}

func (h *handlers) handleSettings(w http.ResponseWriter, r *http.Request) {
	sess, _ := auth.SessionFromContext(r.Context())
	errorMsg := r.URL.Query().Get("error")

	var passkeys []passkeyRow
	if h.deps.CredStore != nil && sess.UserID != "" {
		creds, err := h.deps.CredStore.GetByUserID(r.Context(), sess.UserID)
		if err != nil {
			log.Printf("settings: listing passkeys for %s: %v", sess.UserID, err)
		} else {
			passkeys = make([]passkeyRow, len(creds))
			for i, c := range creds {
				idStr := base64.RawURLEncoding.EncodeToString(c.ID)
				name := c.Name
				if name == "" {
					name = "Passkey"
				}
				passkeys[i] = passkeyRow{
					IDStr:     idStr,
					Name:      name,
					CreatedAt: c.CreatedAt,
					IsCurrent: sess.CredentialID != "" && sess.CredentialID == idStr,
					CSRFToken: sess.CSRFToken,
				}
			}
		}
	}

	web.Render(w, h.pages["settings"], "base.html", settingsData{
		BasePage: web.NewBasePage(r, h.deps.UserStore),
		Passkeys: passkeys,
		ErrorMsg: errorMsg,
	})
}

func (h *handlers) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 512)
	pref := r.FormValue("theme")

	sess, _ := auth.SessionFromContext(r.Context())

	if err := h.deps.UserStore.SetThemePref(r.Context(), sess.UserID, pref); err != nil {
		if errors.Is(err, authstore.ErrInvalidThemePref) {
			http.Error(w, "invalid theme", http.StatusBadRequest)
			return
		}
		log.Printf("settings: set theme pref for %s: %v", sess.UserID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func (h *handlers) handleBeginAddPasskey(w http.ResponseWriter, r *http.Request) {
	if h.deps.Ceremony == nil {
		http.Error(w, "passkey registration not available", http.StatusServiceUnavailable)
		return
	}
	sess, _ := auth.SessionFromContext(r.Context())
	optionsJSON, sessionKey, err := h.deps.Ceremony.BeginRegistration(r.Context(), sess.UserID, sess.Username)
	if err != nil {
		log.Printf("begin-add-passkey: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if encErr := json.NewEncoder(w).Encode(struct {
		Options    json.RawMessage `json:"options"`
		SessionKey string          `json:"sessionKey"`
	}{
		Options:    json.RawMessage(optionsJSON),
		SessionKey: sessionKey,
	}); encErr != nil {
		log.Printf("begin-add-passkey: encoding response: %v", encErr)
	}
}

func (h *handlers) handleFinishAddPasskey(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if h.deps.Ceremony == nil {
		http.Error(w, "passkey registration not available", http.StatusServiceUnavailable)
		return
	}
	sess, _ := auth.SessionFromContext(r.Context())

	var req struct {
		SessionKey string          `json:"sessionKey"`
		Credential json.RawMessage `json:"credential"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	cred, err := h.deps.Ceremony.FinishRegistration(r.Context(), req.SessionKey, sess.Username, "", bytes.NewReader(req.Credential))
	if err != nil {
		log.Printf("finish-add-passkey: FinishRegistration: %v", err)
		http.Error(w, "registration failed", http.StatusBadRequest)
		return
	}
	cred.UserID = sess.UserID

	if err := h.deps.CredStore.Insert(r.Context(), cred); err != nil {
		log.Printf("finish-add-passkey: Insert: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	credIDStr := base64.RawURLEncoding.EncodeToString(cred.ID)
	w.Header().Set("Content-Type", "application/json")
	if encErr := json.NewEncoder(w).Encode(struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		CreatedAt string `json:"createdAt"`
	}{
		ID:        credIDStr,
		Name:      cred.Name,
		CreatedAt: cred.CreatedAt.Format("2 Jan 2006"),
	}); encErr != nil {
		log.Printf("finish-add-passkey: encoding response: %v", encErr)
	}
}

func (h *handlers) handleRenamePasskey(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 512)
	credIDStr := r.PathValue("credid")
	credID, err := base64.RawURLEncoding.DecodeString(credIDStr)
	if err != nil {
		http.Error(w, "invalid credential ID", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		http.Error(w, "name cannot be empty", http.StatusBadRequest)
		return
	}
	sess, _ := auth.SessionFromContext(r.Context())
	if err := h.deps.CredStore.RenameCredential(r.Context(), credID, sess.UserID, name); err != nil {
		log.Printf("rename-passkey: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if web.IsHTMXRequest(r) {
		cred, err := h.deps.CredStore.GetByID(r.Context(), credID)
		if err != nil {
			log.Printf("rename-passkey: GetByID: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		row := passkeyRow{
			IDStr:     credIDStr,
			Name:      name,
			CreatedAt: cred.CreatedAt,
			IsCurrent: sess.CredentialID != "" && sess.CredentialID == credIDStr,
			CSRFToken: sess.CSRFToken,
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		web.RenderPartial(w, h.partials, "passkey-item", row)
		return
	}
	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func (h *handlers) handleDeletePasskey(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 128)
	credIDStr := r.PathValue("credid")
	credID, err := base64.RawURLEncoding.DecodeString(credIDStr)
	if err != nil {
		http.Error(w, "invalid credential ID", http.StatusBadRequest)
		return
	}
	sess, _ := auth.SessionFromContext(r.Context())
	if sess.CredentialID != "" && sess.CredentialID == credIDStr {
		http.Error(w, "cannot remove the passkey used to log in", http.StatusBadRequest)
		return
	}
	if err := h.deps.CredStore.DeleteForUser(r.Context(), credID, sess.UserID); err != nil {
		if errors.Is(err, authstore.ErrLastCredential) {
			http.Error(w, "cannot remove your last passkey", http.StatusBadRequest)
			return
		}
		log.Printf("delete-passkey: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if web.IsHTMXRequest(r) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func (h *handlers) handleGetPasskeyEdit(w http.ResponseWriter, r *http.Request) {
	credIDStr := r.PathValue("credid")
	credID, err := base64.RawURLEncoding.DecodeString(credIDStr)
	if err != nil {
		http.Error(w, "invalid credential ID", http.StatusBadRequest)
		return
	}
	sess, _ := auth.SessionFromContext(r.Context())
	cred, err := h.deps.CredStore.GetByID(r.Context(), credID)
	if errors.Is(err, authstore.ErrCredentialNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		log.Printf("get-passkey-edit: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if cred.UserID != sess.UserID {
		http.NotFound(w, r)
		return
	}
	row := passkeyRow{
		IDStr:     credIDStr,
		Name:      cred.Name,
		CreatedAt: cred.CreatedAt,
		IsCurrent: sess.CredentialID != "" && sess.CredentialID == credIDStr,
		CSRFToken: sess.CSRFToken,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	web.RenderPartial(w, h.partials, "passkey-item-edit", row)
}

func (h *handlers) handleGetPasskeyItem(w http.ResponseWriter, r *http.Request) {
	credIDStr := r.PathValue("credid")
	credID, err := base64.RawURLEncoding.DecodeString(credIDStr)
	if err != nil {
		http.Error(w, "invalid credential ID", http.StatusBadRequest)
		return
	}
	sess, _ := auth.SessionFromContext(r.Context())
	cred, err := h.deps.CredStore.GetByID(r.Context(), credID)
	if errors.Is(err, authstore.ErrCredentialNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		log.Printf("get-passkey-item: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if cred.UserID != sess.UserID {
		http.NotFound(w, r)
		return
	}
	row := passkeyRow{
		IDStr:     credIDStr,
		Name:      cred.Name,
		CreatedAt: cred.CreatedAt,
		IsCurrent: sess.CredentialID != "" && sess.CredentialID == credIDStr,
		CSRFToken: sess.CSRFToken,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	web.RenderPartial(w, h.partials, "passkey-item", row)
}
