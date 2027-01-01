package importer

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// maxColumns is far above what any export has.
const maxColumns = 64

// The columns that are read, by their names in lower case. Each list is of the
// names of one thing.
var (
	titleColumns = []string{"name", "title"}
	noteColumns  = []string{"note", "notes", "extra"}
	totpColumns  = []string{"totp", "otpauth"}
	readColumns  = slices.Concat(titleColumns, noteColumns, totpColumns, []string{"url", "username", "password", "group"})
	// knownColumns are the columns of the known exports that are not read. No
	// other name of a column is repeated: the first line of a file may hold
	// values, so what it says is not taken to be names.
	knownColumns = []string{
		"httpRealm", "formActionOrigin", "guid", "timeCreated", "timeLastUsed", "timePasswordChanged",
		"grouping", "fav", "Icon", "Last Modified", "Created",
	}
)

// loneCR is the line of the first CR outside quotes that no LF follows, or 0.
// The reader takes such a CR for a part of a value, and with it the next line.
// It is not taken for the end of a line either: no export that acred knows has
// one. Quotes pair in every file that the reader accepts.
func loneCR(data []byte) int {
	line, quoted := 1, false
	for i, c := range data {
		switch c {
		case '"':
			quoted = !quoted
		case '\n':
			line++
		case '\r':
			if !quoted && i+1 < len(data) && data[i+1] != '\n' {
				return line
			}
		}
	}
	return 0
}

// parseCSV reads a CSV file by the names of its columns, without regard to case.
// It takes one that names a url and a password column.
func parseCSV(data []byte) (File, error) {
	// Each comma is a value to hold, whatever line it is on.
	if bytes.Count(data, []byte(",")) > maxValues {
		return File{}, errors.New("the CSV file holds too many values to import")
	}
	if line := loneCR(data); line > 0 {
		return File{}, fmt.Errorf("line %d of the file has a CR with no LF after it; nothing was imported. "+
			"Save the file with LF or CRLF line ends", line)
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1 // checked here, so that one line does not stop the rest
	header, err := r.Read()
	if err != nil || len(header) > maxColumns {
		return File{}, errUnknown
	}
	columns := map[string][]int{} // by name
	for i, name := range header {
		name = strings.ToLower(strings.TrimSpace(name))
		columns[name] = append(columns[name], i)
	}
	if columns["url"] == nil || columns["password"] == nil {
		return File{}, errUnknown
	}
	var file File
	unread := make([]bool, len(header))
	for {
		record, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			// A quote out of place leaves the lines after it in doubt. The error of
			// the reader is not repeated, only where it is.
			line := 0
			if parse, ok := errors.AsType[*csv.ParseError](err); ok {
				line = parse.StartLine
			}
			return File{}, fmt.Errorf("line %d of the CSV file has a quote out of place; nothing was imported", line)
		}
		if len(file.Logins)+len(file.Other) >= maxEntries {
			return File{}, errEntries
		}
		line, _ := r.FieldPos(0)
		if len(record) != len(header) {
			// No part of it is taken, since it is not known which part is which.
			file.Logins = append(file.Logins, Login{
				Title: fmt.Sprintf("line %d", line),
				Skip:  fmt.Sprintf("line %d has %d columns, and the first line %d", line, len(record), len(header)),
			})
			continue
		}
		// values are those of the columns of one thing, by the order of its names.
		values := func(names ...string) []string {
			var found []string
			for _, name := range names {
				for _, i := range columns[name] {
					if record[i] != "" {
						found = append(found, record[i])
					}
				}
			}
			return found
		}
		first := func(names ...string) string {
			if found := values(names...); len(found) > 0 {
				return found[0]
			}
			return ""
		}
		for i, value := range record {
			name := strings.ToLower(strings.TrimSpace(header[i]))
			unread[i] = unread[i] || value != "" && !slices.Contains(readColumns, name)
		}
		url := first("url")
		// LastPass writes a secure note as a login for this address.
		if url == "http://sn" {
			file.Other = append(file.Other, Other{Title: first(titleColumns...), Kind: "secure note"})
			continue
		}
		login := Login{
			Title: first(titleColumns...), Username: first("username"), Password: first("password"),
			TOTP: first(totpColumns...),
		}
		for _, thing := range []struct {
			what  string
			names []string
		}{
			{"name", titleColumns}, {"username", []string{"username"}}, {"password", []string{"password"}},
			{"address", []string{"url"}}, {"TOTP", totpColumns},
		} {
			found := values(thing.names...)
			if slices.ContainsFunc(found, func(v string) bool { return v != found[0] }) {
				login.left("another " + thing.what + " column")
			}
		}
		// LastPass writes this where a login has no address.
		if url != "" && url != "http://" {
			login.Sites = []Site{{URL: url}}
		}
		if first(noteColumns...) != "" {
			login.Left = append(login.Left, "notes")
		}
		// KeePassXC exports its recycle bin, a group under the first one.
		if groups := strings.Split(first("group"), "/"); len(groups) > 1 && groups[1] == "Recycle Bin" {
			login.Skip = "it is in the recycle bin"
		}
		file.Logins = append(file.Logins, login)
	}
	for i, name := range header {
		if !unread[i] {
			continue
		}
		name = strings.TrimSpace(name)
		known := slices.IndexFunc(knownColumns, func(k string) bool { return strings.EqualFold(k, name) })
		switch {
		case known < 0:
			file.OtherColumns++
		case !slices.Contains(file.Columns, knownColumns[known]):
			file.Columns = append(file.Columns, knownColumns[known])
		}
	}
	return file, nil
}
