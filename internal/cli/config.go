package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	urfave "github.com/urfave/cli/v3"
	"go.yaml.in/yaml/v4"

	"github.com/brettinternet/acred/internal/cdp"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	configEnv      = "ACRED_CONFIG"
	configLimit    = 64 << 10
	browserKey     = "browser"
	endpointKey    = browserKey + "." + endpointFlag
	userDataDirKey = browserKey + "." + userDataDirFlag
	storeKey       = "store"
	storeTypeKey   = storeKey + ".type"
	storePathKey   = storeKey + ".path"
	storeKeyKey    = storeKey + ".key-file"
	extensionKey   = browserKey + "." + extensionFlag
	// The top-level extension is what the extension may do; browser.extension
	// names an instance to fill.
	saveKey     = extensionFlag + ".save"
	fillKey     = extensionFlag + ".fill"
	cacheDirKey = "cache-dir"
	revealKey   = tuiName + "." + revealFlagName
	// extensionRevealKey is what revealKey is for the extension.
	extensionRevealKey = extensionFlag + "." + revealFlagName
)

// setting is one key of the configuration file: a mapping of keys, or, without
// keys, a string that is not empty, and one of oneOf if that is set. schema/config.schema.json says the same, and
// a test holds the two together.
type setting struct {
	keys      map[string]setting
	atMostOne bool   // the mapping takes one of its keys
	def       string // the value in effect when the key is absent
	oneOf     []string
	check     func(string) error
}

// configSettings is every key acred reads.
var configSettings = setting{keys: map[string]setting{
	storeKey: {keys: map[string]setting{
		"type":     {oneOf: vault.StoreNames()},
		"path":     {},
		"key-file": {},
	}},
	browserKey: {atMostOne: true, keys: map[string]setting{
		userDataDirFlag: {def: cdp.DefaultProfileDir},
		endpointFlag: {check: func(raw string) error {
			_, err := cdp.ParseEndpoint(raw)
			return err
		}},
		extensionFlag: {check: extension.CheckName},
	}},
	cacheDirKey: {},
	tuiName: {keys: map[string]setting{
		revealFlagName: {def: revealConfirm, oneOf: []string{revealConfirm, revealAllow, revealDeny}},
	}},
	extensionFlag: {keys: map[string]setting{
		"save": {def: saveConfirm, oneOf: []string{saveConfirm, saveAllow, saveDeny}},
		"fill": {def: fillAllow, oneOf: []string{fillAllow, fillConfirm}},
		// The same key as tui.reveal, for the popup.
		revealFlagName: {def: revealConfirm, oneOf: []string{revealConfirm, revealAllow, revealDeny}},
	}},
}}

// configFile is the user's configuration file as it was read.
type configFile struct {
	path    string // empty if there is nowhere to look
	named   bool   // ACRED_CONFIG names path
	found   bool
	values  map[string]string // by dotted key
	problem *configProblem    // why it was refused; values is then empty
}

// configProblem is why a configuration file was refused. No part of it repeats a
// value from the file, which may be a secret put in the wrong place.
type configProblem struct{ message, fix string }

type configContextKey struct{}

// configFrom is the configuration that withConfig loaded for this command.
func configFrom(ctx context.Context) configFile {
	file, _ := ctx.Value(configContextKey{}).(configFile)
	return file
}

// withConfig makes every command that does something load the configuration file
// first, and refuse a broken one. Actions alone are wrapped, so help, version,
// and shell completion still work, which repairing a setup needs.
func withConfig(cmd *urfave.Command) {
	for _, sub := range cmd.Commands {
		if len(sub.Commands) > 0 {
			withConfig(sub)
			continue
		}
		// The browser's host reads the file for each request, and must serve the
		// socket whatever it says. The example site reads no configuration.
		if sub.Name == "version" || sub.Name == nativeHost || sub.Name == exampleSite {
			continue
		}
		// doctor reports a broken file itself.
		sub.Action = configured(sub.Action, sub.Name == "doctor")
	}
}

// configured is action with the configuration file loaded first. A broken one
// is refused unless action reports it.
func configured(action urfave.ActionFunc, reports bool) urfave.ActionFunc {
	return func(ctx context.Context, c *urfave.Command) error {
		file := loadConfig()
		if file.problem != nil && !reports {
			return &usageError{msg: file.problem.message}
		}
		return action(context.WithValue(ctx, configContextKey{}, file), c)
	}
}

