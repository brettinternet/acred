// Package activity keeps a short record, on this machine, of what acred signed
// in to, was refused, and changed, for the person to see. It holds no value of
// an account, no username, and of an address only its origin. It is not an audit
// log: whoever can write the file can change it.
package activity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	// Limit is how many entries are kept.
	Limit = 1000
	// OK is the result of an operation that succeeded; any other is its code.
	OK = "ok"
	// Cancelled is the result of one that the person or the client stopped.
	Cancelled = "cancelled"
	// recentRefusal is how long a refusal of an agent is pointed out.
	recentRefusal = 10 * time.Minute
	// lockWait bounds how long a record waits for another process's, which holds
	// the lock for moments. An operation is not kept waiting for longer.
	lockWait = 100 * time.Millisecond
	// readLimit is more than Limit entries of the longest kind take.
	readLimit = 8 << 20
)

// Entry is one operation that ended.
type Entry struct {
	Time   time.Time `json:"time"`
	Client string    `json:"client"` // cli, tui, extension, or mcp
	// ClientName is what an MCP client calls itself, which is only its claim.
	ClientName string `json:"client_name,omitempty"`
	Operation  string `json:"operation"`
	Alias      string `json:"alias,omitempty"`
	Origin     string `json:"origin,omitempty"`
	// Frame is the origin of the frame that was filled, where it is another than
	// Origin, which is the page's.
	Frame  string   `json:"frame,omitempty"`
	Fields []string `json:"fields,omitempty"` // names alone
	Result string   `json:"result"`
	// Submitted marks a sign-in that did not end well after it was submitted.
	Submitted bool `json:"submitted,omitempty"`
	// Accounts is how many an import, backup, restore, or export was of.
	Accounts int `json:"accounts,omitempty"`
}

// NeedsSite reports that the account lacked the site, which adding it fixes.
// For every other failure the account is opened as it is.
func (e Entry) NeedsSite() bool { return e.Result == acrederr.OriginNotAllowed }

// NeedsAccount reports that an agent, by MCP or the terminal's commands, had no
// account for the site, or was not permitted to save one.
func (e Entry) NeedsAccount() bool {
	return e.byAgent() && (e.Result == acrederr.NoMatchingAccount ||
		e.Operation == "save" && e.Result == acrederr.NotPermitted)
}

func (e Entry) byAgent() bool { return e.Client == "mcp" || e.Client == "cli" }

// AgentRefused reports that e is a sign-in or a save that an agent was refused.
func (e Entry) AgentRefused() bool {
	return e.byAgent() && (e.Operation == "fill" || e.Operation == "save") &&
		e.Result != OK && e.Result != Cancelled && e.Result != "usage" && !e.Submitted
}

// Refusals is the recent refusals of agents that no sign-in on their site has
// followed. Both lists are newest first.
func Refusals(entries []Entry, now time.Time) []Entry {
	var standing []Entry
	signedIn := map[string]bool{}
	for _, e := range entries {
		if now.Sub(e.Time) > recentRefusal {
			break
		}
		switch {
		case e.Operation == "fill" && e.Result == OK:
			signedIn[e.Origin] = true
		case e.AgentRefused() && !signedIn[e.Origin]:
			standing = append(standing, e)
		}
	}
	return standing
}

// Log is the record in the file at Path. A nil Log records nothing and has no
// entries.
type Log struct{ Path string }

var code = regexp.MustCompile(`^[a-z_]{1,40}$`)

// text limits s to most runes, and escapes it if any of it would not be drawn.
func text(s string, most int) string {
	if r := []rune(s); len(r) > most {
		s = string(r[:most])
	}
	if strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) {
		quoted := strconv.QuoteToASCII(s)
		s = quoted[1 : len(quoted)-1]
	}
	return s
}

// site is the origin of s, or "" if it has none to keep.
func site(s string) string {
	if s == "" {
		return ""
	}
	o, err := origin.Normalize(s)
	if err != nil {
		// A save names the account's site, which may be a wildcard.
		var rule origin.Rule
		if rule, err = origin.ParseAccountOrigin(s, true); err == nil {
			o = rule.String()
		}
	}
	if err != nil || len(o) > 300 {
		return ""
	}
	return o
}

// Site is the site of e, with that of the frame that was filled where it is
// another.
func (e Entry) Site() string {
	if e.Frame == "" {
		return e.Origin
	}
	return e.Origin + " (frame " + e.Frame + ")"
}

// bounded is e as it is written and as it is read, since the file may have been
// changed by other means.
func bounded(e Entry) Entry {
	e.Client, e.ClientName, e.Operation = text(e.Client, 16), text(e.ClientName, 64), text(e.Operation, 16)
	if r := []rune(e.Alias); len(r) > 128 {
		e.Alias = string(r[:128])
	}
	e.Origin, e.Frame = site(e.Origin), site(e.Frame)
	e.Fields = slices.Clone(e.Fields[:min(len(e.Fields), 20)])
	for i := range e.Fields {
		e.Fields[i] = text(e.Fields[i], 64)
	}
	if !code.MatchString(e.Result) {
		e.Result = "error"
	}
	e.Accounts = max(e.Accounts, 0)
	return e
}

