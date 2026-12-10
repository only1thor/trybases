package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/urfave/cli/v3"

	"bases/internal/guestrt"
)

const defaultSourcesDir = "/var/lib/bases/sources"

func main() {
	// Container init for the guest runtime (unkernel demo); never shown in help.
	if len(os.Args) > 1 && os.Args[1] == "__init" {
		guestrt.RunInit()
		return
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	run(os.Args)
}

func run(args []string) {
	bases := cli.Command{}
	bases.Name = "bases"
	bases.Description = "A self-hosted platform for running your applications"
	bases.UseShortOptionHandling = true
	bases.EnableShellCompletion = true

	bases.Flags = []cli.Flag{
		&cli.StringFlag{
			Name:    "config",
			Aliases: []string{"c"},
			Value:   "/etc/bases.yaml",
		},
	}
	bases.Commands = []*cli.Command{
		{
			Name:   "serve",
			Usage:  "Serve the Bases API and UI",
			Action: Serve,
		},
		{
			Name:   "install",
			Usage:  "Install a new application from a Basefile",
			Action: Install,
		},
		{
			Name:   "start",
			Usage:  "Start an application",
			Action: StartStopDestroy,
		},
		{
			Name:   "stop",
			Usage:  "Stop an application",
			Action: StartStopDestroy,
		},
		{
			Name:   "destroy",
			Usage:  "Destroy an application",
			Action: StartStopDestroy,
		},
		{
			Name:   "invite",
			Usage:  "Generate an invite link for user registration",
			Action: Invite,
		},
		{
			Name:   "__demo-status",
			Usage:  "Print users and services as JSON (browser demo)",
			Hidden: true,
			Action: DemoStatus,
		},
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	if err := bases.Run(ctx, args); err != nil {
		slog.Error("command failed:", "err", err)
		stop()
		os.Exit(1)
	}
	stop()
}
