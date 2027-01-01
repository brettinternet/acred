package cdp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

const browserGUID = "/devtools/browser/0f6e2d1c-1111-4c2b-9d7e-abcdefabcdef"

type cdpRequest struct {
	ID        int64           `json:"id"`
	SessionID string          `json:"sessionId"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params"`
}

// peer is the browser's side of one test connection.
type peer struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (p *peer) send(v any) {
	data, _ := json.Marshal(v)
	p.mu.Lock()
	defer p.mu.Unlock()
	_ = p.conn.Write(context.Background(), websocket.MessageText, data)
}

func (p *peer) reply(req cdpRequest, result any) {
	p.send(map[string]any{"id": req.ID, "sessionId": req.SessionID, "result": result})
}

func (p *peer) fail(req cdpRequest, msg string) {
	p.send(map[string]any{"id": req.ID, "sessionId": req.SessionID, "error": map[string]any{"code": -32000, "message": msg}})
}

func (p *peer) event(session, method string, params any) {
	p.send(map[string]any{"sessionId": session, "method": method, "params": params})
}

type handler func(p *peer, req cdpRequest)

// fakeBrowser serves a mock CDP browser and writes its DevToolsActivePort into a profile directory.
type fakeBrowser struct {
	t       *testing.T
	profile Profile
	mu      sync.Mutex
	methods map[string]handler
	calls   []cdpRequest
}

var defaultTargets = []map[string]any{
	{"targetId": "TAB1", "type": "tab", "title": "Sign in", "url": "https://example.com/login"},
	{"targetId": "PAGE1", "type": "page", "title": "Sign in", "url": "https://example.com/login"},
	{"targetId": "PAGE2", "type": "page", "title": "Other", "url": "http://localhost:3000/"},
	{"targetId": "PRE1", "type": "page", "subtype": "prerender", "title": "", "url": "https://example.com/next"},
	{"targetId": "FRAME1", "type": "iframe", "title": "", "url": "https://ads.example/"},
	{"targetId": "SW1", "type": "service_worker", "title": "", "url": "https://example.com/sw.js"},
}