var errNoPath = errors.New("neither XDG_STATE_HOME nor HOME is an absolute path")

// Append writes e, stamped with the time, and keeps the last Limit entries.
func (l *Log) Append(e Entry) error {
	if l == nil {
		return nil
	}
	if l.Path == "" {
		return errNoPath
	}
	if err := os.MkdirAll(filepath.Dir(l.Path), 0o700); err != nil {
		return err
	}
	// Without the lock, which another process then holds for longer than it
	// should, the line is appended all the same, and shortening is left to a
	// later record.
	unlock, err := vault.LockFile(context.Background(), l.Path+".lock", lockWait)
	locked := err == nil
	if locked {
		defer unlock()
	}
	f, err := open(l.Path, os.O_RDWR|os.O_APPEND|os.O_CREATE)
	if err != nil {
		return err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil {
		return err
	} else if info.Mode().Perm() != 0o600 {
		if err := f.Chmod(0o600); err != nil {
			return err
		}
	}
	e.Time = time.Now().UTC().Truncate(time.Second)
	line, err := json.Marshal(bounded(e))
	if err != nil {
		return err
	}
	line = append(line, '\n')
	if locked {
		data, whole, err := tail(f)
		if err != nil {
			return err
		}
		if !whole || bytes.Count(data, []byte("\n")) >= Limit {
			return l.shorten(data, line)
		}
		// A write that was cut off does not take this line with it.
		if len(data) > 0 && data[len(data)-1] != '\n' {
			line = append([]byte("\n"), line...)
		}
	}
	_, err = f.Write(line)
	return err
}

// shorten replaces the file with the last lines of data and then line. The
// caller holds the lock.
func (l *Log) shorten(data, line []byte) error {
	lines := bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	lines = lines[max(0, len(lines)-(Limit-1)):]
	kept := append(bytes.Join(lines, []byte("\n")), '\n')
	// One name, so that what an interrupted run left is replaced by the next.
	temp := l.Path + ".tmp"
	_ = os.Remove(temp)
	f, err := open(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	_, err = f.Write(append(kept, line...))
	// The umask may have taken the owner's permission too.
	err = errors.Join(err, f.Chmod(0o600), f.Close())
	if err == nil {
		err = os.Rename(temp, l.Path)
	}
	if err != nil {
		_ = os.Remove(temp)
	}
	return err
}

// open opens a regular file, and neither follows a link nor waits on a FIFO.
func open(path string, flag int) (*os.File, error) {
	f, err := os.OpenFile(path, flag|openFlags, 0o600)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return f, nil
}

// tail is the last whole lines of f within readLimit, and whether that is all of
// it.
func tail(f *os.File) ([]byte, bool, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	from := max(0, info.Size()-readLimit)
	data, err := io.ReadAll(io.NewSectionReader(f, from, readLimit))
	if err != nil {
		return nil, false, err
	}
	if from > 0 {
		_, data, _ = bytes.Cut(data, []byte("\n"))
	}
	return data, from == 0, nil
}

// Entries is the record, newest first. A line that is no entry is passed over.
func (l *Log) Entries() ([]Entry, error) {
	if l == nil {
		return nil, nil
	}
	if l.Path == "" {
		return nil, errNoPath
	}
	f, err := open(l.Path, os.O_RDONLY)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, _, err := tail(f)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	lines := bytes.Split(data, []byte("\n"))
	for i := len(lines) - 1; i >= 0 && len(entries) < Limit; i-- {
		var e Entry
		if json.Unmarshal(lines[i], &e) == nil && !e.Time.IsZero() {
			entries = append(entries, bounded(e))
		}
	}
	return entries, nil
}

// overLimit is how many entries past Limit are more than writers that did not
// wait for the lock leave behind.
const overLimit = 100

// Shortenable reports why the file is not kept to its limit, and writes nothing.
// A lock that another process holds for ever shows only as the file growing.
func (l *Log) Shortenable() error {
	lock := l.Path + ".lock"
	switch info, err := os.Stat(lock); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file", lock)
	default:
		if err := writable(lock); err != nil {
			return fmt.Errorf("%s: %w", lock, err)
		}
	}
	f, err := open(l.Path, os.O_RDONLY)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	data, whole, err := tail(f)
	if err != nil {
		return err
	}
	if !whole || bytes.Count(data, []byte("\n")) > Limit+overLimit {
		return fmt.Errorf("%s is well over %d entries; the next record shortens it unless another process holds %s", l.Path, Limit, lock)
	}
	return nil
}

// Writable reports why nothing can be recorded, and writes nothing.
func (l *Log) Writable() error {
	if l.Path == "" {
		return errNoPath
	}
	may := func(path string) error {
		if err := writable(path); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		return nil
	}
	info, err := os.Lstat(l.Path)
	switch {
	case err == nil && !info.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file", l.Path)
	case err == nil:
		if err := may(l.Path); err != nil {
			return err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	// The nearest directory that exists is where the rest is made.
	dir := filepath.Dir(l.Path)
	for {
		info, err := os.Stat(dir)
		if errors.Is(err, fs.ErrNotExist) && filepath.Dir(dir) != dir {
			dir = filepath.Dir(dir)
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%s is not a directory", dir)
		}
		return may(dir)
	}
}
