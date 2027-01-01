package cli

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"go.yaml.in/yaml/v4"
)

// writeConfig makes content the configuration file, through ACRED_CONFIG.
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ACRED_CONFIG", path)
	return path
}

// A file that is not wholly understood stops every command, naming the file and
// the key and no value.
func TestConfigRefused(t *testing.T) {
	for _, tc := range []struct {
		content string
		want    string
	}{
		{"plugin: {}\n", "plugin: line 1: unknown key"},
		{"store:\n  passphrase: hunter2\n", "store.passphrase: line 2: unknown key"},
		{"store:\n  type: hunter2\n", "store.type: line 2: want one of keychain, secret-service, file"},
		{"browser:\n  profile: chromium\n", "browser.profile: line 2: unknown key"},
		{"browser:\n  extension: ../hunter2\n", "browser.extension: line 2: an extension"},
		{"browser:\n  user-data-dir: a\n  user-data-dir: a\n", "browser.user-data-dir: line 3: the key is given twice"},
		{"browser: {}\nbrowser: {}\n", "browser: line 2: the key is given twice"},
		{"browser:\n  user-data-dir: true\n", "browser.user-data-dir: line 2: want a string"},
		{"browser:\n  user-data-dir: 9222\n", "browser.user-data-dir: line 2: want a string"},
		{"browser:\n  user-data-dir:\n", "browser.user-data-dir: line 2: want a string"},
		{"browser:\n  user-data-dir: ''\n", "browser.user-data-dir: line 2: want a string"},
		{"browser:\n", "browser: line 1: want a mapping"},
		{"hunter2\n", "line 1: want a mapping"},
		{"browser:\n  <<: {user-data-dir: a}\n", "browser: line 2: unknown key"},
		{"browser: *hunter2\n", "is not valid YAML"},
		{"browser: \"hunter2\n", "is not valid YAML"},
		{"browser:\n\tuser-data-dir: a\n", "line 2: is not valid YAML"},
		{"browser: {}\n---\nbrowser: {user-data-dir: a}\n", "more than one YAML document"},
		{"browser:\n  cdp-endpoint: http://ann:" + "hunter2" + "@127.0.0.1\n", "browser.cdp-endpoint: line 2: a CDP endpoint"},
		{"browser:\n  cdp-endpoint: http://10.0.0.1/hunter2\n", "browser.cdp-endpoint: line 2: the CDP endpoint host"},
		{"browser: {user-data-dir: a,hunter2}\n", "browser: line 1: unknown key"},
		{"#" + strings.Repeat("x", configLimit), "larger than"},
	} {
		h := newHarness(t)
		path := writeConfig(t, tc.content)
		for _, args := range [][]string{{"account", "list"}, {"fill"}, {"mcp"}} {
			_, errOut := h.run(t, ExitUsage, args...)
			if !strings.Contains(errOut, path) || !strings.Contains(errOut, tc.want) || strings.Contains(errOut, "hunter2") {
				t.Errorf("%.60q %v: %q, want %q", tc.content, args, errOut, tc.want)
			}
		}
	}
}

