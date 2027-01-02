package extension

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"slices"

	"github.com/brettinternet/acred/internal/acrederr"
)

// ErrQuestionOpen is HoldQuestion while the person is being asked already.
var ErrQuestionOpen = errors.New("a question to the person is open")

// Request is what a person asks from the extension's own pages: list the
// accounts, those that may be filled on their tab apart, fill one there, view,
// save, or remove an account, change its password, import a file of them, or show or copy a value of
// one.
type Request struct {
	Op string `json:"-"`
	// Tab is the tab the person is on, of a fill and of a request that fills
	// after it saves.
	Tab   string `json:"tab"`
	URL   string `json:"url,omitempty"`   // list: its origin, or none for no website
	Path  string `json:"path,omitempty"`  // list: the tab's path, without its query
	Alias string `json:"alias,omitempty"` // fill: empty takes the one that fits
	// Opened says that the tab of a fill was opened for it on the account's page.
	Opened bool `json:"opened,omitempty"`
	// Args is the whole of what was sent, which a save and a removal decode for
	// themselves so as to refuse what they do not take. It may hold secrets.
	Args json.RawMessage `json:"-"`
}

var tabID = regexp.MustCompile(`^[0-9]{1,15}$`)

// answerPerson runs one request the browser made of the host and sends back its
// result or error document. The extension numbers these requests, apart from
// the ones the host numbers: a message with an operation is a request, and one
// without is an answer.
func (r *relay) answerPerson(ctx context.Context, h Host, m message) {
	reply := message{ID: m.ID}
	result, err := r.ask(ctx, h, m)
	if err == nil {
		reply.Result, err = json.Marshal(result)
	}
	if err != nil {
		reply.Result, reply.Error = nil, &wireError{Code: "error", Message: err.Error()}
		if e, ok := errors.AsType[*acrederr.Error](err); ok {
			reply.Error.Code, reply.Error.Details = e.Code, e.Details
		}
	}
	// The worker ends the fill's realm at this answer, so a stopped host clears
	// first.
	r.mu.Lock()
	stopped := r.stopped
	r.mu.Unlock()
	if stopped {
		<-r.cleared
	}
	if errors.Is(r.toBrowser(reply), errTooLong) {
		_ = r.toBrowser(message{ID: m.ID, Error: &wireError{Code: "error", Message: "the answer is too long"}})
	}
}

func (r *relay) ask(ctx context.Context, h Host, m message) (any, error) {
	request := Request{Op: m.Op, Args: m.Args}
	// The others decode Args strictly; here only a fill and a list are read.
	read := m.Op == opFill || m.Op == opList
	if h.Person == nil || read && json.Unmarshal(m.Args, &request) != nil {
		return nil, errors.New("this host cannot answer the extension")
	}
	// A save, which is decoded strictly later, may fill the tab it names.
	if slices.Contains([]string{opSave, opChange, opRefill}, request.Op) {
		var named struct {
			Tab string `json:"tab"`
		}
		if json.Unmarshal(m.Args, &named) == nil {
			request.Tab = named.Tab
		}
	}
	// The tab is what a fill's calls are marked with, so it must be one.
	if (request.Op == opFill || request.Tab != "") && !tabID.MatchString(request.Tab) {
		return nil, errors.New("a fill names no tab")
	}
	return h.Person(ctx, request, func(ctx context.Context) (*Client, error) {
		if request.Tab == "" {
			return nil, errors.New("the request names no tab to fill")
		}
		return r.connect(ctx, request.Tab)
	})
}

// connect is a connection of the host's own to its relay, for one fill in tab.
// It has realms, limits, and request numbers of its own, like a connection to
// the socket, and its operations alone are marked with the tab.
func (r *relay) connect(ctx context.Context, tab string) (*Client, error) {
	near, far := net.Pipe()
	c := r.admitConn(far, tab)
	if c == nil {
		_ = near.Close()
		return nil, Unavailable(r.name, nil, stopping)
	}
	client := &Client{name: r.name, conn: near, pending: map[int64]chan message{}}
	if err := client.greet(ctx); err != nil {
		_ = near.Close()
		return nil, Unavailable(r.name, err, err.Error())
	}
	go client.read()
	return client, nil
}
