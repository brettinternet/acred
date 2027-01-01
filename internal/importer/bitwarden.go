package importer

// The JSON of a Bitwarden export that is not encrypted, as far as acred reads
// and writes it.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// The kinds of item of a Bitwarden export, by their numbers.
const bitwardenLoginItem = 1

var bitwardenKinds = map[int]string{
	2: "secure note", 3: "card", 4: "identity", 5: "SSH key",
	6: "bank account", 7: "driving licence", 8: "passport",
}

// unknownKind is an entry whose kind acred does not know.
const unknownKind = "entry of an unknown kind"

// The types of a custom field.
const (
	fieldText = iota
	fieldHidden
	fieldBoolean
	fieldLinked
)

// How Bitwarden decides whether an address is one of a login's sites. A site
// without one takes the person's default, which is matching the base domain.
const (
	matchStartsWith = 2
	matchRegexp     = 4
	matchNever      = 5
)

type bitwardenExport struct {
	Encrypted bool `json:"encrypted"`
	// KeePassXC takes nothing of a file that has no folders.
	Folders []struct{}      `json:"folders"`
	Items   []bitwardenItem `json:"items"`
}

type bitwardenItem struct {
	Type            int               `json:"type"`
	Name            string            `json:"name"`
	Notes           string            `json:"notes,omitempty"`
	DeletedDate     *string           `json:"deletedDate,omitempty"`
	ArchivedDate    *string           `json:"archivedDate,omitempty"`
	Fields          []bitwardenField  `json:"fields,omitempty"`
	Login           *bitwardenLogin   `json:"login,omitempty"`
	PasswordHistory []json.RawMessage `json:"passwordHistory,omitempty"`
	Attachments     []json.RawMessage `json:"attachments,omitempty"`
}

type bitwardenField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Type  int    `json:"type"`
}

type bitwardenLogin struct {
	Username string            `json:"username,omitempty"`
	Password string            `json:"password,omitempty"`
	TOTP     string            `json:"totp,omitempty"`
	URIs     []bitwardenURI    `json:"uris,omitempty"`
	Passkeys []json.RawMessage `json:"fido2Credentials,omitempty"`
}

type bitwardenURI struct {
	URI   string `json:"uri"`
	Match *int   `json:"match"`
}

// Entry is a login to write.
type Entry struct {
	Name, Username, Password string
	TOTP                     string // a base32 secret or an otpauth URI
	// Sites are origins, none of them a pattern.
	Sites []string
	// Opens is the page on one of them to open to sign in, or "".
	Opens string
	// Fields are the further fields that are shown as they are, and Hidden the
	// secret ones.
	Fields, Hidden map[string]string
}

// Bitwarden is the entries as a Bitwarden export that is not encrypted. Each
// site is written to be filled where an address starts with it and a "/", which
// is on that scheme, host, and port alone. Matching the host alone would take an
// http page for an https site, and the base domain any port too. It returns no
// file that Parse refuses, as one of too many entries or bytes.
func Bitwarden(entries []Entry) ([]byte, error) {
	export := bitwardenExport{Folders: []struct{}{}, Items: make([]bitwardenItem, 0, len(entries))}
	for _, e := range entries {
		login := &bitwardenLogin{Username: e.Username, Password: e.Password, TOTP: e.TOTP}
		// First, which is what Bitwarden opens, and never filled for, so that it
		// adds no site.
		if e.Opens != "" {
			never := matchNever
			login.URIs = append(login.URIs, bitwardenURI{URI: e.Opens, Match: &never})
		}
		for _, site := range e.Sites {
			match := matchStartsWith
			login.URIs = append(login.URIs, bitwardenURI{URI: site + "/", Match: &match})
		}
		item := bitwardenItem{Type: bitwardenLoginItem, Name: e.Name, Login: login}
		for _, f := range []struct {
			values map[string]string
			kind   int
		}{{e.Fields, fieldText}, {e.Hidden, fieldHidden}} {
			for _, name := range slices.Sorted(maps.Keys(f.values)) {
				item.Fields = append(item.Fields, bitwardenField{Name: name, Value: f.values[name], Type: f.kind})
			}
		}
		export.Items = append(export.Items, item)
	}
	data, err := json.MarshalIndent(export, "", "  ")
	if err != nil {
		// An error of the encoder could quote a value.
		return nil, errors.New("cannot encode the export")
	}
	data = append(data, '\n')
	if _, err := Parse(data); err != nil {
		return nil, fmt.Errorf("acred import would not read the file: %w", err)
	}
	return data, nil
}
