package cli

import (
	"context"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/extension"
)

const nativeHost = "native-host"

// hostArgs names the native-host command for a browser, which starts the host
// with the caller's origin as the first argument and no other way to say what
// to run.
func hostArgs(args []string) []string {
	if len(args) > 1 && strings.HasPrefix(args[1], "chrome-extension://") {
		return slices.Concat(args[:1], []string{nativeHost, "--"}, args[1:])
	}
	return args
}

func nativeHostCommand(deps Dependencies, out io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:      nativeHost,
		Usage:     "Relay between the acred extension and acred; the browser starts it",
		ArgsUsage: "<extension origin>",
		Hidden:    true,
		Action: func(ctx context.Context, cmd *urfave.Command) error {
			dir, err := extension.SocketDir()
			if err != nil {
				return err
			}
			// A browser that is gone must end the host, which removes its socket,
			// and not kill it at its next write.
			signal.Ignore(syscall.SIGPIPE)
			// A code is handed out again while it is valid, and a secret that was
			// copied does not outlast the host.
			deps := deps
			deps.codes = &codes{}
			if deps.Clipboard != nil {
				deps.copies = &hostCopies{board: deps.Clipboard}
			}
			host := extension.Host{
				Dir: dir, UID: os.Getuid(), Person: deps.person(cmd), Ending: deps.copies.end,
			}
			// The browser may pass more arguments after the origin.
			return host.Serve(ctx, cmd.Args().First(), deps.Stdin, out)
		},
	}
}
