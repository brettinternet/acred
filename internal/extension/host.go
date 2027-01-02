package extension

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
)

const (
	maxConns   = 16
	maxRealms  = 32 // of one connection
	maxPending = 32 // of one connection
	// sendTimeout ends a connection whose other end does not read.
	sendTimeout = 5 * time.Second
	// stopTimeout bounds the whole end of a host, with all it waits for.
	stopTimeout = 10 * time.Second
	// clearTimeout is how long the host waits for a page to answer its clearing,
	// as long as the call deadline of fill.
	clearTimeout = 5 * time.Second
	stopping     = "the native host is stopping"
)

// errNameInUse is a second instance asking for the name of a live one.
var errNameInUse = errors.New("another browser already uses this name; give one of them another name")

// Host is the native messaging host of one browser: a relay between the
// extension and the processes of one user, which also answers the extension.
type Host struct {
	Dir string // the socket directory
	UID int    // the only user served
	// Person answers what a person asks from the extension. connect reaches the
	// browser for a fill in their tab. An error's code and details are those of
	// an *acrederr.Error.
	Person func(ctx context.Context, request Request, connect func(context.Context) (*Client, error)) (any, error)
	// Ending, if set, is called as soon as a host that greeted the browser
	// begins to end, before it waits for anything.
	Ending func()
}

type relay struct {
	uid     int
	name    string // the instance's
	welcome json.RawMessage
	served  sync.WaitGroup // the connections' goroutines
	// clearing is the realms the host is clearing itself, and cleared is closed
	// once a stopped host has done all of them.
	clearing sync.WaitGroup
	cleared  chan struct{}

	// writeMu also keeps a request's admission and its write together, so that
	// what the host sends itself about a realm follows all it passed on.
	writeMu sync.Mutex
	browser io.Writer
	gone    chan struct{} // closed when the browser cannot be read from
	broken  chan struct{} // closed when the browser cannot be written to
	breaks  sync.Once

	mu      sync.Mutex
	nextID  int64
	pending map[int64]request
	conns   map[*hostConn]bool
	stopped bool // by a signal: nothing of the connections passes
	closed  bool // no more connections are admitted
	socket  int  // connections from the socket
}

// request is one the browser has not answered: a connection's, or the host's own
// clearing, which has answered and no conn.
type request struct {
	conn     *hostConn
	id       int64 // the one the connection gave it
	op       string
	realm    string
	answered chan struct{} // closed with the browser's answer
}

type hostConn struct {
	conn    net.Conn
	out     chan message
	done    chan struct{}
	once    sync.Once
	tab     string          // of the host's own connection, for a fill there
	realms  map[string]bool // whether a fill wrote there; guarded by relay.mu
	pending int             // guarded by relay.mu
}

