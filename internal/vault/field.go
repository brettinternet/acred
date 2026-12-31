package vault

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits on named fields. The names and the values that are not secret are
// metadata, which a store keeps in item attributes, so they stay small.
const (
	maxNamedFields  = 16
	maxFieldName    = 64   // bytes
	maxFieldValue   = 512  // bytes, not secret
	maxSecretLength = 4096 // bytes
)

// ValidFieldName reports whether name may name a field beside the username,
// password, TOTP, and passkey: trimmed, with no comma (which separates names in --only),
// "=" (which ends a name in --field), or control or invisible characters.
func ValidFieldName(name string) bool {
	if name == "" || len(name) > maxFieldName || !utf8.ValidString(name) || name != strings.TrimSpace(name) {
		return false
	}
	for _, reserved := range []string{FieldUsername, FieldPassword, "new-password", FieldTOTP, FieldPasskey, "new-passkey"} {
		if strings.EqualFold(name, reserved) {
			return false
		}
	}
	return !strings.ContainsFunc(name, func(c rune) bool {
		return c == ',' || c == '=' || unicode.IsControl(c) || unicode.In(c, unicode.Cf, unicode.Zl, unicode.Zp)
	})
}

// CheckFieldNames checks the names of all of an account's named fields. Its
// error never quotes a name, which may be a secret typed by mistake.
func CheckFieldNames(names []string) error {
	if len(names) > maxNamedFields {
		return fmt.Errorf("an account has at most %d further fields", maxNamedFields)
	}
	for i, name := range names {
		if !ValidFieldName(name) {
			return fmt.Errorf("a field name is 1 to %d bytes, not username, password, new-password, totp, passkey, or new-passkey, "+
				`and holds no comma, "=", or control or invisible characters`, maxFieldName)
		}
		if slices.ContainsFunc(names[:i], func(other string) bool { return strings.EqualFold(name, other) }) {
			return errors.New("two fields have the same name, ignoring case")
		}
	}
	return nil
}

// CheckFields checks an account's named fields. Its error quotes neither names
// nor values.
func CheckFields(values, secrets map[string]string) error {
	if err := CheckFieldNames(slices.Concat(slices.Collect(maps.Keys(values)), slices.Collect(maps.Keys(secrets)))); err != nil {
		return err
	}
	for _, f := range []struct {
		fields map[string]string
		max    int
	}{{values, maxFieldValue}, {secrets, maxSecretLength}} {
		for _, value := range f.fields {
			if value == "" || len(value) > f.max || !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl) {
				return fmt.Errorf("a field value is 1 to %d bytes, or %d for a secret one, with no control characters",
					maxFieldValue, maxSecretLength)
			}
		}
	}
	return nil
}

// namedFields returns the names of the named fields, sorted.
func namedFields(values map[string]string, secretNames []string) []string {
	names := slices.Concat(slices.Collect(maps.Keys(values)), secretNames)
	slices.Sort(names)
	return names
}
