package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"

	"bases/internal/caddy"
	"bases/internal/config"
	"bases/internal/guestrt"
	"bases/internal/incus"
	"bases/internal/install"
	"bases/internal/lifecycle"
	"bases/internal/pathrouter"
)

// containerBackend is what install, lifecycle and healthcheck need from Incus.
type containerBackend interface {
	install.IncusClient
	lifecycle.IncusClient
}

// routeBackend is what install, lifecycle and healthcheck need from Caddy.
type routeBackend interface {
	install.CaddyClient
	lifecycle.CaddyClient
}

// backends bundles the container runtime and router selected by the config.
type backends struct {
	containers containerBackend
	routes     routeBackend
	// router is the in-process path router (guest runtime only); serve
	// listens with it on cfg.RouterListen.
	router *pathrouter.Router
	// serviceURL overrides install.Config.ServiceURL (nil: subdomains).
	serviceURL func(name, subdomain string) string
}

const (
	dataBase            = "/var/lib/bases"
	defaultRouterListen = ":8080"
)

// newBackends returns Incus + Caddy, or with runtime: guest the in-machine
// runtime + path router used by the unkernel browser demo.
func newBackends(cfg *config.Config) (*backends, error) {
	if !cfg.IsGuestRuntime() {
		ic, err := incus.New()
		if err != nil {
			return nil, fmt.Errorf("connecting to Incus: %w", err)
		}
		return &backends{containers: ic, routes: caddy.New("http://localhost:2019")}, nil
	}
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("locating bases binary for the container init: %w", err)
	}
	router := pathrouter.New(filepath.Join(dataBase, "router", "routes.json"))
	base := cfg.BaseURL()
	return &backends{
		containers: guestrt.New(filepath.Join(dataBase, "rt"), self),
		routes:     router,
		router:     router,
		serviceURL: func(name, _ string) string { return pathrouter.ServiceURL(base, name) },
	}, nil
}

func routerListen(cfg *config.Config) string {
	if cfg.RouterListen != "" {
		return cfg.RouterListen
	}
	return defaultRouterListen
}

// loopbackAddr turns a listen address (":8090", "0.0.0.0:8090",
// "127.0.0.1:8090") into one this process can dial.
func loopbackAddr(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return listen
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}
