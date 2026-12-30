package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// stdioTransport is the SDK's stdio transport with its protocol error text
// replaced on the way out. That text quotes what was received: a request the
// SDK cannot decode comes back whole, secrets and all, before any middleware or
// tool sees it.
func stdioTransport(in io.ReadCloser, out io.Writer) mcp.Transport {
	return &mcp.IOTransport{Reader: in, Writer: redactingWriter{out}}
}

// redactingWriter relies on the SDK passing each message, or batch of them, to
// one Write as a whole line. It refuses a line it cannot read, so an SDK that
// splits one stops the server rather than leaking.
type redactingWriter struct{ out io.Writer }

// Close leaves stdout open.
func (redactingWriter) Close() error { return nil }

func (w redactingWriter) Write(line []byte) (int, error) {
	clean, err := redactLine(line)
	if err != nil {
		return 0, err
	}
	if _, err := w.out.Write(clean); err != nil {
		return 0, err
	}
	return len(line), nil
}

// redactLine returns line itself unless it holds a protocol error to replace.
func redactLine(line []byte) ([]byte, error) {
	var messages []json.RawMessage
	batch := bytes.HasPrefix(line, []byte("["))
	if !batch {
		messages = append(messages, line)
	} else if err := json.Unmarshal(line, &messages); err != nil {
		return nil, errUnreadableReply
	}
	changed := false
	for i, raw := range messages {
		var msg struct {
			Version string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id,omitempty"`
			Error   *jsonrpc.Error  `json:"error"`
		}
		if err := json.Unmarshal(raw, &msg); err != nil {
			return nil, errUnreadableReply
		}
		if msg.Error == nil || keepError(msg.Error) {
			continue
		}
		msg.Error = &jsonrpc.Error{Code: msg.Error.Code, Message: errorText(msg.Error.Code)}
		// An error response has no other members.
		redacted, err := json.Marshal(msg)
		if err != nil {
			return nil, errUnreadableReply
		}
		messages[i], changed = redacted, true
	}
	if !changed {
		return line, nil
	}
	var out []byte
	var err error
	if batch {
		out, err = json.Marshal(messages)
	} else {
		out = messages[0]
	}
	if err != nil {
		return nil, errUnreadableReply
	}
	return append(out, '\n'), nil
}

// errUnreadableReply does not wrap the decoding error, which can quote the line.
var errUnreadableReply = errors.New("cannot read an MCP reply to send")

// keepError reports the errors the SDK builds itself and a client acts on: the
// versions to retry with, and which tool it does not have.
func keepError(e *jsonrpc.Error) bool {
	return e.Code == mcp.CodeUnsupportedProtocolVersion ||
		e.Code == jsonrpc.CodeInvalidParams && strings.HasPrefix(e.Message, `unknown tool "`)
}

func errorText(code int64) string {
	switch code {
	case jsonrpc.CodeParseError:
		return "parse error"
	case jsonrpc.CodeInvalidRequest:
		return "invalid request"
	case jsonrpc.CodeMethodNotFound:
		return "method not found"
	case jsonrpc.CodeInvalidParams:
		return "invalid params"
	case jsonrpc.CodeInternalError:
		return "internal error"
	}
	return "request failed"
}
