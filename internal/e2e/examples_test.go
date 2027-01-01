//go:build browser

// These tests run each example as its README says, with acred compiled here:
// the shell blocks, the pages to open, and the console blocks with their output.
// The browser is made headless, and account add, which needs a terminal, is
// stood in for by save_account.
package e2e_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.yaml.in/yaml/v4"

	"github.com/brettinternet/acred/internal/cdp"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/e2e"
	"github.com/brettinternet/acred/internal/vault"
)

const waitDelay = 10 * time.Second

var (
	targetID = regexp.MustCompile(`[0-9A-F]{32}`)
	// The sample target ID and ports that the READMEs show.
	readmeSite, readmeLookalike = "8765", "8766"
)

// run is one example being followed in a copy of its directory.
type run struct {
	t    *testing.T
	name string
	dir  string
	env  []string // of the shell its README sets up
	// home stands for the person's: what acred must neither read nor write.
	home   string
	chrome chrometest.Chrome
	tab    string

	readme          string // with the ports of this run
	site, lookalike string
	account         map[string]string // username, password, TOTP secret
	stopSite        func()
}

func TestExamples(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "acred")
	if out, err := exec.Command("go", "build", "-o", bin, "github.com/brettinternet/acred/cmd/acred").CombinedOutput(); err != nil {
		t.Fatalf("build acred: %v\n%s", err, out)
	}
	shims := browserShim(t)

	entries, err := os.ReadDir(examplesDir)
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		ran++
		t.Run(entry.Name(), func(t *testing.T) {
			r := newRun(t, entry.Name(), shims+string(os.PathListSeparator)+filepath.Dir(bin))
			before := tree(t, r.home)
			r.follow()
			switch {
			case entry.Name() == "ci":
				r.workflow()
			case entry.Name() == "agent-save":
				r.agentSave()
			case strings.HasPrefix(entry.Name(), "agent-"):
				r.agent()
			}
			if after := tree(t, r.home); !maps.Equal(before, after) {
				t.Errorf("the person's home changed:\nbefore %v\nafter  %v", before, after)
			}
			r.ignoredByGit()
		})
	}
	if ran == 0 {
		t.Fatal("no examples")
	}
}

