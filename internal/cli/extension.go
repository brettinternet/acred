package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

func extensionCommand(out io.Writer) *urfave.Command {
	browserFlag := func() []urfave.Flag {
		return []urfave.Flag{&urfave.StringFlag{
			Name:        "browser",
			Usage:       "only this browser: " + strings.Join(extension.BrowserNames(), ", "),
			DefaultText: "every one found",
		}}
	}
	// browser is the --browser value of a command that takes no arguments.
	browser := func(cmd *urfave.Command) (string, error) {
		if cmd.Args().Present() {
			return "", &usageError{msg: cmd.Name + " takes no arguments"}
		}
		name := cmd.String("browser")
		if cmd.IsSet("browser") && !slices.Contains(extension.BrowserNames(), name) {
			return "", &usageError{msg: "--browser is one of " + strings.Join(extension.BrowserNames(), ", ")}
		}
		return name, nil
	}
	return &urfave.Command{
		Name:  "extension",
		Usage: "Let browsers with the acred extension start acred",
		Description: `No release archive has the extension. In a checkout of acred, build it
with "task extension:build" and load bin/extension unpacked in the browser.`,
		Commands: []*urfave.Command{
			{
				Name:  "install",
				Usage: "Write the native messaging host manifest for the Chromium-family browsers installed",
				Flags: browserFlag(),
				Action: func(_ context.Context, cmd *urfave.Command) error {
					only, err := browser(cmd)
					if err != nil {
						return err
					}
					acred, err := ownPath()
					if err != nil {
						return err
					}
					written, err := extension.Install(acred, only)
					if err != nil {
						return err
					}
					if cmd.Bool("json") {
						return writeJSON(out, map[string]any{"installed": written})
					}
					for _, m := range written {
						if _, err := fmt.Fprintf(out, "Wrote %s for %s, naming %s\n", m.Path, m.Browser, m.Acred); err != nil {
							return err
						}
					}
					return nil
				},
			},
			{
				Name:  "uninstall",
				Usage: "Remove the host manifests that install wrote",
				Flags: browserFlag(),
				Action: func(_ context.Context, cmd *urfave.Command) error {
					only, err := browser(cmd)
					if err != nil {
						return err
					}
					removed, kept, err := extension.Uninstall(only)
					if err != nil {
						return err
					}
					if cmd.Bool("json") {
						return writeJSON(out, map[string]any{"removed": removed, "kept": kept})
					}
					var b strings.Builder
					for _, m := range removed {
						fmt.Fprintf(&b, "Removed %s\n", m.Path)
					}
					for _, m := range kept {
						fmt.Fprintf(&b, "Kept %s, which acred did not write\n", m.Path)
					}
					if b.Len() == 0 {
						b.WriteString("No manifest to remove\n")
					}
					_, err = io.WriteString(out, b.String())
					return err
				},
			},
		},
	}
}

// ownPath is how acred was run: a link to it keeps working when an upgrade
// moves its target, and Linux's os.Executable resolves the link.
func ownPath() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	invoked, err := exec.LookPath(os.Args[0])
	if err == nil {
		invoked, err = filepath.Abs(invoked)
	}
	if err != nil {
		return executable, nil
	}
	want, wantErr := os.Stat(executable)
	got, gotErr := os.Stat(invoked)
	if wantErr != nil || gotErr != nil || !os.SameFile(want, got) {
		return executable, nil
	}
	return invoked, nil
}

// instanceTimeout bounds the greeting of one instance in doctor.
const instanceTimeout = time.Second

type probedInstance struct {
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
	Product   string `json:"product,omitempty"`
	Script    string `json:"script,omitempty"` // only one that differs from acred's
}

