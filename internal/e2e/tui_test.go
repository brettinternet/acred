//go:build browser

package e2e_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/cli"
)

// unasked is a terminal nothing is asked at.
type unasked struct{ cli.Prompter }

func (unasked) Terminal() bool { return true }
func (unasked) Close() error   { return nil }

type drawing struct {
	mu    sync.Mutex
	drawn strings.Builder
}

func (s *drawing) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drawn.Write(p)
}

func (s *drawing) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return ansi.Strip(s.drawn.String())
}

func TestTUIShowsOpenTabs(t *testing.T) {
	for _, transport := range chrometest.Transports {
		t.Run(transport.Name, func(t *testing.T) {
			e := newEnv(t)
			t.Chdir(t.TempDir())
			browser := transport.Start(t)
			browser.Open(t, e.approved+"/login?password=left-in-url")
			if transport.Name == "cdp" {
				// The default profile, where a fill would write .acred/.gitignore.
				if err := os.Mkdir(".acred", 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(browser.Value, filepath.Join(".acred", "profile")); err != nil {
					t.Fatal(err)
				}
			} else {
				t.Setenv(browser.Env, browser.Value)
			}
			written := func() (names []string) {
				for _, dir := range []string{".", ".acred"} {
					entries, _ := os.ReadDir(dir)
					for _, entry := range entries {
						names = append(names, filepath.Join(dir, entry.Name()))
					}
				}
				return names
			}
			before := strings.Join(written(), " ")

			input, keys := io.Pipe()
			defer keys.Close()
			deps := cli.DefaultDependencies(input, io.Discard)
			deps.OpenStore = e.deps.OpenStore
			deps.Prompter = unasked{}
			deps.IsTerminal = func(io.Writer) bool { return true }
			drawn := &drawing{}
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			done := make(chan int, 1)
			go func() {
				done <- cli.RunWithDeps(ctx, []string{"acred"}, cli.BuildInfo{}, deps, drawn, io.Discard)
			}()
			eventually(t, "the open tab", func() bool { return strings.Contains(drawn.text(), "open") })
			text := drawn.text()
			for _, want := range []string{username, "password totp", "127.0.0.1", "Chrom"} {
				if !strings.Contains(text, want) {
					t.Errorf("no %q on the screen:\n%s", want, text)
				}
			}
			e.noSecrets(t, text)
			if strings.Contains(text, "left-in-url") {
				t.Errorf("a full URL is drawn:\n%s", text)
			}
			stop()
			if code := <-done; code != cli.ExitOK {
				t.Errorf("exit %d", code)
			}
			if after := strings.Join(written(), " "); after != before {
				t.Errorf("the working directory held %q, then %q", before, after)
			}
		})
	}
}
