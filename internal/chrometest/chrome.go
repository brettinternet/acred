// Package chrometest runs headless Chrome or Chromium with a temporary profile for tests.
package chrometest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/brettinternet/acred/internal/cdp"
)

// Chrome is a running headless Chrome.
type Chrome struct {
	Client *cdp.Client
	Dir    string // its profile directory
	HTTP   string // the debugging port's HTTP endpoint
}

// NoSignCopy is the argument that keeps a browser from making a code signature
// copy. On macOS a browser hard-links its program into a temporary copy of its
// app, and one started meanwhile may be killed as it starts, or look for its
// framework there and abort. A test browser is never updated under itself, which
// is what the copy is for. Chromium heeds only the last --disable-features.
const NoSignCopy = "--disable-features=MacAppCodeSignClone"

// Values returns the value of every input, including those in shadow roots.
const Values = `function () {
	const all = (root) => [...root.querySelectorAll("*")].flatMap((el) =>
		[...(el.tagName === "INPUT" && el.type !== "submit" ? [el.value] : []), ...(el.shadowRoot ? all(el.shadowRoot) : [])]);
	return all(document);
}`

// Find returns CHROME_PATH, or the path of the installed Chrome, or else of
// Chromium. It is empty when there is none.
func Find() string {
	bin := os.Getenv("CHROME_PATH")
	for _, name := range []string{
		"google-chrome", "google-chrome-stable", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"chromium", "chromium-browser", "/Applications/Chromium.app/Contents/MacOS/Chromium",
	} {
		if bin != "" {
			break
		}
		bin, _ = exec.LookPath(name)
	}
	return bin
}

// Binary is Find for a test, which fails when there is no browser.
func Binary(t *testing.T) string {
	t.Helper()
	bin := Find()
	if bin == "" {
		t.Fatal("Chrome or Chromium not found: install one or set CHROME_PATH")
	}
	return bin
}

// Start runs Chrome until the test ends.
func Start(t *testing.T) Chrome {
	t.Helper()
	return start(t, nil, nil, nil)
}

// startTime is how long a browser has to open its debugging port. Twice this is
// what a start may take, so a test of it may change it.
var startTime = 15 * time.Second

// start is Start with more of a command line, and with the files to write into
// the new profile first. prepare, if not nil, is given the command before it
// starts, and returns what to do once it has. A browser that does not open its
// debugging port is ended, and another started, once.
func start(t *testing.T, more []string, files map[string][]byte, prepare func(*exec.Cmd) func()) Chrome {
	t.Helper()
	bin := Binary(t)
	chrome, err := try(t, bin, more, files, prepare)
	if err != nil {
		t.Logf("Chrome did not start, so it is started once more: %v", err)
		if chrome, err = try(t, bin, more, files, prepare); err != nil {
			t.Fatalf("Chrome did not start: %v", err)
		}
	}
	return chrome
}

// try is one attempt of start. An error has what the browser wrote, and leaves
// no browser.
func try(t *testing.T, bin string, more []string, files map[string][]byte, prepare func(*exec.Cmd) func()) (Chrome, error) {
	t.Helper()
	// Not t.TempDir: Chrome's children may still be writing when it is removed.
	dir, err := os.MkdirTemp("", "acred-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, files)
	args := append(headless(dir), "--remote-debugging-port=0")
	args = append(args, more...)
	cmd := command(bin, append(args, "about:blank")...)
	log, err := os.Create(filepath.Join(dir, "browser.log"))
	if err != nil {
		t.Fatal(err)
	}
	// Not the file itself, so that Wait also waits for the processes that copy
	// the browser's output, as the script that starts Google Chrome on Linux has.
	cmd.Stdout = struct{ io.Writer }{log}
	cmd.Stderr = cmd.Stdout
	cmd.WaitDelay = 5 * time.Second
	started := func() {}
	if prepare != nil {
		started = prepare(cmd)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	started()
	exited := wait(cmd)
	stop := func() {
		interrupt(cmd, exited)
		_ = log.Close()
		_ = os.RemoveAll(dir)
	}

	ctx, cancel := context.WithTimeout(t.Context(), startTime)
	defer cancel()
	for {
		client, err := cdp.Connect(ctx, cdp.Profile{Dir: dir})
		if err == nil {
			t.Cleanup(stop)
			t.Cleanup(func() { _ = client.Close() })
			data, err := os.ReadFile(filepath.Join(dir, "DevToolsActivePort"))
			if err != nil {
				t.Fatal(err)
			}
			port, _, _ := strings.Cut(string(data), "\n")
			return Chrome{Client: client, Dir: dir, HTTP: "http://" + net.JoinHostPort("127.0.0.1", port)}, nil
		}
		var state string
		select {
		case <-time.After(50 * time.Millisecond):
			continue
		case <-exited:
			state = "it ended"
		case <-ctx.Done():
			state = "it was still running after " + startTime.String()
			_ = cmd.Process.Kill() // one that hangs may not heed less
		}
		<-exited
		failed := fmt.Errorf("%w\n%s (%s), and wrote:\n%s", err, state, cmd.ProcessState, written(dir))
		stop()
		return Chrome{}, failed
	}
}

// written is the end of what the browser on the profile at dir wrote.
func written(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "browser.log"))
	if err != nil {
		return err.Error()
	}
	return string(data[max(0, len(data)-8<<10):])
}

