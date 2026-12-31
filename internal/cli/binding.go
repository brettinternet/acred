package cli

import (
	"context"
	"fmt"
	"os"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/cdp"
	"github.com/brettinternet/acred/internal/extension"
)

const (
	endpointFlag    = "cdp-endpoint"
	endpointEnv     = "ACRED_CDP_ENDPOINT"
	userDataDirFlag = "user-data-dir"
	userDataDirEnv  = "ACRED_USER_DATA_DIR"
	extensionFlag   = "extension"
	extensionEnv    = "ACRED_EXTENSION"
)

// Binding is the one browser acred fills: over CDP, or through the extension.
type Binding struct {
	cdp.Binding
	Extension string // the instance's name; empty over CDP
}

// String names the bound browser in messages.
func (b Binding) String() string {
	if b.Extension != "" {
		return fmt.Sprintf("the browser of extension %q", b.Extension)
	}
	return b.Binding.String()
}

// The three ways to name a browser, at each level that can.
var bindingNames = struct{ flags, variables, keys [3]string }{
	flags:     [3]string{endpointFlag, userDataDirFlag, extensionFlag},
	variables: [3]string{endpointEnv, userDataDirEnv, extensionEnv},
	keys:      [3]string{endpointKey, userDataDirKey, extensionKey},
}

// bindingFlags choose the browser. They have no environment sources, since
// resolveBinding must tell a flag from a variable.
func bindingFlags() []urfave.Flag {
	return []urfave.Flag{
		&urfave.StringFlag{Name: endpointFlag, Usage: "loopback CDP endpoint of the browser to fill [$" + endpointEnv + "]"},
		&urfave.StringFlag{
			Name:        userDataDirFlag,
			Usage:       "profile directory of the browser to fill [$" + userDataDirEnv + "]",
			DefaultText: cdp.DefaultProfileDir,
		},
		&urfave.StringFlag{Name: extensionFlag, Usage: "name of the acred extension in the browser to fill [$" + extensionEnv + "]"},
	}
}

// given returns the one of the values that is set, as its index, or -1.
func given(values [3]string) (int, []int) {
	var set []int
	for i, v := range values {
		if v != "" {
			set = append(set, i)
		}
	}
	if len(set) == 0 {
		return -1, set
	}
	return set[0], set
}

// resolveBinding returns the browser every command binds to: the one a flag
// names, or else the one a variable names, or else the one the configuration file
// names, or else the default profile's. A binding that is refused as
// browser_unavailable still says how it was chosen.
func resolveBinding(ctx context.Context, cmd *urfave.Command) (Binding, error) {
	var values [3]string
	var flags []string
	for i, name := range bindingNames.flags {
		if cmd.IsSet(name) {
			flags = append(flags, "--"+name)
			values[i] = cmd.String(name)
		}
	}
	selectedBy, settings := "flag", [3]string{}
	for i, name := range bindingNames.flags {
		settings[i] = "--" + name
	}
	switch {
	case len(flags) > 1:
		return Binding{}, &usageError{msg: "give " + flags[0] + " or " + flags[1] + ", not both"}
	case len(flags) == 1:
		if _, set := given(values); len(set) == 0 {
			return Binding{}, &usageError{msg: flags[0] + " is empty"}
		}
	default:
		// An empty variable counts as unset.
		for i, name := range bindingNames.variables {
			values[i] = os.Getenv(name)
		}
		selectedBy, settings = "variable", bindingNames.variables
		_, set := given(values)
		if len(set) > 1 {
			return Binding{}, &usageError{msg: "set " + settings[set[0]] + " or " + settings[set[1]] + ", not both"}
		}
		if len(set) == 0 {
			file := configFrom(ctx).values
			for i, key := range bindingNames.keys {
				values[i] = file[key]
			}
			selectedBy, settings = "file", bindingNames.keys
		}
	}

	i, _ := given(values)
	binding := Binding{Binding: cdp.Binding{SelectedBy: selectedBy}}
	if i >= 0 {
		binding.Setting = settings[i]
	} else {
		binding.SelectedBy = "default"
	}
	switch endpoint, dir, name := values[0], values[1], values[2]; {
	case name != "":
		if err := extension.CheckName(name); err != nil {
			return Binding{}, &usageError{msg: binding.Setting + ": " + err.Error()}
		}
		binding.Extension = name
		return binding, nil
	case endpoint != "":
		e, err := cdp.ParseEndpoint(endpoint)
		if err != nil {
			if acrederr.CodeOf(err) == "" {
				err = &usageError{msg: err.Error()}
			}
			return binding, err
		}
		binding.Endpoint = e
		return binding, nil
	default:
		var err error
		binding.Profile, err = cdp.ResolveProfile(dir)
		return binding, err
	}
}
