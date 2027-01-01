//go:build browser

// The sign-in and the navigation during a fill, through every transport.
package e2e_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/chrometest"
)

// eventually waits for ok to hold.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// overTransports runs test once for each way of reaching a browser.
func overTransports(t *testing.T, test func(*testing.T, *env, chrometest.Transport)) {
	t.Helper()
	for _, transport := range chrometest.Transports {
		t.Run(transport.Name, func(t *testing.T) {
			e := newEnv(t)
			t.Chdir(t.TempDir())
			home := os.Getenv("HOME")
			browser := transport.Start(t)
			// The lock for questions is under it, and the user's own acred or
			// another run of the tests may hold that of the real one. The
			// extension's transport has set its own, after go built acred, which
			// needs the real one.
			if os.Getenv("HOME") == home {
				t.Setenv("HOME", t.TempDir())
			}
			t.Setenv(browser.Env, browser.Value)
			test(t, e, browser)
		})
	}
}

func TestTransports(t *testing.T) {
	for _, transport := range chrometest.Transports {
		t.Run(transport.Name, func(t *testing.T) {
			e := newEnv(t)
			t.Chdir(t.TempDir())
			browser := transport.Start(t)
			t.Setenv(browser.Env, browser.Value)

			// The page shows heading once it has loaded.
			await := func(t *testing.T, id, heading string) {
				t.Helper()
				eventually(t, heading, func() bool {
					return browser.Eval(t, id, `function () { return document.readyState === "complete" && document.querySelector("h1")?.textContent }`) ==
						fmt.Sprintf("%q", heading)
				})
			}
			values := func(t *testing.T, id string, n int) {
				t.Helper()
				want := "["
				for i := range n {
					if i > 0 {
						want += ","
					}
					want += `""`
				}
				if got := browser.Eval(t, id, chrometest.Values); got != want+"]" {
					t.Fatalf("values = %s, want %d empty ones", got, n)
				}
			}

			t.Run("sign-in", func(t *testing.T) {
				id, _ := browser.Open(t, e.approved+"/login")
				e.cli(t, "", "fill")
				await(t, id, "Verification")
				e.cli(t, "", "fill")
				eventually(t, "the code", func() bool { return len(accepted(e.app, "/totp")) == 1 })
				if logins := accepted(e.app, "/login"); len(logins) != 1 {
					t.Fatalf("accepted %d passwords, want 1: %v", len(logins), e.app.Posts())
				}
			})

			// A code fill waits for its period after checking the origin and the
			// fields. Taking the current period first holds it there while the
			// page leaves.
			for _, tc := range []struct {
				page, heading, to string
				inputs            int
			}{
				{"totp", "Verification", "unapproved", 1},
				{"totp", "Verification", "reload", 1},
				{"combined", "Sign in with a code", "reload", 3},
			} {
				t.Run("navigation during a fill: "+tc.page+" "+tc.to, func(t *testing.T) {
					before := len(e.app.Posts())
					e.app.Spring() // a wait the last trap page left would be counted
					id, page := browser.Open(t, e.approved+"/trap/"+tc.page+"?to="+tc.to)
					await(t, id, tc.heading)
					// Not so late in a period that the next begins while the fill is held.
					if left := period - time.Duration(time.Now().UnixNano())%period; left < 3*time.Second {
						time.Sleep(left)
					}
					e.deps.Queue.CacheDir = t.TempDir()
					if _, err := e.deps.Queue.Reserve(alias, period); err != nil {
						t.Fatal(err)
					}
					ctx, cancel := context.WithTimeout(t.Context(), toolTimeout)
					defer cancel()
					var got outcome
					var err error
					done := make(chan struct{})
					go func() {
						defer close(done)
						got, err = e.runCLI(ctx, "fill", alias, "--target", page)
					}()
					defer func() { cancel(); <-done }()

					eventually(t, "the fill to reserve a period", func() bool {
						markers, err := filepath.Glob(filepath.Join(e.deps.Queue.CacheDir, "acred", "totp", "*", "*"))
						return err == nil && len(markers) == 2
					})
					// Nothing sits in the page during the wait, neither password nor code.
					values(t, id, tc.inputs)
					eventually(t, "the trap page", func() bool { return e.app.Spring() > 0 })
					select {
					case <-done:
						t.Fatalf("the fill finished before the page left: %s %v", got.raw, err)
					default:
					}
					<-done
					e.check(t, acrederr.Navigated, "fill", got, err)
					if tc.to == "unapproved" {
						await(t, id, "Sign in")
						values(t, id, 3)
					} else {
						await(t, id, tc.heading)
						values(t, id, tc.inputs)
					}
					if posts := e.app.Posts(); len(posts) != before {
						t.Fatalf("the application received %v", posts[before:])
					}
				})
			}
		})
	}
}
