//go:build browser && compiled

// These tests run the compiled bin/acred, against a gnome-keyring of its own on
// a private D-Bus session and with the file store: task test:compiled.
package e2e_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sys/unix"
)

// processTimeout bounds one acred command, and the server's exit.
const (
	processTimeout = time.Minute
	exitTimeout    = 10 * time.Second
)

// compiled runs bin/acred in an environment that holds nothing of the user's.
type compiled struct {
	bin, dir string
	env      []string

	mu   sync.Mutex
	seen []string // everything acred has shown
}

func (c *compiled) show(text ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seen = append(c.seen, text...)
}

func (c *compiled) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.bin, args...)
	cmd.Dir, cmd.Env = c.dir, c.env
	cmd.WaitDelay = exitTimeout
	return cmd
}

// run runs one command with no terminal and returns its stdout. It must succeed
// and write nothing to stderr.
func (c *compiled) run(t *testing.T, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), processTimeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := c.command(ctx, append([]string{"--json"}, args...)...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	c.show(stdout.String(), stderr.String())
	if err != nil || stderr.Len() != 0 {
		t.Fatalf("acred %v: %v\nstdout: %s\nstderr: %s", args, err, stdout.String(), stderr.String())
	}
	return stdout.String()
}

// screen collects what a terminal shows.
type screen struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(p)
}

func (s *screen) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

// openPTY returns the two ends of a new pseudo-terminal.
func openPTY(t *testing.T) (master, slave *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = master.Close() })
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	slave, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = slave.Close() })
	// Wide, so that no echo is wrapped. acred's line editor wraps at 80 columns
	// whatever the size, so atTerminal also removes line breaks.
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 50, Col: 10000}); err != nil {
		t.Fatal(err)
	}
	return master, slave
}

// atTerminal runs one command with a terminal as its stdin and stderr, typing
// each answer once its prompt shows, and returns stdout.
func (c *compiled) atTerminal(t *testing.T, answers []struct{ prompt, answer string }, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), processTimeout)
	defer cancel()
	master, slave := openPTY(t)
	var stdout bytes.Buffer
	cmd := c.command(ctx, append([]string{"--json"}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, &stdout, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = slave.Close() // so that reading ends when acred exits
	terminal := &screen{}
	read := make(chan struct{})
	go func() {
		defer close(read)
		_, _ = io.Copy(terminal, master)
	}()
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	from := 0
	for _, a := range answers {
		for {
			if i := strings.Index(terminal.String()[from:], a.prompt); i >= 0 {
				from += i + len(a.prompt)
				break
			}
			select {
			case err := <-exited:
				t.Fatalf("acred %v exited before asking %q: %v\n%s", args, a.prompt, err, terminal)
			case <-ctx.Done():
				t.Fatalf("acred %v did not ask %q:\n%s", args, a.prompt, terminal)
			case <-time.After(10 * time.Millisecond):
			}
		}
		// The prompt is written before acred reads, with the terminal already raw.
		if _, err := io.WriteString(master, a.answer+"\r"); err != nil {
			t.Fatal(err)
		}
	}
	err := <-exited
	select {
	case <-read:
	case <-time.After(exitTimeout):
		t.Fatalf("acred %v left its terminal open", args)
	}
	// A wrapped echo would hide a secret from the search.
	c.show(stdout.String(), strings.NewReplacer("\r", "", "\n", "").Replace(terminal.String()))
	if err != nil {
		t.Fatalf("acred %v: %v\nstdout: %s\nterminal: %s", args, err, stdout.String(), terminal)
	}
	return stdout.String()
}

// listAtTerminal runs `account list` with a terminal as its stdout, as a person
// does, and returns what the terminal shows.
func (c *compiled) listAtTerminal(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), processTimeout)
	defer cancel()
	master, slave := openPTY(t)
	cmd := c.command(ctx, "account", "list")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = slave.Close()
	terminal := &screen{}
	read := make(chan struct{})
	go func() {
		defer close(read)
		_, _ = io.Copy(terminal, master)
	}()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("acred account list: %v\n%s", err, terminal)
	}
	select {
	case <-read:
	case <-time.After(exitTimeout):
		t.Fatal("acred account list left its terminal open")
	}
	c.show(terminal.String())
	return terminal.String()
}

