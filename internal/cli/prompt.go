package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/term"
)

// Prompter asks the person at the terminal. Prompts never go to stdout.
type Prompter interface {
	// Terminal reports whether there is a terminal to ask at.
	Terminal() bool
	// Line reads one line with echo.
	Line(ctx context.Context, prompt string) (string, error)
	// Secret reads one line without echo.
	Secret(ctx context.Context, prompt string) (string, error)
	// Say prints one line, such as why an answer was not accepted.
	Say(message string)
	// Close gives the terminal back. It is safe to call without a prior prompt.
	Close() error
}

// terminal prompts on errOut and reads from in when it is a terminal.
//
// From the first prompt until Close the terminal is raw, brackets what is
// pasted, and this process does the echoing. Input that arrives before its prompt is therefore never shown,
// and keys such as Ctrl-C and Ctrl-Z raise no signal that could leave the
// terminal half configured or hand a half-typed secret to the shell.
type terminal struct {
	in     io.Reader
	errOut io.Writer

	state *term.State // non-nil while raw
	lines *term.Terminal
}

// errCancelledAtTerminal is Ctrl-C, or Ctrl-D on an empty line.
var errCancelledAtTerminal = errors.New("cancelled at the terminal")

// noHistory keeps Up and Down from recalling an earlier answer, which would
// let a username or "y" be entered unseen as a password or TOTP secret.
type noHistory struct{}

func (noHistory) Add(string)    {}
func (noHistory) Len() int      { return 0 }
func (noHistory) At(int) string { panic("history is empty") }

func newLineEditor(rw io.ReadWriter) *term.Terminal {
	lines := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{&typedInput{r: rw}, rw}, "")
	lines.History = noHistory{}
	return lines
}

// isTerminal reports whether out is a terminal.
func isTerminal(out io.Writer) bool {
	f, ok := out.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func (t *terminal) file() (*os.File, bool) {
	f, ok := t.in.(*os.File)
	return f, ok && term.IsTerminal(int(f.Fd()))
}

func (t *terminal) Terminal() bool {
	_, ok := t.file()
	return ok
}

func (t *terminal) Line(ctx context.Context, prompt string) (string, error) {
	return t.read(ctx, func(lines *term.Terminal) (string, error) {
		lines.SetPrompt(prompt)
		return lines.ReadLine()
	})
}

func (t *terminal) Secret(ctx context.Context, prompt string) (string, error) {
	return t.read(ctx, func(lines *term.Terminal) (string, error) {
		return lines.ReadPassword(prompt)
	})
}

func (t *terminal) Say(message string) {
	if t.state == nil {
		fmt.Fprintln(t.errOut, message)
		return
	}
	// The line editor ends lines as a raw terminal needs.
	_, _ = fmt.Fprintln(t.lines, message)
}

func (t *terminal) Close() error {
	if t.state == nil {
		return nil
	}
	f, _ := t.file()
	t.lines.SetBracketedPasteMode(false)
	err := term.Restore(int(f.Fd()), t.state)
	t.state = nil
	return err
}

// read runs one terminal read that ctx can abandon, leaving it pending until
// the process exits.
func (t *terminal) read(ctx context.Context, read func(*term.Terminal) (string, error)) (string, error) {
	f, ok := t.file()
	if !ok {
		return "", &usageError{msg: "stdin is not a terminal"}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if t.state == nil {
		state, err := term.MakeRaw(int(f.Fd()))
		if err != nil {
			return "", fmt.Errorf("set up terminal: %w", err)
		}
		t.state = state
		t.lines = newLineEditor(struct {
			io.Reader
			io.Writer
		}{f, t.errOut})
		t.lines.SetBracketedPasteMode(true)
	}

	type answer struct {
		line string
		err  error
	}
	ch := make(chan answer, 1)
	go func() {
		line, err := read(t.lines)
		ch <- answer{line, err}
	}()
	var err error
	select {
	case a := <-ch:
		switch {
		// A line that was all pasted is a line like any other.
		case a.err == nil, errors.Is(a.err, term.ErrPasteIndicator):
			return a.line, nil
		case errors.Is(a.err, io.EOF): // Ctrl-C, or Ctrl-D on an empty line
			err = errCancelledAtTerminal
		default:
			err = fmt.Errorf("read from terminal: %w", a.err)
		}
	case <-ctx.Done():
		err = ctx.Err()
	}
	_ = t.Close()
	fmt.Fprintln(t.errOut)
	return "", err
}
