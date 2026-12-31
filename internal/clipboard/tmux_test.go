//go:build unix

package clipboard

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A paste buffer is readable by every process of the user, so a copy must leave
// none. It runs a tmux server of its own, never the person's.
func TestTmuxKeepsNoBuffer(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("no tmux")
	}
	// Short, as a socket's path has to be.
	dir, err := os.MkdirTemp("/tmp", "acred-tmux-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s")
	tmux := func(args ...string) string {
		out, err := exec.Command("tmux", append([]string{"-S", socket, "-f", "/dev/null"}, args...)...).Output()
		if err != nil {
			t.Fatalf("tmux %s: %v", args[0], err)
		}
		return string(out)
	}
	tmux("new-session", "-d")
	t.Cleanup(func() { tmux("kill-server") })
	// What the clipboard's own calls of tmux go by.
	t.Setenv("TMUX", socket+",0,0")

	board := New(os.Getenv, "linux")
	got, err := board.Copy("made-up", true)
	if err != nil || got.Send || got.ID == 0 {
		t.Fatalf("copy = %+v, %v", got, err)
	}
	if buffers := tmux("list-buffers"); buffers != "" {
		t.Fatalf("after a copy tmux holds %q", buffers)
	}
	if board.Clear(got.ID) {
		t.Fatal("tmux did not take the clearing")
	}
	if buffers := tmux("list-buffers"); buffers != "" {
		t.Fatalf("after a clear tmux holds %q", buffers)
	}
}
