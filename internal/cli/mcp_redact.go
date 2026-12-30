package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// redactedTransport replaces the SDK's protocol error text, which quotes what
// was received: a request it cannot decode comes back whole, secrets and all,
// before any middleware or tool sees it. Tool results are not protocol errors
// and pass unchanged.
type redactedTransport struct{ mcp.Transport }

func (t redactedTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	conn, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &redactedConn{Connection: conn}, nil
}

// redactedConn cannot forward the unexported method by which the SDK tells its
// stdio connection the protocol version, so it does itself what that connection
// does with it: from 2026-07-28 a cancelled call gets no response. (The other
// use, refusing JSON-RPC batches, is lost.)
type redactedConn struct {
	mcp.Connection

	mu         sync.Mutex
	dropsCalls bool // the client speaks 2026-07-28 or later
	dropped    map[jsonrpc.ID]bool
}

// Read also covers the error that stops the server, which acred prints.
func (c *redactedConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	msg, err := c.Connection.Read(ctx)
	switch {
	case err == nil:
		c.noteVersion(msg)
		return msg, nil
	case errors.Is(err, io.EOF), ctx.Err() != nil:
		return nil, err
	}
	return nil, errors.New("cannot read an MCP message from the client")
}

// noteVersion reads the version each request names from 2026-07-28 on; earlier
// versions are negotiated once and name none.
func (c *redactedConn) noteVersion(msg jsonrpc.Message) {
	req, ok := msg.(*jsonrpc.Request)
	if !ok {
		return
	}
	var params struct {
		Meta struct {
			Version string `json:"io.modelcontextprotocol/protocolVersion"`
		} `json:"_meta"`
	}
	if json.Unmarshal(req.Params, &params) == nil && params.Meta.Version >= "2026-07-28" {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.dropsCalls = true
	}
}

// DropResponse is called by the SDK when the client cancels a call.
func (c *redactedConn) DropResponse(id jsonrpc.ID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.dropsCalls {
		return
	}
	if c.dropped == nil {
		c.dropped = make(map[jsonrpc.ID]bool)
	}
	c.dropped[id] = true
}

func (c *redactedConn) Write(ctx context.Context, msg jsonrpc.Message) error {
	if resp, ok := msg.(*jsonrpc.Response); ok {
		c.mu.Lock()
		dropped := c.dropped[resp.ID]
		delete(c.dropped, resp.ID)
		c.mu.Unlock()
		if dropped {
			return nil
		}
		if resp.Error != nil {
			redacted := *resp // the SDK still holds resp
			redacted.Error = redactError(resp.Error)
			msg = &redacted
		}
	}
	return c.Connection.Write(ctx, msg)
}

// redactError keeps the code and gives it fixed text, without data.
func redactError(err error) error {
	var code int64
	if wire, ok := errors.AsType[*jsonrpc.Error](err); ok {
		code = wire.Code
	}
	// These two the SDK builds itself and a client acts on: the versions to
	// retry with, and which tool it does not have.
	if code == mcp.CodeUnsupportedProtocolVersion {
		return err
	}
	if wire, ok := err.(*jsonrpc.Error); ok && code == jsonrpc.CodeInvalidParams && strings.HasPrefix(wire.Message, `unknown tool "`) {
		return err
	}
	message := "request failed"
	switch code {
	case jsonrpc.CodeParseError:
		message = "parse error"
	case jsonrpc.CodeInvalidRequest:
		message = "invalid request"
	case jsonrpc.CodeMethodNotFound:
		message = "method not found"
	case jsonrpc.CodeInvalidParams:
		message = "invalid params"
	case jsonrpc.CodeInternalError:
		message = "internal error"
	}
	return &jsonrpc.Error{Code: code, Message: message}
}
