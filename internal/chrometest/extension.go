package chrometest

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/vault"
)

// Instance is the name the extension takes in a test browser.
const Instance = "chromium"

// ExtensionRelease is the release that the extension of the tests is packed as.
const ExtensionRelease = "0.0.1"

// Extension is a headless Chromium with the acred extension loaded and a host
// manifest in its own profile.
type Extension struct {
	Chrome // the debugging port, for tests to drive and observe
	Client *extension.Client
	pipe   *pipe
}

// root is the module's directory.
func root() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// browserVersion asks the browser for its version once in a process, within
// which CHROME_PATH does not change.
var browserVersion = sync.OnceValues(func() (string, error) {
	cmd := exec.Command(Find(), "--version")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s: %w", cmd, err)
	}
	return string(out), nil
})

// SkipWithoutExtensions skips a test in Google Chrome, which ignores
// --load-extension.
func SkipWithoutExtensions(t *testing.T) {
	t.Helper()
	Binary(t) // fails without a browser
	version, err := browserVersion()
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(version, "Google Chrome") {
		t.Skip("Google Chrome loads no unpacked extension; set CHROME_PATH to a Chromium")
	}
}

// HostStore is the store the browser's host opens, as it would in real use: the
// one the configuration file under its HOME names.
func HostStore() vault.Options {
	home := os.Getenv("HOME")
	return vault.Options{
		Name: vault.StoreFile, Path: filepath.Join(home, "vault"), KeyFile: filepath.Join(home, "key"),
	}
}

// PrepareExtension builds acred, whose confirmer a test answers, and the extension, and gives the test
// a HOME of its own for the sockets. It returns the extension's directory and
// the profile's files: the host manifest naming that acred.
//
// A person grants a site with a click that a headless browser cannot make, so
// the unpacked manifest holds access to hosts from the start.
func PrepareExtension(t *testing.T, hosts ...string) (dir string, profile map[string][]byte) {
	t.Helper()
	return prepareExtension(t, "./internal/chrometest/testhost", hosts)
}

// prepareExtension is PrepareExtension with the package the host is built from.
func prepareExtension(t *testing.T, host string, hosts []string) (dir string, profile map[string][]byte) {
	t.Helper()
	SkipWithoutExtensions(t)
	// Not under t.TempDir, so that the socket's path is short enough.
	work, err := os.MkdirTemp("/tmp", "acred-x-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(work) })

	acred := filepath.Join(work, "acred")
	build := exec.Command("go", "build", "-o", acred, host)
	build.Dir = root()
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build acred: %v\n%s", err, out)
	}

	dir = filepath.Join(work, "extension")
	unpackExtension(t, dir)
	path := filepath.Join(dir, "manifest.json")
	manifest := readManifest(t, path)
	// The store gives the extension its ID, which an unpacked one has by this.
	manifest["key"] = readManifest(t, filepath.Join(root(), "extension", "manifest.json"))["key"]
	patterns := []string{}
	for _, host := range hosts {
		if !strings.Contains(host, "://") {
			host = "http://" + host
		}
		patterns = append(patterns, host+"/*")
	}
	manifest["host_permissions"] = patterns
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	// The browser passes its HOME to the host, which puts the socket under it.
	t.Setenv("HOME", work)
	// The host reads its configuration from there, and nothing of the user's.
	for _, name := range []string{
		"ACRED_CONFIG", "ACRED_STORE", "ACRED_STORE_PATH", "ACRED_STORE_KEY_FILE",
		"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME",
	} {
		t.Setenv(name, "")
	}
	store := HostStore()
	config, err := json.Marshal(map[string]any{"store": map[string]string{
		"type": store.Name, "path": store.Path, "key-file": store.KeyFile,
	}})
	if err != nil {
		t.Fatal(err)
	}
	// JSON is YAML.
	writeFiles(t, work, map[string][]byte{
		".config/acred/config.yaml": config,
		"key":                       []byte(base64.StdEncoding.EncodeToString(make([]byte, 32)) + "\n"),
	})
	return dir, map[string][]byte{
		"NativeMessagingHosts/" + extension.HostName + ".json": extension.HostManifest(acred),
	}
}

// unpackExtension writes to dir what `task extension:package` packs for the
// store, as ExtensionRelease.
func unpackExtension(t *testing.T, dir string) {
	t.Helper()
	packed := dir + ".zip"
	pack := exec.Command("sh", filepath.Join(root(), "scripts", "package-extension.sh"), packed)
	pack.Env = append(os.Environ(), "VERSION="+ExtensionRelease)
	if out, err := pack.CombinedOutput(); err != nil {
		t.Fatalf("package the extension: %v\n%s", err, out)
	}
	files, err := zip.OpenReader(packed)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = files.Close() }()
	if err := os.CopyFS(dir, files); err != nil {
		t.Fatal(err)
	}
}