// server starts `acred mcp` on stdio. stop closes its stdin, waits for it to
// exit by itself, and checks all it wrote.
func (c *compiled) server(t *testing.T, args ...string) (session *mcp.ClientSession, stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var stdout, stderr bytes.Buffer
	fromServer, toClient := io.Pipe()
	cmd := c.command(ctx, append([]string{"mcp"}, args...)...)
	cmd.Stdout, cmd.Stderr = io.MultiWriter(&stdout, toClient), &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() {
		err := cmd.Wait() // returns once stdout and stderr are read to their end
		_ = toClient.Close()
		exited <- err
	}()
	stop = sync.OnceFunc(func() {
		defer cancel()
		// The client must keep reading while the server exits.
		_ = stdin.Close()
		select {
		case err := <-exited:
			if err != nil {
				t.Errorf("acred mcp exit: %v", err)
			}
		case <-time.After(exitTimeout):
			t.Errorf("acred mcp did not exit within %s of its stdin closing", exitTimeout)
			cancel()
			_ = fromServer.Close()
			<-exited
		}
		if session != nil {
			_ = session.Close()
		}
		c.show(stdout.String(), stderr.String())
		if stderr.Len() != 0 {
			t.Errorf("acred mcp stderr: %q", stderr.String())
		}
		for line := range strings.Lines(stdout.String()) {
			if _, err := jsonrpc.DecodeMessage([]byte(line)); err != nil || !strings.HasSuffix(line, "\n") {
				t.Errorf("acred mcp wrote a line to stdout that is not a JSON-RPC message: %q", line)
			}
		}
	})
	t.Cleanup(stop)
	connectCtx, done := context.WithTimeout(t.Context(), processTimeout)
	defer done()
	client := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil)
	session, err = client.Connect(connectCtx, &mcp.IOTransport{Reader: fromServer, Writer: stdin}, nil)
	if err != nil {
		stop()
		t.Fatalf("connect to acred mcp: %v", err)
	}
	return session, stop
}

// throwawayHome gives this process, and the browser it starts, a home of its own,
// and returns an environment that holds nothing else of the user's.
func throwawayHome(t *testing.T) (env []string, dirs map[string]string) {
	t.Helper()
	// Not t.TempDir: its paths can be too long for gnome-keyring's socket.
	root, err := os.MkdirTemp("", "acred-kr-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	env = []string{"PATH=" + os.Getenv("PATH")}
	dirs = map[string]string{}
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR"} {
		dir := filepath.Join(root, strings.ToLower(name))
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		dirs[name] = dir
		env = append(env, name+"="+dir)
		t.Setenv(name, dir)
	}
	// Chromium prefers it to XDG_CONFIG_HOME.
	t.Setenv("CHROME_CONFIG_HOME", "") // restored after the test
	if err := os.Unsetenv("CHROME_CONFIG_HOME"); err != nil {
		t.Fatal(err)
	}
	return env, dirs
}

