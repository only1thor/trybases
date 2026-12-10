package server

import (
	"context"
	"net/http"

	"bases/internal/authhandler"
	"bases/internal/authui"
	"bases/internal/installer"
	"bases/internal/services"
	"bases/internal/settings"
	"bases/internal/users"
	"bases/internal/web"
)

type Server struct {
	handler   http.Handler
	mux       *http.ServeMux
	installer *installer.Installer
}

func New(deps web.Deps) *Server {
	web.ServeStatic(deps.Mux)

	// Register extracted handler packages.
	authhandler.Register(deps)
	settings.Register(deps)
	users.Register(deps)
	services.Register(deps)
	inst := installer.Register(deps)

	// Healthcheck.
	deps.Mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	s := &Server{handler: web.SecurityHeaders(deps.Mux), mux: deps.Mux, installer: inst}

	if deps.Provider != nil && deps.Ceremony != nil {
		auiHandler := authui.New(deps.Ceremony, deps.Provider, deps.Config.Domain, deps.UserStore, deps.CredStore, deps.InviteStore)
		// Auth UI -- public routes, no session middleware.
		deps.Mux.Handle("GET /login", auiHandler)
		deps.Mux.Handle("GET /login/begin", auiHandler)
		deps.Mux.Handle("POST /login", auiHandler)
		deps.Mux.Handle("GET /register", auiHandler)
		deps.Mux.Handle("GET /register/begin", auiHandler)
		deps.Mux.Handle("POST /register", auiHandler)
		deps.Mux.Handle("POST /client-error", auiHandler)
		// OIDC provider -- reserved paths, must not be shadowed by other routes.
		oidcHandler := deps.Provider.Handler()
		deps.Mux.Handle("GET /.well-known/", oidcHandler)
		deps.Mux.Handle("GET /authorize", oidcHandler)
		deps.Mux.Handle("GET /authorize/callback", oidcHandler)
		deps.Mux.Handle("POST /token", oidcHandler)
		deps.Mux.Handle("GET /userinfo", oidcHandler)
		deps.Mux.Handle("POST /userinfo", oidcHandler)
		deps.Mux.Handle("GET /jwks.json", oidcHandler)
		deps.Mux.Handle("GET /ready", oidcHandler)
		deps.Mux.Handle("POST /oauth/introspect", oidcHandler)
		deps.Mux.Handle("POST /revoke", oidcHandler)
		deps.Mux.Handle("GET /end_session", oidcHandler)
		deps.Mux.Handle("POST /end_session", oidcHandler)
		deps.Mux.Handle("POST /device_authorization", oidcHandler)
	}
	return s
}

// Close stops the installer's background progress sweeper.
func (s *Server) Close() {
	s.installer.Close()
}

// InjectInstallProgress inserts a fake in-progress install entry for testing.
// cancel is called when the cancel endpoint is hit.
func (s *Server) InjectInstallProgress(id string, cancel context.CancelFunc) {
	s.installer.InjectProgress(id, cancel)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) Run(addr string) error {
	return http.ListenAndServe(addr, s) //nolint:gosec
}
