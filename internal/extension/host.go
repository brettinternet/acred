package extension

import (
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
	// stopTimeout bounds how long a signalled host lasts for its fills to clear
	// what they wrote. A page that does not answer holds a clearing for the call
	// deadline of fill, which is half of this.
	stopTimeout = 10 * time.Second
	stopping    = "the native host is stopping"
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
}

type relay struct {
	uid     int
	name    string // the instance's
	welcome json.RawMessage
	served  sync.WaitGroup // the connections' goroutines
	filling sync.WaitGroup // open realms that a fill has written to

	writeMu sync.Mutex
	browser io.Writer
	broken  chan struct{} // closed when the browser cannot be written to
	breaks  sync.Once

	mu      sync.Mutex
	nextID  int64
	pending map[int64]request
	conns   map[*hostConn]bool
	stopped bool // by a signal: only what clears a page still passes
	closed  bool // no more connections are admitted
	socket  int  // connections from the socket
}

// request is one the browser has not answered.
type request struct {
	conn  *hostConn
	id    int64 // the one the connection gave it
	op    string
	realm string
	clear bool // a call that clears what a fill wrote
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
// ends first, it gives up the socket, then lasts up to stopTimeout longer for
// the running fills to clear what they wrote. Before the greeting it has neither,
// and ends at once.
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
	if greeting.Protocol != protocolVersion {
		return refuse(errors.New("acred and its extension are different versions; update both"))
	}
	welcome, err := json.Marshal(greeting)
	if err != nil {
		return err
	}
	listener, release, err := listen(h.Dir, greeting.Name, h.UID)
	if err != nil {
		return refuse(err)
	}
	release = sync.OnceFunc(release)

	r := &relay{
		uid: h.UID, name: greeting.Name, welcome: welcome, browser: out, broken: make(chan struct{}),
		pending: map[int64]request{}, conns: map[*hostConn]bool{},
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
	abandoned := false
	select {
	case err = <-ended:
		if errors.Is(err, io.EOF) {
			err = nil
		}
	case <-ctx.Done():
		err = nil
		// The next host can have the name while this one clears.
		release()
		select {
		case <-r.stop(&person):
		case <-ended: // nothing can be cleared without the browser
		case <-r.broken:
		case <-time.After(stopTimeout):
			abandoned = true
		}
	case <-r.broken:
		err = errors.New("cannot write to the browser")
	}
	release()
	endPerson()
	r.mu.Lock()
	r.closed = true
	for c := range r.conns {
		c.close()
	}
	r.mu.Unlock()
	// What did not end in time may never do so.
	if !abandoned {
		person.Wait()
		r.served.Wait()
	}
	return err
}

// stop fails every request that does not clear a page, now and from here on, so
// that each running fill ends and clears as it does when a call fails. The
// channel closes once the person's requests have ended and no realm that a fill
// wrote to is open.
func (r *relay) stop(person *sync.WaitGroup) <-chan struct{} {
	r.mu.Lock()
	r.stopped = true
	for id, p := range r.pending {
		if p.clear || p.op == opClose {
			continue
		}
		delete(r.pending, id)
		p.conn.pending--
		p.conn.send(message{ID: p.id, Error: &wireError{Code: acrederr.BrowserUnavailable, Message: stopping}})
	}
	r.mu.Unlock()
	done := make(chan struct{})
	go func() {
		person.Wait()
		r.filling.Wait()
		close(done)
	}()
	return done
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
		realms := slices.Collect(maps.Keys(c.realms))
		for _, wrote := range c.realms {
			if wrote {
				r.filling.Done()
			}
		}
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

	out, code, text := r.admit(c, m, args)
	if code != "" {
		refuse(code, text)
		return
	}
	if out.ID == 0 {
		return
	}
	if err := r.toBrowser(out); err != nil {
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
	clears := m.Op == opCall && args.Op == "clear"
	if r.stopped && !clears && m.Op != opClose {
		return out, acrederr.BrowserUnavailable, stopping
	}
	switch m.Op {
	case opPages:
		forwarded = socketArgs{Origins: args.Origins}
	case opOpen:
		if len(c.realms) >= maxRealms {
			return out, acrederr.BrowserUnavailable, "too many realms are open on this connection"
		}
		r.nextID++
		forwarded = socketArgs{Page: args.Page, Realm: strconv.FormatInt(r.nextID, 10)}
		c.realms[forwarded.Realm] = false
	case opCall, opClose:
		wrote, open := c.realms[args.Realm]
		if !open {
			return out, acrederr.NotPermitted, "this connection has no such realm"
		}
		forwarded = socketArgs{Realm: args.Realm}
		if m.Op == opCall {
			forwarded.Op, forwarded.Arg = args.Op, args.Arg
			// "fill" is the operation that writes secrets to the page.
			if args.Op == "fill" && !wrote {
				c.realms[args.Realm] = true
				r.filling.Add(1)
			}
		} else {
			if wrote {
				r.filling.Done()
			}
			delete(c.realms, args.Realm)
		}
	default:
		return out, acrederr.NotPermitted, "the socket carries only pages, open, call, and close"
	}
	if m.Op == opPages || m.Op == opOpen {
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
	r.pending[r.nextID] = request{conn: c, id: m.ID, op: m.Op, realm: forwarded.Realm, clear: clears}
	return message{ID: r.nextID, Op: m.Op, Args: data}, "", ""
}

func (r *relay) toBrowser(m message) error {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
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
	if ok {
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
			list.Pages[i].URL = fill.RedactURL(list.Pages[i].URL)
		}
		answer.Result, _ = json.Marshal(list)
	}
	p.conn.send(answer)
}
