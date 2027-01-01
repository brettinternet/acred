//go:build browser

// What a native host that a signal stops leaves in the page.
package e2e_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/vault"
)

// blockingPage holds the page's thread while the password is first written, for
// as long as the server takes to answer.
const blockingPage = `<!doctype html><form method="post" action="/done"><input name="user" autocomplete="username">
<input name="pw" type="password"><button>Sign in</button></form>
<script>document.querySelector("[name=pw]").addEventListener("input", () => {
  const request = new XMLHttpRequest();
  request.open("GET", "/block" + location.search, false);
  request.send();
}, {once: true});</script>`

// TestStoppedHostClears signals the host, which is the built acred that the
// browser started, while a fill of the popup or of an agent has written the
// password and not ended, and while one has written nothing yet.
func TestStoppedHostClears(t *testing.T) {
	blocked := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/block":
			blocked <- struct{}{}
			if r.URL.RawQuery == "never" {
				<-release
				return
			}
			time.Sleep(1500 * time.Millisecond)
		case "/done":
			t.Error("the form was sent")
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(blockingPage))
		}
	}))
	t.Cleanup(func() {
		close(release)
		server.CloseClientConnections()
		server.Close()
	})

	cleared := fmt.Sprintf(`[%q,""]`, username)
	tests := []struct {
		name    string
		signals []syscall.Signal
		agent   bool
		never   bool // the page never answers
		command bool // the signal comes while the password's command runs
		values  string
	}{
		{name: "popup", signals: []syscall.Signal{syscall.SIGTERM}, values: cleared},
		{name: "agent", signals: []syscall.Signal{syscall.SIGTERM}, agent: true, values: cleared},
		{name: "hangup", signals: []syscall.Signal{syscall.SIGHUP}, values: cleared},
		{name: "interrupted twice", signals: []syscall.Signal{syscall.SIGINT, syscall.SIGINT}, agent: true, values: cleared},
		{name: "page never answers", signals: []syscall.Signal{syscall.SIGTERM}, never: true},
		{name: "command running", signals: []syscall.Signal{syscall.SIGTERM}, command: true, values: `["",""]`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, name := range []string{"ACRED_CDP_ENDPOINT", "ACRED_USER_DATA_DIR", "ACRED_EXTENSION"} {
				t.Setenv(name, "")
			}
			granted := []string{}
			if tc.agent {
				granted = []string{"127.0.0.1"}
			}
			x := chrometest.StartAcredExtension(t, granted...)
			home := os.Getenv("HOME")
			store, err := vault.Open(chrometest.HostStore())
			if err != nil {
				t.Fatal(err)
			}
			account := vault.Account{
				Alias: alias, Origins: []string{server.URL}, Username: username, Password: password,
				CreatedVia: vault.CreatedViaCLI,
			}
			started := filepath.Join(home, "started")
			if tc.command {
				account.Password, account.PasswordCommand = "", "touch '"+started+"'; sleep 8; echo late"
			}
			if err := (&vault.Service{Store: store}).Save(t.Context(), account, false); err != nil {
				t.Fatal(err)
			}
			address := server.URL + "/login"
			if tc.never {
				address += "?never"
			}
			id := x.OpenTab(t, address)
			host := hostProcess(t, home)

			fill := exec.Command(filepath.Join(home, "acred"), "--json", "fill", alias, "--extension", chrometest.Instance)
			var output strings.Builder
			fill.Stdout = &output
			if tc.agent {
				if err := fill.Start(); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = fill.Process.Kill() })
			} else {
				x.Click(t, address)
				person{x: x}.choose(t, alias)
			}
			if tc.command {
				eventually(t, "the command", func() bool {
					_, err := os.Stat(started)
					return err == nil
				})
			} else {
				select {
				case <-blocked:
				case <-time.After(20 * time.Second):
					t.Fatalf("the password was not written: %s", output.String())
				}
			}
			stopped := time.Now()
			for _, signal := range tc.signals {
				if err := syscall.Kill(host, signal); err != nil {
					t.Fatal(err)
				}
				time.Sleep(100 * time.Millisecond)
			}
			for alive(host) {
				if time.Since(stopped) > 20*time.Second {
					t.Fatal("the host did not end")
				}
				time.Sleep(20 * time.Millisecond)
			}
			took := time.Since(stopped)
			if took > 12*time.Second || tc.command && took > 5*time.Second {
				t.Errorf("the host took %s to end", took)
			}
			if tc.agent {
				_ = fill.Wait()
				if !strings.Contains(output.String(), `"error"`) {
					t.Errorf("fill = %s", output.String())
				}
			}
			if tc.never {
				return // nothing reads a page that never answers
			}
			got := x.Eval(t, id, chrometest.Values)
			t.Logf("values = %s, ended in %s", got, took)
			if got != tc.values {
				t.Errorf("values = %s, want %s", got, tc.values)
			}
		})
	}
}

// alive reports that a process has not exited. The browser may not have reaped
// one that has.
func alive(pid int) bool {
	state, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	return err == nil && !strings.HasPrefix(strings.TrimSpace(string(state)), "Z")
}

// hostProcess is the ID of the process the browser started as its host.
func hostProcess(t *testing.T, home string) (pid int) {
	t.Helper()
	eventually(t, "one host process", func() bool {
		out, _ := exec.Command("pgrep", "-f", regexp.QuoteMeta(filepath.Join(home, "acred"))+" chrome-extension://").Output()
		var err error
		pid, err = strconv.Atoi(strings.TrimSpace(string(out)))
		return err == nil
	})
	return pid
}
