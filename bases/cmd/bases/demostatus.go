package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"

	"bases/internal/config"
	"bases/internal/db"

	"github.com/urfave/cli/v3"
)

// demoState is what the browser demo's setup guide needs to know.
type demoState struct {
	Users    int                `json:"users"`
	Services []demoServiceState `json:"services"`
}

type demoServiceState struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// DemoStatus prints demoState as JSON (hidden command, used by the demo shell).
func DemoStatus(ctx context.Context, cmd *cli.Command) error {
	cfg, err := config.Load(cmd.String("config"))
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	database, err := db.Open(cfg.DB)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer database.Close()
	st, err := demoStatus(ctx, database)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(st)
}

func demoStatus(ctx context.Context, database *sql.DB) (demoState, error) {
	st := demoState{Services: []demoServiceState{}}
	if err := database.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&st.Users); err != nil {
		return st, fmt.Errorf("counting users: %w", err)
	}
	rows, err := database.QueryContext(ctx, `SELECT name, status FROM services ORDER BY name`)
	if err != nil {
		return st, fmt.Errorf("listing services: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var s demoServiceState
		if err := rows.Scan(&s.Name, &s.Status); err != nil {
			return st, fmt.Errorf("listing services: %w", err)
		}
		st.Services = append(st.Services, s)
	}
	if err := rows.Err(); err != nil {
		return st, fmt.Errorf("listing services: %w", err)
	}
	return st, nil
}