// throwawayKeyring gives this process, and all it starts, a home of its own and
// a private D-Bus session with a new gnome-keyring in it, and returns that
// environment. It fails unless the keyring is verifiably the new one.
func throwawayKeyring(t *testing.T) []string {
	t.Helper()
	env, dirs := throwawayHome(t)

	// The session lasts until the shell's stdin closes.
	cmd := exec.Command("dbus-run-session", "--", "sh", "-euc", `
		printf throwaway | gnome-keyring-daemon --unlock --components=secrets >/dev/null
		echo "$DBUS_SESSION_BUS_ADDRESS"
		read -r _ || true`)
	cmd.Env = env
	cmd.WaitDelay = exitTimeout
	// A group of its own, since its children hold the pipe read below.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	kill := func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("this test needs dbus-run-session: %v", err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		timer := time.AfterFunc(exitTimeout, kill)
		defer timer.Stop()
		if err := cmd.Wait(); err != nil {
			t.Errorf("end the D-Bus session: %v\n%s", err, stderr.String())
		}
	})
	timer := time.AfterFunc(processTimeout, kill)
	address, err := bufio.NewReader(stdout).ReadString('\n')
	timer.Stop()
	if err != nil {
		_ = stdin.Close()
		kill()
		t.Fatalf("this test needs a D-Bus session with gnome-keyring: %v\n%s", err, stderr.String())
	}
	address = strings.TrimSpace(address)

	// Only a keyring daemon that took this HOME writes its keyring here.
	keyring := filepath.Join(dirs["XDG_DATA_HOME"], "keyrings", "login.keyring")
	for deadline := time.Now().Add(exitTimeout); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(keyring); err == nil {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("refusing to run: cannot tell that the keyring is a throwaway one: %v", err)
		}
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", address)
	return append(env, "DBUS_SESSION_BUS_ADDRESS="+address)
}

func TestCompiledProgram(t *testing.T) {
	bin, err := filepath.Abs("../../bin/acred")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("no compiled acred; run task test:compiled: %v", err)
	}
	environment := throwawayKeyring(t)
	e := newEnv(t)
	c := &compiled{bin: bin, dir: workspace(t), env: environment}
	browser := startTool(t, devTools, c.dir)
	seedURI := fmt.Sprintf("otpauth://totp/test?secret=%s&period=%d", seed, period/time.Second)

	answered := func(want []string, raw string) {
		t.Helper()
		o, err := decode(raw)
		e.check(t, "", "acred", o, err)
		for _, s := range want {
			if !strings.Contains(raw, s) {
				t.Fatalf("acred answered %s, want %s", raw, s)
			}
		}
	}
	const none = `"accounts":[]`
	saved := []string{`"site"`, e.approved, `"username"`, `"password"`, `"totp"`}
	signIn := func(fill func(want ...string)) {
		t.Helper()
		browser.open(t, e.approved+"/login")
		browser.await(t, e, "Sign in")
		fill("username", "password")
		browser.await(t, e, "Verification")
		fill("totp")
		browser.await(t, e, "Signed in as "+username)
	}
	filled := func(o outcome, fields []string) {
		t.Helper()
		if o.Alias != alias || strings.Join(o.Filled, ",") != strings.Join(fields, ",") || !o.Submitted {
			t.Fatalf("fill = %s, want %v of %s submitted", o.raw, fields, alias)
		}
	}

	// The CLI. An empty list also shows that nothing else is in this keyring.
	answered([]string{none}, c.run(t, "account", "list"))
	answered(saved, c.atTerminal(t, []struct{ prompt, answer string }{
		{"Username", username}, {"Password", password}, {"TOTP secret", seedURI},
	}, "account", "add", alias, "--site", e.approved))
	answered(saved, c.run(t, "account", "list"))
	signIn(func(want ...string) {
		t.Helper()
		o, err := decode(c.run(t, "fill", alias))
		filled(e.check(t, "", "fill", o, err), want)
	})
	answered([]string{`"removed"`}, c.run(t, "account", "rm", alias, "--yes"))
	answered([]string{none}, c.run(t, "account", "list"))

	// The MCP server, with the same alias, so that its code fill takes a period
	// the CLI's did not.
	session, stop := c.server(t, "--allow-save", e.approved)
	server := acredMCP{env: e, session: session}
	server.call(t, "", "save_account", map[string]any{
		"alias": alias, "origins": []string{e.approved},
		"username": username, "password": password, "totp": seedURI,
	})
	listed := server.call(t, "", "list_accounts", map[string]any{}).raw
	for _, s := range saved {
		if !strings.Contains(listed, s) {
			t.Fatalf("list_accounts = %s, want %s", listed, s)
		}
	}
	signIn(func(want ...string) {
		t.Helper()
		filled(server.call(t, "", "fill", map[string]any{"alias": alias}), want)
	})
	stop()

	logins, codes := accepted(e.app, "/login"), accepted(e.app, "/totp")
	if len(logins) != 2 || len(codes) != 2 {
		t.Fatalf("accepted %d passwords and %d codes, want 2 of each: %v", len(logins), len(codes), e.app.Posts())
	}
	all := strings.Join(c.seen, "\n")
	e.noSecrets(t, all)
	for _, post := range codes { // however long ago their periods were
		if code := post.Form.Get("code"); strings.Contains(withoutTargetIDs(all), code) {
			t.Errorf("acred showed a code it filled:\n%s", all)
		}
	}
}