func newFakeBrowser(t *testing.T) *fakeBrowser {
	t.Helper()
	f := &fakeBrowser{t: t, methods: map[string]handler{
		"Target.getTargets": func(p *peer, req cdpRequest) {
			var params struct {
				Filter []map[string]any `json:"filter"`
			}
			_ = json.Unmarshal(req.Params, &params)
			var out []map[string]any
			for _, tgt := range defaultTargets {
				if tgt["type"] == "tab" && params.Filter == nil {
					continue
				}
				out = append(out, tgt)
			}
			p.reply(req, map[string]any{"targetInfos": out})
		},
		"Target.attachToTarget": func(p *peer, req cdpRequest) {
			var params struct {
				TargetID string `json:"targetId"`
			}
			_ = json.Unmarshal(req.Params, &params)
			p.reply(req, map[string]any{"sessionId": "S-" + params.TargetID})
		},
		"Target.setAutoAttach": func(p *peer, req cdpRequest) {
			// Chrome reports existing children before answering.
			p.event(req.SessionID, "Target.attachedToTarget", map[string]any{
				"sessionId":  "S-child",
				"targetInfo": defaultTargets[3], // a prerender is not the active page
			})
			p.event(req.SessionID, "Target.attachedToTarget", map[string]any{
				"sessionId":  "S-child2",
				"targetInfo": defaultTargets[1],
			})
			p.reply(req, map[string]any{})
		},
		"Target.detachFromTarget": func(p *peer, req cdpRequest) { p.reply(req, map[string]any{}) },
		"Page.getFrameTree": func(p *peer, req cdpRequest) {
			p.reply(req, map[string]any{"frameTree": map[string]any{"frame": map[string]any{"id": "FRAME-" + req.SessionID}}})
		},
		"Page.createIsolatedWorld": func(p *peer, req cdpRequest) {
			p.reply(req, map[string]any{"executionContextId": 7})
		},
		"Runtime.evaluate": func(p *peer, req cdpRequest) {
			p.reply(req, map[string]any{"result": map[string]any{"type": "object", "objectId": "GLOBAL-" + req.SessionID}})
		},
		"Runtime.callFunctionOn": func(p *peer, req cdpRequest) {
			var params struct {
				Arguments []struct {
					Value json.RawMessage `json:"value"`
				} `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params, &params)
			values := []json.RawMessage{}
			for _, a := range params.Arguments {
				values = append(values, a.Value)
			}
			p.reply(req, map[string]any{"result": map[string]any{"type": "object", "value": values}})
		},
	}}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != browserGUID {
			http.Error(w, "no such target", http.StatusNotFound)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		conn.SetReadLimit(readLimit)
		p := &peer{conn: conn}
		for {
			_, data, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var req cdpRequest
			if err := json.Unmarshal(data, &req); err != nil {
				t.Errorf("unmarshal request: %v", err)
				return
			}
			f.mu.Lock()
			f.calls = append(f.calls, req)
			h := f.methods[req.Method]
			f.mu.Unlock()
			if h == nil {
				p.fail(req, "'"+req.Method+"' wasn't found")
				continue
			}
			go h(p, req)
		}
	}))
	t.Cleanup(srv.Close)

	u, _ := url.Parse(srv.URL)
	f.profile = Profile{Dir: t.TempDir()}
	f.writePort(u.Port(), browserGUID)
	return f
}

func (f *fakeBrowser) writePort(port, path string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.profile.Dir, "DevToolsActivePort"), []byte(port+"\n"+path), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeBrowser) handle(method string, h handler) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.methods[method] = h
}

func (f *fakeBrowser) requests(method string) []cdpRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []cdpRequest
	for _, c := range f.calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeBrowser) connect(t *testing.T) *Client {
	t.Helper()
	c, err := Connect(testContext(t), f.profile)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func testContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestConnectUnavailable(t *testing.T) {
	f := newFakeBrowser(t)
	port := strings.Split(mustRead(t, filepath.Join(f.profile.Dir, "DevToolsActivePort")), "\n")[0]

	cases := []struct {
		name    string
		content *string
	}{
		{"missing file", nil},
		{"port only", new(port)},
		{"port zero", new("0\n" + browserGUID)},
		{"port out of range", new("65536\n" + browserGUID)},
		{"port not a number", new("http\n" + browserGUID)},
		{"path not a browser path", new(port + "\n/json/version")},
		{"stale GUID", new(port + "\n/devtools/browser/9a8b7c6d-0000-0000-0000-000000000000")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.content != nil {
				if err := os.WriteFile(filepath.Join(dir, "DevToolsActivePort"), []byte(*tc.content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := Connect(testContext(t), Profile{Dir: dir})
			if !acrederr.IsCode(err, acrederr.BrowserUnavailable) {
				t.Fatalf("Connect = %v, want %s", err, acrederr.BrowserUnavailable)
			}
			if !strings.Contains(err.Error(), "--remote-debugging-port=0") {
				t.Errorf("message lacks launch guidance: %q", err)
			}
		})
	}
}

// A sandbox can block the connection to a browser that is running, which must
// not be reported as a browser that is gone.
func TestDialCause(t *testing.T) {
	dial := func(err error) error { return &net.OpError{Op: "dial", Err: err} }
	for _, tc := range []struct{ err, want error }{
		{dial(syscall.ECONNREFUSED), ErrStaleBrowser},
		{dial(syscall.EPERM), nil},
		{errors.New("the WebSocket handshake answered status 404"), ErrOtherListener},
	} {
		if got := dialCause(fmt.Errorf("WebSocket handshake: %w", tc.err)); got != tc.want {
			t.Errorf("dialCause(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

func mustRead(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestReadActivePortAcceptsTrailingNewline(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "DevToolsActivePort"), []byte("9222\n"+browserGUID+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	port, path, err := readActivePort(dir)
	if err != nil || port != 9222 || path != browserGUID {
		t.Fatalf("readActivePort = %d, %q, %v", port, path, err)
	}
}

func TestProfileGitignore(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)

	custom, err := ResolveProfile("custom/profile")
	if err != nil {
		t.Fatal(err)
	}
	if custom.Default || custom.Dir != filepath.Join(work, "custom/profile") {
		t.Fatalf("ResolveProfile(custom) = %+v", custom)
	}
	if _, err := Connect(testContext(t), custom); !acrederr.IsCode(err, acrederr.BrowserUnavailable) {
		t.Fatalf("Connect(custom) = %v", err)
	}
	for _, name := range []string{"custom/.gitignore", "custom/profile/.gitignore", ".acred"} {
		if _, err := os.Stat(filepath.Join(work, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists after connecting to a custom profile", name)
		}
	}

	def, err := ResolveProfile("")
	if err != nil {
		t.Fatal(err)
	}
	if !def.Default || def.Dir != filepath.Join(work, ".acred", "profile") {
		t.Fatalf("ResolveProfile(\"\") = %+v", def)
	}
	if _, err := Connect(testContext(t), def); !acrederr.IsCode(err, acrederr.BrowserUnavailable) {
		t.Fatalf("Connect(default) = %v", err)
	}
	if got := mustRead(t, filepath.Join(work, ".acred", ".gitignore")); got != "*\n" {
		t.Errorf(".acred/.gitignore = %q, want %q", got, "*\n")
	}
}

func TestPages(t *testing.T) {
	f := newFakeBrowser(t)
	c := f.connect(t)

	pages, err := c.Pages(testContext(t))
	if err != nil {
		t.Fatal(err)
	}
	want := []fill.Page{
		{ID: "PAGE1", URL: "https://example.com/login"},
		{ID: "PAGE2", URL: "http://localhost:3000/"},
	}
	if !slices.Equal(pages, want) {
		t.Fatalf("Pages = %+v, want %+v", pages, want)
	}
}

func TestLargeMessage(t *testing.T) {
	f := newFakeBrowser(t)
	url := "https://example.com/" + strings.Repeat("x", 100<<10)
	f.handle("Target.getTargets", func(p *peer, req cdpRequest) {
		p.reply(req, map[string]any{"targetInfos": []map[string]any{{"targetId": "P", "type": "page", "url": url}}})
	})
	c := f.connect(t)

	pages, err := c.Pages(testContext(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages[0].URL != url {
		t.Fatalf("Pages returned %d pages", len(pages))
	}
}

func TestOpen(t *testing.T) {
	for _, target := range []string{"PAGE1", "TAB1"} {
		t.Run(target, func(t *testing.T) {
			f := newFakeBrowser(t)
			c := f.connect(t)
			ctx := testContext(t)

			r, err := c.Open(ctx, target)
			if err != nil {
				t.Fatal(err)
			}
			got, err := r.Call(ctx, "x", 2)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != `["x",2]` {
				t.Errorf("Call = %s", got)
			}

			world := f.requests("Page.createIsolatedWorld")
			if len(world) != 1 || world[0].SessionID != "S-PAGE1" {
				t.Fatalf("createIsolatedWorld requests = %+v", world)
			}
			var wp map[string]any
			_ = json.Unmarshal(world[0].Params, &wp)
			if wp["frameId"] != "FRAME-S-PAGE1" || wp["worldName"] != "acred" || wp["grantUniveralAccess"] != false {
				t.Errorf("createIsolatedWorld params = %v", wp)
			}
			call := f.requests("Runtime.callFunctionOn")[0]
			var cp map[string]any
			_ = json.Unmarshal(call.Params, &cp)
			if cp["objectId"] != "GLOBAL-S-PAGE1" || cp["executionContextId"] != nil || cp["returnByValue"] != true || cp["awaitPromise"] != true {
				t.Errorf("callFunctionOn params = %v", cp)
			}

			r.Close()
			detached := f.requests("Target.detachFromTarget")
			if len(detached) == 0 || !strings.Contains(string(detached[len(detached)-1].Params), "S-PAGE1") {
				t.Errorf("Close did not detach the page session: %+v", detached)
			}
		})
	}
}

func TestOpenUnknownTarget(t *testing.T) {
	f := newFakeBrowser(t)
	c := f.connect(t)
	for _, id := range []string{"NOPE", "FRAME1", "PRE1", "SW1"} {
		if _, err := c.Open(testContext(t), id); !acrederr.IsCode(err, acrederr.NoMatchingTab) {
			t.Errorf("Open(%s) = %v, want %s", id, err, acrederr.NoMatchingTab)
		}
	}
}

func TestCallGone(t *testing.T) {
	for _, msg := range goneMessages {
		t.Run(msg, func(t *testing.T) {
			f := newFakeBrowser(t)
			f.handle("Runtime.callFunctionOn", func(p *peer, req cdpRequest) { p.fail(req, msg) })
			c := f.connect(t)
			r, err := c.Open(testContext(t), "PAGE1")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.Call(testContext(t), "origin", nil); !errors.Is(err, fill.ErrGone) {
				t.Fatalf("Call = %v, want ErrGone", err)
			}
		})
	}
}

func TestCallReleasedByDetach(t *testing.T) {
	f := newFakeBrowser(t)
	f.handle("Runtime.callFunctionOn", func(p *peer, req cdpRequest) {
		// The tab closes: Chrome never answers the call.
		p.event("", "Target.detachedFromTarget", map[string]any{"sessionId": req.SessionID, "targetId": "PAGE1"})
	})
	c := f.connect(t)
	r, err := c.Open(testContext(t), "PAGE1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Call(testContext(t), "origin", nil); !errors.Is(err, fill.ErrGone) {
		t.Fatalf("Call = %v, want ErrGone", err)
	}
}

// A socket that closes is a lost connection, and the document is as it was,
// unless Chrome first says that it closes with the one tab it is a connection to.
func TestCallReleasedBySocketClose(t *testing.T) {
	for _, closesTab := range []bool{false, true} {
		f := newFakeBrowser(t)
		f.handle("Runtime.callFunctionOn", func(p *peer, req cdpRequest) {
			if closesTab {
				p.event("", "Inspector.detached", map[string]any{"reason": "target_closed"})
			}
			p.conn.Close(websocket.StatusGoingAway, "")
		})
		c := f.connect(t)
		r, err := c.Open(testContext(t), "PAGE1")
		if err != nil {
			t.Fatal(err)
		}
		// The call in flight, and one made after.
		for range 2 {
			_, err := r.Call(testContext(t), "origin", nil)
			lost := errors.Is(err, fill.ErrLost) && acrederr.IsCode(err, acrederr.BrowserUnavailable)
			if errors.Is(err, fill.ErrGone) != closesTab || lost == closesTab {
				t.Fatalf("closes tab %t: Call = %v", closesTab, err)
			}
		}
		if _, err := c.Pages(testContext(t)); !acrederr.IsCode(err, acrederr.BrowserUnavailable) {
			t.Fatalf("Pages after close = %v, want %s", err, acrederr.BrowserUnavailable)
		}
	}
}

func TestCallException(t *testing.T) {
	const secret = "hunter2"
	f := newFakeBrowser(t)
	f.handle("Runtime.callFunctionOn", func(p *peer, req cdpRequest) {
		p.reply(req, map[string]any{
			"result": map[string]any{"type": "object"},
			"exceptionDetails": map[string]any{
				"text": "Uncaught",
				"exception": map[string]any{
					"className":   "TypeError",
					"description": "TypeError: x is not a function\n    at fill (" + secret + ")",
				},
			},
		})
	})
	c := f.connect(t)
	r, err := c.Open(testContext(t), "PAGE1")
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.Call(testContext(t), "fill", secret)
	if _, ok := errors.AsType[*ScriptError](err); !ok {
		t.Fatalf("Call = %v, want *ScriptError", err)
	}
	// Nothing of what was thrown, which a page may choose, and the step.
	if err.Error() != "the page script failed at fill" {
		t.Errorf("Call error = %q", err)
	}
}

func TestCallContextCancel(t *testing.T) {
	f := newFakeBrowser(t)
	f.handle("Runtime.callFunctionOn", func(p *peer, req cdpRequest) {}) // an open alert: no answer
	c := f.connect(t)
	r, err := c.Open(testContext(t), "PAGE1")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := r.Call(ctx, "origin", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Call = %v, want deadline exceeded", err)
	}
	// The connection stays usable.
	if _, err := c.Pages(testContext(t)); err != nil {
		t.Fatalf("Pages after a timed-out call: %v", err)
	}
}

// connectEndpoint parses raw and connects through it.
func connectEndpoint(t *testing.T, raw string) (*Client, error) {
	t.Helper()
	e, err := ParseEndpoint(raw)
	if err != nil {
		return nil, err
	}
	return Binding{Endpoint: e}.Connect(testContext(t))
}

// versionServer answers /json/version with body.
func versionServer(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/version" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// echoServer answers every request with format, which holds the request's path.
// It returns its address.
func echoServer(t *testing.T, format string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			if req, err := http.ReadRequest(bufio.NewReader(conn)); err == nil {
				fmt.Fprintf(conn, format, req.URL.Path)
			}
			conn.Close()
		}
	}()
	return l.Addr().String()
}

func TestConnectEndpoint(t *testing.T) {
	f := newFakeBrowser(t)
	port := strings.Split(mustRead(t, filepath.Join(f.profile.Dir, "DevToolsActivePort")), "\n")[0]
	ws := "ws://127.0.0.1:" + port + browserGUID
	version := versionServer(t, `{"Browser":"Chrome","webSocketDebuggerUrl":"`+ws+`"}`)

	for _, raw := range []string{
		version,
		version + "/",
		strings.Replace(version, "127.0.0.1", "localhost", 1),
		strings.Replace(version, "127.0.0.1", "LOCALHOST.", 1),
		ws,
		strings.Replace(ws, "127.0.0.1", "localhost", 1),
		strings.Replace(ws, "127.0.0.1", "[::ffff:127.0.0.1]", 1),
	} {
		c, err := connectEndpoint(t, raw)
		if err != nil {
			t.Errorf("%s: %v", raw, err)
			continue
		}
		if pages, err := c.Pages(testContext(t)); err != nil || len(pages) != 2 {
			t.Errorf("%s: pages = %v, %v", raw, pages, err)
		}
		c.Close()
	}
}

func TestParseEndpoint(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:9222", "http://127.255.3.4", "http://127.0.0.1.:9222", "http://localhost",
		"http://[::1]:9222", "http://[::1]", "ws://[0:0:0:0:0:0:0:1]:1/devtools/browser/a", "http://[::ffff:127.0.0.2]:9222",
	} {
		if _, err := ParseEndpoint(raw); err != nil {
			t.Errorf("ParseEndpoint(%s) = %v", raw, err)
		}
	}
	for _, raw := range []string{
		"http://example.com:9222", "http://10.0.0.1:9222", "http://0.0.0.0:9222", "http://[::]:9222",
		"http://[::ffff:10.0.0.1]:9222", "http://[::1%25lo0]:9222", "http://169.254.169.254",
		"http://localhost.example.com:9222", "http://127.0.0.1.nip.io", "http://app.localhost:9222",
		"http://localhost..:9222", "http://127.1:9222", "http://2130706433", "http://0x7f.0.0.1",
		"http://0177.0.0.1", "http://127.000.000.001", "ws://example.com/devtools/browser/a",
	} {
		if _, err := ParseEndpoint(raw); !acrederr.IsCode(err, acrederr.BrowserUnavailable) {
			t.Errorf("ParseEndpoint(%s) = %v, want %s", raw, err, acrederr.BrowserUnavailable)
		}
	}
	const secret = "hunter2"
	for _, raw := range []string{
		"", "127.0.0.1:9222", "localhost:9222", "https://127.0.0.1", "wss://127.0.0.1", "http://", "http://127.0.0.1:0",
		"http://127.0.0.1:65536", "http://ann:" + secret + "@127.0.0.1:9222", "http://127.0.0.1:9222@example.com",
		"http://ann:" + secret + "@[bad", "http://ann:" + secret + "/x@127.0.0.1",
	} {
		_, err := ParseEndpoint(raw)
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("ParseEndpoint(%s) = %v, want an error without the password", raw, err)
		}
	}
}

// Nothing an endpoint answers may send acred to another host.
func TestConnectEndpointUnavailable(t *testing.T) {
	f := newFakeBrowser(t)
	port := strings.Split(mustRead(t, filepath.Join(f.profile.Dir, "DevToolsActivePort")), "\n")[0]
	good := versionServer(t, `{"webSocketDebuggerUrl":"ws://127.0.0.1:`+port+browserGUID+`"}`)
	redirect := httptest.NewServer(http.RedirectHandler(good+"/json/version", http.StatusFound))
	t.Cleanup(redirect.Close)
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()

	spoofed := func(ws string) string { return versionServer(t, `{"webSocketDebuggerUrl":"`+ws+`"}`) }
	for name, raw := range map[string]string{
		"nothing listening":    closed.URL,
		"nothing listening ws": "ws" + strings.TrimPrefix(closed.URL, "http") + browserGUID,
		"redirect":             redirect.URL,
		"not found":            good + "/elsewhere",
		"not JSON":             versionServer(t, "<html>"),
		"oversized":            versionServer(t, `{"webSocketDebuggerUrl":"ws://127.0.0.1:`+port+browserGUID+`","pad":"`+strings.Repeat("x", versionLimit)+`"}`),
		"no WebSocket URL":     versionServer(t, `{}`),
		"off-machine":          spoofed("ws://192.0.2.1:9222" + browserGUID),
		"off-machine name":     spoofed("ws://localhost.example.com:" + port + browserGUID),
		"user info":            spoofed("ws://a:b@127.0.0.1:" + port + browserGUID),
		"not ws":               spoofed("http://127.0.0.1:" + port + browserGUID),
		"echoed status":        "http://" + echoServer(t, "HTTP/1.1 %s\r\n\r\n") + browserGUID,
		"echoed status ws":     "ws://" + echoServer(t, "HTTP/1.1 %s\r\n\r\n") + browserGUID,
		"echoed header ws":     "ws://" + echoServer(t, "HTTP/1.1 101 Switching Protocols\r\nConnection: %s\r\n\r\n") + browserGUID,
		"wrong path":           "ws://127.0.0.1:" + port + "/devtools/browser/gone",
	} {
		t.Run(name, func(t *testing.T) {
			c, err := connectEndpoint(t, raw)
			if !acrederr.IsCode(err, acrederr.BrowserUnavailable) {
				if c != nil {
					c.Close()
				}
				t.Fatalf("Connect = %v, want %s", err, acrederr.BrowserUnavailable)
			}
			if strings.Contains(err.Error(), "/devtools/") {
				t.Errorf("message repeats the path: %q", err)
			}
		})
	}
}

// The connection is cut once the values are written and before they are sent.
func TestFillConnectionLost(t *testing.T) {
	f := newFakeBrowser(t)
	f.handle("Runtime.callFunctionOn", func(p *peer, req cdpRequest) {
		var params struct {
			Arguments []struct {
				Value any `json:"value"`
			} `json:"arguments"`
		}
		_ = json.Unmarshal(req.Params, &params)
		value := map[string]any{"filled": []string{"username", "password"}}
		switch params.Arguments[0].Value {
		case "origin":
			value = map[string]any{"origin": "https://example.com"}
		case "submit":
			p.conn.Close(websocket.StatusGoingAway, "")
			return
		}
		p.reply(req, map[string]any{"result": map[string]any{"type": "object", "value": value}})
	})
	accounts := &vault.Service{Store: &vault.MemoryStore{}}
	err := accounts.Save(t.Context(), vault.Account{
		Alias: "site", Origins: []string{"https://example.com"}, Username: "ann", Password: "hunter2", CreatedVia: vault.CreatedViaCLI, // gitleaks:allow (test fixture)
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	filler := &fill.Filler{Browser: f.connect(t), Accounts: accounts}
	_, err = filler.Fill(testContext(t), fill.Options{Alias: "site", TargetID: "PAGE1"})
	const want = "the browser connection closed; the form may have been submitted; the values may still be in the page"
	if !acrederr.IsCode(err, acrederr.BrowserUnavailable) || err.Error() != want {
		t.Fatalf("Fill = %v, want %s: %s", err, acrederr.BrowserUnavailable, want)
	}
}
