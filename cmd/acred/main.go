// Command acred fills saved credentials and TOTP codes in Chrome over CDP.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/brettinternet/acred/internal/cli"
)

// Set by release and local builds through -ldflags.
var (
	buildVersion = "dev"
	buildCommit  = "unknown"
	buildTime    = "unknown"
)

func main() {
	os.Exit(run())
}

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return cli.Run(ctx, os.Args, cli.BuildInfo{
		Version:   buildVersion,
		Commit:    buildCommit,
		BuildTime: buildTime,
	}, os.Stdin, os.Stdout, os.Stderr)
}
