package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/e2e"
)

const exampleSite = "example-site"

// exampleSiteCommand serves the application the end-to-end tests sign in to,
// for the examples. It opens no store and reads no configuration.
func exampleSiteCommand(out io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:  exampleSite,
		Usage: "Serve a sign-in site with a fake account, for the examples",
		Description: `For the examples in acred's repository, so that there is something to sign in
to. It serves sign-in, code, and sign-up pages on this machine, and a
look-alike of the sign-in page on a second port, and prints the fake account.
The account is the same each time, and nothing is kept once it stops.`,
		Flags: []urfave.Flag{
			&urfave.Uint16Flag{Name: "port", Value: 8765, Usage: "port of the site (0 for a free one)"},
			&urfave.Uint16Flag{Name: "lookalike-port", Value: 8766, Usage: "port of the look-alike (0 for a free one)"},
		},
		Action: func(ctx context.Context, cmd *urfave.Command) error {
			if cmd.Args().Present() {
				return &usageError{msg: exampleSite + " takes no arguments"}
			}
			return serveExampleSite(ctx, cmd, out)
		},
	}
}

type exampleSiteInfo struct {
	URL          string `json:"url"`
	LookalikeURL string `json:"lookalike_url"`
	Username     string `json:"username"`
	Password     string `json:"password"`
	TOTPSecret   string `json:"totp_secret"`
}

func serveExampleSite(ctx context.Context, cmd *urfave.Command, out io.Writer) error {
	// Each listens on 127.0.0.1. The site is named localhost, which the
	// pattern http://localhost:* matches and the look-alike does not.
	listen := func(flag, host string) (net.Listener, string, error) {
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(int(cmd.Uint16(flag))))
		if err != nil {
			return nil, "", fmt.Errorf("%w; choose another --%s", err, flag)
		}
		return l, fmt.Sprintf("http://%s:%d", host, l.Addr().(*net.TCPAddr).Port), nil
	}
	site, siteURL, err := listen("port", "localhost")
	if err != nil {
		return err
	}
	defer site.Close()
	lookalike, lookalikeURL, err := listen("lookalike-port", "127.0.0.1")
	if err != nil {
		return err
	}
	defer lookalike.Close()
	app, err := e2e.NewExample(lookalikeURL)
	if err != nil {
		return err
	}

	info := exampleSiteInfo{siteURL, lookalikeURL, e2e.FakeUsername, e2e.FakePassword, e2e.FakeSeed}
	if cmd.Bool("json") {
		err = writeJSON(out, info)
	} else {
		_, err = fmt.Fprintf(out, `site         %s
look-alike   %s
username     %s
password     %s
TOTP secret  %s
Press Ctrl-C to stop.
`, info.URL, info.LookalikeURL, info.Username, info.Password, info.TOTPSecret)
	}
	if err != nil {
		return err
	}

	servers := []*http.Server{
		{Handler: app.Example(), ReadHeaderTimeout: 10 * time.Second},
		{Handler: app.Unapproved(), ReadHeaderTimeout: 10 * time.Second},
	}
	failed := make(chan error, len(servers))
	for i, l := range []net.Listener{site, lookalike} {
		go func() { failed <- servers[i].Serve(l) }()
	}
	select {
	case <-ctx.Done(): // a signal is how the server is stopped
	case err = <-failed:
	}
	for _, s := range servers {
		_ = s.Close()
	}
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}
