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
	return startHostRunning(t, h, caller, name, fill.ScriptDigest())
}

// startHostRunning is startHost for an extension with the given page script.
func startHostRunning(t *testing.T, h Host, caller, name, script string) (*fakeExtension, message) {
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
	args, err := json.Marshal(hello{Protocol: protocolVersion, Script: script, Name: name})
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
	startHost(t, Host{Dir: dir, UID: os.Getuid()}, Origin, "chromium")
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
		{opHello, socketArgs{}},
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

func TestFillRefusesAnotherPageScript(t *testing.T) {
	dir := testHome(t)
	other := strings.Repeat("0", 64)
	startHostRunning(t, Host{Dir: dir, UID: os.Getuid()}, Origin, "chromium", other)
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

// A signalled host lasts for the fills that wrote to a page, and passes the
// browser nothing of them but what clears it. It waits for no fill once the
// browser is gone, and for none that wrote nothing. Nor does one that is
// signalled before the extension's greeting wait for it.
func TestStoppedHostPassesOnlyWhatClears(t *testing.T) {
	dir := testHome(t)
	signalled, signal := context.WithCancel(t.Context())
	signal()
	silent, browser := io.Pipe()
	defer browser.Close()
	ended := make(chan error, 1)
	go func() { ended <- Host{Dir: dir, UID: os.Getuid()}.Serve(signalled, Origin, silent, io.Discard) }()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatalf("Serve signalled before the greeting = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the signalled host waits for the greeting")
	}
	e, _ := startHost(t, Host{Dir: dir, UID: os.Getuid()}, Origin, "chromium")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, "chromium")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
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
			asked <- m.Op + " " + args.Op
			if args.Op != "fill" {
				_ = writeFrame(e.in, message{ID: m.ID, Result: json.RawMessage(`{}`)}, fromBrowserLimit)
			}
		}
	}()
	open := func() fill.Realm {
		t.Helper()
		r, err := c.Open(ctx, "1")
		if err != nil {
			t.Fatal(err)
		}
		<-asked
		return r
	}
	wrote, unwritten := open(), open()
	filled := make(chan error, 1)
	go func() {
		_, err := wrote.Call(ctx, "fill", nil)
		filled <- err
	}()
	<-asked

	e.stop()
	if err := <-filled; !acrederr.IsCode(err, acrederr.BrowserUnavailable) {
		t.Fatalf("the running fill = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "chromium.sock")); !os.IsNotExist(err) {
		t.Fatalf("socket of a stopped host: %v", err)
	}
	if _, err := unwritten.Call(ctx, "fill", nil); !acrederr.IsCode(err, acrederr.BrowserUnavailable) {
		t.Fatalf("a fill after the signal = %v", err)
	}
	if _, err := wrote.Call(ctx, "clear", nil); err != nil {
		t.Fatalf("clear = %v", err)
	}
	if got := <-asked; got != "call clear" {
		t.Fatalf("the browser was asked %q, want the clear alone", got)
	}
	select {
	case <-e.served:
		t.Fatal("the host ended with the realm of the fill open")
	case <-time.After(100 * time.Millisecond):
	}
	_ = e.in.Close()
	select {
	case <-e.served:
	case <-time.After(2 * time.Second):
		t.Fatal("the host waits although the browser is gone")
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
