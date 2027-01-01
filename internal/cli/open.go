package cli

import (
	"context"
	"errors"
	"io/fs"
	"os/exec"
	"runtime"
	"syscall"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/extension"
)

// extensionWait is how long a browser that was started is given to have its
// extension connect.
const extensionWait = 20 * time.Second

// openURL opens address in the default browser with the system's command. The
// command is never one that a setting names: the configuration file is one that
// a page's download may overwrite.
func openURL(_ context.Context, address string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "/usr/bin/open"
	}
	command := exec.Command(name, address)
	// The browser it may start outlives acred and its terminal.
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		return err
	}
	go func() { _ = command.Wait() }()
	return nil
}

// connectToOpen is bound for a sign-in that may open the account's page. Where
// the extension's browser is not running, it starts it on that page. Where
// nothing answers over CDP, the failure says what doctor does.
func (c tuiClient) connectToOpen(alias string) func(context.Context) (Browser, error) {
	connect := c.deps.bound(c.binding)
	return func(ctx context.Context) (Browser, error) {
		browser, err := connect(ctx)
		switch {
		case err == nil || ctx.Err() != nil:
			return browser, err
		case c.binding.Extension == "":
			if found := checkBrowser(ctx, c.deps, c.binding, nil); found.Status == statusFail {
				return nil, &acrederr.Error{
					Code: found.Code, Message: found.Message + "; " + found.Fix,
					Details: payloadOf(err).Details, Err: err,
				}
			}
			return nil, err
		}
		// No socket, or one that a browser left behind.
		stopped := errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED)
		// Over SSH the browser would open on a screen that the person does not see.
		if !stopped || overSSH() || c.deps.OpenURL == nil {
			return nil, err
		}
		accounts, lookupErr := c.deps.accounts()
		if lookupErr != nil {
			return nil, lookupErr
		}
		account, lookupErr := accounts.Lookup(ctx, alias)
		if lookupErr != nil {
			return nil, lookupErr
		}
		page := account.OpenURL()
		if page == "" {
			return nil, err
		}
		if openErr := c.deps.OpenURL(ctx, page); openErr != nil {
			return nil, extension.Unavailable(c.binding.Extension, openErr, "the browser could not be started")
		}
		end := time.Now().Add(extensionWait)
		for {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
			browser, err = connect(ctx)
			if client, ok := browser.(*extension.Client); err == nil && ok {
				client.Started = page
			}
			if err == nil || time.Now().After(end) {
				return browser, err
			}
		}
	}
}
