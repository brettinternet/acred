package e2e_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// examplesDir holds the examples, each in a directory of its own.
const examplesDir = "../../examples"

// blocks returns the text of each fenced block of markdown that is marked language.
func blocks(markdown, language string) []string {
	var found []string
	fence := regexp.MustCompile("(?ms)^```" + language + "\n(.*?)^```$")
	for _, m := range fence.FindAllStringSubmatch(markdown, -1) {
		found = append(found, m[1])
	}
	return found
}

func readFile(t *testing.T, path ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(path...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func decodeJSON(t *testing.T, text string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("%v:\n%s", err, text)
	}
	return v
}

type mcpServer struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env,omitempty"`
}

// mcpServers reads the .mcp.json of an example.
func mcpServers(t *testing.T, path string) map[string]mcpServer {
	t.Helper()
	var config struct {
		Servers map[string]mcpServer `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(readFile(t, path)), &config); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return config.Servers
}

// The README shows the configurations of the examples. An example's
// servers differ only in env, which keeps them to the example's directory.
func TestReadmeConfigurationsAreTheExamples(t *testing.T) {
	example := func(name string) map[string]any {
		servers := mcpServers(t, filepath.Join(examplesDir, name, ".mcp.json"))
		acred := servers["acred"]
		if want := map[string]string{"ACRED_CONFIG": "acred.yaml"}; !reflect.DeepEqual(acred.Env, want) {
			t.Fatalf("%s: env of acred = %v, want %v", name, acred.Env, want)
		}
		acred.Env = nil
		servers["acred"] = acred
		if browser, ok := servers["chrome-devtools"]; ok { // keeps it from writing to the home
			want := map[string]string{"CHROME_DEVTOOLS_MCP_NO_USAGE_STATISTICS": "1", "CHROME_DEVTOOLS_MCP_NO_UPDATE_CHECKS": "1"}
			if !reflect.DeepEqual(browser.Env, want) {
				t.Fatalf("%s: env of chrome-devtools = %v, want %v", name, browser.Env, want)
			}
			browser.Env = nil
			servers["chrome-devtools"] = browser
		}
		data, err := json.Marshal(servers)
		if err != nil {
			t.Fatal(err)
		}
		return decodeJSON(t, string(data))
	}
	devtoolsExample := example("agent-devtools")
	playwrightExample := example("agent-playwright")
	saveExample := example("agent-save")
	playwrightFile := decodeJSON(t, readFile(t, examplesDir, "agent-playwright", "playwright-mcp.json"))

	seen := map[string]bool{}
	for _, block := range blocks(readFile(t, "../../README.md"), "json") {
		if strings.HasPrefix(block, `"`) { // one member of a larger object
			block = "{" + block + "}"
		}
		got := decodeJSON(t, block)
		var name string
		var want, have any
		switch {
		case got["mcpServers"] != nil:
			name, have, want = "mcpServers", got["mcpServers"], devtoolsExample
		case got["playwright"] != nil:
			name, have, want = "playwright", got["playwright"], playwrightExample["playwright"]
			if !reflect.DeepEqual(playwrightExample["acred"], devtoolsExample["acred"]) {
				t.Errorf("agent-playwright runs acred differently: %v", playwrightExample["acred"])
			}
		case got["browser"] != nil:
			name, have, want = "playwright-mcp.json", got, playwrightFile
		case got["command"] != nil:
			name, have, want = "allow-save", got, saveExample["acred"]
		case got["alias"] != nil, got["error"] != nil, got["accounts"] != nil: // answers
			continue
		default:
			t.Errorf("README block that no example holds:\n%s", block)
			continue
		}
		seen[name] = true
		if !reflect.DeepEqual(have, want) {
			t.Errorf("README %s differs from its example:\n%v\nwant\n%v", name, have, want)
		}
	}
	if len(seen) != 4 {
		t.Errorf("README shows %v, want all four configurations", seen)
	}
}
