package vault

import (
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/totp"
)

// An MCP client may start acred without the XDG_CACHE_HOME that a shell
// exports. On macOS it must not matter, or the two neither take turns for a
// TOTP code nor order their saves.
func TestCacheSharedWhateverXDGCacheHome(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	queue := &totp.Queue{Now: func() time.Time { return time.Unix(3_000_000, 0) }}

	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	unlock, err := lockFile(t.Context(), "", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	first, err := queue.Reserve("site", 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("XDG_CACHE_HOME", "")
	if _, err := lockFile(t.Context(), "", 30*time.Millisecond); !acrederr.IsCode(err, acrederr.StoreUnavailable) {
		t.Errorf("a save without it took the held lock: %v", err)
	}
	second, err := queue.Reserve("site", 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if second.Step == first.Step {
		t.Errorf("both were given step %d", first.Step)
	}
}