// Serve runs the host for the caller the browser named, over the browser's
// native messaging streams, until the browser closes them or ctx ends. When ctx
// ends first, it gives up the socket, clears what the running fills wrote, and
// ends. Its end takes stopTimeout at the most. Before the greeting it has
// neither socket nor fill, and ends at once. An extension of another protocol is
// refused, and until the same end the socket says only that.
func (h Host) Serve(ctx context.Context, caller string, in io.Reader, out io.Writer) error {
	if caller != Origin {
		return errors.New("refusing a caller that is not the acred extension")
	}
	// Not waited for: a read of the browser's stream cannot be interrupted.
	var first message
	var err error
	greeted := make(chan struct{})
	go func() {
		first, err = readFrame(in, fromBrowserLimit)
		close(greeted)
	}()
	select {
	case <-ctx.Done():
		return nil
	case <-greeted:
	}
	if err != nil {
		return err
	}
	var greeting hello
	if first.Op != opHello || json.Unmarshal(first.Args, &greeting) != nil {
		return errors.New("the first message is not a hello")
	}
	refuse := func(err error) error {
		refusal := &wireError{Code: acrederr.BrowserUnavailable, Message: err.Error()}
		_ = writeFrame(out, message{ID: first.ID, Error: refusal}, toBrowserLimit)
		return err
	}
	greeting.Acred = Release
	welcome, err := json.Marshal(greeting)
	if err != nil {
		return err
	}
	var differ error
	if greeting.Protocol != protocolVersion {
		m := mismatch(greeting)
		differ = errors.New(m.message + "; " + m.Fix)
	}
	listener, release, err := listen(h.Dir, greeting.Name, h.UID)
	if err != nil {
		// Without a socket, only the popup can say how they differ.
		return refuse(cmp.Or(differ, err))
	}
	release = sync.OnceFunc(release)
	if differ != nil {
		defer release()
		go h.tellRefused(listener, welcome, differ)
		_ = refuse(differ)
		waitForEnd(ctx, in)
		return differ
	}

	r := &relay{
		uid: h.UID, name: greeting.Name, welcome: welcome, browser: out, broken: make(chan struct{}),
		pending: map[int64]request{}, conns: map[*hostConn]bool{},
		gone: make(chan struct{}), cleared: make(chan struct{}),
	}
	_ = r.toBrowser(message{ID: first.ID, Result: welcome})

	r.served.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			if r.add(conn) == nil {
				_ = conn.Close()
			}
		}
	})

	// What the person asked for ends with the host.
	personCtx, endPerson := context.WithCancel(ctx)
	defer endPerson()
	var person sync.WaitGroup
	// Not waited for: a read of the browser's stream cannot be interrupted.
	ended := make(chan error, 1)
	go func() {
		for {
			m, err := readFrame(in, fromBrowserLimit)
			if err != nil {
				close(r.gone)
				ended <- err
				return
			}
			if m.Op == "" {
				r.answer(m)
				continue
			}
			// A fill can take a minute, and needs this loop for its answers.
			r.mu.Lock()
			if !r.closed && !r.stopped {
				person.Go(func() { r.answerPerson(personCtx, h, m) })
			}
			r.mu.Unlock()
		}
	}()
	signalled := false
	select {
	case err = <-ended:
		if errors.Is(err, io.EOF) {
			err = nil
		}
	case <-ctx.Done():
		err, signalled = nil, true
	case <-r.broken:
		err = errors.New("cannot write to the browser")
	}
	// The next host can have the name while this one ends.
	release()
	if h.Ending != nil {
		h.Ending()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if signalled {
			r.stop()
		}
		endPerson()
		r.mu.Lock()
		r.closed = true
		for c := range r.conns {
			c.close()
		}
		r.mu.Unlock()
		person.Wait()
		r.served.Wait()
	}()
	// A page, a command, or a browser that does not read may hold that for ever.
	select {
	case <-done:
	case <-time.After(stopTimeout):
	}
	return err
}

// tellRefused answers each connection, until the listener is closed, with the
// releases that do not match, and reads nothing of it. It passes nothing on.
func (h Host) tellRefused(listener net.Listener, welcome json.RawMessage, differ error) {
	m := message{Result: welcome, Error: &wireError{Code: acrederr.BrowserUnavailable, Message: differ.Error()}}
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		if checkPeer(conn, h.UID) == nil {
			_ = conn.SetWriteDeadline(time.Now().Add(sendTimeout))
			_ = writeFrame(conn, m, fromBrowserLimit)
		}
		_ = conn.Close()
	}
}

// waitForEnd waits until the browser closes its stream, dropping what it sends,
// or ctx ends.
func waitForEnd(ctx context.Context, in io.Reader) {
	// Not waited for: a read of the browser's stream cannot be interrupted.
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		_, _ = io.Copy(io.Discard, in)
	}()
	select {
	case <-closed:
	case <-ctx.Done():
	}
}

// stop takes the fills of a signalled host out of their clients' hands, which may
// be dead or stopped: it fails what is in flight, passes nothing more of any
// connection, and clears and closes every open realm that a fill wrote to.
func (r *relay) stop() {
	r.mu.Lock()
	r.stopped = true
	for id, p := range r.pending {
		if p.conn == nil {
			continue
		}
		delete(r.pending, id)
		p.conn.pending--
		p.conn.send(message{ID: p.id, Error: &wireError{Code: acrederr.BrowserUnavailable, Message: stopping}})
	}
	for c := range r.conns {
		r.clearWritten(c)
	}
	r.mu.Unlock()
	r.clearing.Wait()
	close(r.cleared)
}

// clearWritten takes from c the realms that a fill wrote to and clears them. The
// caller holds r.mu.
func (r *relay) clearWritten(c *hostConn) {
	for realm, wrote := range c.realms {
		if wrote {
			delete(c.realms, realm)
			r.clearing.Go(func() { r.clear(realm) })
		}
	}
}

