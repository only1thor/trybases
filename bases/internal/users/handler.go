// Package users registers the user management handlers (admin-only).
package users

import (
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"time"

	"bases/internal/auth"
	"bases/internal/authstore"
	"bases/internal/web"
)

//go:embed templates
var templateFS embed.FS

const inviteTTL = 24 * time.Hour

// userRow is the view model for a single row in the users table.
type userRow struct {
	ID           string
	Username     string
	Email        string
	IsAdmin      bool
	PasskeyCount int
	PasskeySlice []struct{} // pre-computed for pip rendering
	Error        string
}

// usersData is the page model for GET /users.
type usersData struct {
	web.BasePage
	Users      []userRow
	Total      int
	AdminCount int
}

// inviteResultData is the view model for invite/sign-in link partials.
type inviteResultData struct {
	URL          string
	NotSupported bool
	Error        string
}

// userPasskeyRow is one passkey displayed on the user-edit page.
type userPasskeyRow struct {
	EncodedID string // base64url-encoded credential ID for use in URLs
	AddedAt   string // formatted date string
}

// userEditData is the page model for GET /users/{id}.
type userEditData struct {
	web.BasePage
	ID       string
	Username string
	Email    string
	IsAdmin  bool
	IsSelf   bool
	Error    string
	Passkeys []userPasskeyRow
}

type handlers struct {
	deps     web.Deps
	pages    map[string]*template.Template
	partials *template.Template
}

// Register wires the user management routes onto deps.Mux.
func Register(deps web.Deps) {
	h := &handlers{
		deps: deps,
		pages: map[string]*template.Template{
			"users":     web.ParsePage("users", templateFS, "user-row"),
			"user-edit": web.ParsePage("user-edit", templateFS),
		},
		partials: web.ParsePartials(templateFS, "user-row", "user-edit"),
	}
	wrapAdmin := web.WrapAdmin(deps.Config, deps.DB)
	deps.Mux.Handle("GET /users", wrapAdmin(h.handleUsers))
	deps.Mux.Handle("GET /users/{id}", wrapAdmin(h.handleUserEdit))
	deps.Mux.Handle("POST /users/{id}", wrapAdmin(h.handleUpdateUser))
	deps.Mux.Handle("POST /users/{id}/grant-admin", wrapAdmin(h.handleGrantAdmin))
	deps.Mux.Handle("POST /users/{id}/revoke-admin", wrapAdmin(h.handleRevokeAdmin))
	deps.Mux.Handle("DELETE /users/{id}", wrapAdmin(h.handleRemoveUser))
	deps.Mux.Handle("POST /users/{id}/remove", wrapAdmin(h.handleRemoveUser))
	deps.Mux.Handle("POST /users/{id}/invite", wrapAdmin(h.handleUserInvite))
	deps.Mux.Handle("DELETE /users/{id}/passkeys/{credid}", wrapAdmin(h.handleRemovePasskey))
	deps.Mux.Handle("POST /users/{id}/passkeys/{credid}/remove", wrapAdmin(h.handleRemovePasskey))
	deps.Mux.Handle("POST /users/{id}/admin-toggle", wrapAdmin(h.handleToggleAdmin))
	deps.Mux.Handle("POST /users/invite", wrapAdmin(h.handleInviteUser))
}

func (h *handlers) handleUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.deps.UserStore.List(r.Context())
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	rows := make([]userRow, len(users))
	for i, u := range users {
		passkeyCount := 0
		if h.deps.CredStore != nil {
			creds, credErr := h.deps.CredStore.GetByUserID(r.Context(), u.ID)
			if credErr != nil {
				log.Printf("users: fetching credentials for %s: %v", u.ID, credErr)
			} else {
				passkeyCount = len(creds)
			}
		}
		rows[i] = userRow{
			ID:           u.ID,
			Username:     u.Username,
			Email:        u.Email,
			IsAdmin:      u.IsAdmin,
			PasskeyCount: passkeyCount,
			PasskeySlice: make([]struct{}, passkeyCount),
		}
	}

	adminCount := 0
	for _, row := range rows {
		if row.IsAdmin {
			adminCount++
		}
	}
	web.Render(w, h.pages["users"], "base.html", usersData{
		BasePage:   web.NewBasePage(r, h.deps.UserStore),
		Users:      rows,
		Total:      len(rows),
		AdminCount: adminCount,
	})
}

