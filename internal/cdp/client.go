package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
)

// Protocol messages carry secrets as call arguments. Nothing in this file may
// log a message, its params, or its result.

// detachTimeout bounds the best-effort detach in Realm.Close.
const detachTimeout = 2 * time.Second

// Chrome's messages for a realm whose document or tab is gone.
var goneMessages = []string{
	"Cannot find context with specified id",
	"Inspected target navigated or closed",
	"Execution context was destroyed",
	"Session with given id not found",
	"No frame for given id",
	"No target with given id",
	// A call on a document of another site that a navigation took.
	"Couldn't parse value object in call argument",
}

var (
	errClosed   = errors.New("browser connection closed")
	errDetached = errors.New("target detached")
)

var (
	_ fill.Browser = (*Client)(nil)
	_ fill.Framed  = (*Client)(nil)
	_ fill.Realm   = (*realm)(nil)

	_ fill.MainWorld = (*realm)(nil)
	_ fill.Opener    = (*Client)(nil)
)

// Client is a CDP connection to one browser. It implements fill.Browser.
type Client struct {
	conn   *websocket.Conn
	ctx    context.Context // lives as long as the connection
	cancel context.CancelFunc
	done   chan struct{}

	mu       sync.Mutex
	nextID   int64
	pending  map[int64]*pendingCall
	attached map[string]chan targetInfo // session -> targets it auto-attached
	err      error                      // set once the connection has ended
}

type pendingCall struct {
	session string
	ch      chan reply
}

type reply struct {
	result json.RawMessage
	err    error
}

