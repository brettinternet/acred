package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
)

// closeTimeout bounds the best-effort close of a realm.
const closeTimeout = 2 * time.Second

var errClosed = errors.New("extension connection closed")

// ErrVersion is a host of another build of acred: the one the browser goes on
// running after acred is updated, or a newer one than this acred.
var ErrVersion = errors.New("the extension and its host are of another version of acred than this one")

var (
	_ fill.Browser = (*Client)(nil)
	_ fill.Access  = (*Client)(nil)
	_ fill.Framed  = (*Client)(nil)
	_ fill.Realm   = (*realm)(nil)

	_ fill.MainWorld = (*realm)(nil)
	_ fill.Opener    = (*Client)(nil)
	_ fill.Started   = (*Client)(nil)
)

// Client is a connection to the browser of one instance. It implements
// fill.Browser.
type Client struct {
	name     string
	conn     net.Conn
	greeting hello
	// Started is the page that the browser was started on for this connection.
	Started string

	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan message
	err     error
}

// Fix is what to do about a Dial that failed with err.
func Fix(err error) string {
	if errors.Is(err, ErrVersion) {
		return "update whichever is older, the extension or acred, reload an unpacked extension " +
			"on the browser's extensions page, and start the browser again"
	}
	return connectFix
}

// connectFix is what to do when no browser answers. The popup knows of causes
// that acred cannot, such as a host that refused the extension's protocol.
const connectFix = "start the browser in which the acred extension has that name, after `acred extension install`; " +
	"the extension's popup shows why a browser is not connected"

// Unavailable is a browser_unavailable failure that says which instance is bound.
func Unavailable(name string, err error, message string) *acrederr.Error {
	return &acrederr.Error{
		Code:    acrederr.BrowserUnavailable,
		Message: fmt.Sprintf("no browser connection through extension %q: %s", name, message),
		Details: map[string]any{"extension": name},
		Err:     err,
	}
}

// Dial connects to the instance with the given name.
func Dial(ctx context.Context, name string) (*Client, error) {
	c := &Client{name: name, pending: map[int64]chan message{}}
	if err := c.dial(ctx); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, Unavailable(name, err, err.Error()+"; "+Fix(err))
	}
	go c.read()
	return c, nil
}

// dial connects and reads the host's greeting.
func (c *Client) dial(ctx context.Context) (err error) {
	dir, err := SocketDir()
	if err != nil {
		return err
	}
	path, err := socketPath(dir, c.name)
	if err != nil {
		return err
	}
	uid := os.Getuid()
	if err := checkDir(dir, uid); err != nil {
		return err
	}
	if c.conn, err = (&net.Dialer{}).DialContext(ctx, "unix", path); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = c.conn.Close()
		}
	}()
	if err := checkPeer(c.conn, uid); err != nil {
		return err
	}
	return c.greet(ctx)
}

// greet reads the host's greeting, the first message of a connection.
func (c *Client) greet(ctx context.Context) error {
	stop := context.AfterFunc(ctx, func() { _ = c.conn.SetReadDeadline(time.Unix(1, 0)) })
	first, err := readFrame(c.conn, fromBrowserLimit)
	if !stop() {
		return context.Cause(ctx)
	}
	if err != nil {
		return fmt.Errorf("no greeting from the host: %w", err)
	}
	if json.Unmarshal(first.Result, &c.greeting) != nil || c.greeting.Protocol != protocolVersion {
		return ErrVersion
	}
	return nil
}

// Close closes the connection, which closes its realms.
func (c *Client) Close() error { return c.conn.Close() }

// ScriptDigest is the one the extension reported of the scripts it runs.
func (c *Client) ScriptDigest() string { return c.greeting.Script }

// Product is how the browser names itself.
func (c *Client) Product(context.Context) (string, error) { return c.greeting.Product, nil }

func (c *Client) read() {
	for {
		m, err := readFrame(c.conn, fromBrowserLimit)
		c.mu.Lock()
		if err != nil {
			c.err = errClosed
			for id, ch := range c.pending {
				delete(c.pending, id)
				close(ch)
			}
			c.mu.Unlock()
			return
		}
		if ch, ok := c.pending[m.ID]; ok {
			delete(c.pending, m.ID)
			ch <- m
		}
		c.mu.Unlock()
	}
}

// send asks the host for one operation. A refusal comes back as *acrederr.Error.
func (c *Client) send(ctx context.Context, op string, args socketArgs) (json.RawMessage, error) {
	data, err := json.Marshal(args)
	if err != nil {
		return nil, fmt.Errorf("encode %s arguments: invalid value", op)
	}
	ch := make(chan message, 1)
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return nil, c.err
	}
	c.nextID++
	id := c.nextID
	c.pending[id] = ch
	c.mu.Unlock()
	forget := func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}

	c.writeMu.Lock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(sendTimeout))
	err = writeFrame(c.conn, message{ID: id, Op: op, Args: data}, toBrowserLimit)
	c.writeMu.Unlock()
	if err != nil {
		forget()
		return nil, errClosed
	}
	select {
	case m, ok := <-ch:
		switch {
		case !ok:
			return nil, errClosed
		case m.Error != nil:
			return nil, &acrederr.Error{Code: m.Error.Code, Message: m.Error.Message, Details: m.Error.Details}
		}
		return m.Result, nil
	case <-ctx.Done():
		forget()
		return nil, ctx.Err()
	}
}

// lost maps a lost connection to browser_unavailable.
func (c *Client) lost(err error) error {
	if errors.Is(err, errClosed) {
		return Unavailable(c.name, err, "the connection closed")
	}
	return err
}

