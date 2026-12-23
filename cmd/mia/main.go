package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/henriquemanduca/mia/internal/cli"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app := cli.NewApp(cli.WithVersion(cli.VersionInfo{
		Version: version,
		Commit:  commit,
		Date:    date,
	}))

	os.Exit(cli.Execute(ctx, app, os.Args[1:]))
}
