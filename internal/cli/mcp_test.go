package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

type mcpServer struct {
	*mcp.ClientSession
	stop context.CancelFunc // what a signal does
	exit func() int         // waits for the command to return
}

// serveMCP runs `acred mcp` over an in-memory transport and connects a client.
func serveMCP(t *testing.T, deps Dependencies) *mcpServer {
	t.Helper()
	clientSide, serverSide := mcp.NewInMemoryTransports()
	deps.MCPTransport = serverSide
	t.Chdir(t.TempDir()) // where the command writes .acred
	ctx, stop := context.WithCancel(context.Background())
	var out, errOut bytes.Buffer
	done := make(chan struct{})
	var code int
	go func() {
		defer close(done)
		code = RunWithDeps(ctx, []string{"acred", "mcp"}, BuildInfo{Version: "test"}, deps, &out, &errOut)
	}()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &mcpServer{ClientSession: session, stop: stop, exit: func() int {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("acred mcp did not exit")
		}
		return code
	}}
	t.Cleanup(func() {
		_ = session.Close()
		if got := s.exit(); got != ExitOK || out.Len() != 0 || errOut.Len() != 0 {
			t.Errorf("acred mcp: exit=%d stdout=%q stderr=%q", got, out.String(), errOut.String())
		}
		stop()
	})
	return s
}

// call returns the text of a tool result, which must not hold a secret.
func (s *mcpServer) call(t *testing.T, wantError bool, tool string, args map[string]any) string {
	t.Helper()
	res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s %v: %v", tool, args, err)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{testPassword, testSeed} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("%s %v: result holds a secret: %s", tool, args, raw)
		}
	}
	if res.IsError != wantError || len(res.Content) != 1 {
		t.Fatalf("%s %v: result = %s", tool, args, raw)
	}
	return res.Content[0].(*mcp.TextContent).Text
}

// fail expects a tool error and returns it.
func (s *mcpServer) fail(t *testing.T, tool string, args map[string]any) errorPayload {
	t.Helper()
	text := s.call(t, true, tool, args)
	var env errorEnvelope
	if err := json.Unmarshal([]byte(text), &env); err != nil || env.Error.Code == "" || env.Error.Message == "" {
		t.Fatalf("%s %v: error = %q (%v)", tool, args, text, err)
	}
	return env.Error
}

// scripted refuses every page script call with one code.
type scripted struct {
	*fakeBrowser
	code string
}

func (b scripted) Open(context.Context, string) (fill.Realm, error) { return b, nil }

func (b scripted) Call(context.Context, string, ...any) (json.RawMessage, error) {
	return json.Marshal(map[string]any{"code": b.code, "message": "refused", "found": []map[string]string{{"name": "q"}}})
}

func TestMCPTools(t *testing.T) {
	h := newHarness(t)
	h.add(t, "site", "https://example.com", testSeed)
	s := serveMCP(t, h.deps)

	tools, err := s.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if got := strings.Join(names, " "); got != "fill_login fill_totp list_accounts" {
		t.Fatalf("tools = %q", got)
	}

	for _, tc := range []struct{ tool, filled string }{
		{"fill_login", `["username","password"]`},
		{"fill_totp", `["totp"]`},
	} {
		// Each fill_totp takes a TOTP period, so give each its own queue.
		h.deps.Queue.CacheDir = t.TempDir()
		h.browser.sent = nil
		got := s.call(t, false, tc.tool, map[string]any{"alias": "site"})
		want := `{"filled":` + tc.filled + `,"origin":"https://example.com","submitted":true,"target":"P1"}`
		if canonical(t, got) != want || !strings.Contains(strings.Join(h.browser.sent, ""), `["submit",`) {
			t.Fatalf("%s = %s, calls %v", tc.tool, got, h.browser.sent)
		}

		h.deps.Queue.CacheDir = t.TempDir()
		h.browser.sent = nil
		got = s.call(t, false, tc.tool, map[string]any{"alias": "site", "target": "T9", "submit": false})
		want = `{"filled":` + tc.filled + `,"origin":"https://example.com","submitted":false,"target":"T9"}`
		if canonical(t, got) != want || h.browser.opened != "T9" || strings.Contains(strings.Join(h.browser.sent, ""), `["submit",`) {
			t.Fatalf("%s = %s, opened %q, calls %v", tc.tool, got, h.browser.opened, h.browser.sent)
		}
	}
}