func (c *Client) list(ctx context.Context, origins []string) (pageList, error) {
	var list pageList
	result, err := c.send(ctx, opPages, socketArgs{Origins: origins})
	if err != nil {
		return list, c.lost(err)
	}
	if err := json.Unmarshal(result, &list); err != nil {
		return list, Unavailable(c.name, err, "the host listed no pages")
	}
	return list, nil
}

// Pages returns the tabs the extension has access to.
func (c *Client) Pages(ctx context.Context) ([]fill.Page, error) {
	list, err := c.list(ctx, nil)
	if err != nil {
		return nil, err
	}
	pages := make([]fill.Page, len(list.Pages))
	for i, p := range list.Pages {
		pages[i] = fill.Page{ID: p.ID, URL: p.URL}
	}
	return pages, nil
}

// Permitted refuses with not_permitted when the extension has access to none of
// the origins, so that no tab of them can be listed.
func (c *Client) Permitted(ctx context.Context, origins []string) error {
	list, err := c.list(ctx, origins)
	if err != nil || list.Permitted {
		return err
	}
	return &acrederr.Error{
		Code: acrederr.NotPermitted,
		Message: "the acred extension has no access to the account's sites; " +
			"open one in the browser, click the acred button, and allow the site",
		Details: map[string]any{"extension": c.name, "origins": origins},
	}
}

// StartedOn is the page that the browser was started on, if it was.
func (c *Client) StartedOn() string { return c.Started }

// NewTab opens address, which must be on a site the extension has access to, in
// a new tab and returns the tab's ID.
func (c *Client) NewTab(ctx context.Context, address string) (string, error) {
	result, err := c.send(ctx, opCreate, socketArgs{URL: address})
	if err != nil {
		return "", c.lost(err)
	}
	var created socketArgs
	if err := json.Unmarshal(result, &created); err != nil || created.Page == "" {
		return "", Unavailable(c.name, err, "the host opened no tab")
	}
	return created.Page, nil
}

// Open opens a realm in the tab's main frame.
func (c *Client) Open(ctx context.Context, pageID string) (fill.Realm, error) {
	return c.open(ctx, socketArgs{Page: pageID})
}

// Frames lists the documents below the tab's main frame that the extension has
// access to.
func (c *Client) Frames(ctx context.Context, pageID string) ([]string, error) {
	result, err := c.send(ctx, opFrames, socketArgs{Page: pageID})
	if err != nil {
		return nil, c.realmErr(err)
	}
	var listed frameList
	if err := json.Unmarshal(result, &listed); err != nil {
		return nil, Unavailable(c.name, err, "the host listed no frames")
	}
	return listed.Frames, nil
}

// OpenFrame opens a realm in a document that Frames listed.
func (c *Client) OpenFrame(ctx context.Context, pageID, frame string) (fill.Realm, error) {
	return c.open(ctx, socketArgs{Page: pageID, Frame: frame})
}

func (c *Client) open(ctx context.Context, args socketArgs) (fill.Realm, error) {
	result, err := c.send(ctx, opOpen, args)
	if err != nil {
		return nil, c.realmErr(err)
	}
	var opened socketArgs
	if err := json.Unmarshal(result, &opened); err != nil {
		return nil, Unavailable(c.name, err, "the host opened no realm")
	}
	return &realm{c: c, id: opened.Realm}, nil
}

// realmErr maps a document or tab that went away to fill.ErrGone. A lost
// connection says nothing about the document, which may still hold what was
// filled, so it is never ErrGone.
func (c *Client) realmErr(err error) error {
	refused, _ := errors.AsType[*acrederr.Error](err)
	switch {
	// An error page is there to stay, unlike a document that is being replaced.
	case refused != nil && refused.Details["error_page"] == true:
		return fill.ErrorPage()
	case acrederr.IsCode(err, acrederr.Navigated):
		return fmt.Errorf("%w: %s", fill.ErrGone, err.Error())
	case errors.Is(err, errClosed):
		return Unavailable(c.name, fmt.Errorf("%w: %w", fill.ErrLost, err), "the connection closed")
	}
	return err
}

type realm struct {
	c    *Client
	id   string
	once sync.Once
}

// Call runs an operation of the page script.
func (r *realm) Call(ctx context.Context, op string, arg any) (json.RawMessage, error) {
	return r.call(ctx, op, arg, false)
}

// Main returns a realm for the passkey script in the page's own world, in the
// document this realm was opened in and no other.
func (r *realm) Main(context.Context) (fill.Realm, error) { return mainRealm{r}, nil }

// mainRealm is closed with the realm it came from.
type mainRealm struct{ world *realm }

func (m mainRealm) Call(ctx context.Context, op string, arg any) (json.RawMessage, error) {
	return m.world.call(ctx, op, arg, true)
}

func (m mainRealm) Close() error { return nil }

func (r *realm) call(ctx context.Context, op string, arg any, main bool) (json.RawMessage, error) {
	data, err := json.Marshal(arg)
	if err != nil {
		return nil, fmt.Errorf("encode %s argument: invalid value", op)
	}
	result, err := r.c.send(ctx, opCall, socketArgs{Realm: r.id, Op: op, Arg: data, Main: main})
	if err != nil {
		return nil, r.c.realmErr(err)
	}
	if len(result) == 0 {
		result = json.RawMessage("null")
	}
	return result, nil
}

// Close closes the realm, best effort.
func (r *realm) Close() error {
	r.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		defer cancel()
		_, _ = r.c.send(ctx, opClose, socketArgs{Realm: r.id})
	})
	return nil
}
