package importer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// Limits on a JSON document, checked before any of it is decoded.
const (
	maxDepth = 32
	// maxValues bounds the memory that decoding takes, which many small values
	// multiply.
	maxValues = 2 << 20
)

// decode unmarshals a document that may hold anything, within the limits. Its
// errors give a line and no part of the document.
func decode(data []byte, v any) error {
	depth, values, quoted := 0, 0, false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if quoted {
			switch c {
			case '\\':
				i++
			case '"':
				quoted = false
			}
			continue
		}
		switch c {
		case '"':
			quoted = true
		case '{', '[':
			depth++
			values++
		case '}', ']':
			depth--
		case ',':
			values++
		}
		if depth > maxDepth || values > maxValues {
			return errors.New("the file is nested too deeply, or holds too many values, to import")
		}
	}
	err := json.Unmarshal(data, v)
	if err == nil {
		return nil
	}
	// The error of the decoder can quote the document.
	var offset int64
	if e, ok := errors.AsType[*json.SyntaxError](err); ok {
		offset = e.Offset
	} else if e, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		offset = e.Offset
	}
	line := 1 + bytes.Count(data[:min(int(offset), len(data))], []byte("\n"))
	return fmt.Errorf("line %d of the file cannot be read; it is damaged, or not an export that acred knows", line)
}

// The kinds of item of a Bitwarden export, by their numbers.
var bitwardenKinds = map[int]string{
	2: "secure note", 3: "card", 4: "identity", 5: "SSH key",
	6: "bank account", 7: "driving licence", 8: "passport",
}

// unknownKind is an entry whose kind acred does not know.
const unknownKind = "entry of an unknown kind"

type bitwardenItem struct {
	Type         int     `json:"type"`
	Name         string  `json:"name"`
	Notes        string  `json:"notes"`
	DeletedDate  *string `json:"deletedDate"`
	ArchivedDate *string `json:"archivedDate"`
	Fields       []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
		Type  int    `json:"type"` // 0 text, 1 hidden, 2 boolean, 3 linked
	} `json:"fields"`
	Login *struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTP     string `json:"totp"`
		URIs     []struct {
			URI   string `json:"uri"`
			Match *int   `json:"match"`
		} `json:"uris"`
		Passkeys []json.RawMessage `json:"fido2Credentials"`
	} `json:"login"`
	PasswordHistory []json.RawMessage `json:"passwordHistory"`
	Attachments     []json.RawMessage `json:"attachments"`
}

// parseBitwarden reads the JSON export of Bitwarden.
func parseBitwarden(data []byte) (File, error) {
	// An encrypted export is told before the rest is read.
	var head struct {
		Encrypted *bool           `json:"encrypted"`
		Items     json.RawMessage `json:"items"`
	}
	if err := decode(data, &head); err != nil {
		return File{}, err
	}
	switch {
	case head.Encrypted != nil && *head.Encrypted:
		return File{}, errEncrypted
	case head.Encrypted == nil || !bytes.HasPrefix(head.Items, []byte("[")):
		return File{}, errUnknown
	}
	var export struct {
		Items []bitwardenItem `json:"items"`
	}
	if err := decode(data, &export); err != nil {
		return File{}, err
	}
	if len(export.Items) > maxEntries {
		return File{}, errEntries
	}
	var file File
	for _, item := range export.Items {
		if item.Type != 1 {
			kind, ok := bitwardenKinds[item.Type]
			if !ok {
				kind = unknownKind
			}
			file.Other = append(file.Other, Other{Title: item.Name, Kind: kind})
			continue
		}
		login := Login{Title: item.Name}
		if in := item.Login; in != nil {
			login.Username, login.Password, login.TOTP = in.Username, in.Password, in.TOTP
			for _, u := range in.URIs {
				site := Site{URL: u.URI}
				switch {
				case u.Match != nil && *u.Match == 4:
					site.Refuse = "a pattern (a regular expression)"
				case u.Match != nil && *u.Match == 5:
					site.Refuse = "set never to be filled there"
				}
				if u.URI != "" {
					login.Sites = append(login.Sites, site)
				}
			}
			if len(in.Passkeys) > 0 {
				login.Left = append(login.Left, "a passkey")
			}
		}
		for _, f := range item.Fields {
			switch {
			case (f.Type == 0 || f.Type == 1) && f.Value != "":
				login.Fields = append(login.Fields, Field{Name: f.Name, Value: f.Value})
			case f.Type == 2 || f.Type == 3:
				login.left(fmt.Sprintf("the field %q, which is not text", f.Name))
			case f.Type != 0 && f.Type != 1:
				login.left(fmt.Sprintf("the field %q, which is of an unknown type", f.Name))
			}
		}
		if item.Notes != "" {
			login.Left = append(login.Left, "notes")
		}
		if len(item.Attachments) > 0 {
			login.Left = append(login.Left, "attachments")
		}
		if len(item.PasswordHistory) > 0 {
			login.Left = append(login.Left, "previous passwords")
		}
		switch {
		case item.DeletedDate != nil:
			login.Skip = "it is in the trash"
		case item.ArchivedDate != nil:
			login.Skip = "it is archived"
		}
		file.Logins = append(file.Logins, login)
	}
	return file, nil
}

