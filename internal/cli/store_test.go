package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/vault"
)

// Each of the store's settings comes from its own highest level, and the file
// store is used only when something names it.
func TestStoreSelection(t *testing.T) {
	h := newHarness(t)
	var opened []vault.Options
	h.deps.OpenStore = func(o vault.Options) (vault.Store, error) {
		opened = append(opened, o)
		return h.store, nil
	}
	platform := vault.PlatformStore().Name
	data := filepath.Join(os.Getenv("HOME"), ".local", "share", "acred", "vault")
	t.Setenv("XDG_DATA_HOME", "relative") // ignored
	list := func(want vault.Options, args ...string) {
		t.Helper()
		opened = nil
		h.run(t, ExitOK, append([]string{"account", "list"}, args...)...)
		if len(opened) != 1 || opened[0] != want {
			t.Errorf("%v: opened %+v, want %+v", args, opened, want)
		}
	}

	list(vault.Options{Name: platform})
	// A path or key file selects nothing.
	t.Setenv(storePathEnv, "from-variable")
	t.Setenv(storeKeyEnv, "key")
	list(vault.Options{Name: platform})
	t.Setenv(storePathEnv, "")
	t.Setenv(storeKeyEnv, "")

	writeConfig(t, "store: {type: file, path: from-file, key-file: file-key}\n")
	list(vault.Options{Name: "file", Path: "from-file", KeyFile: "file-key"})
	list(vault.Options{Name: platform}, "--store", platform)
	t.Setenv(storePathEnv, "from-variable")
	list(vault.Options{Name: "file", Path: "from-variable", KeyFile: "file-key"}, "--store", "file")
	t.Setenv(storeEnv, platform)
	list(vault.Options{Name: platform})
	list(vault.Options{Name: "file", Path: "from-variable", KeyFile: "file-key"}, "--store=file")

	writeConfig(t, "")
	t.Setenv(storePathEnv, "")
	t.Setenv(storeEnv, "file")
	list(vault.Options{Name: "file", Path: data})

	other := vault.StoreKeychain
	if platform == other {
		other = vault.StoreSecretService
	}
	opened = nil
	for _, args := range [][]string{
		{"--store", other}, {"--store", testPassword}, {"--store", ""},
	} {
		for _, command := range [][]string{{"account", "list"}, {"fill"}, {"mcp"}, {"doctor"}} {
			h.run(t, ExitUsage, append(command, args...)...)
		}
	}
	t.Setenv(storeEnv, other)
	h.run(t, ExitUsage, "account", "rm", "site", "--yes")
	if len(opened) != 0 {
		t.Errorf("a refused selection opened %+v", opened)
	}
}