// browserShim is a directory with a google-chrome that runs the tests' browser
// headless, with a home of its own. Like chrometest's own, that browser does
// not outlive the test program.
func browserShim(t *testing.T) string {
	t.Helper()
	// The feature is off for the reason in chrometest's headless.
	flags := "--headless=new --use-mock-keychain --disable-features=MacAppCodeSignClone"
	if runtime.GOOS == "linux" {
		flags += " --no-sandbox"
	}
	dir := t.TempDir()
	home, err := os.MkdirTemp("", "acred-browser-home-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	script := fmt.Sprintf("#!/bin/sh\n%s\nHOME=%s exec %s %s \"$@\"\n",
		chrometest.Watch(), vault.ShellQuote(home), vault.ShellQuote(chrometest.Binary(t)), flags)
	if err := os.WriteFile(filepath.Join(dir, "google-chrome"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// tree is what is under dir: each path with its mode and content.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		found[path] = info.Mode().String()
		if d.Type().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			found[path] += " " + string(data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
}

// newRun copies an example as a clone has it, and gives the person a home with
// a configuration that acred cannot read and a store that is theirs.
func newRun(t *testing.T, name, path string) *run {
	t.Helper()
	dir := workspace(t)
	source := filepath.Join(examplesDir, name)
	err := filepath.WalkDir(source, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, file)
		if err != nil {
			return err
		}
		if d.IsDir() {
			// What a run by hand left behind is not part of the example.
			if d.Name() == ".acred" || d.Name() == "accounts" || d.Name() == ".playwright-mcp" {
				return fs.SkipDir
			}
			return os.MkdirAll(filepath.Join(dir, rel), 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		// Group-writable, as a clone under umask 002 is.
		mode := info.Mode().Perm() | 0o020
		if err := os.WriteFile(filepath.Join(dir, rel), data, mode); err != nil {
			return err
		}
		return os.Chmod(filepath.Join(dir, rel), mode)
	})
	if err != nil {
		t.Fatal(err)
	}

	home := t.TempDir()
	for file, content := range map[string]string{
		".config/acred/config.yaml":       "not: [a configuration", // reading it fails
		".local/share/acred/vault/theirs": "not an account",
	} {
		file = filepath.Join(home, file)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return &run{
		t: t, name: name, dir: dir, home: home,
		env:    []string{"HOME=" + home, "PATH=" + path + string(os.PathListSeparator) + os.Getenv("PATH")},
		readme: readFile(t, examplesDir, name, "README.md"),
	}
}

// follow does what the README says, in its order.
func (r *run) follow() {
	t := r.t
	t.Helper()
	// Stray settings, which the setup must drop.
	stray := []string{"ACRED_STORE=keychain", "ACRED_STORE_PATH=/nowhere", "ACRED_CDP_ENDPOINT=http://127.0.0.1:1"}
	setup := blocks(r.readme, "sh")[0]
	cmd := exec.Command("sh", "-euc", setup+"\nenv")
	cmd.Dir, cmd.Env = r.dir, append(slices.Clone(r.env), stray...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("setup: %v\n%s", err, setup)
	}
	r.env = strings.Split(strings.TrimSpace(string(out)), "\n")

	r.startSite()

	step := regexp.MustCompile("(?ms)^```(\\w+)\n(.*?)^```$|^Open <([^>]+)>$")
	var macOS, linux string
	for _, m := range step.FindAllStringSubmatch(r.readme, -1) {
		switch language, block, page := m[1], strings.TrimSpace(m[2]), m[3]; {
		case page != "":
			r.navigate(page)
		case language == "sh" && strings.HasPrefix(block, "google-chrome "):
			linux = strings.TrimPrefix(strings.TrimSuffix(block, " &"), "google-chrome ")
			r.startBrowser(strings.TrimSuffix(block, " &"))
		case language == "sh" && strings.HasPrefix(block, "open -na "):
			_, macOS, _ = strings.Cut(block, " --args ")
		case language == "console" && !strings.HasPrefix(block, "$ acred example-site\n"):
			r.console(block)
		}
	}
	if macOS != linux {
		t.Errorf("the macOS and Linux browsers differ:\n%s\n%s", macOS, linux)
	}
}

// startSite runs acred example-site on free ports, requires what the README
// shows, and puts its ports in the README.
func (r *run) startSite() {
	t := r.t
	t.Helper()
	sitePort, lookalikePort := freePort(t), freePort(t)
	r.readme = strings.NewReplacer(readmeSite, sitePort, readmeLookalike, lookalikePort).Replace(r.readme)
	r.site, r.lookalike = "http://localhost:"+sitePort, "http://127.0.0.1:"+lookalikePort

	var want string
	for _, block := range blocks(r.readme, "console") {
		if rest, ok := strings.CutPrefix(block, "$ acred example-site\n"); ok {
			want = rest
		}
	}
	if want == "" { // it saves the account without the site
		r.account = map[string]string{"username": e2e.FakeUsername, "password": e2e.FakePassword, "TOTP secret": e2e.FakeSeed}
		r.stopSite = func() {}
		return
	}
	cmd := exec.Command("sh", "-c", "exec acred example-site --port "+sitePort+" --lookalike-port "+lookalikePort)
	cmd.Dir, cmd.Env = r.dir, r.env
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r.stopSite = func() {
		if cmd.ProcessState != nil {
			return
		}
		_ = cmd.Process.Signal(os.Interrupt)
		if err := cmd.Wait(); err != nil {
			t.Errorf("acred example-site: %v", err)
		}
	}
	t.Cleanup(r.stopSite)

	var got strings.Builder
	lines := bufio.NewScanner(stdout)
	for range strings.Count(want, "\n") {
		if !lines.Scan() {
			break
		}
		got.WriteString(lines.Text() + "\n")
	}
	if got.String() != want {
		t.Fatalf("acred example-site printed\n%s\nwant\n%s", got.String(), want)
	}
	r.account = map[string]string{}
	for line := range strings.Lines(got.String()) {
		for _, name := range []string{"username", "password", "TOTP secret"} {
			if value, ok := strings.CutPrefix(line, name+" "); ok {
				r.account[name] = strings.TrimSpace(value)
			}
		}
	}
}

// startBrowser runs the README's browser command and waits for its tab.
func (r *run) startBrowser(command string) {
	t := r.t
	t.Helper()
	cmd := exec.Command("sh", "-c", "exec "+command)
	cmd.Dir, cmd.Env = r.dir, r.env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.WaitDelay = waitDelay
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		timer := time.AfterFunc(5*time.Second, func() { _ = cmd.Process.Kill() })
		_ = cmd.Wait()
		timer.Stop()
		if t.Failed() {
			t.Logf("browser stderr:\n%s", stderr.String())
		}
	})
	address := command[strings.LastIndex(command, " ")+1:]
	profile := filepath.Join(r.dir, ".acred", "profile")
	eventually(t, "the browser", func() bool {
		client, err := cdp.Connect(t.Context(), cdp.Profile{Dir: profile})
		if err != nil {
			return false
		}
		t.Cleanup(func() { _ = client.Close() })
		data, err := os.ReadFile(filepath.Join(profile, "DevToolsActivePort"))
		if err != nil {
			return false
		}
		port, _, _ := strings.Cut(string(data), "\n")
		r.chrome = chrometest.Chrome{Client: client, Dir: profile, HTTP: "http://127.0.0.1:" + port}
		return true
	})
	eventually(t, "the tab", func() bool {
		res, err := http.Get(r.chrome.HTTP + "/json/list")
		if err != nil {
			return false
		}
		defer res.Body.Close()
		var targets []struct{ ID, Type, URL string }
		if json.NewDecoder(res.Body).Decode(&targets) != nil {
			return false
		}
		for _, target := range targets {
			if target.Type == "page" && target.URL == address {
				r.tab = target.ID
				return true
			}
		}
		return false
	})
	r.arrived(address)
}

// loaded waits for the tab's page.
func (r *run) loaded() {
	r.t.Helper()
	eventually(r.t, "the page to load", func() bool {
		return r.chrome.Eval(r.t, r.tab, `function () { return document.readyState }`) == `"complete"`
	})
}

// arrived waits for the tab to show address, loaded.
func (r *run) arrived(address string) {
	r.t.Helper()
	eventually(r.t, address, func() bool {
		return r.chrome.Eval(r.t, r.tab, `function () { return location.href }`) == strconv.Quote(address)
	})
	r.loaded()
}

// navigate is the person typing an address into the tab.
func (r *run) navigate(address string) {
	r.t.Helper()
	r.chrome.Command(r.t, r.tab, "Page.navigate", map[string]any{"url": address})
	r.arrived(address)
}

// console runs the commands of a console block and requires their output.
func (r *run) console(block string) {
	t := r.t
	t.Helper()
	for _, step := range strings.Split(strings.TrimPrefix(block, "$ "), "\n$ ") {
		command, want, _ := strings.Cut(step, "\n")
		want = strings.TrimSpace(want)
		if args, ok := strings.CutPrefix(command, "acred account add "); ok {
			r.accountAdd(args, want)
			continue
		}
		cmd := exec.Command("sh", "-c", command)
		cmd.Dir, cmd.Env = r.dir, r.env
		out, _ := cmd.CombinedOutput() // a refusal is shown as it prints
		got := strings.TrimSpace(string(out))
		if targetID.ReplaceAllString(got, "ID") != targetID.ReplaceAllString(want, "ID") {
			t.Fatalf("$ %s\nprinted\n%s\nwant\n%s", command, got, want)
		}
		if r.tab != "" {
			r.loaded()
		}
	}
}

// accountAdd saves what account add would, from the same command line, the
// username the README shows typed, and the site's password and TOTP secret.
func (r *run) accountAdd(args, want string) {
	t := r.t
	t.Helper()
	// The command line itself, which gets as far as wanting a terminal.
	add := exec.Command("sh", "-c", "acred account add "+args)
	add.Dir, add.Env = r.dir, r.env
	if out, _ := add.CombinedOutput(); !strings.Contains(string(out), "account add needs a terminal") {
		t.Fatalf("$ acred account add %s\n%s", args, out)
	}
	cmd := exec.Command("sh", "-c", `printf '%s\0' `+args)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	words := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	name, flags := words[0], map[string]string{}
	generate := slices.Contains(words, "--generate-password")
	words = slices.DeleteFunc(words[1:], func(w string) bool { return w == "--generate-password" })
	for i := 0; i+1 < len(words); i += 2 {
		flags[words[i]] = words[i+1]
	}
	site := flags["--site"]
	if !strings.Contains(site, "://") {
		site = "http://" + site
	}

	var saved struct {
		Alias   string   `json:"alias"`
		Origins []string `json:"origins"`
		Fields  []string `json:"fields"`
	}
	if flags["--password-command"] != "" {
		// save_account takes no commands, by design.
		config := struct {
			CacheDir string `yaml:"cache-dir"`
			Store    struct {
				Path    string `yaml:"path"`
				KeyFile string `yaml:"key-file"`
			} `yaml:"store"`
		}{}
		if err := yaml.Unmarshal([]byte(readFile(t, r.dir, "acred.yaml")), &config); err != nil {
			t.Fatal(err)
		}
		store, err := vault.Open(vault.Options{
			Name: vault.StoreFile,
			Path: filepath.Join(r.dir, config.Store.Path), KeyFile: filepath.Join(r.dir, config.Store.KeyFile),
			CacheDir: filepath.Join(r.dir, config.CacheDir),
		})
		if err != nil {
			t.Fatal(err)
		}
		account := vault.Account{
			Alias: name, Origins: []string{site}, CreatedVia: vault.CreatedViaCLI,
			UsernameCommand: flags["--username-command"], PasswordCommand: flags["--password-command"],
			TOTPCommand: flags["--totp-command"],
		}
		if err := (&vault.Service{Store: store}).Save(t.Context(), account, false); err != nil {
			t.Fatal(err)
		}
		saved.Alias, saved.Origins, saved.Fields = name, account.Origins, []string{"username", "password", "totp"}
	} else {
		_, username, ok := strings.Cut(want, "Username (empty to skip): ")
		username, _, _ = strings.Cut(username, "\n")
		if !ok || username == "" {
			t.Fatalf("no typed username in:\n%s", want)
		}
		input := map[string]any{"alias": name, "origins": []string{site}, "username": username}
		if generate {
			input["generate_password"] = true
		} else {
			if username != r.account["username"] {
				t.Fatalf("the README types %q, and the site's username is %q", username, r.account["username"])
			}
			input["password"], input["totp"] = r.account["password"], r.account["TOTP secret"]
		}
		server := r.acred(mcpServer{Command: "acred", Args: []string{"mcp", "--allow-save", "*"}}, r.env)
		answer := toolText(t, server, "save_account", input)
		if err := json.Unmarshal([]byte(answer), &saved); err != nil || saved.Alias != name {
			t.Fatalf("save_account = %s", answer)
		}
	}
	line := fmt.Sprintf("Saved account %q for %s with %s",
		saved.Alias, strings.Join(saved.Origins, ", "), strings.Join(saved.Fields, ", "))
	if !strings.HasSuffix(want, line) {
		t.Fatalf("account add prints %q, and the README shows\n%s", line, want)
	}
}

// acred connects to the acred server of a configuration, with env and its own.
func (r *run) acred(server mcpServer, env []string) *mcp.ClientSession {
	t := r.t
	t.Helper()
	cmd := exec.Command(r.find(server.Command), server.Args...)
	cmd.Dir, cmd.Env = r.dir, slices.Clone(env)
	for name, value := range server.Env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	cmd.WaitDelay = waitDelay
	ctx, cancel := context.WithTimeout(t.Context(), toolTimeout)
	defer cancel()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil).
		Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("start acred mcp: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// find is where the shell of the run finds name.
func (r *run) find(name string) string {
	cmd := exec.Command("sh", "-c", "command -v "+name)
	cmd.Env = r.env
	out, err := cmd.Output()
	if err != nil {
		r.t.Fatalf("no %s: %v", name, err)
	}
	return strings.TrimSpace(string(out))
}

func toolText(t *testing.T, session *mcp.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), toolTimeout)
	defer cancel()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	return text.String()
}

// servers starts the two servers of the example's .mcp.json: the browser tool,
// pinned and headless, and acred, with no more of the shell than its
// configuration needs, and where the setup puts the record of activity.
func (r *run) servers() (*browserTool, *mcp.ClientSession) {
	t := r.t
	t.Helper()
	configured := mcpServers(t, filepath.Join(r.dir, ".mcp.json"))
	var browser *browserTool
	for name, server := range configured {
		if name == "acred" {
			continue
		}
		// bunx <package>@latest <args>, run from the pinned copy instead.
		pkg, script, kind := "", "", toolKind("")
		switch name {
		case "chrome-devtools":
			pkg, script, kind = "chrome-devtools-mcp@latest", "chrome-devtools-mcp/out/Default/gen/src/bin/chrome-devtools-mcp.js", devTools
		case "playwright":
			pkg, script, kind = "@playwright/mcp@latest", "@playwright/mcp/cli.js", playwright
		}
		if server.Command != "bunx" || len(server.Args) == 0 || server.Args[0] != pkg {
			t.Fatalf("unknown server %s: %v", name, server)
		}
		args := append([]string{filepath.Join(toolsDir, script)}, server.Args[1:]...)
		if kind == devTools {
			args = append(args, "--headless", "--executablePath="+chrometest.Binary(t), "--chromeArg=--use-mock-keychain",
				"--no-usage-statistics", "--no-performance-crux",
				"--no-page-id-routing") // act on the selected tab
			if runtime.GOOS == "linux" {
				args = append(args, "--chromeArg=--no-sandbox")
			}
		} else {
			args = append(args, "--headless", "--executable-path="+chrometest.Binary(t))
			if runtime.GOOS == "linux" {
				args = append(args, "--no-sandbox")
			}
		}
		cmd := exec.Command("bun", args...)
		toolHome := workspace(t)
		cmd.Dir, cmd.Env = r.dir, append(slices.Clone(r.env), "HOME="+toolHome)
		for name, value := range server.Env {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
		// Before the tool starts, so that it has exited.
		t.Cleanup(func() {
			for file := range tree(t, toolHome) {
				if strings.Contains(file, "-mcp") {
					t.Errorf("the tool wrote to the home: %s", file)
				}
			}
		})
		browser = launchTool(t, kind, cmd)
	}
	if browser == nil || len(configured) != 2 {
		t.Fatalf("servers = %v", configured)
	}
	minimal := slices.DeleteFunc(slices.Clone(r.env), func(v string) bool {
		return !strings.HasPrefix(v, "HOME=") && !strings.HasPrefix(v, "PATH=") && !strings.HasPrefix(v, "XDG_STATE_HOME=")
	})
	return browser, r.acred(configured["acred"], minimal)
}

// answers requires what a tool answered to be the README's next such block.
func (r *run) answers(shown *[]string, got string) {
	t := r.t
	t.Helper()
	if len(*shown) == 0 {
		t.Fatalf("the README shows no answer for %s", got)
	}
	want := (*shown)[0]
	*shown = (*shown)[1:]
	normal := func(s string) map[string]any { return decodeJSON(t, targetID.ReplaceAllString(s, "ID")) }
	if !reflect.DeepEqual(normal(got), normal(want)) {
		t.Fatalf("answered %s, and the README shows\n%s", got, want)
	}
}

// await takes snapshots until one shows want. None may hold a secret of the
// account.
func (r *run) await(browser *browserTool, want string) {
	t := r.t
	t.Helper()
	eventually(t, want+" in a snapshot", func() bool {
		snapshot := browser.snapshot(t)
		for _, secret := range []string{r.account["password"], r.account["TOTP secret"]} {
			if strings.Contains(snapshot, secret) {
				t.Fatalf("a snapshot holds a secret:\n%s", snapshot)
			}
		}
		return strings.Contains(snapshot, want)
	})
}

// agent does what the prompt of an agent example asks.
func (r *run) agent() {
	t := r.t
	t.Helper()
	browser, acred := r.servers()
	shown := blocks(r.readme, "json")
	browser.open(t, r.site+"/login")
	r.await(browser, "Sign in")
	if listed := toolText(t, acred, "list_accounts", map[string]any{}); !strings.Contains(listed, `"alias":"example"`) {
		t.Fatalf("list_accounts = %s", listed)
	}
	r.answers(&shown, toolText(t, acred, "fill", map[string]any{}))
	r.await(browser, "Welcome")
	browser.open(t, r.lookalike+"/login")
	r.await(browser, "Sign in")
	r.answers(&shown, toolText(t, acred, "fill", map[string]any{}))
	browser.emptyInputs(t, 3)
	if len(shown) != 0 {
		t.Fatalf("the README shows answers that nothing gave: %v", shown)
	}
}

// agentSave does what the prompt of agent-save asks.
func (r *run) agentSave() {
	t := r.t
	t.Helper()
	browser, acred := r.servers()
	shown := blocks(r.readme, "json")
	const email, chosen = "agent@example.com", "made up by the agent" // gitleaks:allow (fake)

	// The agent types these into the form with its browser tool.
	res, err := http.PostForm(r.site+"/register", url.Values{"username": {email}, "password": {chosen}, "confirm": {chosen}})
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(page), "Account created") {
		t.Fatalf("register: %s", page)
	}
	r.answers(&shown, toolText(t, acred, "save_account", map[string]any{
		"alias": "agent-user", "origins": []string{r.site}, "username": email, "password": chosen,
	}))
	browser.open(t, r.site+"/login")
	browser.snapshot(t)
	r.answers(&shown, toolText(t, acred, "fill", map[string]any{}))
	if got := browser.snapshot(t); !strings.Contains(got, "Signed in as "+email) {
		t.Fatalf("not signed in:\n%s", got)
	}
	r.answers(&shown, toolText(t, acred, "save_account", map[string]any{
		"alias": "other", "origins": []string{"https://example.com"}, "username": email, "password": chosen,
	}))
	if listed := toolText(t, acred, "list_accounts", map[string]any{}); strings.Contains(listed, "example.com\"") {
		t.Fatalf("list_accounts = %s", listed)
	}
	if len(shown) != 0 {
		t.Fatalf("the README shows answers that nothing gave: %v", shown)
	}
}

// workflow runs the run steps of the CI example's workflow in what its README
// says to copy, and requires the output it shows.
func (r *run) workflow() {
	t := r.t
	t.Helper()
	r.stopSite() // the workflow starts its own on the same ports
	key := readFile(t, r.dir, ".acred", "key")
	checkout := workspace(t)
	for _, name := range []string{"acred.yaml", "accounts"} {
		// Git keeps only whether a file is executable.
		command := exec.Command("sh", "-c", "cp -R \"$1\" \"$2\" && chmod -R go+rX \"$2\"", "sh",
			filepath.Join(r.dir, name), filepath.Join(checkout, name))
		if out, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	var workflow struct {
		Jobs map[string]struct {
			Env   map[string]string
			Steps []struct {
				Name, Uses, Run string
				Env             map[string]string
			}
		}
	}
	if err := yaml.Unmarshal([]byte(readFile(t, r.dir, "sign-in.yaml")), &workflow); err != nil {
		t.Fatal(err)
	}
	job := workflow.Jobs["sign-in"]
	path := filepath.Dir(r.find("google-chrome")) + string(os.PathListSeparator) + filepath.Dir(r.find("acred"))
	runner := []string{"HOME=" + workspace(t), "PATH=" + path + string(os.PathListSeparator) + os.Getenv("PATH")}
	for name, value := range job.Env {
		runner = append(runner, name+"="+value)
	}
	ports := strings.NewReplacer(readmeSite, r.site[strings.LastIndex(r.site, ":")+1:],
		"acred example-site", "acred example-site --port "+r.site[strings.LastIndex(r.site, ":")+1:]+
			" --lookalike-port "+r.lookalike[strings.LastIndex(r.lookalike, ":")+1:])
	var last []byte
	for _, step := range job.Steps {
		if step.Uses != "" {
			continue
		}
		cmd := exec.Command("bash", "-e", "-c", ports.Replace(step.Run))
		cmd.Dir, cmd.Env = checkout, slices.Clone(runner)
		for name, value := range step.Env {
			if value != "${{ secrets.ACRED_KEY }}" {
				t.Fatalf("step %s: unknown value %s", step.Name, value)
			}
			cmd.Env = append(cmd.Env, name+"="+strings.TrimSpace(key))
		}
		// What a step leaves running stays until the job ends.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		cmd.WaitDelay = waitDelay
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
		if err := cmd.Wait(); err != nil {
			t.Fatalf("step %s: %v\n%s", step.Name, err, out.String())
		}
		last = out.Bytes()
	}
	want := blocks(r.readme, "text")[0]
	if targetID.ReplaceAllString(string(last), "ID") != targetID.ReplaceAllString(want, "ID") {
		t.Fatalf("the last step printed\n%s\nand the README shows\n%s", last, want)
	}
}

// ignoredByGit requires Git to ignore the key, store, and profile the run made.
func (r *run) ignoredByGit() {
	t := r.t
	t.Helper()
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = r.dir
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + r.home, "GIT_CONFIG_NOSYSTEM=1"}
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return string(out)
	}
	run("init", "-q")
	for file := range strings.Lines(run("ls-files", "--others", "--exclude-standard")) {
		for _, made := range []string{".acred/", "accounts/", ".playwright-mcp/"} {
			if strings.HasPrefix(file, made) {
				t.Errorf("Git does not ignore %s", file)
			}
		}
	}
}
