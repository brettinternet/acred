//go:build darwin || linux

package extension

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
)

// testHome makes a HOME short enough to hold a socket.
func testHome(t *testing.T) string {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "acred-h-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	dir, err := SocketDir()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// fakeExtension is a host and the browser's ends of its streams.
type fakeExtension struct {
	in     *io.PipeWriter
	out    *io.PipeReader
	served chan error
	stop   context.CancelFunc // as a signal does
}

func startHost(t *testing.T, h Host, caller, name string) (*fakeExtension, message) {
	t.Helper()
	return startHostWith(t, h, caller, hello{Protocol: protocolVersion, Script: fill.ScriptDigest(), Name: name})
}

// startHostWith is startHost for an extension that greets with the given hello.
func startHostWith(t *testing.T, h Host, caller string, greeting hello) (*fakeExtension, message) {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	e := &fakeExtension{in: inW, out: outR, served: make(chan error, 1)}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	e.stop = cancel
	go func() {
		e.served <- h.Serve(ctx, caller, inR, outW)
		_ = inR.Close()
		_ = outW.Close()
	}()
	t.Cleanup(func() {
		_ = inW.Close()
		_ = outR.Close()
		cancel()
	})
	args, err := json.Marshal(greeting)
	if err != nil {
		t.Fatal(err)
	}
	// A refused caller's hello is never read.
	go func() { _ = writeFrame(inW, message{ID: 1, Op: opHello, Args: args}, fromBrowserLimit) }()
	reply, _ := readFrame(outR, toBrowserLimit)
	return e, reply
}

func TestHostRefusesAnotherExtension(t *testing.T) {
	dir := testHome(t)
	e, _ := startHost(t, Host{Dir: dir, UID: os.Getuid()},
		"chrome-extension://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/", "chromium")
	if err := <-e.served; err == nil {
		t.Fatal("the host served another extension")
	}
	if _, err := os.Stat(filepath.Join(dir, "chromium.sock")); !os.IsNotExist(err) {
		t.Fatalf("socket: %v", err)
	}
}

func TestSocketRefusesAnotherUser(t *testing.T) {
	dir := testHome(t)
	// A host that serves another user than the one connecting.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	listener, release, err := listen(dir, "chromium", os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	r := &relay{uid: os.Getuid() + 1, conns: map[*hostConn]bool{}}
	go func() {
		client, err := net.Dial("unix", listener.Addr().String())
		if err == nil {
			defer client.Close()
			_, _ = io.ReadAll(client)
		}
	}()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if r.add(conn) != nil {
		t.Fatal("the connection of another user was admitted")
	}
	// Nor is a directory of another user's used.
	if checkDir(dir, os.Getuid()+1) == nil {
		t.Fatal("a directory of another user was accepted")
	}
}

func TestSocketCarriesOnlyTheTransport(t *testing.T) {
	dir := testHome(t)
	// What a person asks of acred is the browser's alone.
	person := func(context.Context, Request, func(context.Context) (*Client, error)) (any, error) {
		t.Error("the socket reached what answers a person")
		return nil, nil
	}
	startHost(t, Host{Dir: dir, UID: os.Getuid(), Person: person}, Origin, "chromium")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, "chromium")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// Nothing answers for the browser, so a request that got through would not return.
	for _, tc := range []struct {
		op   string
		args socketArgs
	}{
		{"list_accounts", socketArgs{}},
		{opList, socketArgs{}},
		// What a person asks from the extension's pages.
		{"view", socketArgs{}},
		{"show", socketArgs{}},
		{"copy", socketArgs{}},
		{opFill, socketArgs{}},
		{"save", socketArgs{}},
		{opHello, socketArgs{}},
		{"import", socketArgs{}},
		{opCall, socketArgs{Realm: "1", Op: "origin"}},
		{opClose, socketArgs{Realm: "1"}},
	} {
		if _, err := c.send(ctx, tc.op, tc.args); !acrederr.IsCode(err, acrederr.NotPermitted) {
			t.Errorf("%s = %v, want %s", tc.op, err, acrederr.NotPermitted)
		}
	}
}

