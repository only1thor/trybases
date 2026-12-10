// Package web provides shared infrastructure for handler packages.
package web

import (
	"database/sql"
	"html/template"
	"log"
	"net/http"

	"bases/internal/auth"
	"bases/internal/authstore"
	"bases/internal/authui"
	"bases/internal/config"
	"bases/internal/install"
	"bases/internal/lifecycle"
	"bases/internal/oidcprovider"
)

// Deps is the shared dependency bag for all handler packages.
type Deps struct {
	DB         *sql.DB
	Config     *config.Config
	Mux        *http.ServeMux
	UserStore  *authstore.UserStore
	InviteStore *authstore.InviteStore
	CredStore  *authstore.CredentialStore
	OIDCClients *authstore.OIDCClientStore
	Incus      install.IncusClient
	Caddy      install.CaddyClient
	InstallCfg install.Config
	Lifecycle  lifecycle.Deps
	Ceremony   authui.Ceremony
	Provider   *oidcprovider.Provider
}

// BasePage is embedded in every page data struct to provide fields
// shared across all pages that use base.html.
type BasePage struct {
	NoFlashScript template.JS
	ThemePref     string
	IsAdmin       bool
	CSRFToken     string
}

// NewBasePage builds a BasePage from the current request context.
// It reads the session from context, looks up the user's theme preference,
// and determines admin status. Falls back to ThemePref="auto" on error.
func NewBasePage(r *http.Request, userStore *authstore.UserStore) BasePage {
	sess, _ := auth.SessionFromContext(r.Context())
	if sess.UserID == "" || userStore == nil {
		return BasePage{NoFlashScript: noFlashScript, ThemePref: "auto"}
	}
	pref, err := userStore.GetThemePref(r.Context(), sess.UserID)
	if err != nil {
		log.Printf("NewBasePage: getting theme pref for %s: %v", sess.UserID, err)
		pref = "auto"
	}
	return BasePage{
		NoFlashScript: noFlashScript,
		ThemePref:     pref,
		IsAdmin:       auth.IsAdmin(sess),
		CSRFToken:     sess.CSRFToken,
	}
}

// Render executes the named template with the given data and writes the result
// to w with Content-Type text/html.
func Render(w http.ResponseWriter, tmpl *template.Template, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

// RenderPartial executes a named template partial and logs on error.
// Unlike Render, it does not set Content-Type (partials are fragments
// within an existing response).
func RenderPartial(w http.ResponseWriter, tmpl *template.Template, name string, data any) {
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

// IsHTMXRequest reports whether the request was initiated by HTMX.
func IsHTMXRequest(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true"
}
