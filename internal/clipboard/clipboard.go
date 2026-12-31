// Package clipboard puts a value on the clipboard of the computer the person
// sits at, and takes it off again.
package clipboard

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Route is how a value reaches the clipboard.
type Route int

// The routes, the first that applies.
const (
	// Tmux has tmux send the value to its client's terminal.
	Tmux Route = iota
	// Terminal is OSC 52, which the program writes between its frames.
	Terminal
	// Pasteboard is the system pasteboard of macOS.
	Pasteboard
)

// Choose takes the route for a program with the environment getenv on goos.
func Choose(getenv func(string) string, goos string) Route {
	switch {
	case getenv("TMUX") != "":
		return Tmux
	case getenv("SSH_CONNECTION") != "" || getenv("SSH_TTY") != "" || goos != "darwin":
		return Terminal
	}
	return Pasteboard
}

// tmuxTimeout bounds each call of tmux.
const tmuxTimeout = 5 * time.Second

// Clipboard copies by one route, and keeps how to clear the last secret.
type Clipboard struct {
	route Route

	mu     sync.Mutex
	copies int
	// clear takes the last secret off, and reports that the program must do it,
	// by sending a space as OSC 52. Nil when there is no secret to clear.
	clear func() (send bool)
}

// New copies as a program with the environment getenv on goos does.
func New(getenv func(string) string, goos string) *Clipboard {
	return &Clipboard{route: Choose(getenv, goos)}
}

// Copy is what became of a value to be copied.
type Copy struct {
	// Send says that the program has to send the value as OSC 52, and then call
	// Sent. A terminal does not answer it.
	Send bool
	// Known says that the value is on the clipboard.
	Known bool
	// ID names a secret that Clear takes off again, else it is 0.
	ID int
}

// Copy puts value on the clipboard, or says that the program has to. A secret
// is kept to be cleared. Anything else stays, and ends the clearing of what it
// replaced.
func (c *Clipboard) Copy(value string, secret bool) (Copy, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch c.route {
	case Tmux:
		// A tmux too old for load-buffer -w, or gone, leaves OSC 52.
		if tmuxCopy(value) != nil {
			return Copy{Send: true}, nil
		}
		clear := func() bool { return tmuxCopy(" ") != nil }
		return Copy{ID: c.keep(secret, clear)}, nil
	case Pasteboard:
		clear, err := systemCopy(value)
		if err != nil {
			return Copy{}, err
		}
		return Copy{Known: true, ID: c.keep(secret, func() bool { clear(); return false })}, nil
	}
	return Copy{Send: true}, nil
}

// Sent records that the program sent a value as OSC 52, and returns its ID.
func (c *Clipboard) Sent(secret bool) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.keep(secret, func() bool { return true })
}

func (c *Clipboard) keep(secret bool, clear func() bool) int {
	c.clear = nil
	c.copies++
	if !secret {
		return 0
	}
	c.clear = clear
	return c.copies
}

// Clear takes the secret of id off the clipboard, or with 0 whichever is on it,
// and does nothing if there is none or another copy came after. send says that
// the program has to do it, by sending a space as OSC 52: an empty one does not
// pass through tmux, and terminals differ on what it means. Such a secret is
// kept until Cleared, since a program that ends can drop what it was sending.
func (c *Clipboard) Clear(id int) (send bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.clear == nil || id != 0 && id != c.copies {
		return false
	}
	if send = c.clear(); !send {
		c.clear = nil
	}
	return send
}

// Cleared records that the space the program sent to clear the secret of id has
// been written.
func (c *Clipboard) Cleared(id int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if id == c.copies {
		c.clear = nil
	}
}

// tmuxCopy has tmux put value on its client's clipboard and keep no buffer of
// it. The value goes in on stdin, never in an argument, which ps shows. It takes
// no context: a tmux that was stopped here may already have sent the value,
// which then has to be cleared.
func tmuxCopy(value string) error {
	loading, cancel := context.WithTimeout(context.Background(), tmuxTimeout)
	defer cancel()
	load := exec.CommandContext(loading, "tmux", "load-buffer", "-w", "-b", "acred", "-")
	load.Stdin = strings.NewReader(value)
	err := load.Run()
	// Even if the load timed out.
	deleting, done := context.WithTimeout(context.Background(), tmuxTimeout)
	defer done()
	_ = exec.CommandContext(deleting, "tmux", "delete-buffer", "-b", "acred").Run()
	return err
}
