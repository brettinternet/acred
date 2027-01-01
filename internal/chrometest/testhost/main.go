// Command testhost is acred with a confirmer that a test answers, for the
// browser tests: a test must never ask the person at the computer. It writes the
// question to confirm/asked under HOME and reads the answer, "yes" or anything
// else, from confirm/answer. A question withdrawn leaves confirm/withdrawn.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/brettinternet/acred/internal/cli"
	"github.com/brettinternet/acred/internal/clipboard"
	"github.com/brettinternet/acred/internal/confirm"
)

type fileConfirmer struct{}

func (fileConfirmer) Confirm(ctx context.Context, change confirm.Change) error {
	dir := filepath.Join(os.Getenv("HOME"), "confirm")
	question, err := json.Marshal(change)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Whole or not there, as the test reads it.
	partial := filepath.Join(dir, "partial")
	if err := os.WriteFile(partial, question, 0o600); err != nil {
		return err
	}
	if err := os.Rename(partial, filepath.Join(dir, "asked")); err != nil {
		return err
	}
	for {
		answer, err := os.ReadFile(filepath.Join(dir, "answer"))
		if err == nil {
			_ = os.Remove(filepath.Join(dir, "answer"))
			if string(answer) == "yes" {
				return nil
			}
			return errors.New("denied")
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		select {
		case <-ctx.Done():
			_ = os.WriteFile(filepath.Join(dir, "withdrawn"), nil, 0o600)
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// fileClipboard holds what was copied in the file clipboard under HOME: a test
// must never write the person's pasteboard.
type fileClipboard struct{ copies int }

func (c *fileClipboard) Copy(value string, _ bool) (clipboard.Copy, error) {
	c.copies++
	err := os.WriteFile(filepath.Join(os.Getenv("HOME"), "clipboard"), []byte(value), 0o600)
	return clipboard.Copy{Known: true, ID: c.copies}, err
}

func (c *fileClipboard) Clear(id int) bool {
	if id == 0 && c.copies > 0 || id == c.copies && id > 0 {
		_ = os.WriteFile(filepath.Join(os.Getenv("HOME"), "clipboard"), nil, 0o600)
	}
	return false
}

func main() {
	deps := cli.DefaultDependencies(os.Stdin, os.Stderr)
	deps.Confirmer = fileConfirmer{}
	deps.Clipboard = &fileClipboard{}
	os.Exit(cli.RunWithDeps(context.Background(), os.Args, cli.BuildInfo{}, deps, os.Stdout, os.Stderr))
}