func readManifest(t *testing.T, path string) (manifest map[string]any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest
}

// StartExtension runs such a Chromium until the test ends and connects to it
// through the extension, which has access to hosts.
func StartExtension(t *testing.T, hosts ...string) Extension {
	t.Helper()
	return StartExtensionWith(t, nil, hosts...)
}

// StartExtensionWith is StartExtension with more of a command line.
func StartExtensionWith(t *testing.T, flags []string, hosts ...string) Extension {
	t.Helper()
	dir, profile := PrepareExtension(t, hosts...)
	return startExtension(t, flags, dir, profile)
}

// StartAlteredExtension is StartExtension with the built extension in dir
// changed by alter before the browser loads it.
func StartAlteredExtension(t *testing.T, alter func(dir string), hosts ...string) Extension {
	t.Helper()
	dir, profile := PrepareExtension(t, hosts...)
	alter(dir)
	return startExtension(t, nil, dir, profile)
}

// StartAcredExtension is StartExtension with acred as it is released for the
// host, which stops on a signal as it does there. It asks the real person, so a
// test must give it nothing to ask about.
func StartAcredExtension(t *testing.T, hosts ...string) Extension {
	t.Helper()
	dir, profile := prepareExtension(t, "./cmd/acred", hosts)
	return startExtension(t, nil, dir, profile)
}

func startExtension(t *testing.T, flags []string, dir string, profile map[string][]byte) Extension {
	t.Helper()
	var clicks *pipe
	// A screen that lets a popup be as tall as Chrome allows one, 600px.
	flags = append(append([]string{"--load-extension=" + dir, "--screen-info={1280x900}"}, pipeFlags...), flags...)
	chrome := start(t, flags, profile, func(cmd *exec.Cmd) func() {
		var started func()
		clicks, started = attach(t, cmd)
		return started
	})
	deadline := time.Now().Add(30 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		client, err := extension.Dial(ctx, Instance)
		cancel()
		if err == nil {
			t.Cleanup(func() { _ = client.Close() })
			return Extension{Chrome: chrome, Client: client, pipe: clicks}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the extension did not connect: %v\nthe browser wrote:\n%s", err, written(chrome.Dir))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// LaunchWithoutDebugging runs such a Chromium on address with no debugging port,
// so that nothing can reach it but the extension. It returns the profile
// directory, and stops the browser when the test ends or at stop, which returns
// what the browser and the host it started wrote to stderr.
func LaunchWithoutDebugging(t *testing.T, address string, hosts ...string) (profile string, stop func() string) {
	t.Helper()
	return PrepareWithoutDebugging(t, hosts...)(address)
}

// PrepareWithoutDebugging is LaunchWithoutDebugging with the browser not yet
// running, for a test of what starts it.
func PrepareWithoutDebugging(t *testing.T, hosts ...string) func(address string) (profile string, stop func() string) {
	t.Helper()
	dir, files := PrepareExtension(t, hosts...)
	return func(address string) (string, func() string) { return launch(t, address, dir, files) }
}

// LaunchAlteredExtension is LaunchWithoutDebugging with the built extension in
// dir, or the host at acred in HOME, changed by alter before the browser runs.
func LaunchAlteredExtension(t *testing.T, alter func(dir string), address string, hosts ...string) (stop func() string) {
	t.Helper()
	dir, files := PrepareExtension(t, hosts...)
	alter(dir)
	_, stop = launch(t, address, dir, files)
	return stop
}

func launch(t *testing.T, address, dir string, files map[string][]byte) (profile string, stop func() string) {
	t.Helper()
	bin := Binary(t)
	profile, err := os.MkdirTemp("", "acred-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(profile) })
	writeFiles(t, profile, files)
	var stderr bytes.Buffer
	cmd := command(bin, append(headless(profile), "--enable-logging=stderr", "--load-extension="+dir, address)...)
	cmd.Stderr = &stderr
	// A process left holding the pipe must not hang the test.
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := wait(cmd)
	stopped := sync.OnceValue(func() string {
		interrupt(cmd, exited)
		return stderr.String()
	})
	t.Cleanup(func() { _ = stopped() })
	return profile, stopped
}

func startExtensionTransport(t *testing.T) Transport {
	t.Helper()
	// localhost too, where a passkey can be registered.
	x := StartExtension(t, "127.0.0.1", "localhost")
	return Transport{Chrome: x.Chrome, Browser: x.Client, Env: "ACRED_EXTENSION", Value: Instance}
}

// BreakHostStore makes the host's store refuse to be read, as a directory that
// others can reach does.
func BreakHostStore(t *testing.T) {
	t.Helper()
	if err := os.Chmod(HostStore().Path, 0o755); err != nil {
		t.Fatal(err)
	}
}