// configPath is the file to read: the one ACRED_CONFIG names, or acred's in the
// XDG configuration directory. It is empty if no absolute directory is known.
func configPath() (path string, named bool) {
	if path = os.Getenv(configEnv); path != "" {
		return path, true
	}
	// The XDG specification says to ignore a relative path, and one under HOME
	// would give each working directory a file of its own.
	return xdgPath("XDG_CONFIG_HOME", ".config", "config.yaml"), false
}

// xdgPath is acred's file name in the XDG directory that variable names, or else
// in fallback under HOME. It is empty if no absolute directory is known.
func xdgPath(variable, fallback, name string) string {
	if dir := os.Getenv(variable); filepath.IsAbs(dir) {
		return filepath.Join(dir, "acred", name)
	}
	return xdgDefault(fallback, name)
}

// xdgDefault is xdgPath where the variable names no directory.
func xdgDefault(fallback, name string) string {
	home := os.Getenv("HOME")
	if !filepath.IsAbs(home) {
		return ""
	}
	return filepath.Join(home, fallback, "acred", name)
}

// loadConfig reads the configuration file.
func loadConfig() configFile {
	path, named := configPath()
	return loadConfigAt(path, named)
}

// loadConfigAt reads the configuration file at path. A missing file sets nothing.
func loadConfigAt(path string, named bool) configFile {
	file := configFile{path: path, named: named}
	if file.path == "" {
		return file
	}
	data, problem := readConfig(file.path)
	if data == nil && problem == nil {
		return file
	}
	file.found = true
	if problem == nil {
		file.values, problem = parseConfig(data)
	}
	if problem != nil {
		file.values = nil
		problem.message = "config file " + file.path + ": " + problem.message
		file.problem = problem
	}
	return file
}

// readConfig returns the content of the file at path, or nil and no problem if
// there is none.
func readConfig(path string) ([]byte, *configProblem) {
	unreadable := func(err error) *configProblem {
		// A PathError repeats the path, which the message already names.
		if pe, ok := errors.AsType[*fs.PathError](err); ok {
			err = pe.Err
		}
		return &configProblem{"cannot be read: " + err.Error(), "make it a file your user can read, or move it away"}
	}
	// O_NONBLOCK so that opening a FIFO does not wait for a writer.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		if danglingLink(path) {
			return nil, &configProblem{"is or goes through a symbolic link to a missing file", "restore what the link names, or remove the link"}
		}
		return nil, nil
	}
	if err != nil {
		return nil, unreadable(err)
	}
	defer f.Close()
	info, err := f.Stat()
	switch {
	case err != nil:
		return nil, unreadable(err)
	case !info.Mode().IsRegular():
		return nil, &configProblem{"is not a regular file", "name a file"}
	case info.Mode().Perm()&0o022 != 0:
		// Whoever writes it chooses the browser that receives passwords.
		return nil, &configProblem{"its group or others may write to it", "run chmod go-w " + vault.ShellQuote(path)}
	}
	data, err := io.ReadAll(io.LimitReader(f, configLimit+1))
	if err != nil {
		return nil, unreadable(err)
	}
	if len(data) > configLimit {
		return nil, &configProblem{fmt.Sprintf("is larger than %d KiB", configLimit>>10), "keep only settings in it"}
	}
	return data, nil
}

// danglingLink reports that path, which does not open, is missing because it or
// a directory above it is a link that leads nowhere, as to an unmounted volume.
func danglingLink(path string) bool {
	for {
		if _, err := os.Lstat(path); err == nil {
			_, err = os.Stat(path)
			return errors.Is(err, fs.ErrNotExist)
		}
		if path == filepath.Dir(path) {
			return false
		}
		path = filepath.Dir(path)
	}
}

// parseConfig decodes the file against configSettings, converting nothing.
func parseConfig(data []byte) (map[string]string, *configProblem) {
	values := map[string]string{}
	loader, err := yaml.NewLoader(bytes.NewReader(data))
	if err != nil {
		return nil, syntaxProblem(err)
	}
	var document, second yaml.Node
	switch err := loader.Load(&document); {
	case errors.Is(err, io.EOF): // empty, or only comments
		return values, nil
	case err != nil:
		return nil, syntaxProblem(err)
	}
	if err := loader.Load(&second); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, syntaxProblem(err)
		}
		return nil, &configProblem{"holds more than one YAML document", "keep one document"}
	}
	if len(document.Content) == 0 {
		return values, nil
	}
	root := document.Content[0]
	// A bare "---" is an empty document.
	if root.Kind == yaml.ScalarNode && root.ShortTag() == "!!null" && root.Value == "" {
		return values, nil
	}
	return values, decodeSetting(root, "", configSettings, values)
}