func TestConfigUnreadable(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	if err := os.WriteFile(at("writable"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// Chmod, since the umask would take the bit from WriteFile's mode.
	if err := os.Chmod(at("writable"), 0o620); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(at("fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(at("gone"), at("dangling")); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"dangling/in": "symbolic link to a missing file",
		"writable":    "may write to it",
		"fifo":        "not a regular file",
		"dangling":    "symbolic link to a missing file",
		".":           "not a regular file",
		"writable/in": "cannot be read",
	} {
		t.Setenv("ACRED_CONFIG", at(name))
		if _, errOut := h.run(t, ExitUsage, "account", "list"); !strings.Contains(errOut, want) {
			t.Errorf("%s: %q, want %q", name, errOut, want)
		}
	}
}

// What repairs a setup works with a broken file.
func TestConfigBrokenStillHelps(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, "bogus: 1\n")
	for _, args := range []string{
		"", "--help", "--version", "version", "help", "account", "fill --help", "completion bash",
		"fill --generate-shell-completion", "account list --generate-shell-completion",
	} {
		h.run(t, ExitOK, strings.Fields(args)...)
	}
}

func TestConfigLocation(t *testing.T) {
	h := newHarness(t)
	t.Chdir(t.TempDir())
	h.add(t, "site", "https://example.com", "")
	home, xdg := t.TempDir(), t.TempDir()
	for path, dir := range map[string]string{
		filepath.Join(home, ".config", "acred", "config.yaml"): "/from-home",
		filepath.Join(xdg, "acred", "config.yaml"):             "/from-xdg",
		// A relative XDG_CONFIG_HOME is ignored.
		filepath.Join("relative", "acred", "config.yaml"): "/from-relative",
		"named.yaml": "/from-named",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("browser: {user-data-dir: "+dir+"}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	defaultDir, err := filepath.Abs(".acred/profile")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		home, xdg, named, want string
	}{
		{home: home, want: "/from-home"},
		{home: home, xdg: xdg, want: "/from-xdg"},
		{home: home, xdg: "relative", want: "/from-home"},
		{home: home, xdg: xdg, named: "named.yaml", want: "/from-named"},
		// A missing file sets nothing, named or not.
		{home: home, xdg: xdg, named: "absent.yaml", want: defaultDir},
		{home: t.TempDir(), want: defaultDir},
		{home: "", want: defaultDir},
	} {
		t.Setenv("HOME", tc.home)
		t.Setenv("XDG_CONFIG_HOME", tc.xdg)
		t.Setenv("ACRED_CONFIG", tc.named)
		h.bound = nil
		h.run(t, ExitOK, "fill", "site", "--no-submit")
		if len(h.bound) != 1 || h.bound[0].Profile.Dir != tc.want {
			t.Errorf("%+v: bound %v", tc, h.bound)
		}
	}
}

func TestDoctorConfig(t *testing.T) {
	h := doctorHarness(t)
	report := func(wantCode int) []check {
		t.Helper()
		out, errOut := h.run(t, wantCode, "--json", "doctor")
		var got struct{ Checks []check }
		if err := json.Unmarshal([]byte(out), &got); err != nil || errOut != "" {
			t.Fatalf("doctor = %q %q (%v)", out, errOut, err)
		}
		return got.Checks
	}

	path := writeConfig(t, "browser: {user-data-dir: mine}\n")
	checks := report(ExitError)
	if checks[0].Status != statusOK || checks[0].Details["path"] != path || checks[0].Details["found"] != true ||
		checks[2].Details["selected_by"] != "file" || checks[2].Details["setting"] != userDataDirKey {
		t.Errorf("read file: %+v", checks)
	}

	// Named and missing is worth a look, though it is no failure.
	t.Setenv("ACRED_CONFIG", path+".absent")
	if checks := report(ExitError); checks[0].Status != statusWarn {
		t.Errorf("named missing file: %+v", checks[0])
	}

	// A broken file is the whole report: no setting falls back to a default.
	writeConfig(t, "browser: {user-data-dri: mine}\n")
	checks = report(ExitUsage)
	if len(checks) != 1 || checks[0].Status != statusFail || checks[0].Code != "usage" || checks[0].Fix == "" ||
		!strings.Contains(checks[0].Message, "browser.user-data-dri") {
		t.Errorf("broken file: %+v", checks)
	}
}

// schemaOf is the JSON Schema of s, without descriptions.
func schemaOf(s setting) map[string]any {
	result := map[string]any{"type": "string", "minLength": 1.0}
	if s.keys != nil {
		properties := map[string]any{}
		for name, sub := range s.keys {
			properties[name] = schemaOf(sub)
		}
		result = map[string]any{"type": "object", "additionalProperties": false, "properties": properties}
	}
	if s.atMostOne {
		result["maxProperties"] = 1.0
	}
	if s.oneOf != nil {
		values := []any{}
		for _, value := range s.oneOf {
			values = append(values, value)
		}
		result["enum"] = values
	}
	if s.def != "" {
		result["default"] = s.def
	}
	return result
}

// The published schema and the keys acred reads say the same: the same keys,
// types, sets, and defaults, and a description of each.
func TestConfigSchema(t *testing.T) {
	data, err := os.ReadFile("../../schema/config.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var published map[string]any
	if err := json.Unmarshal(data, &published); err != nil {
		t.Fatal(err)
	}
	delete(published, "$schema")
	delete(published, "$id")
	delete(published, "title")
	var strip func(at string, schema map[string]any)
	strip = func(at string, schema map[string]any) {
		if text, _ := schema["description"].(string); text == "" {
			t.Errorf("%s has no description", at)
		}
		delete(schema, "description")
		properties, _ := schema["properties"].(map[string]any)
		for name, sub := range properties {
			strip(at+"/"+name, sub.(map[string]any))
		}
	}
	strip("", published)
	if want := schemaOf(configSettings); !reflect.DeepEqual(published, want) {
		t.Errorf("schema = %v\nacred reads %v", published, want)
	}
}

// Samples that together hold every key pass the schema and acred alike.
func TestConfigSamples(t *testing.T) {
	data, err := os.ReadFile("../../schema/config.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	read := map[string]bool{}
	for _, sample := range []string{
		"browser:\n  user-data-dir: /home/ann/profile\n",
		"store:\n  type: file\n  path: /var/lib/agent/vault\n  key-file: /run/secrets/acred\n",
		"browser:\n  cdp-endpoint: http://127.0.0.1:9222\n",
		"browser:\n  extension: chromium\n",
		"extension:\n  save: confirm\n  fill: allow\n  reveal: confirm\n",
		"tui:\n  reveal: confirm\n",
		"cache-dir: /var/lib/agent/cache\n",
	} {
		var document map[string]any
		if err := yaml.Unmarshal([]byte(sample), &document); err != nil {
			t.Fatal(err)
		}
		if err := resolved.Validate(document); err != nil {
			t.Errorf("%q: %v", sample, err)
		}
		values, problem := parseConfig([]byte(sample))
		if problem != nil {
			t.Errorf("%q: %s", sample, problem.message)
		}
		for key := range values {
			read[key] = true
		}
	}
	var leaves func(prefix string, s setting) []string
	leaves = func(prefix string, s setting) []string {
		if s.keys == nil {
			return []string{strings.TrimPrefix(prefix, ".")}
		}
		var all []string
		for name, sub := range s.keys {
			all = append(all, leaves(prefix+"."+name, sub)...)
		}
		return all
	}
	want := leaves("", configSettings)
	slices.Sort(want)
	if got := slices.Sorted(maps.Keys(read)); !slices.Equal(got, want) {
		t.Errorf("the samples set %v, want %v", got, want)
	}
}
