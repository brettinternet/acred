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
	if !acrederr.IsCode(err, acrederr.BrowserUnavailable) ||
		!strings.Contains(err.Error(), other) || !strings.Contains(err.Error(), fill.ScriptDigest()) {
		t.Fatalf("Fill = %v, want %s naming both digests", err, acrederr.BrowserUnavailable)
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
