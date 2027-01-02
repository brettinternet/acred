// Command acred fills saved credentials and TOTP codes in Chrome over CDP.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/brettinternet/acred/internal/cli"
	"github.com/brettinternet/acred/internal/extension"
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
	ctx, stop := signalContext()
	defer stop()
	extension.Release = buildVersion
	return cli.Run(ctx, os.Args, cli.BuildInfo{
		Version:   buildVersion,
		Commit:    buildCommit,
		BuildTime: buildTime,
	}, os.Stdin, os.Stdout, os.Stderr)
}

// signalContext is cancelled by a signal that stops acred, which then kills a
// running command and clears a half-finished fill.
func signalContext() (context.Context, context.CancelFunc) {
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	// Asking for an ignored SIGHUP, as under nohup, would stop ignoring it.
	if !signal.Ignored(syscall.SIGHUP) {
		signals = append(signals, syscall.SIGHUP)
	}
	return signal.NotifyContext(context.Background(), signals...)
}