type message struct {
	ID        int64           `json:"id,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Message string `json:"message"`
}

type request struct {
	ID        int64  `json:"id"`
	SessionID string `json:"sessionId,omitempty"`
	Method    string `json:"method"`
	Params    any    `json:"params,omitempty"`
}

type targetInfo struct {
	TargetID string `json:"targetId"`
	Type     string `json:"type"`
	Subtype  string `json:"subtype"`
	URL      string `json:"url"`
}

// commandError is a CDP error response. It holds the method and Chrome's
// message, never the params.
type commandError struct {
	method  string
	message string
}

func (e *commandError) Error() string { return e.method + ": " + e.message }

func newClient(conn *websocket.Conn) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{
		conn:     conn,
		ctx:      ctx,
		cancel:   cancel,
		done:     make(chan struct{}),
		pending:  map[int64]*pendingCall{},
		attached: map[string]chan targetInfo{},
	}
	go c.readLoop()
	return c
}

// Close closes the connection and fails every call still waiting.
func (c *Client) Close() error {
	err := c.conn.Close(websocket.StatusNormalClosure, "")
	c.cancel()
	<-c.done
	if errors.Is(err, websocket.CloseError{Code: websocket.StatusNormalClosure}) {
		return nil
	}
	return err
}

func (c *Client) readLoop() {
	defer close(c.done)
	// Why the connection ended, as its calls are told.
	ended := errClosed
	for {
		_, data, err := c.conn.Read(c.ctx)
		if err != nil {
			c.shutdown(ended)
			return
		}
		var m message
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch {
		case m.ID != 0:
			c.deliver(m)
		case m.Method == "Inspector.detached" && m.SessionID == "":
			// A connection to one tab or page, which Chrome closes with it.
			var p struct {
				Reason string `json:"reason"`
			}
			if json.Unmarshal(m.Params, &p) == nil && p.Reason == "target_closed" {
				ended = errDetached
			}
		case m.Method == "Target.detachedFromTarget":
			var p struct {
				SessionID string `json:"sessionId"`
			}
			if json.Unmarshal(m.Params, &p) == nil {
				c.failSession(p.SessionID)
			}
		case m.Method == "Target.attachedToTarget":
			var p struct {
				TargetInfo targetInfo `json:"targetInfo"`
			}
			if json.Unmarshal(m.Params, &p) == nil {
				c.mu.Lock()
				if ch, ok := c.attached[m.SessionID]; ok {
					select {
					case ch <- p.TargetInfo:
					default:
					}
				}
				c.mu.Unlock()
			}
		}
	}
}

func (c *Client) deliver(m message) {
	c.mu.Lock()
	call, ok := c.pending[m.ID]
	delete(c.pending, m.ID)
	c.mu.Unlock()
	if !ok {
		return
	}
	if m.Error != nil {
		call.ch <- reply{err: &commandError{message: m.Error.Message}}
		return
	}
	call.ch <- reply{result: m.Result}
}

// failSession releases calls in flight on a detached session. Chrome never
// answers them when a tab closes.
func (c *Client) failSession(session string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, call := range c.pending {
		if call.session == session {
			delete(c.pending, id)
			call.ch <- reply{err: errDetached}
		}
	}
}

func (c *Client) shutdown(ended error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = ended
	for id, call := range c.pending {
		delete(c.pending, id)
		call.ch <- reply{err: ended}
	}
}

// send calls method on session ("" for the browser) and waits for the result.
func (c *Client) send(ctx context.Context, session, method string, params any, result any) error {
	call := &pendingCall{session: session, ch: make(chan reply, 1)}
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return c.err
	}
	c.nextID++
	id := c.nextID
	c.pending[id] = call
	c.mu.Unlock()

	data, err := json.Marshal(request{ID: id, SessionID: session, Method: method, Params: params})
	if err == nil {
		// The connection's own context: a write cancelled midway closes the socket.
		err = c.conn.Write(c.ctx, websocket.MessageText, data)
		if err != nil {
			err = errClosed
		}
	}
	if err != nil {
		c.forget(id)
		return err
	}

	select {
	case r := <-call.ch:
		if r.err != nil {
			if ce, ok := errors.AsType[*commandError](r.err); ok {
				ce.method = method
			}
			return r.err
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(r.result, result)
	case <-ctx.Done():
		c.forget(id)
		return ctx.Err()
	}
}

func (c *Client) forget(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// Pages returns the browser's top-level pages.
func (c *Client) Pages(ctx context.Context) ([]fill.Page, error) {
	targets, err := c.targets(ctx, false)
	if err != nil {
		return nil, err
	}
	var pages []fill.Page
	for _, t := range targets {
		if isPage(t) {
			pages = append(pages, fill.Page{ID: t.TargetID, URL: t.URL})
		}
	}
	return pages, nil
}

func isPage(t targetInfo) bool { return t.Type == "page" && t.Subtype != "prerender" }

func (c *Client) targets(ctx context.Context, withTabs bool) ([]targetInfo, error) {
	var params any
	if withTabs {
		// The default filter omits tab targets.
		params = map[string]any{"filter": []map[string]any{{}}}
	}
	var res struct {
		TargetInfos []targetInfo `json:"targetInfos"`
	}
	if err := c.send(ctx, "", "Target.getTargets", params, &res); err != nil {
		return nil, c.browserErr(err)
	}
	return res.TargetInfos, nil
}

// NewTab opens address in a new tab and returns the ID of its page, without
// waiting for it to load.
func (c *Client) NewTab(ctx context.Context, address string) (string, error) {
	var res struct {
		TargetID string `json:"targetId"`
	}
	if err := c.send(ctx, "", "Target.createTarget", map[string]any{"url": address}, &res); err != nil {
		return "", c.browserErr(err)
	}
	return res.TargetID, nil
}

// ScriptDigest is that of the script acred holds: CDP runs what it is sent.
func (c *Client) ScriptDigest() string { return fill.ScriptDigest() }

// Open opens a private isolated world in the main frame of a page. targetID
// may name the page or the tab that holds it.
func (c *Client) Open(ctx context.Context, targetID string) (fill.Realm, error) {
	pageID, err := c.pageOf(ctx, targetID)
	if err != nil {
		return nil, err
	}
	return c.openRealm(ctx, pageID, "")
}

// A frame of another site runs in a process of its own and is a target of its
// own, with its frame's ID. Frames marks it so.
const remoteFrame = "target:"

// Frames lists the frames below the main frame, of the same process as the page
// or of another.
func (c *Client) Frames(ctx context.Context, targetID string) ([]string, error) {
	pageID, err := c.pageOf(ctx, targetID)
	if err != nil {
		return nil, err
	}
	inProcess, remote, err := c.frameIDs(ctx, pageID)
	if err != nil {
		return nil, c.realmErr(err)
	}
	for _, id := range remote {
		inProcess = append(inProcess, remoteFrame+id)
	}
	return inProcess, nil
}

// OpenFrame opens such a world in a frame that Frames listed.
func (c *Client) OpenFrame(ctx context.Context, targetID, frame string) (fill.Realm, error) {
	if id, ok := strings.CutPrefix(frame, remoteFrame); ok {
		return c.openRealm(ctx, id, "")
	}
	pageID, err := c.pageOf(ctx, targetID)
	if err != nil {
		return nil, err
	}
	return c.openRealm(ctx, pageID, frame)
}

// frameIDs lists the frames below a page's main frame: those in its process, and
// the targets of those that are not.
func (c *Client) frameIDs(ctx context.Context, pageID string) (inProcess, remote []string, err error) {
	session, err := c.attach(ctx, pageID)
	if err != nil {
		return nil, nil, err
	}
	targets, stop, err := c.autoAttach(ctx, session)
	if err != nil {
		return nil, nil, err
	}
	defer stop()
	var tree struct {
		FrameTree frameTree `json:"frameTree"`
	}
	if err := c.send(ctx, session, "Page.getFrameTree", nil, &tree); err != nil {
		return nil, nil, err
	}
	inProcess = tree.FrameTree.below(nil)
	// Chrome reports the targets there are before it answers setAutoAttach.
	for {
		select {
		case t := <-targets:
			if t.Type == "iframe" {
				remote = append(remote, t.TargetID)
			}
		default:
			return inProcess, remote, nil
		}
	}
}

type frameTree struct {
	Frame struct {
		ID string `json:"id"`
	} `json:"frame"`
	ChildFrames []frameTree `json:"childFrames"`
}

func (t frameTree) below(ids []string) []string {
	for _, child := range t.ChildFrames {
		ids = child.below(append(ids, child.Frame.ID))
	}
	return ids
}

// pageOf returns the page that targetID names, or that the tab it names holds.
func (c *Client) pageOf(ctx context.Context, targetID string) (string, error) {
	targets, err := c.targets(ctx, true)
	if err != nil {
		return "", err
	}
	pageID := ""
	for _, t := range targets {
		if t.TargetID != targetID {
			continue
		}
		switch {
		case isPage(t):
			pageID = t.TargetID
		case t.Type == "tab":
			if pageID, err = c.tabPage(ctx, t.TargetID); err != nil {
				return "", err
			}
		}
	}
	if pageID == "" {
		return "", &acrederr.Error{
			Code:    acrederr.NoMatchingTab,
			Message: fmt.Sprintf("no page or tab with target ID %s", targetID),
			Details: map[string]any{"target": targetID},
		}
	}
	return pageID, nil
}

func (c *Client) attach(ctx context.Context, targetID string) (string, error) {
	var attach struct {
		SessionID string `json:"sessionId"`
	}
	err := c.send(ctx, "", "Target.attachToTarget", map[string]any{"targetId": targetID, "flatten": true}, &attach)
	return attach.SessionID, err
}

// openRealm attaches to a page or frame target and opens a world in the frame,
// or in the target's own if frame is "".
func (c *Client) openRealm(ctx context.Context, targetID, frame string) (fill.Realm, error) {
	session, err := c.attach(ctx, targetID)
	if err != nil {
		return nil, c.realmErr(err)
	}
	r := &realm{c: c, session: session}
	if r.object, err = c.isolatedGlobal(ctx, session, frame); err != nil {
		r.Close()
		return nil, c.realmErr(err)
	}
	return r, nil
}

// autoAttach has a session report the targets below it. stop, which is also done
// on failure, detaches the session.
func (c *Client) autoAttach(ctx context.Context, session string) (<-chan targetInfo, func(), error) {
	ch := make(chan targetInfo, 256)
	c.mu.Lock()
	c.attached[session] = ch
	c.mu.Unlock()
	stop := func() {
		c.mu.Lock()
		delete(c.attached, session)
		c.mu.Unlock()
		detach(c, session)
	}
	err := c.send(ctx, session, "Target.setAutoAttach", map[string]any{
		"autoAttach": true, "waitForDebuggerOnStart": false, "flatten": true,
	}, nil)
	if err != nil {
		stop()
		return nil, nil, err
	}
	return ch, stop, nil
}

// tabPage returns the active page target of a tab target, which Chrome
// reports only to a client attached to the tab.
func (c *Client) tabPage(ctx context.Context, tabID string) (string, error) {
	tab, err := c.attach(ctx, tabID)
	if err != nil {
		return "", c.realmErr(err)
	}
	ch, stop, err := c.autoAttach(ctx, tab)
	if err != nil {
		return "", c.realmErr(err)
	}
	defer stop()
	for {
		select {
		case t := <-ch:
			if isPage(t) {
				return t.TargetID, nil
			}
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// isolatedGlobal creates the acred world in a frame, or in the session's main
// frame if frame is "", and returns a handle to its global object. The numeric
// context ID is used for this one call only: Chrome reuses it across processes,
// so a later call by number can run in the next document, while a call through
// the handle fails.
func (c *Client) isolatedGlobal(ctx context.Context, session, frame string) (string, error) {
	if frame == "" {
		var tree struct {
			FrameTree frameTree `json:"frameTree"`
		}
		if err := c.send(ctx, session, "Page.getFrameTree", nil, &tree); err != nil {
			return "", err
		}
		frame = tree.FrameTree.Frame.ID
	}
	var world struct {
		ExecutionContextID int64 `json:"executionContextId"`
	}
	err := c.send(ctx, session, "Page.createIsolatedWorld", map[string]any{
		"frameId":             frame,
		"worldName":           "acred",
		"grantUniveralAccess": false, // sic, the protocol's spelling
	}, &world)
	if err != nil {
		return "", err
	}
	var eval evalResult
	err = c.send(ctx, session, "Runtime.evaluate", map[string]any{
		"expression":    "globalThis",
		"contextId":     world.ExecutionContextID,
		"returnByValue": false,
	}, &eval)
	if err != nil {
		return "", err
	}
	if err := eval.failed(pageScript, "start"); err != nil {
		return "", err
	}
	if eval.Result.ObjectID == "" {
		return "", errors.New("isolated world has no global object")
	}
	return eval.Result.ObjectID, nil
}

// browserErr maps a closed connection to browser_unavailable. One that no tab
// took with it is lost, which leaves a document as it was.
func (c *Client) browserErr(err error) error {
	if errors.Is(err, errClosed) {
		err = fmt.Errorf("%w: %w", fill.ErrLost, err)
	}
	if errors.Is(err, errClosed) || errors.Is(err, errDetached) {
		return &acrederr.Error{
			Code:    acrederr.BrowserUnavailable,
			Message: "the browser connection closed",
			Err:     err,
		}
	}
	return err
}

// realmErr maps a document or tab that went away to fill.ErrGone. A lost
// connection says nothing about the document, which may still hold what was
// filled, so it is never ErrGone.
func (c *Client) realmErr(err error) error {
	if errors.Is(err, errClosed) {
		return c.browserErr(err)
	}
	if errors.Is(err, errDetached) {
		return fmt.Errorf("%w: %w", fill.ErrGone, err)
	}
	if ce, ok := errors.AsType[*commandError](err); ok {
		for _, m := range goneMessages {
			if strings.Contains(ce.message, m) {
				return fmt.Errorf("%w: %s", fill.ErrGone, ce.message)
			}
		}
	}
	return err
}

func detach(c *Client, session string) {
	ctx, cancel := context.WithTimeout(context.Background(), detachTimeout)
	defer cancel()
	_ = c.send(ctx, "", "Target.detachFromTarget", map[string]any{"sessionId": session}, nil)
}

type remoteObject struct {
	ObjectID            string          `json:"objectId"`
	Value               json.RawMessage `json:"value"`
	UnserializableValue string          `json:"unserializableValue"`
}

type evalResult struct {
	Result remoteObject `json:"result"`
	// ExceptionDetails is set when a script threw or rejected. What it holds is
	// not decoded: a page can choose its text, class, and name.
	ExceptionDetails *struct{} `json:"exceptionDetails"`
}

// failed reports whether the script threw, or returned what is not JSON. This
// is the one way out for both, and repeats nothing of the reply.
func (e evalResult) failed(script, step string) error {
	if e.ExceptionDetails == nil && e.Result.UnserializableValue == "" {
		return nil
	}
	return &ScriptError{Script: script, Step: step}
}

// ScriptError is a failure of one of acred's scripts in a page, in acred's
// words alone.
type ScriptError struct {
	Script string // "page script" or "passkey script"
	Step   string // the operation that failed, or "start"
}

func (e *ScriptError) Error() string { return "the " + e.Script + " failed at " + e.Step }

const (
	pageScript    = "page script"
	passkeyScript = "passkey script"
)

// realm is an isolated world in one document, addressed by its global object handle.
type realm struct {
	c       *Client
	session string
	object  string
	once    sync.Once
}

type callArgument struct {
	Value any `json:"value"`
}

// Call runs an operation of the page script.
func (r *realm) Call(ctx context.Context, op string, arg any) (json.RawMessage, error) {
	return r.call(ctx, pageScript, op, fill.Script, op, arg)
}

// Main returns a realm for the passkey script in the page's own world: the
// main frame's default execution context, held by its global object.
func (r *realm) Main(ctx context.Context) (fill.Realm, error) {
	var eval evalResult
	err := r.c.send(ctx, r.session, "Runtime.evaluate", map[string]any{
		"expression": "globalThis", "returnByValue": false,
	}, &eval)
	if err != nil {
		return nil, r.c.realmErr(err)
	}
	if err := eval.failed(passkeyScript, "start"); err != nil {
		return nil, err
	}
	if eval.Result.ObjectID == "" {
		return nil, errors.New("the page has no global object")
	}
	return &mainRealm{realm{c: r.c, session: r.session, object: eval.Result.ObjectID}}, nil
}

// mainRealm shares the session of the realm it came from, which closes it.
type mainRealm struct{ world realm }

func (m *mainRealm) Call(ctx context.Context, op string, arg any) (json.RawMessage, error) {
	return m.world.call(ctx, passkeyScript, op, fill.PasskeyScript, op, arg)
}

func (m *mainRealm) Close() error { return nil }

// Run runs function with this bound to the realm's global object and returns
// its JSON result, awaiting a returned promise. Tests use it to read a page.
func (r *realm) Run(ctx context.Context, function string, args ...any) (json.RawMessage, error) {
	return r.call(ctx, "script", "run", function, args...)
}

// call is Run, with what to call a failure of the function.
func (r *realm) call(ctx context.Context, script, step, function string, args ...any) (json.RawMessage, error) {
	arguments := make([]callArgument, len(args))
	for i, a := range args {
		arguments[i] = callArgument{Value: a}
	}
	var res evalResult
	err := r.c.send(ctx, r.session, "Runtime.callFunctionOn", map[string]any{
		"functionDeclaration": function,
		"objectId":            r.object,
		"arguments":           arguments,
		"returnByValue":       true,
		"awaitPromise":        true,
	}, &res)
	if err != nil {
		err = r.c.realmErr(err)
		// A page can have a reply that Chrome cannot return, as a cyclic one,
		// which Chrome refuses in words of its own.
		if _, ok := errors.AsType[*commandError](err); ok {
			err = fmt.Errorf("%w: %w", &ScriptError{Script: script, Step: step}, err)
		}
		return nil, err
	}
	if err := res.failed(script, step); err != nil {
		return nil, err
	}
	if len(res.Result.Value) == 0 {
		return json.RawMessage("null"), nil
	}
	return res.Result.Value, nil
}

// Close detaches from the page, best effort.
func (r *realm) Close() error {
	r.once.Do(func() { detach(r.c, r.session) })
	return nil
}