// With the file store and no D-Bus session bus, the compiled program adds,
// lists, fills, replaces, and removes an account.
func TestCompiledProgramFileStore(t *testing.T) {
	bin, err := filepath.Abs("../../bin/acred")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("no compiled acred; run task test:compiled: %v", err)
	}
	// No DBUS_SESSION_BUS_ADDRESS.
	environment, dirs := throwawayHome(t)
	e := newEnv(t)
	key := filepath.Join(dirs["HOME"], "key")
	if err := os.WriteFile(key, []byte(base64.StdEncoding.EncodeToString(make([]byte, 32))+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	environment = append(environment, "ACRED_STORE_KEY_FILE="+key)
	c := &compiled{bin: bin, dir: workspace(t), env: environment}
	browser := startTool(t, devTools, c.dir)

	// With the default store there is no keyring, and doctor says what else.
	ctx, cancel := context.WithTimeout(t.Context(), processTimeout)
	defer cancel()
	report, err := c.command(ctx, "doctor").Output()
	for _, want := range []string{"store_unavailable", "ACRED_STORE=file"} {
		if err == nil || !strings.Contains(string(report), want) {
			t.Fatalf("doctor without a keyring = %v, want %s:\n%s", err, want, report)
		}
	}
	c.env = append(environment, "ACRED_STORE=file")

	answered := func(raw string, want ...string) {
		t.Helper()
		for _, s := range want {
			if !strings.Contains(raw, s) {
				t.Fatalf("acred answered %s, want %s", raw, s)
			}
		}
	}
	add := func(prompts []struct{ prompt, answer string }, saved ...string) {
		t.Helper()
		answered(c.atTerminal(t, prompts, "account", "add", alias, "--site", e.approved), saved...)
	}
	type prompt = struct{ prompt, answer string }
	answered(c.run(t, "account", "list"), `"accounts":[]`)
	add([]prompt{{"Username", username}, {"Password", "not the password"}, {"TOTP secret", ""}},
		`"fields":["username","password"]`)
	add([]prompt{
		{"Replace it?", "y"}, {"Username", username}, {"Password", password},
		{"TOTP secret", fmt.Sprintf("otpauth://totp/test?secret=%s&period=%d", seed, period/time.Second)},
	}, `"totp"`)
	listed := c.run(t, "account", "list")
	answered(listed, `"site"`, e.approved, `"username"`, `"password"`, `"totp"`)
	if strings.Contains(listed, username) {
		t.Fatalf("account list --json holds the username: %s", listed)
	}
	answered(c.listAtTerminal(t), "USERNAME", username)

	browser.open(t, e.approved+"/login")
	browser.await(t, e, "Sign in")
	answered(c.run(t, "fill", alias), `"filled":["username","password"]`, `"submitted":true`)
	browser.await(t, e, "Verification")
	answered(c.run(t, "fill", alias), `"filled":["totp"]`, `"submitted":true`)
	browser.await(t, e, "Signed in as "+username)

	answered(c.run(t, "account", "rm", alias, "--yes"), `"removed"`)
	answered(c.run(t, "account", "list"), `"accounts":[]`)

	codes := accepted(e.app, "/totp")
	if len(accepted(e.app, "/login")) != 1 || len(codes) != 1 {
		t.Fatalf("accepted posts: %v", e.app.Posts())
	}
	all := strings.Join(c.seen, "\n")
	e.noSecrets(t, all)
	if code := codes[0].Form.Get("code"); strings.Contains(withoutTargetIDs(all), code) {
		t.Errorf("acred showed a code it filled:\n%s", all)
	}
}
