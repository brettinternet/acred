package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/vault"
)

const (
	storeFlagName = "store"
	storeEnv      = "ACRED_STORE"
	storePathEnv  = "ACRED_STORE_PATH"
	storeKeyEnv   = "ACRED_STORE_KEY_FILE"
)

// storeSelection is the store a command uses, and how its name was chosen.
type storeSelection struct {
	vault.Options
	SelectedBy string // "flag", "variable", "file", or "default"
	Setting    string // the flag, variable, or key, empty by default
}

// storeFlag chooses the store. Like bindingFlags it has no environment source.
func storeFlag() urfave.Flag {
	return &urfave.StringFlag{
		Name:  storeFlagName,
		Usage: "secret store: " + strings.Join(vault.StoreNames(), ", ") + " (default: the system's) [$" + storeEnv + "]",
	}
}

// selectStore returns d with the store the command line selects. The name, the
// file store's directory, and its key file are three settings, each from its
// variable, else the configuration file, else its default; the name alone has a
// flag. The directory and key file are ignored unless the file store is selected.
func (d Dependencies) selectStore(ctx context.Context, cmd *urfave.Command) (Dependencies, error) {
	values := configFrom(ctx).values
	s := storeSelection{SelectedBy: "flag", Setting: "--" + storeFlagName}
	s.Name = cmd.String(storeFlagName)
	if !cmd.IsSet(storeFlagName) {
		// An empty variable counts as unset.
		switch s.Name, s.SelectedBy, s.Setting = os.Getenv(storeEnv), "variable", storeEnv; {
		case s.Name != "":
		case values[storeTypeKey] != "":
			s.Name, s.SelectedBy, s.Setting = values[storeTypeKey], "file", storeTypeKey
		default:
			s.Name, s.SelectedBy, s.Setting = vault.PlatformStore().Name, "default", ""
		}
	}
	// The default may be no store at all, which opening it reports.
	if s.SelectedBy != "default" {
		// No message repeats the name, which may be a secret put in the wrong place.
		if !slices.Contains(vault.StoreNames(), s.Name) {
			return d, &usageError{msg: s.Setting + " must be one of " + strings.Join(vault.StoreNames(), ", ")}
		}
		if !vault.Available(s.Name) {
			return d, &usageError{msg: s.Setting + ": this system has no " + s.Name + " store"}
		}
	}
	d.reach = ""
	if s.SelectedBy == "flag" {
		d.reach = " --store " + s.Name
	}
	if s.Name == vault.StoreFile {
		var refused error
		setting := func(variable, key string) string {
			value, name := os.Getenv(variable), variable
			if value == "" {
				value, name = values[key], key
			}
			// Before it is used or printed.
			if vault.IsKey(value) {
				refused = &usageError{msg: name + " holds a key; it takes a path"}
			}
			return value
		}
		if s.Path = setting(storePathEnv, storePathKey); s.Path == "" {
			s.Path = xdgPath("XDG_DATA_HOME", ".local/share", "vault")
		}
		s.KeyFile = setting(storeKeyEnv, storeKeyKey)
		if refused != nil {
			return d, refused
		}
	}
	// Of both the save lock and the TOTP queue. Only the file sets it, so that the
	// processes that read one share them whatever their environment, and a
	// relative one is beside the file, not under each working directory.
	if dir := values[cacheDirKey]; dir != "" {
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(filepath.Dir(configFrom(ctx).path), dir)
		}
		dir, err := filepath.Abs(dir)
		if err != nil {
			return d, fmt.Errorf("resolve %s: %w", cacheDirKey, err)
		}
		s.CacheDir = dir
		if d.Queue != nil {
			queue := *d.Queue
			queue.CacheDir = dir
			d.Queue = &queue
		}
	}
	d.store = s
	return d, nil
}