// clear has the page empty what a fill wrote in realm, waits for its answer as a
// client does, and closes the realm.
func (r *relay) clear(realm string) {
	select {
	case <-r.gone: // there is nobody to send it to
		return
	default:
	}
	args, err := json.Marshal(socketArgs{Realm: realm, Op: "clear", Arg: json.RawMessage(`{}`)})
	if err != nil {
		return
	}
	answered := make(chan struct{})
	r.mu.Lock()
	r.nextID++
	id := r.nextID
	r.pending[id] = request{answered: answered}
	r.mu.Unlock()
	if r.toBrowser(message{ID: id, Op: opCall, Args: args}) != nil {
		return
	}
	select {
	case <-answered:
	case <-r.gone:
	case <-r.broken:
	case <-time.After(clearTimeout):
	}
	r.closeRealm(realm)
}

// add admits and serves a connection of the served user, or returns nil.
func (r *relay) add(conn net.Conn) *hostConn {
	if checkPeer(conn, r.uid) != nil {
		return nil
	}
	return r.admitConn(conn, "")
}

// admitConn serves a connection: one of the socket's, or with a tab, the host's
// own, which does not count against the socket's. A stopped host takes none.
func (r *relay) admitConn(conn net.Conn, tab string) *hostConn {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.stopped || tab == "" && r.socket >= maxConns {
		return nil
	}
	c := &hostConn{
		conn: conn, out: make(chan message, maxPending+1), done: make(chan struct{}),
		tab: tab, realms: map[string]bool{},
	}
	r.conns[c] = true
	if tab == "" {
		r.socket++
	}
	r.served.Go(func() { r.write(c) })
	r.served.Go(func() { r.serve(c) })
	return c
}

func (c *hostConn) close() {
	c.once.Do(func() {
		close(c.done)
		_ = c.conn.Close()
	})
}

// send queues an answer. A connection too far behind is closed.
func (c *hostConn) send(m message) {
	select {
	case c.out <- m:
	default:
		c.close()
	}
}

// write greets the connection, then writes its answers.
func (r *relay) write(c *hostConn) {
	defer c.close()
	m := message{Result: r.welcome}
	for {
		_ = c.conn.SetWriteDeadline(time.Now().Add(sendTimeout))
		if writeFrame(c.conn, m, fromBrowserLimit) != nil {
			return
		}
		select {
		case m = <-c.out:
		case <-c.done:
			return
		}
	}
}

// serve reads one connection's requests until it ends, then closes its realms.
func (r *relay) serve(c *hostConn) {
	defer func() {
		c.close()
		r.mu.Lock()
		delete(r.conns, c)
		if c.tab == "" {
			r.socket--
		}
		maps.DeleteFunc(r.pending, func(_ int64, p request) bool { return p.conn == c })
		// A client that goes without closing a realm may be one that was killed
		// in a fill.
		r.clearWritten(c)
		realms := slices.Collect(maps.Keys(c.realms))
		r.mu.Unlock()
		for _, realm := range realms {
			r.closeRealm(realm)
		}
	}()
	for {
		// A request is as short as the browser takes.
		m, err := readFrame(c.conn, toBrowserLimit)
		if err != nil {
			return
		}
		r.forward(c, m)
	}
}

// forward sends one request of c to the browser, if it is one the socket carries.
// No refusal repeats any part of it.
func (r *relay) forward(c *hostConn, m message) {
	refuse := func(code, text string) {
		c.send(message{ID: m.ID, Error: &wireError{Code: code, Message: text}})
	}
	var args socketArgs
	if len(m.Args) > 0 && json.Unmarshal(m.Args, &args) != nil {
		refuse(acrederr.NotPermitted, "the arguments are not those of an operation of the socket")
		return
	}

	r.writeMu.Lock()
	out, code, text := r.admit(c, m, args)
	var err error
	if code == "" && out.ID != 0 {
		err = r.writeLocked(out)
	}
	r.writeMu.Unlock()
	if code != "" {
		refuse(code, text)
		return
	}
	if err != nil {
		r.answer(message{ID: out.ID, Error: &wireError{
			Code: acrederr.BrowserUnavailable, Message: "the request could not be sent to the browser",
		}})
	}
}

