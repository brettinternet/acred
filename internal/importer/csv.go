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
)

// parseCSV reads a CSV file by the names of its columns, without regard to case.
// It takes one that names a url and a password column.
func parseCSV(data []byte) (File, error) {
	// Each comma is a value to hold, whatever line it is on.
	if bytes.Count(data, []byte(",")) > maxValues {
		return File{}, errors.New("the CSV file holds too many values to import")
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1 // checked here, so that one line does not stop the rest
	header, err := r.Read()
	if err != nil || len(header) > maxColumns {
		return File{}, errUnknown
	}
	column := map[string]int{}
	for i, name := range header {
		name = strings.ToLower(strings.TrimSpace(name))
		if _, ok := column[name]; !ok {
			column[name] = i
		}
	}
	_, url := column["url"]
	if _, password := column["password"]; !url || !password {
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
		first := func(names ...string) string {
			for _, name := range names {
				if i, ok := column[name]; ok && record[i] != "" {
					return record[i]
				}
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
		if unread[i] {
			file.Columns = append(file.Columns, strings.TrimSpace(name))
		}
	}
	return file, nil
}