// left adds what to what the login leaves, once.
func (l *Login) left(what string) {
	if !l.seen[what] {
		if l.seen == nil {
			l.seen = map[string]bool{}
		}
		l.seen[what], l.Left = true, append(l.Left, what)
	}
}

// The categories of item of a 1PUX file.
const onePasswordLogin = "001"

var onePasswordKinds = map[string]string{
	"002": "card", "003": "secure note", "004": "identity", "005": "password without a login", "006": "document",
	"100": "software licence", "101": "bank account", "102": "database", "103": "driving licence",
	"104": "outdoor licence", "105": "membership", "106": "passport", "107": "rewards programme",
	"108": "social security number", "109": "wireless router", "110": "server", "111": "email account",
	"112": "API credential", "113": "medical record", "114": "SSH key",
}

type onePasswordItem struct {
	State    string `json:"state"`
	Category string `json:"categoryUuid"`
	Overview struct {
		Title string `json:"title"`
		URL   string `json:"url"`
		URLs  []struct {
			URL string `json:"url"`
		} `json:"urls"`
	} `json:"overview"`
	Details struct {
		LoginFields []struct {
			Value       json.RawMessage `json:"value"`
			Name        string          `json:"name"`
			Designation string          `json:"designation"`
		} `json:"loginFields"`
		Notes    string `json:"notesPlain"`
		Sections []struct {
			Fields []struct {
				Title string                     `json:"title"`
				Value map[string]json.RawMessage `json:"value"`
			} `json:"fields"`
		} `json:"sections"`
		PasswordHistory []json.RawMessage `json:"passwordHistory"`
		Document        json.RawMessage   `json:"documentAttributes"`
	} `json:"details"`
}

// empty reports whether a JSON value says nothing.
func empty(v json.RawMessage) bool {
	switch string(v) {
	case "", "null", `""`, "{}", "[]", "false":
		return true
	}
	return false
}

// readText is a JSON value that is a string, or "" where there is none. ok is
// false for any other.
func readText(v json.RawMessage) (s string, ok bool) {
	return s, len(v) == 0 || json.Unmarshal(v, &s) == nil
}

// parseExportData reads export.data of a 1PUX file.
func parseExportData(data []byte) (File, error) {
	var export struct {
		Accounts []struct {
			Vaults []struct {
				Items []onePasswordItem `json:"items"`
			} `json:"vaults"`
		} `json:"accounts"`
	}
	if err := decode(data, &export); err != nil {
		return File{}, err
	}
	if export.Accounts == nil {
		return File{}, errUnknown
	}
	var file File
	for _, account := range export.Accounts {
		for _, vault := range account.Vaults {
			for _, item := range vault.Items {
				if len(file.Logins)+len(file.Other) >= maxEntries {
					return File{}, errEntries
				}
				if item.Category != onePasswordLogin {
					kind, ok := onePasswordKinds[item.Category]
					if !ok {
						kind = unknownKind
					}
					file.Other = append(file.Other, Other{Title: item.Overview.Title, Kind: kind})
					continue
				}
				file.Logins = append(file.Logins, item.login())
			}
		}
	}
	return file, nil
}

func (item onePasswordItem) login() Login {
	login := Login{Title: item.Overview.Title}
	urls := []string{item.Overview.URL}
	for _, u := range item.Overview.URLs {
		urls = append(urls, u.URL)
	}
	seen := map[string]bool{"": true}
	for _, u := range urls {
		if !seen[u] {
			login.Sites = append(login.Sites, Site{URL: u})
			seen[u] = true
		}
	}
	for _, f := range item.Details.LoginFields {
		var to *string
		switch f.Designation {
		case "username":
			to = &login.Username
		case "password":
			to = &login.Password
		default:
			// What the browser extension saw on the page beside them.
			if !empty(f.Value) {
				login.left("other inputs of the sign-in form")
			}
			continue
		}
		value, ok := readText(f.Value)
		switch {
		case !ok && f.Designation == "password":
			// Without it the login would be added as one that has none.
			login.Skip = "its password cannot be read"
		case !ok:
			login.left("a username that is not text")
		case *to == "":
			*to = value
		case value != "" && value != *to:
			login.left("a second " + f.Designation)
		}
	}
	for _, section := range item.Details.Sections {
		for _, field := range section.Fields {
			for kind, value := range field.Value {
				switch {
				case empty(value):
				case kind == "totp":
					switch seed, ok := readText(value); {
					case !ok:
						login.left("a TOTP secret that is not text")
					case login.TOTP == "":
						login.TOTP = seed
					default:
						login.left("a second TOTP secret")
					}
				case kind == "passkey":
					login.left("a passkey")
				default:
					login.left(fmt.Sprintf("the field %q", field.Title))
				}
			}
		}
	}
	if item.Details.Notes != "" {
		login.left("notes")
	}
	if !empty(item.Details.Document) {
		login.left("attachments")
	}
	if len(item.Details.PasswordHistory) > 0 {
		login.left("previous passwords")
	}
	// "active", or "archived".
	if item.State != "" && item.State != "active" {
		login.Skip = "it is archived or deleted"
	}
	return login
}
