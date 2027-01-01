// Command demo is the shell that docs/demo.tape records. The top of the terminal
// shows, as text, the page open in a headless browser; account list and fill
// run below it with a fake account, never the user's store, configuration, or
// browser.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/brettinternet/acred/internal/cdp"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/cli"
	"github.com/brettinternet/acred/internal/e2e"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	username = "ann@example.com"
	password = "correct horse" // gitleaks:allow (fake test account)
	// A long period, so that no fill waits for the next one.
	seed = "otpauth://totp/acme?secret=JBSWY3DPEHPK3PXP&period=600" // gitleaks:allow (fake test account)

	site      = "acme.localhost:8765"
	lookalike = "acme-login.localhost:8766"

	pageRows = 11 // the address bar and the page
)

func main() {
	var err error
	code := 0
	switch filepath.Base(os.Args[0]) {
	case "acred":
		code, err = acred()
	case "open":
		err = open(os.Args[1])
	default:
		err = shell()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "demo:", err)
		code = 1
	}
	os.Exit(code)
}

// shell serves the site and its look-alike, starts the browser, and runs bash
// under the page until it exits.
func shell() error {
	config, err := totp.Parse(seed)
	if err != nil {
		return err
	}
	app := &e2e.App{Username: username, Password: password, TOTP: config}
	for _, host := range []string{site, lookalike} {
		_, port, _ := net.SplitHostPort(host)
		listener, err := net.Listen("tcp", "127.0.0.1:"+port)
		if err != nil {
			return err
		}
		go func() { _ = http.Serve(listener, withScript(app.Approved())) }()
	}

	root, err := os.MkdirTemp("", "acred-demo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	self, err := os.Executable()
	if err != nil {
		return err
	}
	commands := filepath.Join(root, "bin")
	if err := os.Mkdir(commands, 0o700); err != nil {
		return err
	}
	for _, name := range []string{"acred", "open"} {
		if err := os.Symlink(self, filepath.Join(commands, name)); err != nil {
			return err
		}
	}

	bin := chrometest.Find()
	if bin == "" {
		return errors.New("no Chrome or Chromium: install one or set CHROME_PATH")
	}
	chrome := exec.Command(bin, "--headless=new", "--remote-debugging-port=0",
		"--user-data-dir="+filepath.Join(root, cdp.DefaultProfileDir),
		"--no-first-run", "--no-default-browser-check", "--use-mock-keychain", "http://"+site+"/login")
	if err := chrome.Start(); err != nil {
		return err
	}
	defer func() {
		_ = chrome.Process.Signal(os.Interrupt)
		_ = chrome.Wait()
	}()

	// The profile directory is relative to the working directory.
	if err := os.Chdir(root); err != nil {
		return err
	}
	v, err := connect()
	if err != nil {
		return err
	}
	// Clear the screen, and scroll only the rows under the page.
	fmt.Printf("\x1b[2J\x1b[%d;r\x1b[%d;1H", pageRows+2, pageRows+2)
	defer fmt.Print("\x1b[r")
	v.settle()
	_ = v.browser.Close()

	bash := exec.Command("bash", "--noprofile", "--norc")
	bash.Env = append(os.Environ(), "PATH="+commands+":"+os.Getenv("PATH"), "HOME="+root,
		"XDG_CONFIG_HOME="+root, "XDG_CACHE_HOME="+root, "XDG_STATE_HOME="+root, "ACRED_CONFIG=", "ACRED_CDP_ENDPOINT=", "ACRED_USER_DATA_DIR=", "ACRED_STORE=",
		"PS1=> ", "BASH_SILENCE_DEPRECATION_WARNING=1")
	bash.Stdin, bash.Stdout, bash.Stderr = os.Stdin, os.Stdout, os.Stderr
	return bash.Run()
}

// submitSlowly submits a form by script after a delay, so the filled form can
// be seen. While a plain submission is pending, Chrome answers no debugger.
const submitSlowly = `<script>
addEventListener("submit", async (e) => {
  e.preventDefault();
  const body = new URLSearchParams(new FormData(e.target));
  await new Promise((done) => setTimeout(done, 1500));
  location.href = (await fetch(e.target.action, {method: "POST", body})).url;
});
</script>`

func withScript(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		fmt.Fprint(w, submitSlowly)
	})
}