func (h *handlers) handleUserEdit(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("id")
	u, err := h.deps.UserStore.GetByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, authstore.ErrUserNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	var passkeys []userPasskeyRow
	if h.deps.CredStore != nil {
		creds, credErr := h.deps.CredStore.GetByUserID(r.Context(), userID)
		if credErr != nil {
			log.Printf("user-edit: fetching credentials for %s: %v", userID, credErr)
		}
		passkeys = make([]userPasskeyRow, len(creds))
		for i, c := range creds {
			passkeys[i] = userPasskeyRow{
				EncodedID: base64.RawURLEncoding.EncodeToString(c.ID),
				AddedAt:   c.CreatedAt.Format("2 Jan 2006"),
			}
		}
	}

	sess, _ := auth.SessionFromContext(r.Context())
	web.Render(w, h.pages["user-edit"], "base.html", userEditData{
		BasePage: web.NewBasePage(r, h.deps.UserStore),
		ID:       u.ID,
		Username: u.Username,
		Email:    u.Email,
		IsAdmin:  u.IsAdmin,
		IsSelf:   sess.UserID == userID,
		Error:    r.URL.Query().Get("error"),
		Passkeys: passkeys,
	})
}

func (h *handlers) handleGrantAdmin(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("id")
	if err := h.deps.UserStore.SetAdmin(r.Context(), userID, true); err != nil {
		log.Printf("grant-admin %s: %v", userID, err)
		summary, _ := web.Humanize(err)
		web.RenderPartial(w, h.partials, "user-row-error", userRow{ID: userID, Error: summary})
		return
	}
	store := &web.DBStore{DB: h.deps.DB}
	if sessErr := store.DeleteSessionsByUserID(r.Context(), userID); sessErr != nil {
		log.Printf("grant-admin %s: deleting sessions: %v", userID, sessErr)
	}
	// Fetch full user data for the partial render
	u, fetchErr := h.deps.UserStore.GetByID(r.Context(), userID)
	if fetchErr != nil {
		log.Printf("grant-admin: re-fetch %s: %v", userID, fetchErr)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	var passkeyCount int
	if h.deps.CredStore != nil {
		creds, _ := h.deps.CredStore.GetByUserID(r.Context(), userID)
		passkeyCount = len(creds)
	}
	web.RenderPartial(w, h.partials, "user-row", userRow{
		ID:           u.ID,
		Username:     u.Username,
		Email:        u.Email,
		IsAdmin:      u.IsAdmin,
		PasskeyCount: passkeyCount,
		PasskeySlice: make([]struct{}, passkeyCount),
	})
}

func (h *handlers) handleRevokeAdmin(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("id")

	// Prevent an admin from revoking their own admin status.
	sess, _ := auth.SessionFromContext(r.Context())
	if sess.UserID == userID {
		web.RenderPartial(w, h.partials, "user-row-error",
			userRow{ID: userID, IsAdmin: true, Error: "cannot revoke your own admin status"})
		return
	}

	// Prevent removing the last admin.
	adminCount, countErr := h.deps.UserStore.CountAdmins(r.Context())
	if countErr != nil {
		log.Printf("revoke-admin %s: count admins: %v", userID, countErr)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if adminCount == 1 {
		web.RenderPartial(w, h.partials, "user-row-error",
			userRow{ID: userID, IsAdmin: true, Error: "cannot remove the last admin"})
		return
	}

	if err := h.deps.UserStore.SetAdmin(r.Context(), userID, false); err != nil {
		log.Printf("revoke-admin %s: %v", userID, err)
		summary, _ := web.Humanize(err)
		web.RenderPartial(w, h.partials, "user-row-error", userRow{ID: userID, IsAdmin: true, Error: summary})
		return
	}
	store := &web.DBStore{DB: h.deps.DB}
	if sessErr := store.DeleteSessionsByUserID(r.Context(), userID); sessErr != nil {
		log.Printf("revoke-admin %s: deleting sessions: %v", userID, sessErr)
	}
	// Fetch full user data for the partial render
	u, fetchErr := h.deps.UserStore.GetByID(r.Context(), userID)
	if fetchErr != nil {
		log.Printf("revoke-admin: re-fetch %s: %v", userID, fetchErr)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	var passkeyCount int
	if h.deps.CredStore != nil {
		creds, _ := h.deps.CredStore.GetByUserID(r.Context(), userID)
		passkeyCount = len(creds)
	}
	web.RenderPartial(w, h.partials, "user-row", userRow{
		ID:           u.ID,
		Username:     u.Username,
		Email:        u.Email,
		IsAdmin:      u.IsAdmin,
		PasskeyCount: passkeyCount,
		PasskeySlice: make([]struct{}, passkeyCount),
	})
}

func (h *handlers) handleRemoveUser(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("id")

	// DELETE can only come from HTMX (HTML forms can't issue DELETE).
	// POST /users/{id}/remove can come from HTMX or a plain no-JS form submission.
	isHTMX := r.Method == http.MethodDelete || web.IsHTMXRequest(r)

	// Prevent an admin from deleting their own account.
	sess, _ := auth.SessionFromContext(r.Context())
	if sess.UserID == userID {
		if isHTMX {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = fmt.Fprint(w, `<div class="notice notice--error">cannot delete your own account</div>`)
			return
		}
		http.Redirect(w, r, "/users/"+userID+"?error=cannot+delete+your+own+account", http.StatusSeeOther)
		return
	}

	// Prevent deleting the last admin.
	if blocked := h.blockIfLastAdmin(w, r, userID, isHTMX); blocked {
		return
	}

	if err := h.deps.UserStore.Delete(r.Context(), userID); err != nil {
		log.Printf("remove-user %s: %v", userID, err)
		summary, _ := web.Humanize(err)
		if isHTMX {
			web.RenderPartial(w, h.partials, "user-row-error",
				userRow{ID: userID, Error: summary})
			return
		}
		http.Redirect(w, r, "/users/"+userID+"?error="+url.QueryEscape(summary), http.StatusSeeOther)
		return
	}
	// Invalidate all sessions for the removed user.
	store := &web.DBStore{DB: h.deps.DB}
	if sessErr := store.DeleteSessionsByUserID(r.Context(), userID); sessErr != nil {
		log.Printf("remove-user %s: deleting sessions: %v", userID, sessErr)
	}
	if isHTMX {
		// Tell HTMX to navigate to the users list.
		w.Header().Set("HX-Redirect", "/users")
		w.WriteHeader(http.StatusOK)
		return
	}
	// No-JS POST /users/{id}/remove: redirect to the users list.
	http.Redirect(w, r, "/users", http.StatusSeeOther)
}

// blockIfLastAdmin fetches userID and, if they are the sole admin, writes an
// error response and returns true. Returns false when deletion may proceed.
func (h *handlers) blockIfLastAdmin(w http.ResponseWriter, r *http.Request, userID string, isHTMX bool) bool {
	target, fetchErr := h.deps.UserStore.GetByID(r.Context(), userID)
	if fetchErr != nil && !errors.Is(fetchErr, authstore.ErrUserNotFound) {
		log.Printf("remove-user %s: fetch: %v", userID, fetchErr)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return true
	}
	if !target.IsAdmin {
		return false
	}
	adminCount, countErr := h.deps.UserStore.CountAdmins(r.Context())
	if countErr != nil {
		log.Printf("remove-user %s: count admins: %v", userID, countErr)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return true
	}
	if adminCount != 1 {
		return false
	}
	if isHTMX {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<div class="notice notice--error">cannot delete the last admin</div>`)
		return true
	}
	http.Redirect(w, r, "/users/"+userID+"?error=cannot+delete+the+last+admin", http.StatusSeeOther)
	return true
}

func (h *handlers) handleInviteUser(w http.ResponseWriter, r *http.Request) {
	inv, err := h.deps.InviteStore.Generate(r.Context(), inviteTTL)
	if err != nil {
		log.Printf("invite: %v", err)
		summary, _ := web.Humanize(err)
		web.RenderPartial(w, h.partials, "invite-result", inviteResultData{Error: summary})
		return
	}
	inviteURL := "https://" + h.deps.Config.Domain + "/register?token=" + inv.Token
	web.RenderPartial(w, h.partials, "invite-result", inviteResultData{URL: inviteURL})
}

func (h *handlers) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("id")
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	username := r.FormValue("username")
	email := r.FormValue("email")
	if err := h.deps.UserStore.Update(r.Context(), userID, username, email); err != nil {
		if errors.Is(err, authstore.ErrUserNotFound) {
			http.NotFound(w, r)
			return
		}
		log.Printf("update-user %s: %v", userID, err)
		summary, _ := web.Humanize(err)
		http.Redirect(w, r, "/users/"+userID+"?error="+url.QueryEscape(summary), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/users/"+userID, http.StatusSeeOther)
}

func (h *handlers) handleRemovePasskey(w http.ResponseWriter, r *http.Request) {
	credIDStr := r.PathValue("credid")
	credID, err := base64.RawURLEncoding.DecodeString(credIDStr)
	if err != nil {
		http.Error(w, "invalid credential ID", http.StatusBadRequest)
		return
	}
	if err := h.deps.CredStore.Delete(r.Context(), credID); err != nil {
		log.Printf("remove-passkey: %v", err)
		summary, _ := web.Humanize(err)
		target := "/users/" + r.PathValue("id") + "?error=" + url.QueryEscape(summary)
		if web.IsHTMXRequest(r) {
			// A plain redirect would be followed by fetch and swapped into the
			// passkey item; tell HTMX to navigate instead.
			w.Header().Set("HX-Redirect", target)
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	if web.IsHTMXRequest(r) {
		// HTMX outerHTML swap removes the passkey-item div.
		w.WriteHeader(http.StatusOK)
		return
	}
	// No-JS: redirect back to the user edit page.
	userID := r.PathValue("id")
	http.Redirect(w, r, "/users/"+userID, http.StatusSeeOther)
}

func (h *handlers) handleUserInvite(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("id")
	inv, err := h.deps.InviteStore.GenerateForUser(r.Context(), inviteTTL, userID)
	if err != nil {
		log.Printf("user-invite: %v", err)
		summary, _ := web.Humanize(err)
		web.RenderPartial(w, h.partials, "signin-link-result", inviteResultData{Error: summary})
		return
	}
	inviteURL := "https://" + h.deps.Config.Domain + "/register?token=" + inv.Token
	web.RenderPartial(w, h.partials, "signin-link-result", inviteResultData{URL: inviteURL})
}

func (h *handlers) handleToggleAdmin(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("id")
	u, err := h.deps.UserStore.GetByID(r.Context(), userID)
	if err != nil {
		log.Printf("toggle-admin %s: get user: %v", userID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	newAdmin := !u.IsAdmin

	sess, _ := auth.SessionFromContext(r.Context())

	// Prevent an admin from revoking their own admin status.
	if !newAdmin && sess.UserID == userID {
		if web.IsHTMXRequest(r) {
			http.Error(w, "cannot revoke your own admin status", http.StatusForbidden)
			return
		}
		http.Redirect(w, r, "/users/"+userID, http.StatusSeeOther)
		return
	}

	if err := h.deps.UserStore.SetAdmin(r.Context(), userID, newAdmin); err != nil {
		log.Printf("toggle-admin %s: set admin: %v", userID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	store := &web.DBStore{DB: h.deps.DB}
	if sessErr := store.DeleteSessionsByUserID(r.Context(), userID); sessErr != nil {
		log.Printf("toggle-admin %s: deleting sessions: %v", userID, sessErr)
	}
	if web.IsHTMXRequest(r) {
		data := struct {
			ID      string
			IsAdmin bool
			IsSelf  bool
		}{ID: userID, IsAdmin: newAdmin, IsSelf: sess.UserID == userID}
		web.RenderPartial(w, h.partials, "user-edit-role", data)
		return
	}
	http.Redirect(w, r, "/users/"+userID, http.StatusSeeOther)
}