// canonical sorts the keys of a JSON object.
func canonical(t *testing.T, s string) string {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("%q: %v", s, err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMCPErrors(t *testing.T) {
	h := newHarness(t)
	h.add(t, "site", "https://example.com", testSeed)
	h.add(t, "plain", "https://example.com", "")
	h.add(t, "elsewhere", "https://elsewhere.example", "")
	var browser Browser = h.browser
	h.deps.OpenBrowser = func(context.Context, string) (Browser, error) { return browser, nil }
	s := serveMCP(t, h.deps)

	for range 2 { // take every period a caller may wait for
		if _, err := h.deps.Queue.Reserve("site", 30*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if e := s.fail(t, "fill_totp", map[string]any{"alias": "site"}); e.Code != acrederr.TOTPBusy || e.Details["retry_after_seconds"] == nil {
		t.Fatalf("busy = %+v", e)
	}
	for code, args := range map[string]map[string]any{
		acrederr.NoTOTP:         {"alias": "plain"},
		acrederr.UnknownAccount: {"alias": "nobody"},
	} {
		if e := s.fail(t, "fill_totp", args); e.Code != code {
			t.Fatalf("%s = %+v", code, e)
		}
	}
	browser = scripted{h.browser, acrederr.NoSubmitControl}
	if e := s.fail(t, "fill_login", map[string]any{"alias": "site"}); e.Code != acrederr.NoSubmitControl || e.Details["found"] == nil {
		t.Fatalf("no submit = %+v", e)
	}

	browser = h.browser
	// A form submitted by GET leaves the password in the URL, which also titles
	// a page that has no title.
	leaked := "example.com/login?password=" + testPassword
	h.browser.pages = append(h.browser.pages, fill.Page{ID: "P2", URL: "https://" + leaked + "#" + testPassword, Title: leaked})
	e := s.fail(t, "fill_login", map[string]any{"alias": "site"})
	if candidates, _ := e.Details["candidates"].([]any); e.Code != acrederr.AmbiguousTab || len(candidates) != 2 {
		t.Fatalf("ambiguous = %+v", e)
	}

	// history.replaceState cleans the URL but not the URL Chrome titled the page
	// by, which has escapes decoded and a punycode host in Unicode.
	h.browser.pages = append(h.browser.pages,
		fill.Page{ID: "P3", URL: "http://www.localhost:3000/replaced", Title: "localhost:3000/a b?pw=" + testPassword},
		fill.Page{ID: "P4", URL: "http://xn--bcher-kva.localhost/", Title: "bücher.localhost/?pw=a " + testPassword},
		fill.Page{ID: "P5", URL: "https://example.org/", Title: "Why? example.org - Sign in"})
	e = s.fail(t, "fill_login", map[string]any{"alias": "elsewhere"})
	var titles []string
	candidates, _ := e.Details["candidates"].([]any)
	for _, c := range candidates {
		page, _ := c.(map[string]any)
		title, _ := page["title"].(string)
		titles = append(titles, title)
	}
	// Page-authored titles stay: they tell two tabs on one origin apart.
	if want := []string{"Sign in", "", "", "", "Why? example.org - Sign in"}; e.Code != acrederr.NoMatchingTab || !slices.Equal(titles, want) {
		t.Fatalf("no matching tab = %q, want %q", titles, want)
	}

	// Failures without a stable code of their own.
	if e := s.fail(t, "fill_login", nil); e.Code != "error" {
		t.Fatalf("no alias = %+v", e)
	}
	e = s.fail(t, "list_accounts", map[string]any{"url": "https://bob:" + testPassword + "@example.com:x/"})
	if e.Code != "usage" {
		t.Fatalf("bad url = %+v", e)
	}
}

// Command strings may carry tokens, and their output is the secret.
func TestMCPCommandAccounts(t *testing.T) {
	h := newHarness(t)
	const token = "command-token"
	accounts := &vault.Service{Store: h.store}
	for alias, password := range map[string]string{
		"works": "printf %s '" + testPassword + "' # " + token,
		"fails": "echo '" + testPassword + "' " + token + " >&2; exit 3",
	} {
		if err := accounts.Save(t.Context(), vault.Account{
			Alias: alias, Origins: []string{"https://example.com"}, CreatedVia: vault.CreatedViaCLI,
			Username: "ann", PasswordCommand: password,
		}, false); err != nil {
			t.Fatal(err)
		}
	}
	s := serveMCP(t, h.deps)

	results := s.call(t, false, "list_accounts", nil)
	results += s.call(t, false, "fill_login", map[string]any{"alias": "works"})
	if !strings.Contains(strings.Join(h.browser.sent, ""), testPassword) {
		t.Fatal("the command's output never reached the page")
	}
	if e := s.fail(t, "fill_login", map[string]any{"alias": "fails"}); e.Code != acrederr.SourceFailed {
		t.Fatalf("failing command = %+v", e)
	}
	results += s.call(t, true, "fill_login", map[string]any{"alias": "fails"})
	// No argument registers or replaces a command.
	results += s.call(t, true, "fill_login", map[string]any{"alias": "works", "password_command": "true"})
	if strings.Contains(results, token) {
		t.Fatalf("a result holds a command: %s", results)
	}
}

// secretReads counts reads of any account's secret.
type secretReads struct {
	vault.Store
	n int
}

func (s *secretReads) Get(ctx context.Context, alias string) ([]byte, []byte, error) {
	s.n++
	return s.Store.Get(ctx, alias)
}

func TestMCPListAccounts(t *testing.T) {
	h := newHarness(t)
	h.add(t, "site", "https://example.com", testSeed)
	h.add(t, "other", "https://other.example", "")
	store := &secretReads{Store: h.store}
	h.deps.OpenStore = func() (vault.Store, error) { return store, nil }
	s := serveMCP(t, h.deps)

	got := s.call(t, false, "list_accounts", map[string]any{"url": "https://example.com/login?next=/"})
	if want := `{"accounts":[{"alias":"site","origins":["https://example.com"],"has_totp":true,"created_via":"cli"}]}`; canonical(t, got) != canonical(t, want) {
		t.Fatalf("list url = %s", got)
	}
	if got := s.call(t, false, "list_accounts", map[string]any{"url": "https://none.example"}); got != `{"accounts":[]}` {
		t.Fatalf("list none = %s", got)
	}
	if got := s.call(t, false, "list_accounts", nil); !strings.Contains(got, `"other"`) || !strings.Contains(got, `"site"`) {
		t.Fatalf("list = %s", got)
	}
	if store.n != 0 {
		t.Fatalf("list_accounts read %d secrets", store.n)
	}
}

// The server outlives an unavailable store and browser.
func TestMCPStartsWithoutStoreOrBrowser(t *testing.T) {
	t.Setenv("ACRED_USER_DATA_DIR", "")
	h := newHarness(t)
	h.add(t, "site", "https://example.com", "")
	locked, running := true, false
	h.deps.OpenStore = func() (vault.Store, error) {
		if locked {
			return nil, &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "no store"}
		}
		return h.store, nil
	}
	h.deps.OpenBrowser = func(ctx context.Context, dir string) (Browser, error) {
		if !running {
			return openBrowser(ctx, dir) // no browser wrote this profile
		}
		return h.browser, nil
	}
	s := serveMCP(t, h.deps)
	if _, err := s.ListTools(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(".acred/.gitignore"); err != nil || string(data) != "*\n" {
		t.Fatalf(".gitignore at startup = %q, %v", data, err)
	}

	login := map[string]any{"alias": "site"}
	for _, tool := range []string{"list_accounts", "fill_login"} {
		args := login
		if tool == "list_accounts" {
			args = nil
		}
		if e := s.fail(t, tool, args); e.Code != acrederr.StoreUnavailable {
			t.Fatalf("%s = %+v", tool, e)
		}
	}
	locked = false
	for range 2 { // the browser starts, exits, and starts again
		running = false
		if e := s.fail(t, "fill_login", login); e.Code != acrederr.BrowserUnavailable {
			t.Fatalf("without a browser = %+v", e)
		}
		running = true
		s.call(t, false, "fill_login", login)
	}
}

// hungBrowser never answers.
type hungBrowser struct {
	*fakeBrowser
	called chan struct{}
}

func (b hungBrowser) Pages(ctx context.Context) ([]fill.Page, error) {
	close(b.called)
	<-ctx.Done()
	return nil, ctx.Err()
}

// A signal must not wait for a fill in progress.
func TestMCPStopCancelsCalls(t *testing.T) {
	h := newHarness(t)
	h.add(t, "site", "https://example.com", "")
	browser := hungBrowser{h.browser, make(chan struct{})}
	h.deps.OpenBrowser = func(context.Context, string) (Browser, error) { return browser, nil }
	s := serveMCP(t, h.deps)

	go func() {
		_, _ = s.CallTool(t.Context(), &mcp.CallToolParams{Name: "fill_login", Arguments: map[string]any{"alias": "site"}})
	}()
	<-browser.called
	s.stop()
	s.exit() // fails after 3s, within the 5s a browser call may take
}
