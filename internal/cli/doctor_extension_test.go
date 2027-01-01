//go:build darwin || linux

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The browser's host may read another file than doctor does, so a setting that
// it would take differently must not be reported as if it were in effect.
func TestDoctorSettingsTheHostMayNotRead(t *testing.T) {
	h := doctorHarness(t)
	home := os.Getenv("HOME")
	// The extension check appears only with a manifest.
	for _, dir := range []string{"Library/Application Support/Chromium", ".config/chromium"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	h.run(t, ExitOK, "extension", "install", "--browser", "chromium")
	usual := filepath.Join(home, ".config", "acred", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(usual), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ named, usual, keys string }{
		{"save: allow", "", "extension.save"},
		{"save: deny", "save: allow", "extension.save"},
		{"fill: confirm", "", "extension.fill"},
		{"save: deny, fill: confirm", "", "extension.save and extension.fill"},
		{"save: confirm, fill: allow", "", ""},
		{"save: deny, fill: confirm", "save: deny, fill: confirm", ""},
	} {
		named := writeConfig(t, "extension: {"+tc.named+"}\n")
		if err := os.WriteFile(usual, []byte("extension: {"+tc.usual+"}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		out, _ := h.run(t, ExitError, "--json", "doctor") // there is no browser
		var report struct{ Checks []check }
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatal(err)
		}
		got := report.Checks[len(report.Checks)-1]
		want, fix := statusOK, ""
		if tc.keys != "" {
			want, fix = statusWarn, "set "+tc.keys+" in "+usual+" too"
		}
		if got.Name != "extension" || got.Status != want || got.Fix != fix ||
			(tc.keys != "" && !strings.Contains(got.Message, "may not read "+named+", which sets "+tc.keys)) {
			t.Errorf("%+v: %+v", tc, got)
		}
	}
}
