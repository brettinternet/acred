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
	"github.com/brettinternet/acred/internal/fill"
)

// extensionWait is how long a browser that was started is given to have its
// extension connect.
const extensionWait = 20 * time.Second

// openURL opens address in the default browser with the system's command, and
// returns once that ends, with its failure. The command is never one that a
// setting names: the configuration file is one that a page's download may
// overwrite.
func openURL(_ context.Context, address string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "/usr/bin/open"
	}
	command := exec.Command(name, address)
	// The browser it may start outlives acred and its terminal.
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return command.Run()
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
		fill.AtStage(ctx, fill.StageStarting, "")
		// The command may last as long as the browser it starts.
		opened := make(chan error, 1)
		go func() { opened <- c.deps.OpenURL(ctx, page) }()
		end := time.Now().Add(extensionWait)
		for {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case openErr := <-opened:
				if openErr != nil {
					return nil, notStarted(c.binding.Extension, openErr)
				}
				opened = nil // and the browser may still be starting
				continue
			case <-time.After(250 * time.Millisecond):
			}
			browser, err = connect(ctx)
			if client, ok := browser.(*extension.Client); err == nil && ok {
				client.Started = page
			}
			switch {
			case err == nil:
				return browser, nil
			case mismatched(err): // which more time does not change
				return nil, err
			case time.Now().After(end):
				// It has none, or one under another name.
				return nil, extension.Unavailable(c.binding.Extension, err,
					"it did not connect from the default browser, which was opened")
			}
		}
	}
}

func mismatched(err error) bool {
	_, ok := errors.AsType[*extension.Mismatch](err)
	return ok
}

// notStarted is the failure of the system's command that opens a page.
func notStarted(instance string, err error) error {
	message := "the browser could not be started"
	if missing, ok := errors.AsType[*exec.Error](err); ok {
		message = missing.Name + " was not found, so no browser was started"
	}
	return extension.Unavailable(instance, err, message)
}