func TestInstanceNames(t *testing.T) {
	dir := testHome(t)
	h := Host{Dir: dir, UID: os.Getuid()}
	dial := func() error {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		c, err := Dial(ctx, "chromium")
		if err == nil {
			_ = c.Close()
		}
		return err
	}

	// What a host that was killed leaves behind.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "chromium.sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	_ = stale.Close()
	if err := dial(); !acrederr.IsCode(err, acrederr.BrowserUnavailable) {
		t.Fatalf("dial of a stale socket = %v, want %s", err, acrederr.BrowserUnavailable)
	}

	first, reply := startHost(t, h, Origin, "chromium")
	if reply.Error != nil {
		t.Fatalf("the name of a stale socket was not taken: %v", reply.Error)
	}
	if second, reply := startHost(t, h, Origin, "chromium"); reply.Error == nil || <-second.served == nil {
		t.Fatal("two instances share a name")
	}
	if err := dial(); err != nil {
		t.Fatalf("the first instance after a second was refused: %v", err)
	}

	_ = first.in.Close()
	if err := <-first.served; err != nil {
		t.Fatalf("Serve after the browser closed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "chromium.sock")); !os.IsNotExist(err) {
		t.Fatalf("socket after exit: %v", err)
	}
}

// setRelease makes this an acred of the release until the test ends.
func setRelease(t *testing.T, release string) {
	was := Release
	t.Cleanup(func() { Release = was })
	Release = release
}

// says checks that a refusal names what the person needs to update.
func says(t *testing.T, message string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(message, part) {
			t.Errorf("%q does not say %q", message, part)
		}
	}
}

func TestHostRefusesAnotherProtocol(t *testing.T) {
	setRelease(t, "0.3.0")
	dial := func() error {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		_, err := Dial(ctx, "chromium")
		if !acrederr.IsCode(err, acrederr.BrowserUnavailable) {
			t.Fatalf("Dial = %v, want %s", err, acrederr.BrowserUnavailable)
		}
		return err
	}
	for _, tc := range []struct {
		greeting hello
		want     []string
	}{
		{hello{Release: "0.2.0"}, []string{"0.2.0", "Developer mode"}},
		{hello{Release: "0.2.0-4-g1a2b3c4", Unpacked: true}, []string{"0.2.0-4-g1a2b3c4", "task extension:build"}},
		// One that says no release, or what is none.
		{hello{}, []string{"(unknown release)"}},
		{hello{Release: "0.2.0; run this"}, []string{"(unknown release)"}},
	} {
		tc.greeting.Name, tc.greeting.Protocol = "chromium", protocolVersion-1
		e, reply := startHostWith(t, Host{Dir: testHome(t), UID: os.Getuid()}, Origin, tc.greeting)
		if reply.Error == nil || reply.Error.Code != acrederr.BrowserUnavailable {
			t.Fatalf("hello = %+v, want %s", reply, acrederr.BrowserUnavailable)
		}
		want := append(tc.want, "0.3.0", "update acred")
		says(t, reply.Error.Message, want...)
		// A terminal is told the same, as often as it asks.
		for range 2 {
			says(t, dial().Error(), want...)
		}
		// An acred that was updated meanwhile says what the browser still runs.
		Release = "0.4.0"
		says(t, dial().Error(), "this is acred 0.4.0", "the browser runs acred 0.3.0")
		Release = "0.3.0"
		// Nothing of it is left once the browser has closed.
		_ = e.in.Close()
		if <-e.served == nil {
			t.Fatal("a refused extension was served")
		}
		if err := dial(); strings.Contains(err.Error(), "do not match") {
			t.Fatalf("Dial after the browser closed = %v", err)
		}
	}
}

// The extension connects again after a refusal, which its host may still be
// ending, and an acred that it matches then has the name.
func TestHostAfterARefusedOne(t *testing.T) {
	h := Host{Dir: testHome(t), UID: os.Getuid()}
	refused, _ := startHostWith(t, h, Origin, hello{Protocol: protocolVersion - 1, Name: "chromium"})
	time.AfterFunc(lockTimeout/3, func() { _ = refused.in.Close() })
	if _, reply := startHost(t, h, Origin, "chromium"); reply.Error != nil {
		t.Fatalf("hello after a refused one = %v", reply.Error)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, "chromium")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
}

// The browser goes on running the host of the acred from before an update.
func TestDialRefusesAnotherHost(t *testing.T) {
	dir := testHome(t)
	listener, release, err := listen(dir, "chromium", os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = writeFrame(conn, message{Result: json.RawMessage(
			`{"protocol": 1, "name": "chromium", "release": "0.1.0", "acred": "0.2.0"}`)}, fromBrowserLimit)
	}()
	setRelease(t, "0.3.0")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err = Dial(ctx, "chromium")
	if !acrederr.IsCode(err, acrederr.BrowserUnavailable) {
		t.Fatalf("Dial = %v, want %s", err, acrederr.BrowserUnavailable)
	}
	says(t, err.Error(), "0.1.0", "0.2.0", "0.3.0", "update acred", "update the extension", "start the browser again")
}

