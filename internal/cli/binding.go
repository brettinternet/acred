package cli

import (
	"context"
	"os"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/cdp"
)

const (
	endpointFlag    = "cdp-endpoint"
	endpointEnv     = "ACRED_CDP_ENDPOINT"
	userDataDirFlag = "user-data-dir"
	userDataDirEnv  = "ACRED_USER_DATA_DIR"
)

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
	}
}

// resolveBinding returns the browser every command binds to: the one a flag
// names, or else the one a variable names, or else the one the configuration file
// names, or else the default profile's. A
// binding that is refused as browser_unavailable still says how it was chosen.
func resolveBinding(ctx context.Context, cmd *urfave.Command) (cdp.Binding, error) {
	endpoint, dir := cmd.String(endpointFlag), cmd.String(userDataDirFlag)
	selectedBy, endpointName, dirName := "flag", "--"+endpointFlag, "--"+userDataDirFlag
	switch hasEndpoint, hasDir := cmd.IsSet(endpointFlag), cmd.IsSet(userDataDirFlag); {
	case hasEndpoint && hasDir:
		return cdp.Binding{}, &usageError{msg: "give --" + endpointFlag + " or --" + userDataDirFlag + ", not both"}
	case hasEndpoint && endpoint == "":
		return cdp.Binding{}, &usageError{msg: "--" + endpointFlag + " is empty"}
	case hasDir && dir == "":
		return cdp.Binding{}, &usageError{msg: "--" + userDataDirFlag + " is empty"}
	case !hasEndpoint && !hasDir:
		// An empty variable counts as unset.
		endpoint, dir = os.Getenv(endpointEnv), os.Getenv(userDataDirEnv)
		selectedBy, endpointName, dirName = "variable", endpointEnv, userDataDirEnv
		if endpoint != "" && dir != "" {
			return cdp.Binding{}, &usageError{msg: "set " + endpointEnv + " or " + userDataDirEnv + ", not both"}
		}
		if endpoint == "" && dir == "" {
			values := configFrom(ctx).values
			endpoint, dir = values[endpointKey], values[userDataDirKey]
			selectedBy, endpointName, dirName = "file", endpointKey, userDataDirKey
		}
	}
	if endpoint != "" {
		e, err := cdp.ParseEndpoint(endpoint)
		if err != nil {
			if acrederr.CodeOf(err) == "" {
				err = &usageError{msg: err.Error()}
			}
			return cdp.Binding{SelectedBy: selectedBy, Setting: endpointName}, err
		}
		return cdp.Binding{Endpoint: e, SelectedBy: selectedBy, Setting: endpointName}, nil
	}
	binding := cdp.Binding{SelectedBy: selectedBy, Setting: dirName}
	if dir == "" {
		binding.SelectedBy, binding.Setting = "default", ""
	}
	var err error
	binding.Profile, err = cdp.ResolveProfile(dir)
	return binding, err
}
