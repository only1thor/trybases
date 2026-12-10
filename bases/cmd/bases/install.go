package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"bases/internal/authstore"
	"bases/internal/basefile"
	"bases/internal/caddy"
	"bases/internal/config"
	"bases/internal/db"
	"bases/internal/incus"
	"bases/internal/install"

	"github.com/urfave/cli/v3"
)

var errUsageInstall = errors.New("usage: bases install <path>")

func Install(ctx context.Context, cmd *cli.Command) error {
	cfg, err := config.Load(cmd.String("config"))
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	database, err := db.Open(cfg.DB)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer func() { _ = database.Close() }()
	if cmd.Args().Len() < 1 {
		return errUsageInstall
	}
	source := cmd.Args().First()

	// Preview the Basefile to determine the service name for the subdomain prompt.
	var bf *basefile.Basefile
	if basefile.IsGitURL(source) {
		sourcesDir := cfg.SourcesDir
		if sourcesDir == "" {
			sourcesDir = defaultSourcesDir
		}
		bf, err = basefile.ParseFromURLPreview(ctx, source, sourcesDir)
	} else {
		bf, err = basefile.Parse(source)
	}
	if err != nil {
		return fmt.Errorf("parsing Basefile: %w", err)
	}

	defaultSubdomain := bf.Name + "." + cfg.Domain
	fmt.Printf("Subdomain [%s]: ", defaultSubdomain)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	subdomain := strings.TrimSpace(line)
	if subdomain == "" {
		subdomain = defaultSubdomain
	}

	incusClient, err := incus.New()
	if err != nil {
		return fmt.Errorf("connecting to Incus: %w", err)
	}

	caddyClient := caddy.New("http://localhost:2019")

	ownerUID, ownerGID, err := config.ResolveOwner(cfg.Owner)
	if err != nil {
		return fmt.Errorf("resolving owner: %w", err)
	}
	installCfg := install.Config{
		DataBase:   "/var/lib/bases",
		CaddyURL:   "http://localhost:2019",
		Domain:     cfg.Domain,
		SourcesDir: cfg.SourcesDir,
		Issuer:     cfg.EmbeddedAuth.Issuer,
		OwnerUID:   ownerUID,
		OwnerGID:   ownerGID,
	}
	deps := install.Deps{
		Incus:       incusClient,
		Caddy:       caddyClient,
		DB:          database,
		OIDCClients: authstore.NewOIDCClientStore(database),
	}

	if err := install.Run(ctx, source, subdomain, installCfg, deps, func(s string) {
		fmt.Println(s)
	}); err != nil {
		return fmt.Errorf("install: %w", err)
	}
	return nil
}
