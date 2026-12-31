//go:build darwin || linux

package extension

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstallLeavesForeignManifests(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	base := filepath.Join(home, ".config")
	chromium, brave := "chromium", "BraveSoftware/Brave-Browser"
	if runtime.GOOS == "darwin" {
		base, chromium = filepath.Join(home, "Library", "Application Support"), "Chromium"
	}
	manifest := func(browser string) string {
		return filepath.Join(base, browser, "NativeMessagingHosts", HostName+".json")
	}
	for _, browser := range []string{chromium, brave} {
		if err := os.MkdirAll(filepath.Join(base, browser), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// Another program's manifest under acred's name.
	foreign := strings.ReplaceAll(string(HostManifest("/opt/other")), ID, strings.Repeat("a", 32))
	if err := os.MkdirAll(filepath.Dir(manifest(brave)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest(brave), []byte(foreign), 0o600); err != nil {
		t.Fatal(err)
	}
	untouched := func() {
		t.Helper()
		if data, err := os.ReadFile(manifest(brave)); err != nil || string(data) != foreign {
			t.Fatalf("the foreign manifest changed: %q, %v", data, err)
		}
	}

	if _, err := Install("/opt/acred", ""); err == nil {
		t.Fatal("Install wrote over a foreign manifest")
	}
	if _, err := os.Stat(manifest(chromium)); !os.IsNotExist(err) {
		t.Fatalf("a refused Install wrote a manifest: %v", err)
	}
	untouched()

	written, err := Install("/opt/acred", "chromium")
	if err != nil || len(written) != 1 || written[0].Path != manifest(chromium) {
		t.Fatalf("Install = %+v, %v", written, err)
	}
	removed, kept, err := Uninstall("")
	if err != nil || len(removed) != 1 || len(kept) != 1 {
		t.Fatalf("Uninstall = %+v, %+v, %v", removed, kept, err)
	}
	untouched()
	// A browser that is not installed gets no directory.
	if _, err := Install("/opt/acred", "edge"); err == nil {
		t.Fatal("Install found a browser that is not there")
	}
}