// checkExtension reports the host manifests, the instances with a socket, and
// what the extension may save, fill, and show. It is nil where there is no manifest and no
// socket, as for someone who does not use the extension.
func checkExtension(ctx context.Context, file configFile, canAsk bool) *check {
	manifests, manifestErr := extension.Manifests()
	names, socketErr := extension.Instances()
	if len(manifests) == 0 && len(names) == 0 {
		return nil
	}
	result := &check{Name: "extension", Status: statusOK, Details: map[string]any{}}
	var parts []string
	warn := func(text, fix string) {
		if result.Status == statusOK {
			result.Status, result.Fix = statusWarn, fix
		}
		parts = append(parts, text)
	}
	if err := errors.Join(manifestErr, socketErr); err != nil {
		warn("cannot list manifests or instances", "make your home directory readable")
	}

	var installed []string
	for _, m := range manifests {
		switch _, err := os.Stat(m.Acred); {
		case m.Foreign:
			warn(m.Browser+" has a manifest acred did not write", "move "+vault.ShellQuote(m.Path)+" away, then run acred extension install")
		case errors.Is(err, fs.ErrNotExist):
			warn(m.Browser+"'s manifest names a missing acred", "run acred extension install")
		default:
			installed = append(installed, m.Browser)
		}
	}
	if len(installed) > 0 {
		parts = append(parts, "manifest for "+strings.Join(installed, ", "))
	} else if len(manifests) == 0 {
		parts = append(parts, "no manifest")
	}
	result.Details["manifests"] = manifests

	var instances []probedInstance
	var differ []string
	for _, name := range names {
		instance := probedInstance{Name: name}
		dialCtx, cancel := context.WithTimeout(ctx, instanceTimeout)
		client, err := extension.Dial(dialCtx, name)
		cancel()
		if err != nil {
			fix := "start the browser of that instance, or ignore this if it was closed"
			if errors.Is(err, extension.ErrVersion) {
				fix = extension.Fix(err)
			}
			warn(name+" is not connected", fix)
		} else {
			instance.Connected = true
			if product, err := client.Product(ctx); err == nil && productShape.MatchString(product) {
				instance.Product = product
			}
			if digest := client.ScriptDigest(); digest != fill.ScriptDigest() {
				instance.Script = fmt.Sprintf("%.64q", digest)
				differ = append(differ, name)
			} else {
				parts = append(parts, name+" is connected")
			}
			_ = client.Close()
		}
		instances = append(instances, instance)
	}
	result.Details["instances"] = instances
	if len(differ) > 0 {
		result.Status, result.Code = statusFail, acrederr.BrowserUnavailable
		result.Details["acred_script"] = fill.ScriptDigest()
		result.Fix = "update the acred extension and acred to the same version, then reload the extension"
		parts = append(parts, "the scripts of "+strings.Join(differ, ", ")+" differ from acred's")
	}
	setting, selectedBy := saveSetting(file)
	result.Details["save"], result.Details["save_selected_by"] = setting, selectedBy
	saving := saveKey + " " + setting + " (" + selectedBy + ")"
	if setting == saveConfirm && !canAsk {
		saving += ", which refuses here, with no way to ask"
	}
	parts = append(parts, saving)
	setting, selectedBy = fillSetting(file)
	result.Details["fill"], result.Details["fill_selected_by"] = setting, selectedBy
	filling := fillKey + " " + setting + " (" + selectedBy + ")"
	if setting == fillConfirm {
		filling += ", which asks before a fill from the browser, not before one at a terminal"
		if !canAsk {
			filling += ", and refuses here, with no way to ask"
		}
	}
	parts = append(parts, filling)
	setting, selectedBy = extensionRevealSetting(file)
	result.Details["reveal"], result.Details["reveal_selected_by"] = setting, selectedBy
	revealing := extensionRevealKey + " " + setting + " (" + selectedBy + ")"
	if setting == revealConfirm && !canAsk {
		revealing += ", which refuses here, with no way to ask"
	}
	parts = append(parts, revealing)
	// The host gets none of the shell's variables, so it may read the usual file
	// where doctor read another. What would differ there is reported.
	usual := filepath.Join(os.Getenv("HOME"), ".config", "acred", "config.yaml")
	host := loadConfigAt(usual, false)
	var keys, there []string
	for _, s := range []struct {
		key string
		of  func(configFile) (string, string)
	}{{saveKey, saveSetting}, {fillKey, fillSetting}, {extensionRevealKey, extensionRevealSetting}} {
		value, _ := s.of(file)
		if hosts, _ := s.of(host); value != hosts {
			keys = append(keys, s.key)
			there = append(there, s.key+" is "+hosts)
		}
	}
	const unseen = "the browser, which gets none of your shell's variables, may read "
	switch {
	case host.problem != nil:
		// The host refuses every request of the extension's pages.
		warn(unseen+"another file, and then lists, fills, shows, saves, and removes nothing for you: "+host.problem.message,
			host.problem.fix)
	case len(keys) > 0:
		warn(unseen+usual+" instead, where "+strings.Join(there, " and "),
			"set "+strings.Join(keys, " and ")+" in "+usual+" to what doctor reports")
	}
	if usual := xdgDefault(".local/state", "activity.jsonl"); activityPath() != usual {
		warn(unseen+"nothing of XDG_STATE_HOME, and records activity in "+usual,
			"unset XDG_STATE_HOME to have one record")
	}
	result.Message = strings.Join(parts, "; ")
	return result
}