func TestFillRefusesAnotherPageScript(t *testing.T) {
	dir := testHome(t)
	setRelease(t, "0.3.0")
	other := strings.Repeat("0", 64)
	startHostWith(t, Host{Dir: dir, UID: os.Getuid()}, Origin,
		hello{Protocol: protocolVersion, Script: other, Name: "chromium", Release: "0.2.0"})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, "chromium")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// The refusal comes before anything is asked of the browser or the store.
	_, err = (&fill.Filler{Browser: c}).Fill(ctx, fill.Options{Alias: "site"})
	refusal, ok := errors.AsType[*acrederr.Error](err)
	if !ok || refusal.Code != acrederr.BrowserUnavailable ||
		refusal.Details["browser_script"] != other || refusal.Details["acred_script"] != fill.ScriptDigest() {
		t.Fatalf("Fill = %v, want %s with both digests", err, acrederr.BrowserUnavailable)
	}
	says(t, refusal.Message, "0.2.0", "0.3.0", "update acred", "update the extension")
}

// A connection that is lost says nothing about the document, so a fill must not
// take it for a submit that left the page.
func TestLostConnectionIsNotGone(t *testing.T) {
	dir := testHome(t)
	e, _ := startHost(t, Host{Dir: dir, UID: os.Getuid()}, Origin, "chromium")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, "chromium")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	go func() { // the browser opens a realm, then goes away during a call
		open, err := readFrame(e.out, toBrowserLimit)
		if err != nil {
			return
		}
		_ = writeFrame(e.in, message{ID: open.ID, Result: json.RawMessage(`{}`)}, fromBrowserLimit)
		_, _ = readFrame(e.out, toBrowserLimit)
		_ = e.in.Close()
	}()
	r, err := c.Open(ctx, "1")
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.Call(ctx, "left", nil)
	if errors.Is(err, fill.ErrGone) || !acrederr.IsCode(err, acrederr.BrowserUnavailable) {
		t.Fatalf("Call = %v, want %s and not ErrGone", err, acrederr.BrowserUnavailable)
	}
}

