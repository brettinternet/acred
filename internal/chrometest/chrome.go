// Package chrometest runs headless Chrome or Chromium with a temporary profile for tests.
package chrometest

import (
	"context"
	"encoding/json"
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

// start is Start with more of a command line, and with the files to write into
// the new profile first. prepare, if not nil, is given the command before it
// starts, and returns what to do once it has.
func start(t *testing.T, more []string, files map[string][]byte, prepare func(*exec.Cmd) func()) Chrome {
	t.Helper()
	bin := Binary(t)
	// Not t.TempDir: Chrome's children may still be writing when it is removed.
	dir, err := os.MkdirTemp("", "acred-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, files)
	args := append(headless(dir), "--remote-debugging-port=0")
	args = append(args, more...)
	cmd := exec.Command(bin, append(args, "about:blank")...)
	started := func() {}
	if prepare != nil {
		started = prepare(cmd)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	started()
	t.Cleanup(func() {
		interrupt(cmd)
		_ = os.RemoveAll(dir)
	})

	deadline := time.Now().Add(30 * time.Second)
	for {
		client, err := cdp.Connect(t.Context(), cdp.Profile{Dir: dir})
		if err == nil {
			t.Cleanup(func() { _ = client.Close() })
			data, err := os.ReadFile(filepath.Join(dir, "DevToolsActivePort"))
			if err != nil {
				t.Fatal(err)
			}
			port, _, _ := strings.Cut(string(data), "\n")
			return Chrome{Client: client, Dir: dir, HTTP: "http://" + net.JoinHostPort("127.0.0.1", port)}
		}
		if time.Now().After(deadline) {
			t.Fatalf("Chrome did not start: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// headless is the command line of a browser on the profile at dir.
func headless(dir string) []string {
	args := []string{
		"--headless=new", "--user-data-dir=" + dir,
		"--no-first-run", "--no-default-browser-check", "--use-mock-keychain",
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

// interrupt stops a browser and waits for it.
func interrupt(cmd *exec.Cmd) {
	_ = cmd.Process.Signal(os.Interrupt)
	timer := time.AfterFunc(5*time.Second, func() { _ = cmd.Process.Kill() })
	_ = cmd.Wait()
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
	var evaluated struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails any
	}
	raw := c.Command(t, id, "Runtime.evaluate",
		map[string]any{"expression": expression, "awaitPromise": true, "returnByValue": true})
	if err := json.Unmarshal(raw, &evaluated); err != nil || evaluated.ExceptionDetails != nil {
		t.Fatalf("evaluate %s: %v %v", expression, err, evaluated.ExceptionDetails)
	}
	return string(evaluated.Result.Value)
}

// Command calls one CDP method of the page and returns its result.
func (c Chrome) Command(t *testing.T, id, method string, params map[string]any) json.RawMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(c.HTTP, "http")+"/devtools/page/"+id, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(16 << 20) // a screenshot
	err = wsjson.Write(ctx, conn, map[string]any{"id": 1, "method": method, "params": params})
	var reply struct {
		Error  any
		Result json.RawMessage
	}
	if err == nil {
		err = wsjson.Read(ctx, conn, &reply)
	}
	if err != nil || reply.Error != nil {
		t.Fatalf("%s: %v %v", method, err, reply.Error)
	}
	return reply.Result
}

// Eval runs function in the tab and returns its JSON, or "" while it cannot run.
func (c Chrome) Eval(t *testing.T, id, function string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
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
