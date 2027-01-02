// Package extension reaches a browser through the acred extension. The browser
// starts acred as the extension's native messaging host, which relays the
// transport's calls between the extension and a Unix socket that other acred
// processes connect to.
package extension

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
)

// Frames carry secrets as call arguments. Nothing in this package may log a
// message, its arguments, or its result.

const (
	// ID is the extension's, fixed by the key in its manifest.
	ID = "hcifhikhfmpnmejeiaoedhhdkhfakaal"
	// Origin is what the browser passes a host it starts for the extension.
	Origin = "chrome-extension://" + ID + "/"
	// HostName names the native messaging host.
	HostName = "io.github.brettinternet.acred"

	protocolVersion = 13
)

const (
	// The browser refuses a longer message from a host.
	toBrowserLimit = 1 << 20
	// The other direction may be longer: a browser can list many long URLs.
	fromBrowserLimit = 8 << 20
)

// AnswerRoom is the longest that the result of a person's request encodes to: a
// frame to the browser, less what is around the result.
const AnswerRoom = toBrowserLimit - 64

// The operations the socket carries, the extension's first message, and the one
// of its requests that the host treats apart.
const (
	opHello = "hello"
	opFill  = "fill"
	// These requests of a person may fill a tab after they save.
	opSave   = "save"
	opChange = "change"
	opRefill = "refill"
	opList   = "list"
	opPages  = "pages"
	opFrames = "frames"
	opOpen   = "open"
	// opCreate opens a tab, as the terminal UI does for a sign-in.
	opCreate = "create"
	opCall   = "call"
	opClose  = "close"
)

// message is a request, {"id", "op", "args"}, or its answer, {"id", "result"}
// or {"id", "error"}.
type message struct {
	ID     int64           `json:"id"`
	Op     string          `json:"op,omitempty"`
	Args   json.RawMessage `json:"args,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *wireError      `json:"error,omitempty"`
}

// wireError is the error document the CLI prints with --json.
type wireError struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

// socketArgs is every argument the socket's operations take, and the results of
// open and create.
type socketArgs struct {
	Origins []string `json:"origins,omitempty"` // pages
	Page    string   `json:"page,omitempty"`    // frames, open, and create's result
	URL     string   `json:"url,omitempty"`     // create
	// Frame is the document below the page's main frame to open, as frames
	// listed it. Without one, open is of the main frame.
	Frame string          `json:"frame,omitempty"` // open
	Realm string          `json:"realm,omitempty"` // call, close; given to open by the host
	Op    string          `json:"op,omitempty"`    // call
	Arg   json.RawMessage `json:"arg,omitempty"`   // call
	// Main has a call run the passkey script in the page's own world, in place of
	// the page script.
	Main bool `json:"main,omitempty"` // call
	// Tab marks an operation of a fill the person started, which may use the
	// access their click gave to that tab. Only the host sets it, on its own
	// connection: forward builds what it sends, so none comes from the socket.
	Tab string `json:"tab,omitempty"` // pages, frames, open
}

type hello struct {
	Protocol int    `json:"protocol"`
	Script   string `json:"script"` // the digest of the scripts, as fill.ScriptDigest
	Name     string `json:"name"`
	Product  string `json:"product"` // as CDP names it, such as Chromium/159.0.0.0
	Release  string `json:"release"` // the extension's
	// Unpacked is an extension loaded from a directory, and not from a store.
	Unpacked bool   `json:"unpacked"`
	Acred    string `json:"acred,omitempty"` // the host's release, which the host adds
}

type pageList struct {
	Pages []page `json:"pages"`
	// Permitted says whether the extension has access to any of the origins asked
	// about.
	Permitted bool `json:"permitted,omitempty"`
}

type frameList struct {
	Frames []string `json:"frames"`
}

type page struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// CheckName refuses a name that cannot be an instance's. Its error does not
// repeat the name.
func CheckName(name string) error {
	if !namePattern.MatchString(name) {
		return errors.New("an extension instance's name is 1 to 32 of a-z, 0-9, _ and -, starting with a letter or digit")
	}
	return nil
}

var errTooLong = errors.New("message is longer than the limit")

// readFrame reads one native messaging frame: a length in native byte order and
// that many bytes of JSON.
func readFrame(r io.Reader, limit int) (message, error) {
	var m message
	var size [4]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return m, err
	}
	n := binary.NativeEndian.Uint32(size[:])
	if uint64(n) > uint64(limit) {
		return m, errTooLong
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return m, io.ErrUnexpectedEOF
	}
	if err := json.Unmarshal(data, &m); err != nil {
		// A decoding error can quote what it read.
		return m, errors.New("message is not valid JSON")
	}
	return m, nil
}

// writeFrame writes one frame with a single Write.
func writeFrame(w io.Writer, m message, limit int) error {
	data, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode %s message: invalid value", m.Op)
	}
	if len(data) > limit {
		return errTooLong
	}
	frame := make([]byte, 4, 4+len(data))
	binary.NativeEndian.PutUint32(frame, uint32(len(data)))
	_, err = w.Write(append(frame, data...))
	return err
}