// Watch is a line of a shell script that goes on to exec a browser. It starts a
// second shell, which ends that browser within a second of the end of this test
// program, however that ends, and ends with the browser.
func Watch() string {
	// $$ is the browser's process, which exec keeps. Descriptors 3 and 4 are the
	// browser's pipe, which the watcher must not hold open.
	return fmt.Sprintf("(while kill -0 $$; do kill -0 %d || kill -9 $$; sleep 1; done) >/dev/null 2>&1 3<&- 4<&- &", os.Getpid())
}

// command is the command that runs a browser with Watch.
func command(bin string, args ...string) *exec.Cmd {
	return exec.Command("/bin/sh", append([]string{"-c", Watch() + "\nexec \"$0\" \"$@\"", bin}, args...)...)
}

// headless is the command line of a browser on the profile at dir.
func headless(dir string) []string {
	args := []string{
		"--headless=new", "--user-data-dir=" + dir,
		"--no-first-run", "--no-default-browser-check", "--use-mock-keychain",
		NoSignCopy,
	}
	if runtime.GOOS == "linux" {
		args = append(args, "--no-sandbox")
	}
	return args
}

func writeFiles(t *testing.T, dir string, files map[string][]byte) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// wait waits for a browser, and returns a channel that is closed once it has
// exited.
func wait(cmd *exec.Cmd) <-chan struct{} {
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	return exited
}

// interrupt stops a browser and waits for it.
func interrupt(cmd *exec.Cmd, exited <-chan struct{}) {
	_ = cmd.Process.Signal(os.Interrupt)
	timer := time.AfterFunc(5*time.Second, func() { _ = cmd.Process.Kill() })
	<-exited
	timer.Stop()
}

// OpenTab opens address in a new tab, waits for it to load, and closes it when
// the test ends. It returns the page target ID.
func (c Chrome) OpenTab(t *testing.T, address string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, c.HTTP+"/json/new?"+url.QueryEscape(address), nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var target struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(res.Body).Decode(&target); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if res, err := http.Get(c.HTTP + "/json/close/" + target.ID); err == nil {
			res.Body.Close()
		}
	})
	deadline := time.Now().Add(10 * time.Second)
	for c.Eval(t, target.ID, `function () { return location.href !== "about:blank" && document.readyState }`) != `"complete"` {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not load", address)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return target.ID
}

// EvalMain runs an expression in the page's own world, where a chrome:// page
// has its APIs, awaits its promise, and returns its JSON.
func (c Chrome) EvalMain(t *testing.T, id, expression string) string {
	t.Helper()
	call, detach := c.attach(t, id, 5*time.Second)
	defer detach()
	return evalMain(t, call, expression)
}

// EvalMainWithAuthenticator is EvalMain, for up to 15 seconds, in a tab whose
// passkey requests go to a virtual authenticator with options and to no real
// one, so that none asks the person. The browser takes it away when any client
// lets go of the tab, so nothing else may use the tab meanwhile.
func (c Chrome) EvalMainWithAuthenticator(t *testing.T, id string, options map[string]any, expression string) string {
	t.Helper()
	call, detach := c.attach(t, id, 15*time.Second)
	defer detach()
	call("WebAuthn.enable", nil)
	call("WebAuthn.addVirtualAuthenticator", map[string]any{"options": options})
	return evalMain(t, call, expression)
}

func evalMain(t *testing.T, call caller, expression string) string {
	t.Helper()
	var evaluated struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails any
	}
	raw := call("Runtime.evaluate",
		map[string]any{"expression": expression, "awaitPromise": true, "returnByValue": true})
	if err := json.Unmarshal(raw, &evaluated); err != nil || evaluated.ExceptionDetails != nil {
		t.Fatalf("evaluate %s: %v %v", expression, err, evaluated.ExceptionDetails)
	}
	return string(evaluated.Result.Value)
}

// Command calls one CDP method of the page and returns its result.
func (c Chrome) Command(t *testing.T, id, method string, params map[string]any) json.RawMessage {
	t.Helper()
	call, detach := c.attach(t, id, 5*time.Second)
	defer detach()
	return call(method, params)
}

// caller calls one CDP method over a connection and returns its result.
type caller func(method string, params map[string]any) json.RawMessage

// attach opens a connection to the page that lasts until detach, or for limit.
func (c Chrome) attach(t *testing.T, id string, limit time.Duration) (call caller, detach func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(c.HTTP, "http")+"/devtools/page/"+id, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	conn.SetReadLimit(16 << 20) // a screenshot
	return func(method string, params map[string]any) json.RawMessage {
			t.Helper()
			err := wsjson.Write(ctx, conn, map[string]any{"id": 1, "method": method, "params": params})
			var reply struct {
				ID     int
				Method string // of an event, which has no ID
				Error  any
				Result json.RawMessage
			}
			// A page that the command closes says so in place of a reply.
			for err == nil && reply.ID == 0 && reply.Method != "Inspector.detached" {
				err = wsjson.Read(ctx, conn, &reply)
			}
			if err != nil || reply.Error != nil {
				t.Fatalf("%s: %v %v", method, err, reply.Error)
			}
			return reply.Result
		}, func() {
			_ = conn.CloseNow()
			cancel()
		}
}

// Eval runs function in the tab and returns its JSON, or "" while it cannot run.
// On a busy macOS a tab in the background may take many seconds to answer.
func (c Chrome) Eval(t *testing.T, id, function string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	realm, err := c.Client.Open(ctx, id)
	if err != nil {
		return ""
	}
	defer realm.Close()
	raw, err := realm.(interface {
		Run(context.Context, string, ...any) (json.RawMessage, error)
	}).Run(ctx, function)
	if err != nil {
		return ""
	}
	return string(raw)
}
