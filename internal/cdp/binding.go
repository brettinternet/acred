package cdp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/brettinternet/acred/internal/acrederr"
)

// versionLimit bounds the /json/version answer, which is a few hundred bytes.
const versionLimit = 64 << 10

// Binding is the one browser acred fills: the one at Endpoint, or, without an
// endpoint, the one using Profile.
type Binding struct {
	Profile  Profile // zero with an endpoint, so there is nothing to Git-ignore
	Endpoint *Endpoint
	// SelectedBy says how the browser was chosen: "flag", "variable", "file", or
	// "default".
	SelectedBy string
	Setting    string // the flag, variable, or key that chose it, empty by default
}

// Connect connects to the bound browser and never to another.
func (b Binding) Connect(ctx context.Context) (*Client, error) {
	if b.Endpoint == nil {
		return Connect(ctx, b.Profile)
	}
	return b.connectEndpoint(ctx)
}

// Probe is Connect for diagnosis: it writes nothing, not even the default
// profile's .gitignore.
func (b Binding) Probe(ctx context.Context) (*Client, error) {
	if b.Endpoint == nil {
		return connectProfile(ctx, b.Profile)
	}
	return b.connectEndpoint(ctx)
}

func (b Binding) connectEndpoint(ctx context.Context) (*Client, error) {
	ws, err := b.Endpoint.webSocketURL(ctx)
	var client *Client
	if err == nil {
		client, err = dial(ctx, ws)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, b.Unavailable(err, "no browser connection through CDP endpoint %s: %v", b.Endpoint, err)
	}
	return client, nil
}

// String names the bound browser in messages.
func (b Binding) String() string {
	if b.Endpoint != nil {
		return "the browser at CDP endpoint " + b.Endpoint.String()
	}
	return "the browser for profile " + b.Profile.Dir
}

// Unavailable is a browser_unavailable failure that says which browser is bound.
func (b Binding) Unavailable(err error, format string, args ...any) *acrederr.Error {
	details := map[string]any{"user_data_dir": b.Profile.Dir}
	if b.Endpoint != nil {
		details = map[string]any{"cdp_endpoint": b.Endpoint.String()}
	}
	return &acrederr.Error{
		Code:    acrederr.BrowserUnavailable,
		Message: fmt.Sprintf(format, args...),
		Details: details,
		Err:     err,
	}
}

// Endpoint is a CDP URL whose host is loopback. ParseEndpoint makes one.
type Endpoint struct{ url url.URL }

// String is the endpoint without its path and query, which can hold a token or
// the browser's GUID.
func (e *Endpoint) String() string { return e.url.Scheme + "://" + e.url.Host }

// ParseEndpoint accepts an http URL, or a ws WebSocket debugger URL, on
// localhost, 127.0.0.0/8, or [::1]. It makes no connection. A host that is not
// loopback is browser_unavailable; any other error is one of syntax. No error
// repeats raw, which may hold a password.
func ParseEndpoint(raw string) (*Endpoint, error) {
	syntax := errors.New("a CDP endpoint is an http:// or ws:// URL on loopback, without user info")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "ws") || u.User != nil || u.Hostname() == "" {
		return nil, syntax
	}
	port := u.Port()
	if n, err := strconv.ParseUint(port, 10, 16); port != "" && (err != nil || n == 0) {
		return nil, syntax
	}
	addrs := loopbackAddrs(u.Hostname())
	if addrs == nil {
		return nil, &acrederr.Error{
			Code:    acrederr.BrowserUnavailable,
			Message: "the CDP endpoint host is not loopback: use localhost, 127.0.0.0/8, or [::1]",
		}
	}
	// Chrome answers only a Host header that is an IP address or localhost.
	host := addrs[0]
	if len(addrs) > 1 {
		host = "localhost"
	}
	switch {
	case port != "":
		u.Host = net.JoinHostPort(host, port)
	case strings.Contains(host, ":"):
		u.Host = "[" + host + "]"
	default:
		u.Host = host
	}
	return &Endpoint{url: *u}, nil
}

// loopbackAddrs returns the addresses to dial for host, or nil if host is not
// loopback. localhost is never resolved: it is dialled as a loopback address.
// Only the standard spellings of an IP address are accepted.
func loopbackAddrs(host string) []string {
	host = strings.TrimSuffix(host, ".")
	if strings.ToLower(host) == "localhost" {
		return []string{"127.0.0.1", "::1"}
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || addr.Zone() != "" || !addr.Unmap().IsLoopback() {
		return nil
	}
	return []string{addr.Unmap().String()}
}

// loopbackClient makes every connection to a browser. It uses no proxy, follows
// no redirect, and dials loopback addresses only.
var loopbackClient = &http.Client{
	Transport: &http.Transport{Proxy: nil, DialContext: dialLoopback, DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func dialLoopback(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	var failed error
	for _, addr := range loopbackAddrs(host) {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(addr, port))
		if err == nil {
			return conn, nil
		}
		failed = cmp.Or(failed, err)
	}
	return nil, cmp.Or(failed, errors.New("refusing to dial a host that is not loopback"))
}

// connectError reports why a request to a listener failed. Only a connection
// error is passed on, since it names nothing but addresses: the others quote
// the URL or the answer, and an answer can echo a token from the URL.
func connectError(err error) error {
	if op, ok := errors.AsType[*net.OpError](err); ok {
		return op
	}
	return errors.New("no valid answer")
}

// webSocketURL returns the URL to dial: a ws endpoint itself, or the one an
// http endpoint reports at /json/version.
func (e *Endpoint) webSocketURL(ctx context.Context) (string, error) {
	if e.url.Scheme == "ws" {
		return e.url.String(), nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.url.JoinPath("json", "version").String(), nil)
	if err != nil {
		return "", errors.New("/json/version: invalid URL")
	}
	res, err := loopbackClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("/json/version: %w", connectError(err))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("/json/version answered status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, versionLimit+1))
	if err != nil {
		return "", fmt.Errorf("/json/version: %w", connectError(err))
	}
	var version struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if len(data) > versionLimit || json.Unmarshal(data, &version) != nil {
		return "", errors.New("/json/version did not answer with a version document")
	}
	ws, err := ParseEndpoint(version.WebSocketDebuggerURL)
	if err != nil || ws.url.Scheme != "ws" {
		return "", errors.New("/json/version gave no loopback ws:// webSocketDebuggerUrl")
	}
	return ws.url.String(), nil
}
