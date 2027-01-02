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
	"time"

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

			drawn, _, stop := startTUI(t, e)
			eventually(t, "the open tab", func() bool { return strings.Contains(drawn.text(), "Open in Chrom") })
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
			if after := strings.Join(written(), " "); after != before {
				t.Errorf("the working directory held %q, then %q", before, after)
			}
		})
	}
}

// startTUI runs acred at a terminal. press types at it, and stop ends it as a
// signal does.
func startTUI(t *testing.T, e *env) (drawn *drawing, press func(...string), stop func()) {
	t.Helper()
	input, keys := io.Pipe()
	deps := cli.DefaultDependencies(input, io.Discard)
	deps.OpenStore, deps.Queue = e.deps.OpenStore, e.deps.Queue
	deps.Prompter = unasked{}
	if e.deps.Activity != nil {
		deps.Activity = e.deps.Activity
	}
	deps.IsTerminal = func(io.Writer) bool { return true }
	drawn = &drawing{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan int, 1)
	go func() {
		done <- cli.RunWithDeps(ctx, []string{"acred"}, cli.BuildInfo{}, deps, drawn, io.Discard)
	}()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			if code := <-done; code != cli.ExitOK {
				t.Errorf("exit %d", code)
			}
			_ = keys.Close()
		})
	}
	t.Cleanup(stop)
	press = func(typed ...string) {
		for _, key := range typed {
			if _, err := keys.Write([]byte(key)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return drawn, press, stop
}

// f signs in, in both steps. With two tabs that fit, one is offered and
// filled. F fills a new password.
func TestTUIFills(t *testing.T) {
	for _, transport := range chrometest.Transports {
		// start opens the pages and the TUI, once it shows want of their tabs.
		start := func(t *testing.T, want string, paths ...string) (*env, *drawing, func(...string)) {
			t.Helper()
			e := newEnv(t)
			t.Chdir(t.TempDir())
			browser := transport.Start(t)
			t.Setenv(browser.Env, browser.Value)
			for _, path := range paths {
				browser.Open(t, e.approved+path)
			}
			drawn, press, _ := startTUI(t, e)
			eventually(t, "the open tabs", func() bool { return strings.Contains(drawn.text(), want) })
			return e, drawn, press
		}
		t.Run(transport.Name+" two steps", func(t *testing.T) {
			e, _, press := start(t, "Open in Chrom", "/login")
			press("f")
			eventually(t, "the password", func() bool { return len(accepted(e.app, "/login")) == 1 })
			// f does nothing until the first fill has ended, so press it
			// until the code arrives.
			eventually(t, "the code", func() bool {
				press("f")
				time.Sleep(200 * time.Millisecond)
				return len(accepted(e.app, "/totp")) == 1
			})
		})
		t.Run(transport.Name+" two tabs", func(t *testing.T) {
			e, drawn, press := start(t, "●2 ", "/login?password=left-in-url", "/login")
			press("f")
			eventually(t, "the menu", func() bool { return strings.Contains(drawn.text(), "which tab?") })
			if len(e.app.Posts()) != 0 || strings.Contains(drawn.text(), "left-in-url") {
				t.Fatalf("posts %v, screen:\n%s", e.app.Posts(), drawn.text())
			}
			press("j", "\r")
			eventually(t, "the sign-in", func() bool { return len(accepted(e.app, "/login")) == 1 })
		})
		t.Run(transport.Name+" new password", func(t *testing.T) {
			e, drawn, press := start(t, "Open in Chrom", "/register")
			// username, new-password, and submit.
			press("F", " ", "j", "j", " ", "j", "j", " ", "\r")
			defer func() {
				if t.Failed() {
					t.Log(drawn.text())
				}
			}()
			eventually(t, "the registration", func() bool { return len(e.app.Posts()) == 1 })
			post := e.app.Posts()[0]
			if post.Path != "/register" || post.Form.Get("password") != password || post.Form.Get("confirm") != password {
				t.Fatalf("posted %s", post.Path)
			}
		})
	}
}
