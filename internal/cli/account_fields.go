package cli

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/vault"
)

func namedFieldFlags() []urfave.Flag {
	return []urfave.Flag{
		&urfave.StringSliceFlag{Name: "field", Usage: "name=value of another field to fill; not secret, so listings show it (repeatable)"},
		&urfave.StringSliceFlag{Name: "secret-field", Usage: "name of another field to fill, whose secret value is asked for (repeatable)"},
	}
}

// parseNamedFields reads --field and --secret-field. No error quotes what was
// given, which may be a secret typed by mistake.
func parseNamedFields(cmd *urfave.Command) (values map[string]string, secretNames []string, err error) {
	var names []string
	values = map[string]string{}
	for _, field := range cmd.StringSlice("field") {
		name, value, ok := strings.Cut(field, "=")
		if !ok || value == "" {
			return nil, nil, &usageError{msg: "--field takes name=value, with a value"}
		}
		name = strings.TrimSpace(name)
		names = append(names, name)
		values[name] = value
	}
	for _, name := range cmd.StringSlice("secret-field") {
		secretNames = append(secretNames, strings.TrimSpace(name))
	}
	if err := vault.CheckFieldNames(append(names, secretNames...)); err != nil {
		return nil, nil, &usageError{msg: "--field and --secret-field: " + err.Error()}
	}
	// The names are good, so this can only be about a value.
	if err := vault.CheckFields(values, nil); err != nil {
		return nil, nil, &usageError{msg: "--field: " + err.Error()}
	}
	return values, secretNames, nil
}

// promptSecretFields asks for each secret field's value, until it is one that
// can be saved. An empty answer leaves the field out, as for a password, and the
// prompt says so where that removes one that the replaced account has.
func promptSecretFields(
	ctx context.Context, prompter Prompter, names []string, removes func(field string) bool,
) (map[string]string, error) {
	values := map[string]string{}
	for _, name := range names {
		empty := "skip"
		if removes(name) {
			empty = "remove"
		}
		for {
			value, err := prompter.Secret(ctx, name+" (empty to "+empty+"): ")
			if err != nil {
				return nil, err
			}
			if value == "" {
				break
			}
			if err = vault.CheckFields(nil, map[string]string{name: value}); err == nil {
				values[name] = value
				break
			}
			prompter.Say(err.Error())
		}
	}
	return values, nil
}

// listedFields is the FIELDS column of account list: each name, with its value
// if that is not secret.
func listedFields(v accountView) string {
	fields := slices.Clone(v.Fields)
	for i, name := range fields {
		value, ok := v.Values[name]
		if !ok {
			continue
		}
		// Quoted when it would read as more than one value, or hide characters.
		if strings.ContainsAny(value, `,"`) || vault.HidesCharacters(value) {
			value = strconv.Quote(value)
		}
		fields[i] = fmt.Sprintf("%s=%s", name, value)
	}
	return strings.Join(fields, ",")
}