// acred runs the real command line over a store that holds the fake account,
// drawing the page meanwhile.
func acred() (int, error) {
	config, err := totp.Parse(seed)
	if err != nil {
		return 0, err
	}
	store := &vault.MemoryStore{}
	err = (&vault.Service{Store: store}).Save(context.Background(), vault.Account{
		Alias: "acme", Origins: []string{"http://" + site}, Username: username, Password: password,
		TOTP: &config, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		return 0, err
	}
	deps := cli.Dependencies{
		OpenStore:   func(vault.Options) (vault.Store, error) { return store, nil },
		OpenBrowser: cli.OpenBrowser,
		Queue:       &totp.Queue{},
		// The output is collected, then printed to the recorded terminal.
		IsTerminal: func(io.Writer) bool { return true },
	}
	v, err := connect()
	if err != nil {
		return 0, err
	}
	defer v.browser.Close()

	var out, errOut bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- cli.RunWithDeps(context.Background(), os.Args, cli.BuildInfo{Version: "demo"}, deps, &out, &errOut)
	}()
	for {
		select {
		case code := <-done:
			fmt.Print(out.String(), errOut.String())
			v.settle()
			return code, nil
		case <-time.After(50 * time.Millisecond):
			v.draw()
		}
	}
}

// open loads address in the browser's one tab.
func open(address string) error {
	v, err := connect()
	if err != nil {
		return err
	}
	defer v.browser.Close()
	if _, err := v.call(`function (url) { location.href = url }`, address); err != nil {
		return err
	}
	v.settle()
	return nil
}

// view draws the browser's page at the top of the terminal.
type view struct {
	browser *cdp.Client
	width   int
	last    string
}

func connect() (*view, error) {
	width, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil {
		return nil, err
	}
	profile, err := cdp.ResolveProfile("")
	if err != nil {
		return nil, err
	}
	// The browser may still be starting.
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		client, err := cdp.Connect(context.Background(), profile)
		if err == nil {
			return &view{browser: client, width: width}, nil
		}
		if time.Now().After(deadline) {
			return nil, err
		}
	}
}

func (v *view) call(function string, args ...any) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pages, err := v.browser.Pages(ctx)
	if err != nil {
		return nil, err
	}
	if len(pages) != 1 {
		return nil, fmt.Errorf("%d tabs are open", len(pages))
	}
	realm, err := v.browser.Open(ctx, pages[0].ID)
	if err != nil {
		return nil, err
	}
	defer realm.Close()
	// Run is not part of fill.Realm, which runs the page script only.
	return realm.(interface {
		Run(context.Context, string, ...any) (json.RawMessage, error)
	}).Run(ctx, function, args...)
}

// settle draws until a page that is still loading has had time to appear.
func (v *view) settle() {
	for range 12 {
		time.Sleep(50 * time.Millisecond)
		v.draw()
	}
}

// readPage lists what the page shows. A password leaves it only as bullets.
const readPage = `function () {
	return document.readyState === "complete" && {
		url: location.href,
		parts: [...document.querySelectorAll("h1, p, label, button")].map((el) => {
			const input = el.querySelector("input");
			return {
				kind: el.localName,
				text: el.textContent.trim(),
				value: !input ? "" : input.type === "password" ? "•".repeat(input.value.length) : input.value,
			};
		}),
	};
}`

const (
	bar    = "\x1b[0;48;2;204;208;218;38;2;76;79;105m"
	body   = "\x1b[0;48;2;239;241;245;38;2;76;79;105m"
	bold   = "\x1b[1m"
	input  = "\x1b[48;2;255;255;255;38;2;30;102;245m"
	button = "\x1b[1;48;2;30;102;245;38;2;255;255;255m"
)

// draw shows the page, unless it is loading or looks as it did.
func (v *view) draw() {
	raw, err := v.call(readPage)
	if err != nil {
		return // between two documents
	}
	var page struct {
		URL   string
		Parts []struct{ Kind, Text, Value string }
	}
	if json.Unmarshal(raw, &page) != nil || page.URL == "" {
		return
	}
	address, err := url.PathUnescape(page.URL)
	if err != nil {
		return
	}

	const formWidth, labelWidth = 52, 20
	left := (v.width - formWidth) / 2
	lines := []string{v.line(bar, 1, address, utf8.RuneCountInString(address)), v.line(body, 0, "", 0)}
	for _, p := range page.Parts {
		text, width := p.Text, utf8.RuneCountInString(p.Text)
		switch p.Kind {
		case "h1":
			text = bold + text
		case "label":
			text = fmt.Sprintf("%-*s%s %-*s", labelWidth, p.Text, input, formWidth-labelWidth-1, p.Value)
			width = formWidth
		case "button":
			text = button + "  " + p.Text + "  "
			width += 4
		}
		lines = append(lines, v.line(body, left, text, width), v.line(body, 0, "", 0))
	}
	for len(lines) < pageRows {
		lines = append(lines, v.line(body, 0, "", 0))
	}
	// Save the cursor, draw from the top corner, and put the cursor back.
	screen := "\x1b7\x1b[H" + strings.Join(lines[:pageRows], "\r\n") + "\x1b[0m\x1b8"
	if screen != v.last {
		fmt.Print(screen)
		v.last = screen
	}
}

// line is one full row in a style, with text, width columns wide, from column left.
func (v *view) line(style string, left int, text string, width int) string {
	return style + strings.Repeat(" ", left) + text + style + strings.Repeat(" ", max(0, v.width-left-width))
}
