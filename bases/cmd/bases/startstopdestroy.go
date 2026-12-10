package main

import (
	"context"
	"errors"
	"fmt"

	"bases/internal/authstore"
	"bases/internal/caddy"
	"bases/internal/config"
	"bases/internal/db"
	"bases/internal/incus"
	"bases/internal/lifecycle"

	"github.com/urfave/cli/v3"
)

var ErrAppExpected = errors.New("one argument expected: the name of the app")

func StartStopDestroy(ctx context.Context, cmd *cli.Command) error {
	cfg, err := config.Load(cmd.String("config"))
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	database, err := db.Open(cfg.DB)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer func() { _ = database.Close() }()

	if cmd.Args().Len() != 1 {
		return ErrAppExpected
	}
	name := cmd.Args().First()

	incusClient, err := incus.New()
	if err != nil {
		return fmt.Errorf("connecting to Incus: %w", err)
	}

	caddyClient := caddy.New("http://localhost:2019")
	lcSourcesDir := cfg.SourcesDir
	if lcSourcesDir == "" {
		lcSourcesDir = defaultSourcesDir
	}
	deps := lifecycle.Deps{
		Incus:       incusClient,
		Caddy:       caddyClient,
		DB:          database,
		SourcesDir:  lcSourcesDir,
		OIDCClients: authstore.NewOIDCClientStore(database),
	}
	progress := func(s string) { fmt.Println(s) }

	switch cmd.Name {
	case "start":
		err = lifecycle.Start(ctx, name, deps, progress)
	case "stop":
		err = lifecycle.Stop(ctx, name, deps, progress)
	case "destroy":
		err = lifecycle.Destroy(ctx, name, deps, progress)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", cmd.Name, err)
	}
	return nil
}