// The host marks its own fill's operations with the tab, which lets them use the
// access the person's click gave there. Nothing from the socket may carry it,
// and a fill that waits must not hold up the socket.
func TestOnlyThePersonsFillCarriesTheTab(t *testing.T) {
	dir := testHome(t)
	person := func(ctx context.Context, request Request, connect func(context.Context) (*Client, error)) (any, error) {
		c, err := connect(ctx)
		if err != nil {
			return nil, err
		}
		defer c.Close()
		return c.Pages(ctx)
	}
	e, _ := startHost(t, Host{Dir: dir, UID: os.Getuid(), Person: person}, Origin, "chromium")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	socket, err := Dial(ctx, "chromium")
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	browserReads := func() (message, socketArgs) {
		t.Helper()
		m, err := readFrame(e.out, toBrowserLimit)
		var args socketArgs
		if err != nil || json.Unmarshal(m.Args, &args) != nil {
			t.Fatalf("the browser read %v, %v", m, err)
		}
		return m, args
	}
	browserWrites := func(m message) {
		t.Helper()
		if err := writeFrame(e.in, m, fromBrowserLimit); err != nil {
			t.Fatal(err)
		}
	}

	// The extension numbers its request as it likes, here as the host will.
	browserWrites(message{ID: 1, Op: opFill, Args: json.RawMessage(`{"tab":"7"}`)})
	own, args := browserReads()
	if own.Op != opPages || args.Tab != "7" {
		t.Fatalf("the fill asked %s with tab %q", own.Op, args.Tab)
	}

	// The socket is served while that waits.
	done := make(chan error, 1)
	go func() {
		_, err := socket.send(ctx, opPages, socketArgs{Tab: "7"})
		if err == nil {
			_, err = socket.send(ctx, opOpen, socketArgs{Page: "7", Tab: "7"})
		}
		done <- err
	}()
	for range 2 {
		m, args := browserReads()
		if args.Tab != "" {
			t.Fatalf("%s from the socket carries the tab", m.Op)
		}
		browserWrites(message{ID: m.ID, Result: json.RawMessage(`{"pages":[]}`)})
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	browserWrites(message{ID: own.ID, Result: json.RawMessage(`{"pages":[]}`)})
	reply, err := readFrame(e.out, toBrowserLimit)
	if err != nil || reply.ID != 1 || reply.Op != "" || reply.Error != nil {
		t.Fatalf("answer to the extension = %+v, %v", reply, err)
	}
}

// A host clears what a fill wrote to a realm that its client will not close:
// one whose connection goes, and every one when the host is signalled, which
// from then on passes nothing of a client. A realm that its client closes is
// left as it is.
func TestStoppedHostAndGoneClientsAreCleared(t *testing.T) {
	dir := testHome(t)
	e, _ := startHost(t, Host{Dir: dir, UID: os.Getuid()}, Origin, "chromium")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	// The browser answers all but a fill, which its page is busy with.
	asked := make(chan string, 16)
	go func() {
		for {
			m, err := readFrame(e.out, toBrowserLimit)
			if err != nil {
				return
			}
			var args socketArgs
			_ = json.Unmarshal(m.Args, &args)
			asked <- strings.TrimSpace(m.Op + " " + args.Op)
			if args.Op != "fill" && m.ID != 0 {
				_ = writeFrame(e.in, message{ID: m.ID, Result: json.RawMessage(`{}`)}, fromBrowserLimit)
			}
		}
	}()
	expect := func(want ...string) {
		t.Helper()
		for _, w := range want {
			select {
			case got := <-asked:
				if got != w {
					t.Fatalf("the browser was asked %q, want %q", got, w)
				}
			case <-ctx.Done():
				t.Fatalf("the browser was not asked %q", w)
			}
		}
	}
	// filling is a client with a realm whose fill is not answered.
	filling := func() (*Client, fill.Realm, chan error) {
		t.Helper()
		c, err := Dial(ctx, "chromium")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		r, err := c.Open(ctx, "1")
		if err != nil {
			t.Fatal(err)
		}
		filled := make(chan error, 1)
		go func() {
			_, err := r.Call(ctx, "fill", nil)
			filled <- err
		}()
		expect("open", "call fill")
		return c, r, filled
	}

	gone, _, _ := filling()
	_ = gone.Close()
	expect("call clear", "close")

	_, closed, _ := filling()
	_ = closed.Close()
	expect("close")

	c, wrote, filled := filling()
	e.stop()
	if err := <-filled; !acrederr.IsCode(err, acrederr.BrowserUnavailable) {
		t.Fatalf("the running fill = %v", err)
	}
	// Whether or not the client is still there to ask for it.
	expect("call clear", "close")
	if _, err := os.Stat(filepath.Join(dir, "chromium.sock")); !os.IsNotExist(err) {
		t.Fatalf("socket of a stopped host: %v", err)
	}
	if _, err := wrote.Call(ctx, "fill", nil); err == nil {
		t.Fatal("a fill after the signal was passed on")
	}
	if _, err := c.Open(ctx, "1"); err == nil {
		t.Fatal("a realm was opened after the signal")
	}
	select {
	case <-e.served:
	case <-ctx.Done():
		t.Fatal("the host did not end")
	}
	select {
	case got := <-asked:
		t.Fatalf("the browser was also asked %q", got)
	default:
	}
}

// Nothing holds the end of a signalled host past its limit: not a browser that
// does not read. Nor does one that is signalled before the extension's greeting
// wait for it.
func TestStoppedHostEndsInBoundedTime(t *testing.T) {
	signalled, signal := context.WithCancel(t.Context())
	signal()
	silent, browser := io.Pipe()
	defer browser.Close()
	early := Host{Dir: testHome(t), UID: os.Getuid()}
	ended := make(chan error, 1)
	go func() { ended <- early.Serve(signalled, Origin, silent, io.Discard) }()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatalf("Serve signalled before the greeting = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the signalled host waits for the greeting")
	}

	for _, wrote := range []bool{false, true} {
		e, _ := startHost(t, Host{Dir: testHome(t), UID: os.Getuid()}, Origin, "chromium")
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		c, err := Dial(ctx, "chromium")
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		// The browser answers the open, and reads nothing more.
		go func() {
			open, err := readFrame(e.out, toBrowserLimit)
			if err == nil {
				_ = writeFrame(e.in, message{ID: open.ID, Result: json.RawMessage(`{}`)}, fromBrowserLimit)
			}
		}()
		r, err := c.Open(ctx, "1")
		if err != nil {
			t.Fatal(err)
		}
		if wrote {
			go func() { _, _ = r.Call(ctx, "fill", nil) }()
			time.Sleep(100 * time.Millisecond) // until its write blocks
		}
		start := time.Now()
		e.stop()
		select {
		case <-e.served:
		case <-time.After(stopTimeout + 2*time.Second):
			t.Fatalf("with a fill %t: the host did not end in %s", wrote, time.Since(start))
		}
	}
}

// A fill can be waiting for a code when the browser goes. The host must end it,
// not wait it out.
func TestHostEndsAWaitingFill(t *testing.T) {
	dir := testHome(t)
	waiting := make(chan struct{})
	person := func(ctx context.Context, _ Request, _ func(context.Context) (*Client, error)) (any, error) {
		close(waiting)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	e, _ := startHost(t, Host{Dir: dir, UID: os.Getuid(), Person: person}, Origin, "chromium")
	if err := writeFrame(e.in, message{ID: 2, Op: opFill, Args: json.RawMessage(`{"tab":"7"}`)}, fromBrowserLimit); err != nil {
		t.Fatal(err)
	}
	<-waiting
	go func() { _, _ = io.Copy(io.Discard, e.out) }()
	_ = e.in.Close()
	select {
	case <-e.served:
	case <-time.After(5 * time.Second):
		t.Fatal("the host waits for the fill")
	}
}