func TestFileStoreCommands(t *testing.T) {
	h := doctorHarness(t)
	h.deps.OpenStore = vault.Open
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	key, dir := filepath.Join(root, "key"), filepath.Join(root, "vault")
	t.Setenv(storeEnv, "file")
	t.Setenv(storePathEnv, dir)

	// A key given where a path belongs is never repeated, nor made a directory.
	t.Chdir(t.TempDir())
	raw := []byte(strings.Repeat("\xfb\xef", 16))
	value := base64.StdEncoding.EncodeToString(raw)
	bare := strings.TrimRight(value, "=")
	slashes := base64.StdEncoding.EncodeToString(append([]byte{0xff, 0xff}, raw[2:]...))
	for _, tc := range []struct{ given, core string }{
		{slashes, strings.TrimRight(slashes, "=")}, // starts with //
		{value, bare}, {value + " ", bare}, {value + "\r\n", bare}, {" " + value, bare},
		{`"` + value + `"`, bare}, {"'" + value + "'", bare}, {bare, bare},
		{base64.URLEncoding.EncodeToString(raw), base64.RawURLEncoding.EncodeToString(raw)},
		{base64.RawURLEncoding.EncodeToString(raw), base64.RawURLEncoding.EncodeToString(raw)},
	} {
		for _, at := range []struct{ variable, key string }{{storePathEnv, "path"}, {storeKeyEnv, "key-file"}} {
			for _, fromFile := range []bool{false, true} {
				t.Setenv(storePathEnv, dir)
				t.Setenv(storeKeyEnv, key)
				if fromFile {
					t.Setenv(at.variable, "")
					quoted, err := json.Marshal(tc.given)
					if err != nil {
						t.Fatal(err)
					}
					writeConfig(t, "store: {"+at.key+": "+string(quoted)+"}\n")
				} else {
					t.Setenv(at.variable, tc.given)
				}
				for _, args := range [][]string{{"doctor"}, {"--json", "doctor"}, {"account", "add"}, {"account", "list"}, {"account", "rm", "site"}, {"fill"}, {"mcp"}} {
					if out, errOut := h.run(t, ExitUsage, args...); strings.Contains(out+errOut, tc.core) {
						t.Fatalf("%q %s %v repeats the key: %q %q", tc.given, at.key, args, out, errOut)
					}
				}
				writeConfig(t, "")
			}
		}
	}
	if left, err := os.ReadDir("."); err != nil || len(left) != 0 {
		t.Fatalf("made %v (%v)", left, err)
	}
	t.Setenv(storePathEnv, dir)
	t.Setenv(storeKeyEnv, "")

	// Refused before anything is typed.
	h.prompt.answers = nil
	_, errOut := h.run(t, ExitError, "account", "add", "site", "--site", "https://example.com")
	if !strings.Contains(errOut, "no key file") || !strings.Contains(errOut, "("+acrederr.StoreUnavailable+")") {
		t.Fatalf("add without a key: %q", errOut)
	}
	t.Setenv(storeKeyEnv, key)
	store, _ := h.doctor(t, ExitError)
	checkFailed(t, store, acrederr.StoreUnavailable, "openssl rand -base64 32 > "+key)

	encoded := base64.StdEncoding.EncodeToString(make([]byte, 32))
	if err := os.WriteFile(key, []byte(encoded), 0o600); err != nil {
		t.Fatal(err)
	}
	h.add(t, "site", "https://example.com", "")
	if out, _ := h.run(t, ExitOK, "fill", "site", "--no-submit"); !strings.Contains(out, "Filled") {
		t.Fatalf("fill = %q", out)
	}
	h.bound = nil
	store, _ = h.doctor(t, ExitError) // there is no browser
	if store.Status != statusOK || store.Details["store"] != "file" || store.Details["selected_by"] != "variable" || store.Details["key_file"] != key ||
		!strings.Contains(store.Message, "protected as the key file") {
		t.Fatalf("store = %+v", store)
	}
	if err := os.Chmod(key, 0o644); err != nil {
		t.Fatal(err)
	}
	store, _ = h.doctor(t, ExitError)
	checkFailed(t, store, acrederr.StoreDenied, "chmod 600 "+key)
	if err := os.Chmod(key, 0o600); err != nil {
		t.Fatal(err)
	}

	// A damaged account fails with its code, and can still be removed.
	entries, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %v (%v)", entries, err)
	}
	if err := os.WriteFile(entries[0], []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := h.run(t, ExitError, "--json", "fill", "site")
	var failure errorEnvelope
	if err := json.Unmarshal([]byte(out), &failure); err != nil || failure.Error.Code != acrederr.StoreDenied {
		t.Fatalf("fill of a damaged account = %q", out)
	}
	// Whether it names a token cannot be told, so the token is saved, and the
	// question is that of a replacement.
	asked := &answers{yes: true}
	h.deps.Confirmer = asked
	h.prompt.answers = []string{"token"}
	h.run(t, ExitOK, "token", "add", "op-work")
	if len(asked.asked) != 1 || !asked.asked[0].Replaces {
		t.Errorf("token add beside a damaged account asked %+v", asked.asked)
	}
	h.run(t, ExitOK, "account", "rm", "site", "--yes")
	h.run(t, ExitOK, "account", "list")

	// So can a damaged token, which its error says how to do.
	tokens, err := filepath.Glob(filepath.Join(dir, "*.acred-token"))
	if err != nil || len(tokens) != 1 {
		t.Fatalf("tokens = %v (%v)", tokens, err)
	}
	data, err := os.ReadFile(tokens[0])
	if err != nil {
		t.Fatal(err)
	}
	// Cut inside its metadata, the file is damaged to every read and still shows
	// its name.
	if err := os.WriteFile(tokens[0], data[:bytes.Index(data, []byte("saved_at"))], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, errOut := h.run(t, ExitError, "token", "list"); !strings.Contains(errOut, "acred token rm --store file op-work") {
		t.Errorf("token list beside a damaged token = %q", errOut)
	}
	// It still asks, and says when there is none.
	h.prompt.answers = []string{"n"}
	if _, errOut := h.run(t, ExitError, "token", "rm", "op-work"); !strings.Contains(errOut, "was not removed") {
		t.Errorf("a refused removal = %q", errOut)
	}
	h.run(t, ExitOK, "token", "rm", "op-work", "--yes")
	if _, errOut := h.run(t, ExitError, "token", "rm", "op-work", "--yes"); !strings.Contains(errOut, "no token has that name") {
		t.Errorf("a second removal = %q", errOut)
	}
}

// The processes that read one configuration file must share a lock and a queue,
// from whatever directory each runs.
func TestCacheDir(t *testing.T) {
	h := newHarness(t)
	config := writeConfig(t, "cache-dir: cache\n")
	t.Chdir(t.TempDir())
	h.add(t, "site", "https://example.com", testSeed)
	h.run(t, ExitOK, "fill", "site", "--only", "totp")

	shared := filepath.Join(filepath.Dir(config), "cache", "acred")
	if markers, err := filepath.Glob(filepath.Join(shared, "totp", "*", "*")); err != nil || len(markers) != 1 {
		t.Errorf("TOTP queue beside the configuration file = %v (%v)", markers, err)
	}
}
