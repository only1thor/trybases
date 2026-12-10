package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"bases/internal/authstore"
	"bases/internal/authui"
	"bases/internal/config"
	"bases/internal/db"
	"bases/internal/healthcheck"
	"bases/internal/install"
	"bases/internal/lifecycle"
	"bases/internal/oidcprovider"
	"bases/internal/pathrouter"
	"bases/internal/server"
	"bases/internal/web"

	"github.com/urfave/cli/v3"
)

func Serve(ctx context.Context, cmd *cli.Command) error {
	cfg, err := config.Load(cmd.String("config"))
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	database, err := db.Open(cfg.DB)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer func() { _ = database.Close() }()

	// Bootstrap embedded auth keys if this is the first run.
	if cfg.EmbeddedAuth.SigningKey == "" {
		signingKey, signerr := oidcprovider.GenerateSigningKey()
		if signerr != nil {
			return fmt.Errorf("generating embedded auth signing key: %w", signerr)
		}
		clientID, geniderr := generateRandomToken(16)
		if geniderr != nil {
			return fmt.Errorf("generating embedded auth client ID: %w", geniderr)
		}
		clientSecret, gensecreterr := generateRandomToken(32)
		if gensecreterr != nil {
			return fmt.Errorf("generating embedded auth client secret: %w", gensecreterr)
		}
		cfg.EmbeddedAuth.SigningKey = signingKey
		cfg.EmbeddedAuth.ManagementClientID = clientID
		cfg.EmbeddedAuth.ManagementClientSecret = clientSecret
		cfg.EmbeddedAuth.Issuer = cfg.BaseURL()
		cfg.EmbeddedAuth.ManagementRedirectURIs = []string{cfg.BaseURL() + "/auth/callback"}
		cfg.OIDC.Issuer = cfg.EmbeddedAuth.Issuer
		cfg.OIDC.ClientID = cfg.EmbeddedAuth.ManagementClientID
		cfg.OIDC.ClientSecret = cfg.EmbeddedAuth.ManagementClientSecret
		cfg.OIDC.RedirectURI = cfg.BaseURL() + "/auth/callback"
		if err = config.Save(cmd.String("config"), cfg); err != nil {
			return fmt.Errorf("saving config with embedded auth keys: %w", err)
		}
	}

	_, hostPort, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return fmt.Errorf("parsing listen address %q: %w", cfg.Listen, err)
	}
	be, err := newBackends(cfg)
	if err != nil {
		return err
	}
	if cfg.IsGuestRuntime() {
		// The public URL is the browser's origin, not reachable from inside
		// the guest: talk to the embedded provider directly.
		cfg.OIDC.BackchannelURL = "http://" + loopbackAddr(cfg.Listen)
	}
	incusClient, caddyClient := be.containers, be.routes
	sourcesDir := cfg.SourcesDir
	if sourcesDir == "" {
		sourcesDir = defaultSourcesDir
	}
	if err = os.MkdirAll(sourcesDir, 0o755); err != nil {
		return fmt.Errorf("creating sources dir: %w", err)
	}
	ownerUID, ownerGID, err := config.ResolveOwner(cfg.Owner)
	if err != nil {
		return fmt.Errorf("resolving owner: %w", err)
	}
	installCfg := install.Config{
		DataBase:   "/var/lib/bases",
		CaddyURL:   "http://localhost:2019",
		Domain:     cfg.Domain,
		SourcesDir: sourcesDir,
		Issuer:     cfg.EmbeddedAuth.Issuer,
		OwnerUID:   ownerUID,
		OwnerGID:   ownerGID,
	}
	installCfg.ServiceURL = be.serviceURL
	userStore := authstore.NewUserStore(database)
	inviteStore := authstore.NewInviteStore(database)
	credStore := authstore.NewCredentialStore(database)
	oidcClients := authstore.NewOIDCClientStore(database)

	lcDeps := lifecycle.Deps{
		Incus:       incusClient,
		Caddy:       caddyClient,
		DB:          database,
		HostPort:    hostPort,
		SourcesDir:  sourcesDir,
		OIDCClients: oidcClients,
	}
	if err = caddyClient.RegisterMgmtRoute(ctx, cfg.Domain, hostPort); err != nil {
		return fmt.Errorf("registering management route: %w", err)
	}

	// Construct authstore managers needed by the OIDC provider.
	codeManager := authstore.NewCodeManager(database)
	accessManager := authstore.NewAccessTokenManager(database)
	refreshManager := authstore.NewRefreshTokenManager(database)
	pkceManager := authstore.NewPKCEManager(database)

	// Construct the embedded OIDC provider.
	provider, err := oidcprovider.New(
		cfg.EmbeddedAuth,
		userStore,
		codeManager,
		accessManager,
		refreshManager,
		pkceManager,
		oidcClients,
	)
	if err != nil {
		return fmt.Errorf("constructing embedded auth provider: %w", err)
	}

	// Construct RealCeremony (rpID = main domain, origin = main domain).
	ceremony, err := authui.NewRealCeremony(
		cfg.Domain,    // rpID
		cfg.Domain,    // display name
		cfg.BaseURL(), // expected origin
		credStore,
		userStore,
		log.Default(),
	)
	if err != nil {
		return fmt.Errorf("constructing WebAuthn ceremony: %w", err)
	}

	// Start health check poller
	hcDeps := healthcheck.Deps{
		DB:       database,
		Incus:    incusClient,
		Caddy:    caddyClient,
		HostPort: hostPort,
	}
	hcCtx, hcCancel := context.WithCancel(ctx)
	defer hcCancel()
	go healthcheck.Run(hcCtx, hcDeps, time.Minute)

	deps := web.Deps{
		DB:          database,
		Config:      cfg,
		Mux:         http.NewServeMux(),
		UserStore:   userStore,
		InviteStore: inviteStore,
		CredStore:   credStore,
		OIDCClients: oidcClients,
		Incus:       incusClient,
		Caddy:       caddyClient,
		InstallCfg:  installCfg,
		Lifecycle:   lcDeps,
		Ceremony:    ceremony,
		Provider:    provider,
	}
	srv := server.New(deps)
	defer srv.Close()
	if cfg.IsGuestRuntime() {
		// A browser reload reboots the guest: bring back what was running.
		go lifecycle.Resume(ctx, lcDeps, func(s string) { log.Printf("%s", s) })
	}
	if be.router != nil {
		routerAddr := routerListen(cfg)
		log.Printf("guest runtime: routing %s on %s (services under %s)", cfg.BaseURL(), routerAddr, pathrouter.Prefix)
		routerSrv := &http.Server{Addr: routerAddr, Handler: be.router, ReadHeaderTimeout: 30 * time.Second}
		go func() {
			if rerr := routerSrv.ListenAndServe(); rerr != nil && !errors.Is(rerr, http.ErrServerClosed) {
				log.Printf("path router: %v", rerr)
			}
		}()
		defer func() { _ = routerSrv.Close() }()
	}
	if err := srv.Run(cfg.Listen); err != nil {
		return fmt.Errorf("server error: %w", err)
	}
	return nil
}

// generateRandomToken generates a cryptographically random URL-safe base64 token of n bytes.
func generateRandomToken(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generating random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}
