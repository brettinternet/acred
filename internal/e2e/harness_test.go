//go:build browser

package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/cli"
	"github.com/brettinternet/acred/internal/e2e"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	alias    = "site"
	username = "ann@example.com"
	password = "correct horse"    // gitleaks:allow (test fixture)
	seed     = "JBSWY3DPEHPK3PXP" // gitleaks:allow (test fixture)
	// Short, so that waiting for the next period keeps the suite quick.
	period = 10 * time.Second

	toolTimeout = time.Minute
)

// The browser tools, pinned by testdata/mcp/bun.lock.
var toolsDir, _ = filepath.Abs("testdata/mcp/node_modules")

// env is the test application and an acred whose only account signs in to it.
type env struct {
	app        *e2e.App
	approved   string
	unapproved string
	totp       totp.Config
	queueDir   string
	deps       cli.Dependencies
}

func newEnv(t *testing.T) *env {
	t.Helper()
	t.Setenv("ACRED_CDP_ENDPOINT", "")
	t.Setenv("ACRED_USER_DATA_DIR", "")
	for _, name := range []string{"ACRED_STORE", "ACRED_STORE_PATH", "ACRED_STORE_KEY_FILE"} {
		t.Setenv(name, "")
	}
	t.Setenv("ACRED_EXTENSION", "")
	// Never the user's own configuration file.
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	// Nor the user's record of activity.
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("ACRED_CONFIG", "")
	config, err := totp.Parse(fmt.Sprintf("otpauth://totp/test?secret=%s&period=%d", seed, period/time.Second))
	if err != nil {
		t.Fatal(err)
	}
	app := &e2e.App{Username: username, Password: password, TOTP: config}
	serve := func(s *httptest.Server) string {
		t.Cleanup(func() {
			s.CloseClientConnections() // a trap page may be waiting
			s.Close()
		})
		return s.URL
	}
	e := &env{app: app, totp: config, queueDir: t.TempDir()}
	e.approved = serve(httptest.NewServer(app.Approved()))
	e.unapproved = serve(httptest.NewServer(app.Unapproved()))
	app.UnapprovedURL = e.unapproved

	store := &vault.MemoryStore{}
	err = (&vault.Service{Store: store}).Save(t.Context(), vault.Account{
		Alias: alias, Origins: []string{e.approved}, Username: username, Password: password,
		TOTP: &config, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	e.deps = cli.Dependencies{
		OpenStore:   func(vault.Options) (vault.Store, error) { return store, nil },
		OpenBrowser: cli.OpenBrowser,
		Queue:       &totp.Queue{CacheDir: e.queueDir},
	}
	return e
}

// outcome is what acred answered, by either interface.
type outcome struct {
	raw       string
	Alias     string   `json:"alias"`
	Target    string   `json:"target"`
	Origin    string   `json:"origin"`
	Frame     string   `json:"frame"`
	Filled    []string `json:"filled"`
	Submitted bool     `json:"submitted"`
	Steps     int      `json:"steps"`
	Ended     string   `json:"ended"`
	Error     *struct {
		Code    string `json:"code"`
		Details struct {
			Candidates []map[string]string `json:"candidates"`
		} `json:"details"`
	} `json:"error"`
}

func (o outcome) code() string {
	if o.Error == nil {
		return ""
	}
	return o.Error.Code
}

func decode(raw string) (outcome, error) {
	o := outcome{raw: raw}
	if err := json.Unmarshal([]byte(raw), &o); err != nil {
		return o, fmt.Errorf("acred answered %q: %w", raw, err)
	}
	return o, nil
}

// runCLI runs one acred command. It is safe to call from any goroutine.
func (e *env) runCLI(ctx context.Context, args ...string) (outcome, error) {
	var out, errOut bytes.Buffer
	cli.RunWithDeps(ctx, append([]string{"acred", "--json"}, args...), cli.BuildInfo{Version: "test"}, e.deps, &out, &errOut)
	if errOut.Len() != 0 {
		return outcome{}, fmt.Errorf("acred %v: stderr %q", args, errOut.String())
	}
	return decode(out.String())
}

// cli runs one acred command, which must answer want: an error code, or empty
// for success.
func (e *env) cli(t *testing.T, want string, args ...string) outcome {
	t.Helper()
	o, err := e.runCLI(t.Context(), args...)
	return e.check(t, want, strings.Join(args, " "), o, err)
}

func (e *env) check(t *testing.T, want, call string, o outcome, err error) outcome {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	e.noSecrets(t, o.raw)
	if o.code() != want {
		t.Fatalf("%s: answered %s, want error %q", call, o.raw, want)
	}
	return o
}

// acredMCP is a client of `acred mcp`, run in process.
type acredMCP struct {
	env     *env
	session *mcp.ClientSession
}

func (e *env) mcp(t *testing.T, flags ...string) acredMCP {
	t.Helper()
	clientSide, serverSide := mcp.NewInMemoryTransports()
	deps := e.deps
	deps.MCPTransport = serverSide
	ctx, stop := context.WithCancel(context.Background())
	var out, errOut bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- cli.RunWithDeps(ctx, append([]string{"acred", "mcp"}, flags...), cli.BuildInfo{Version: "test"}, deps, &out, &errOut)
	}()
	t.Cleanup(func() {
		stop()
		select {
		case code := <-done:
			if code != cli.ExitOK || errOut.Len() != 0 {
				t.Errorf("acred mcp: exit=%d stderr=%q", code, errOut.String())
			}
		case <-time.After(10 * time.Second):
			t.Error("acred mcp did not exit")
		}
	})
	client := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return acredMCP{env: e, session: session}
}

// run calls one acred tool. It is safe to call from any goroutine.
func (a acredMCP) run(ctx context.Context, tool string, args map[string]any) (outcome, error) {
	res, err := a.session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return outcome{}, fmt.Errorf("%s: %w", tool, err)
	}
	if len(res.Content) != 1 {
		return outcome{}, fmt.Errorf("%s: %d content blocks", tool, len(res.Content))
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		return outcome{}, fmt.Errorf("%s: content is not text", tool)
	}
	return decode(text.Text)
}

