package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/brettinternet/acred/internal/clipboard"
	"github.com/brettinternet/acred/internal/confirm"
)

// Clipboard is a clipboard.Clipboard of the computer that acred runs on, which
// says that it has taken a value.
type Clipboard interface {
	Copy(value string, secret bool) (clipboard.Copy, error)
	Clear(id int) (send bool)
}

// hostClipboard is the system's, or nil where the browser's host cannot copy:
// it has no terminal to send a value through. The browser may have been started
// in tmux, whose clipboard is a terminal's and not the browser's.
func hostClipboard() Clipboard {
	env := func(name string) string {
		if name == "TMUX" {
			return ""
		}
		return os.Getenv(name)
	}
	if clipboard.Choose(env, runtime.GOOS) != clipboard.Pasteboard {
		return nil
	}
	return clipboard.New(env, runtime.GOOS)
}

// clearAfter is how long a copied secret stays. It is a variable for the tests.
var clearAfter = 45 * time.Second

// hostCopies is what the host copied, which it takes off again after clearAfter
// and when it ends.
type hostCopies struct {
	board Clipboard

	mu    sync.Mutex
	ended bool
}

func (c *hostCopies) copy(value string, secret bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Nothing would clear it.
	if c.ended {
		return errors.New("acred is stopping; nothing was copied")
	}
	copied, err := c.board.Copy(value, secret)
	if err != nil {
		return err
	}
	if !copied.Known {
		return errors.New("the clipboard did not take the value")
	}
	if copied.ID != 0 {
		// A later copy has another ID, which this leaves.
		go c.clearAt(copied.ID, time.Now().Add(clearAfter).Round(0), min(clearAfter, time.Second))
	}
	return nil
}

// clearAt clears the copy of id at the deadline, which has no monotonic reading:
// a timer does not count the time the computer sleeps.
func (c *hostCopies) clearAt(id int, deadline time.Time, tick time.Duration) {
	for time.Now().Before(deadline) {
		time.Sleep(tick)
	}
	c.board.Clear(id)
}

// end clears the secret that was copied last, and lets no more be copied. c may
// be nil.
func (c *hostCopies) end() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ended = true
	c.board.Clear(0)
}

// shownValue is what the host answers a show with.
type shownValue struct {
	Value     string     `json:"value"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"` // when a code ends
}

// revealForExtension shows or copies one value of the account that was viewed,
// as operation says. A copy answers with the name of the field alone.
func revealForExtension(ctx context.Context, ops recorded, operation string, args json.RawMessage) (any, error) {
	var in struct {
		Alias   string    `json:"alias"`
		Field   string    `json:"field"`
		SavedAt time.Time `json:"saved_at"`
		// ReplacedAt asks for a previous password, by when it was replaced.
		ReplacedAt time.Time `json:"replaced_at"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	if in.SavedAt.IsZero() {
		return nil, &usageError{msg: "a value is shown or copied of the account that was viewed, by its saved_at"}
	}
	if operation == confirm.Copy && ops.deps.copies == nil {
		return nil, notPermitted("acred cannot copy here; show the value instead", nil)
	}
	got, err := ops.reveal(ctx, operation, in.Alias, in.Field, in.SavedAt, in.ReplacedAt)
	if err != nil {
		return nil, err
	}
	if operation == confirm.Copy {
		if err := ops.deps.copies.copy(got.Value, got.Secret); err != nil {
			return nil, err
		}
		return map[string]string{"copied": in.Field}, nil
	}
	answer := shownValue{Value: got.Value}
	if !got.Until.IsZero() {
		answer.ExpiresAt = &got.Until
	}
	return answer, nil
}
