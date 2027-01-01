package clipboard

import "testing"

// A value in tmux or over SSH must not land on the clipboard of the machine
// acred runs on.
func TestChoose(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		env  map[string]string
		goos string
		want Route
	}{
		{map[string]string{"TMUX": "/tmp/s,1,0", "SSH_TTY": "/dev/ttys001"}, "darwin", Tmux},
		{map[string]string{"TMUX": "/tmp/s,1,0"}, "linux", Tmux},
		{map[string]string{"SSH_CONNECTION": "10.0.0.1 1 10.0.0.2 22"}, "darwin", Terminal},
		{map[string]string{"SSH_TTY": "/dev/ttys001"}, "darwin", Terminal},
		{nil, "linux", Terminal},
		{nil, "darwin", Pasteboard},
	} {
		if got := Choose(func(name string) string { return tc.env[name] }, tc.goos); got != tc.want {
			t.Errorf("%v on %s = %d, want %d", tc.env, tc.goos, got, tc.want)
		}
	}
}