func (a acredMCP) call(t *testing.T, want, tool string, args map[string]any) outcome {
	t.Helper()
	o, err := a.run(t.Context(), tool, args)
	return a.env.check(t, want, tool, o, err)
}

// workspace is a directory standing for one Git worktree. Its browser uses
// .acred/profile under it.
func workspace(t *testing.T) string {
	t.Helper()
	// Not t.TempDir: Chrome's children may still be writing when it is removed.
	dir, err := os.MkdirTemp("", "acred-ws-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

type toolKind string

const (
	devTools   toolKind = "chrome-devtools-mcp"
	playwright toolKind = "playwright-mcp"
)

// browserTool is Chrome DevTools MCP or Playwright MCP driving a headless
// Chrome of its own, as an agent would run it.
type browserTool struct {
	kind    toolKind
	session *mcp.ClientSession
	stop    func() // exits the tool and its browser; safe to repeat
}

// startTool starts a tool in dir. Its browser launches on the first call that needs one.
func startTool(t *testing.T, kind toolKind, dir string) *browserTool {
	t.Helper()
	chrome := chrometest.Binary(t)
	// Both get a relative profile directory, which they resolve against dir.
	var args []string
	switch kind {
	case devTools:
		args = []string{
			filepath.Join(toolsDir, "chrome-devtools-mcp/out/Default/gen/src/bin/chrome-devtools-mcp.js"),
			"--headless", "--userDataDir=.acred/profile", "--executablePath=" + chrome,
			"--chromeArg=--remote-debugging-port=0", "--chromeArg=--use-mock-keychain",
			// Puppeteer adds its own --disable-features to this one.
			"--chromeArg=" + chrometest.NoSignCopy,
			"--no-usage-statistics", "--no-performance-crux",
			"--experimentalInteropTools", // get_tab_id
			"--no-page-id-routing",       // act on the selected tab, as Playwright MCP does
		}
		if runtime.GOOS == "linux" {
			args = append(args, "--chromeArg=--no-sandbox")
		}
	case playwright:
		// Playwright MCP has no flag for a browser argument. Its browser still
		// makes a code signature copy: Playwright passes a --disable-features
		// of its own, which chrometest.NoSignCopy would replace, and that list
		// changes with its version.
		chromeArgs := []string{"--remote-debugging-port=0", "--use-mock-keychain"}
		config, err := json.Marshal(map[string]any{"browser": map[string]any{"launchOptions": map[string]any{"args": chromeArgs}}})
		if err != nil {
			t.Fatal(err)
		}
		configFile := filepath.Join(t.TempDir(), "playwright.json")
		if err := os.WriteFile(configFile, config, 0o600); err != nil {
			t.Fatal(err)
		}
		args = []string{
			filepath.Join(toolsDir, "@playwright/mcp/cli.js"),
			"--headless", "--user-data-dir=.acred/profile", "--executable-path=" + chrome,
			"--config=" + configFile, "--output-dir=" + t.TempDir(),
		}
		if runtime.GOOS == "linux" {
			args = append(args, "--no-sandbox")
		}
	}
	if _, err := os.Stat(args[0]); err != nil {
		t.Fatalf("%s is not installed; run task test:browser: %v", kind, err)
	}
	cmd := exec.Command("bun", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CHROME_DEVTOOLS_MCP_NO_UPDATE_CHECKS=1")
	return launchTool(t, kind, cmd)
}

// launchTool connects to the browser tool that cmd runs.
func launchTool(t *testing.T, kind toolKind, cmd *exec.Cmd) *browserTool {
	t.Helper()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	client := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil)
	ctx, cancel := context.WithTimeout(t.Context(), toolTimeout)
	defer cancel()
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("start %s: %v\n%s", kind, err, stderr.String())
	}
	b := &browserTool{kind: kind, session: session}
	b.stop = sync.OnceFunc(func() {
		started := descendants(t, cmd.Process.Pid)
		_ = session.Close()
		awaitExit(t, started)
		if t.Failed() {
			t.Logf("%s stderr:\n%s", kind, stderr.String())
		}
	})
	t.Cleanup(b.stop)
	return b
}

// descendants returns the processes pid has started, and theirs.
func descendants(t *testing.T, pid int) []int {
	t.Helper()
	out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=").Output()
	if err != nil {
		t.Errorf("list processes: %v", err)
		return nil
	}
	children := map[int][]int{}
	for line := range strings.Lines(string(out)) {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		child, _ := strconv.Atoi(fields[0])
		parent, _ := strconv.Atoi(fields[1])
		children[parent] = append(children[parent], child)
	}
	found := children[pid]
	for i := 0; i < len(found); i++ {
		found = append(found, children[found[i]]...)
	}
	return found
}

// awaitExit waits for processes to exit, and kills and reports any that stay.
func awaitExit(t *testing.T, pids []int) {
	t.Helper()
	if len(pids) == 0 {
		return
	}
	list := make([]string, len(pids))
	for i, pid := range pids {
		list[i] = strconv.Itoa(pid)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		// ps prints a line per process still there; a zombie has already exited.
		out, _ := exec.Command("ps", "-o", "pid=,stat=,command=", "-p", strings.Join(list, ",")).Output()
		var left []int
		var commands []string
		for line := range strings.Lines(string(out)) {
			// Chrome wakes its installation's updater, which is not the browser's to stop.
			if fields := strings.Fields(line); len(fields) > 2 && !strings.HasPrefix(fields[1], "Z") && !strings.Contains(line, "GoogleUpdater") {
				pid, _ := strconv.Atoi(fields[0])
				left = append(left, pid)
				commands = append(commands, line)
			}
		}
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			for _, pid := range left {
				if p, err := os.FindProcess(pid); err == nil {
					_ = p.Kill()
				}
			}
			t.Errorf("processes outlived their browser tool:\n%s", strings.Join(commands, ""))
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// call runs one tool of the browser tool and returns its text.
func (b *browserTool) call(t *testing.T, tool string, args map[string]any) string {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	ctx, cancel := context.WithTimeout(t.Context(), toolTimeout)
	defer cancel()
	res, err := b.session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s %s: %v", b.kind, tool, err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	if res.IsError {
		t.Fatalf("%s %s %v: %s", b.kind, tool, args, text.String())
	}
	return text.String()
}

// open loads url in the current tab.
func (b *browserTool) open(t *testing.T, url string) {
	t.Helper()
	if b.kind == playwright {
		b.call(t, "browser_navigate", map[string]any{"url": url})
		return
	}
	b.call(t, "navigate_page", map[string]any{"type": "url", "url": url})
}

// snapshot returns the tool's accessibility snapshot of the current tab.
func (b *browserTool) snapshot(t *testing.T) string {
	t.Helper()
	if b.kind == playwright {
		return b.call(t, "browser_snapshot", nil)
	}
	return b.call(t, "take_snapshot", nil)
}

// eval runs a function in the current tab and returns the tool's report of its result.
func (b *browserTool) eval(t *testing.T, function string) string {
	t.Helper()
	if b.kind == playwright {
		return b.call(t, "browser_evaluate", map[string]any{"function": function})
	}
	return b.call(t, "evaluate_script", map[string]any{"function": function})
}

// emptyInputs requires the current tab to have n inputs, all empty.
func (b *browserTool) emptyInputs(t *testing.T, n int) {
	t.Helper()
	got := b.eval(t, `() => {
		const values = [...document.querySelectorAll("input")].map((el) => el.value);
		return values.every((v) => v === "") ? "empty-inputs:" + values.length + ";" : "filled-inputs";
	}`)
	if !strings.Contains(got, fmt.Sprintf("empty-inputs:%d;", n)) {
		t.Fatalf("inputs are not %d empty ones: %s", n, got)
	}
}

// await takes snapshots until one shows want. None may hold a secret.
func (b *browserTool) await(t *testing.T, e *env, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		snapshot := b.snapshot(t)
		e.noSecrets(t, snapshot)
		if strings.Contains(snapshot, want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %q in the %s snapshot:\n%s", want, b.kind, snapshot)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