// admit records a request and returns what to send the browser for it, or why
// it is refused. A zero message is nothing to send.
func (r *relay) admit(c *hostConn, m message, args socketArgs) (out message, code, text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var forwarded socketArgs
	if r.stopped {
		return out, acrederr.BrowserUnavailable, stopping
	}
	switch m.Op {
	case opPages:
		forwarded = socketArgs{Origins: args.Origins}
	case opFrames:
		forwarded = socketArgs{Page: args.Page}
	case opCreate:
		// For a connection to the socket alone. Only where to go is passed on.
		if c.tab != "" {
			return out, acrederr.NotPermitted, "a fill from the browser opens no tab"
		}
		forwarded = socketArgs{URL: fill.PersonURL(args.URL)}
	case opOpen:
		if len(c.realms) >= maxRealms {
			return out, acrederr.BrowserUnavailable, "too many realms are open on this connection"
		}
		r.nextID++
		forwarded = socketArgs{Page: args.Page, Frame: args.Frame, Realm: strconv.FormatInt(r.nextID, 10)}
		c.realms[forwarded.Realm] = false
	case opCall, opClose:
		wrote, open := c.realms[args.Realm]
		if !open {
			return out, acrederr.NotPermitted, "this connection has no such realm"
		}
		forwarded = socketArgs{Realm: args.Realm}
		if m.Op == opCall {
			forwarded.Op, forwarded.Arg, forwarded.Main = args.Op, args.Arg, args.Main
			// "fill" is the operation that writes secrets to the page.
			c.realms[args.Realm] = wrote || args.Op == "fill"
		} else {
			delete(c.realms, args.Realm)
		}
	default:
		return out, acrederr.NotPermitted, "the socket carries only pages, frames, create, open, call, and close"
	}
	if m.Op == opPages || m.Op == opFrames || m.Op == opOpen {
		forwarded.Tab = c.tab
	}
	data, err := json.Marshal(forwarded)
	if err != nil {
		return out, acrederr.NotPermitted, "the arguments are not those of an operation of the socket"
	}
	if c.pending >= maxPending {
		c.close()
		return out, "", ""
	}
	c.pending++
	r.nextID++
	r.pending[r.nextID] = request{conn: c, id: m.ID, op: m.Op, realm: forwarded.Realm}
	return message{ID: r.nextID, Op: m.Op, Args: data}, "", ""
}

func (r *relay) toBrowser(m message) error {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	return r.writeLocked(m)
}

// writeLocked writes one message to the browser. The caller holds writeMu.
func (r *relay) writeLocked(m message) error {
	err := writeFrame(r.browser, m, toBrowserLimit)
	// A message too long was not written at all; any other failure ends the host.
	if err != nil && !errors.Is(err, errTooLong) {
		r.breaks.Do(func() { close(r.broken) })
	}
	return err
}

func (r *relay) closeRealm(realm string) {
	args, err := json.Marshal(socketArgs{Realm: realm})
	if err != nil {
		return
	}
	// Nobody waits for the answer to ID 0.
	_ = r.toBrowser(message{Op: opClose, Args: args})
}

// answer passes an answer of the browser to the connection that asked.
func (r *relay) answer(m message) {
	r.mu.Lock()
	p, ok := r.pending[m.ID]
	if ok && p.conn == nil {
		delete(r.pending, m.ID)
		close(p.answered)
		ok = false
	} else if ok {
		delete(r.pending, m.ID)
		p.conn.pending--
		if p.op == opOpen && m.Error != nil {
			delete(p.conn.realms, p.realm)
		}
	}
	r.mu.Unlock()
	if !ok {
		return
	}
	answer := message{ID: p.id, Result: m.Result, Error: m.Error}
	switch {
	case m.Error != nil:
	case p.op == opOpen:
		answer.Result, _ = json.Marshal(socketArgs{Realm: p.realm})
	case p.op == opPages:
		var list pageList
		if json.Unmarshal(m.Result, &list) != nil {
			answer = message{ID: p.id, Error: &wireError{
				Code: acrederr.BrowserUnavailable, Message: "the browser listed no pages that acred can read",
			}}
			break
		}
		// A form submitted by GET leaves the password or code in the URL.
		for i := range list.Pages {
			list.Pages[i].URL = fill.PersonURL(list.Pages[i].URL)
		}
		answer.Result, _ = json.Marshal(list)
	}
	p.conn.send(answer)
}
