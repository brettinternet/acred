// Package cdp resolves the bound browser and implements fill.Browser over the Chrome DevTools Protocol.
package cdp

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/coder/websocket"

	"github.com/brettinternet/acred/internal/acrederr"
)

// DefaultProfileDir is the browser profile directory used when none is given,
// relative to the working directory.
const DefaultProfileDir = ".acred/profile"

// readLimit bounds one CDP message. The library default of 32 KiB is smaller
// than a target list or a script result can be.
const readLimit = 64 << 20

// Why Connect could not use a profile, wrapped by its browser_unavailable error.
var (
	ErrNoProfile     = errors.New("no profile directory")
	ErrNotDirectory  = errors.New("the profile path is not a directory")
	ErrNoAccess      = errors.New("no permission to read the profile")
	ErrNoActivePort  = errors.New("no DevToolsActivePort")
	ErrBadActivePort = errors.New("unreadable DevToolsActivePort")
	ErrStaleBrowser  = errors.New("nothing listens at the port in DevToolsActivePort")
	ErrOtherListener = errors.New("what listens at the port is not the browser that wrote DevToolsActivePort")
)

var browserPath = regexp.MustCompile(`^/devtools/browser/[A-Za-z0-9-]+$`)

// Profile is the browser profile directory acred binds to.
type Profile struct {
	Dir     string // absolute
	Default bool   // Dir is DefaultProfileDir under the working directory
}

// ResolveProfile returns the profile for userDataDir, the value of
// --user-data-dir or ACRED_USER_DATA_DIR, or the default profile when it is
// empty. A relative directory resolves against the working directory.
func ResolveProfile(userDataDir string) (Profile, error) {
	p := Profile{Dir: userDataDir}
	if p.Dir == "" {
		p = Profile{Dir: DefaultProfileDir, Default: true}
	}
	dir, err := filepath.Abs(p.Dir)
	if err != nil {
		return Profile{}, fmt.Errorf("resolve browser profile directory: %w", err)
	}
	p.Dir = dir
	return p, nil
}

// EnsureGitignore writes .acred/.gitignore, containing "*", when p is the
// default profile, so the live session cookies in it cannot be committed. It
// leaves an existing file and any other profile directory untouched.
func (p Profile) EnsureGitignore() error {
	if !p.Default {
		return nil
	}
	parent := filepath.Dir(p.Dir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", parent, err)
	}
	name := filepath.Join(parent, ".gitignore")
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("create %s: %w", name, err)
	}
	if _, err := f.WriteString("*\n"); err != nil {
		f.Close()
		return fmt.Errorf("write %s: %w", name, err)
	}
	return f.Close()
}

// Connect ensures the default profile is ignored by Git, then connects to the
// browser that wrote p.Dir/DevToolsActivePort. It never scans ports or falls
// back to another browser.
func Connect(ctx context.Context, p Profile) (*Client, error) {
	if err := p.EnsureGitignore(); err != nil {
		return nil, err
	}
	return connectProfile(ctx, p)
}

// connectProfile is Connect without writing anything.
func connectProfile(ctx context.Context, p Profile) (*Client, error) {
	port, path, err := readActivePort(p.Dir)
	if err != nil {
		err = fmt.Errorf("%w: %w", activePortCause(p.Dir, err), err)
		return nil, unavailable(p.Dir, "no browser is running with profile %s: start one with --user-data-dir=%s --remote-debugging-port=0", err, p.Dir, p.Dir)
	}
	addr := "127.0.0.1:" + strconv.Itoa(port)
	client, err := dial(ctx, "ws://"+addr+path)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if cause := dialCause(err); cause != nil {
			err = fmt.Errorf("%w: %w", cause, err)
		}
		return nil, unavailable(p.Dir, "the browser for profile %s did not accept a connection at %s; DevToolsActivePort may be left from a browser that exited: start one with --user-data-dir=%s --remote-debugging-port=0", err, p.Dir, addr, p.Dir)
	}
	return client, nil
}

// activePortCause says why reading dir/DevToolsActivePort failed.
func activePortCause(dir string, err error) error {
	info, statErr := os.Stat(dir)
	_, linkErr := os.Lstat(dir)
	switch {
	// ENOTDIR is a path that goes through a file, and ELOOP a link to itself. A
	// path that exists but leads nowhere is a broken link.
	case errors.Is(statErr, syscall.ENOTDIR), errors.Is(statErr, syscall.ELOOP),
		errors.Is(statErr, fs.ErrNotExist) && linkErr == nil, statErr == nil && !info.IsDir():
		return ErrNotDirectory
	case errors.Is(statErr, fs.ErrPermission), errors.Is(err, fs.ErrPermission):
		return ErrNoAccess
	case errors.Is(statErr, fs.ErrNotExist):
		return ErrNoProfile
	case errors.Is(err, fs.ErrNotExist):
		return ErrNoActivePort
	}
	return ErrBadActivePort
}

// dialCause says what a failed connection shows about the browser a port file
// names. It is nil when no connection was made and none was refused, as when a
// sandbox blocks it, which shows nothing.
func dialCause(err error) error {
	if errors.Is(err, syscall.ECONNREFUSED) {
		return ErrStaleBrowser
	}
	if op, ok := errors.AsType[*net.OpError](err); ok && op.Op == "dial" {
		return nil
	}
	return ErrOtherListener
}

// dial opens a CDP connection to a loopback WebSocket URL.
func dial(ctx context.Context, wsURL string) (*Client, error) {
	conn, res, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPClient: loopbackClient})
	if err != nil {
		if res != nil && res.StatusCode != http.StatusSwitchingProtocols {
			return nil, fmt.Errorf("the WebSocket handshake answered status %d", res.StatusCode)
		}
		return nil, fmt.Errorf("WebSocket handshake: %w", connectError(err))
	}
	conn.SetReadLimit(readLimit)
	return newClient(conn), nil
}

// readActivePort reads the port and WebSocket path that the browser writes to
// dir/DevToolsActivePort.
func readActivePort(dir string) (int, string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "DevToolsActivePort"))
	if err != nil {
		return 0, "", err
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) < 2 {
		return 0, "", errors.New("DevToolsActivePort: want a port and a path")
	}
	port, err := strconv.ParseUint(strings.TrimSpace(lines[0]), 10, 16)
	if err != nil || port == 0 {
		return 0, "", errors.New("DevToolsActivePort: invalid port")
	}
	path := strings.TrimSpace(lines[1])
	if !browserPath.MatchString(path) {
		return 0, "", errors.New("DevToolsActivePort: invalid browser path")
	}
	return int(port), path, nil
}

func unavailable(dir, format string, err error, args ...any) error {
	return &acrederr.Error{
		Code:    acrederr.BrowserUnavailable,
		Message: fmt.Sprintf(format, args...),
		Details: map[string]any{"user_data_dir": dir},
		Err:     err,
	}
}
