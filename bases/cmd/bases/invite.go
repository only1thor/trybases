package main

import (
	"context"
	"fmt"
	"time"

	"bases/internal/authstore"
	"bases/internal/config"
	"bases/internal/db"

	"github.com/urfave/cli/v3"
)

func Invite(ctx context.Context, cmd *cli.Command) error {
	cfg, err := config.Load(cmd.String("config"))
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	database, err := db.Open(cfg.DB)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer database.Close()
	inviteStore := authstore.NewInviteStore(database)
	inv, err := inviteStore.Generate(ctx, 24*time.Hour)
	if err != nil {
		return fmt.Errorf("generating invite token: %w", err)
	}
	fmt.Printf("https://%s/register?token=%s\n", cfg.Domain, inv.Token)

	return nil
}