// syntaxProblem gives the line of a YAML error, and never its text, which can
// quote the file.
func syntaxProblem(err error) *configProblem {
	message := "is not valid YAML"
	if e, ok := errors.AsType[*yaml.LoadError](err); ok && e.Mark.Line > 0 {
		message = fmt.Sprintf("line %d: %s", e.Mark.Line, message)
	}
	return &configProblem{message, "correct its YAML; indent with spaces, not tabs"}
}

// plainKey is what a key must look like to be repeated in a message.
var plainKey = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,32}$`)

func decodeSetting(node *yaml.Node, key string, s setting, values map[string]string) *configProblem {
	at := func(name string, line int, text, fix string) *configProblem {
		if name != "" {
			name += ": "
		}
		return &configProblem{fmt.Sprintf("%sline %d: %s", name, line, text), fix}
	}
	want := func(kind string) *configProblem {
		return at(key, node.Line, "want "+kind, "give "+nameOf(key)+" "+kind)
	}
	if node.Kind == yaml.AliasNode {
		return at(key, node.Line, "aliases are not supported", "write the value out")
	}
	if s.keys == nil {
		if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!str" || node.Value == "" {
			return want("a string that is not empty")
		}
		if s.oneOf != nil && !slices.Contains(s.oneOf, node.Value) {
			return want("one of " + strings.Join(s.oneOf, ", "))
		}
		if s.check != nil {
			// The checks' errors never repeat the value.
			if err := s.check(node.Value); err != nil {
				return at(key, node.Line, err.Error(), "correct "+key)
			}
		}
		values[key] = node.Value
		return nil
	}
	names := slices.Sorted(maps.Keys(s.keys))
	if node.Kind != yaml.MappingNode || node.ShortTag() != "!!map" {
		return want("a mapping of " + strings.Join(names, ", "))
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(node.Content); i += 2 {
		name, value := node.Content[i], node.Content[i+1]
		sub, known := s.keys[name.Value]
		child := name.Value
		if key != "" {
			child = key + "." + child
		}
		switch {
		case name.Kind != yaml.ScalarNode || name.ShortTag() != "!!str" || !known:
			// An unquoted comma in a flow mapping splits a value, and its tail
			// reads as a key without a value.
			split := node.Style&yaml.FlowStyle != 0 && value.ShortTag() == "!!null" && value.Value == ""
			if split || name.Kind != yaml.ScalarNode || !plainKey.MatchString(name.Value) {
				child = key
			}
			return at(child, name.Line, "unknown key", "use only "+strings.Join(names, ", ")+" in "+nameOf(key))
		case seen[name.Value]:
			return at(child, name.Line, "the key is given twice", "keep one "+child)
		}
		seen[name.Value] = true
		if s.atMostOne && len(seen) > 1 {
			return at(key, name.Line, "takes one of "+strings.Join(names, " or ")+", not two", "keep one key in "+key)
		}
		if problem := decodeSetting(value, child, sub, values); problem != nil {
			return problem
		}
	}
	return nil
}

// nameOf names the mapping at key in a fix.
func nameOf(key string) string {
	if key == "" {
		return "the file"
	}
	return key
}

// checkConfig says which file was read. What it set is shown by the check of
// each thing that is set.
func checkConfig(file configFile) check {
	result := check{Name: "config", Status: statusOK, Details: map[string]any{"found": file.found}}
	if file.path == "" {
		result.Message = "no file: neither XDG_CONFIG_HOME nor HOME is an absolute path"
		return result
	}
	result.Details["path"] = file.path
	switch {
	case file.problem != nil:
		result.Status, result.Code = statusFail, "usage"
		result.Message, result.Fix = file.problem.message, file.problem.fix
	case file.found:
		result.Message = file.path + ": read"
	case file.named:
		result.Status = statusWarn
		result.Message = file.path + " (" + configEnv + "): no such file, so it sets nothing"
		result.Fix = "create that file, or unset " + configEnv
	default:
		result.Message = "no file at " + file.path + ", so it sets nothing"
	}
	return result
}
