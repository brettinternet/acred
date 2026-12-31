package extension

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
)

// browsers are the Chromium-family browsers whose host manifests acred manages,
// with the directory of each one's user data on macOS and on Linux.
var browsers = []struct{ name, darwin, linux string }{
	{"chrome", "Google/Chrome", "google-chrome"},
	{"chrome-beta", "Google/Chrome Beta", "google-chrome-beta"},
	{"chromium", "Chromium", "chromium"},
	{"edge", "Microsoft Edge", "microsoft-edge"},
	{"brave", "BraveSoftware/Brave-Browser", "BraveSoftware/Brave-Browser"},
}

// BrowserNames are the browsers Install and Uninstall take.
func BrowserNames() []string {
	names := make([]string, len(browsers))
	for i, b := range browsers {
		names[i] = b.name
	}
	return names
}

// Manifest is a host manifest of acred's name in one browser's directory.
type Manifest struct {
	Browser string `json:"browser"`
	Path    string `json:"path"`            // of the manifest
	Acred   string `json:"acred,omitempty"` // the program it names
	// Foreign is a file that acred did not write, which it leaves alone.
	Foreign bool `json:"foreign,omitempty"`
}

// userDataDirs returns the user data directory of each browser, or of only the
// named one, that exists. acred makes none.
func userDataDirs(only string) ([]Manifest, error) {
	home := os.Getenv("HOME")
	if !filepath.IsAbs(home) {
		return nil, errors.New("HOME is not an absolute path")
	}
	var base string
	switch runtime.GOOS {
	case "darwin":
		base = filepath.Join(home, "Library", "Application Support")
	case "linux":
		// Chromium follows XDG_CONFIG_HOME.
		if base = os.Getenv("XDG_CONFIG_HOME"); !filepath.IsAbs(base) {
			base = filepath.Join(home, ".config")
		}
	default:
		return nil, errors.New("the extension transport runs on macOS and Linux only")
	}
	var found []Manifest
	for _, b := range browsers {
		if only != "" && b.name != only {
			continue
		}
		dir := b.linux
		if runtime.GOOS == "darwin" {
			dir = b.darwin
		}
		dir = filepath.Join(base, filepath.FromSlash(dir))
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		found = append(found, Manifest{Browser: b.name, Path: filepath.Join(dir, "NativeMessagingHosts", HostName+".json")})
	}
	return found, nil
}

// read fills in what is at m.Path, and reports whether anything is.
func (m *Manifest) read() (bool, error) {
	info, err := os.Lstat(m.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	}
	m.Foreign = true
	if !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return true, nil
	}
	data, err := os.ReadFile(m.Path)
	if err != nil {
		return false, err
	}
	var found hostManifest
	if json.Unmarshal(data, &found) == nil && found.Name == HostName && found.Type == "stdio" &&
		slices.Equal(found.AllowedOrigins, []string{Origin}) {
		m.Foreign, m.Acred = false, found.Path
	}
	return true, nil
}

// Manifests returns the manifests that are there.
func Manifests() ([]Manifest, error) {
	dirs, err := userDataDirs("")
	if err != nil {
		return nil, err
	}
	var present []Manifest
	for _, m := range dirs {
		there, err := m.read()
		if err != nil {
			return nil, err
		}
		if there {
			present = append(present, m)
		}
	}
	return present, nil
}

// Install writes the manifest that names acred, an absolute path, for every
// browser found, or for only the named one. It writes none if any browser has a
// manifest of that name that acred did not write.
func Install(acred, only string) ([]Manifest, error) {
	dirs, err := userDataDirs(only)
	if err != nil {
		return nil, err
	}
	if len(dirs) == 0 {
		return nil, errors.New("found no configuration directory of a supported browser; start the browser once, then retry")
	}
	for _, m := range dirs {
		if _, err := m.read(); err != nil {
			return nil, err
		}
		if m.Foreign {
			return nil, fmt.Errorf("%s is not a manifest acred wrote; move it away, then retry", m.Path)
		}
	}
	for i := range dirs {
		if err := writeManifest(dirs[i].Path, HostManifest(acred)); err != nil {
			return nil, err
		}
		dirs[i].Acred = acred
	}
	return dirs, nil
}

// writeManifest replaces the file at path whole.
func writeManifest(path string, content []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".acred-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }() // gone once renamed
	_, err = f.Write(content)
	if err == nil {
		err = f.Chmod(0o644)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Uninstall removes the manifests acred wrote, for every browser or for only the
// named one, and returns them and the files of that name it left alone.
func Uninstall(only string) (removed, kept []Manifest, err error) {
	dirs, err := userDataDirs(only)
	if err != nil {
		return nil, nil, err
	}
	removed, kept = []Manifest{}, []Manifest{} // arrays in JSON
	for _, m := range dirs {
		there, err := m.read()
		switch {
		case err != nil:
			return removed, kept, err
		case !there:
		case m.Foreign:
			kept = append(kept, m)
		default:
			if err := os.Remove(m.Path); err != nil {
				return removed, kept, err
			}
			removed = append(removed, m)
		}
	}
	return removed, kept, nil
}
