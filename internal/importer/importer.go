// Package importer reads the file that another password manager exports, and
// writes one of them, that of Bitwarden. A file that is read may come from
// anyone: what is decoded is bounded, and no error holds a value of it. The
// formats, and where each was checked, are under Import in docs/design.md.
package importer

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"unicode/utf8"
)

// Limits on a file.
const (
	// maxData is the most that is decoded: a file, or export.data of a 1PUX file.
	maxData = 32 << 20
	// maxArchive is the largest 1PUX file, most of which is attachments that are
	// not read.
	maxArchive = 256 << 20
	maxEntries = 20000
)

// File is what an export holds.
type File struct {
	Logins []Login
	// Other are the entries that are not logins.
	Other []Other
	// Columns are the columns of a CSV file that hold something and are not read,
	// of those whose names a known export has. OtherColumns counts the rest.
	Columns      []string
	OtherColumns int
	// OnDisk says that the file read was a regular one, and not a pipe.
	OnDisk bool
}

// Login is a login as the file has it. Nothing of it is checked. It never prints
// its values.
type Login struct {
	Title, Username, Password, TOTP string
	Sites                           []Site
	// Page is the address that is to be opened to sign in and not filled for, as
	// acred exports it: the first of a login, set never to be filled. It is not
	// one of the Sites, and does not count among them.
	Page string
	// Fields are the further fields that may become those of an account.
	Fields []Field
	// Left names what the login has that has no place in an account.
	Left []string
	// Skip says why the login is not to be imported, if it is not.
	Skip string

	seen map[string]bool // what is in Left
}

// Format redacts the values under every verb.
func (l Login) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "importer.Login{%q, [redacted]}", l.Title)
}

// Site is where a login signs in. Refuse, if set, says why it is not to be used
// as a site.
type Site struct{ URL, Refuse string }

// Field is a further field of a login.
type Field struct{ Name, Value string }

// Other is an entry that is not a login.
type Other struct{ Title, Kind string }

// instead is what to export where a file is refused.
const instead = "export a CSV file, a Bitwarden .json file that is not encrypted, or a 1Password .1pux file"

var (
	errUnknown   = errors.New("acred cannot import this file; " + instead)
	errEncrypted = errors.New("the export is encrypted, which acred cannot read; " + instead)
	ErrBackup    = errors.New("the file is a backup of acred's; bring it back with acred restore <file>")
	errTooLarge  = fmt.Errorf("the file is too large to import: over %d MiB", maxData>>20)
	errEntries   = fmt.Errorf("the file has more than %d entries, which is too many to import", maxEntries)
)

// ReadFile reads the export at path, which may be a pipe. It only reads it. A
// read that ctx ends is left pending until the process exits, as one of a pipe
// that nothing writes to.
func ReadFile(ctx context.Context, path string) (File, error) {
	type result struct {
		file File
		err  error
	}
	done := make(chan result, 1)
	go func() {
		file, err := open(path)
		done <- result{file, err}
	}()
	select {
	case r := <-done:
		return r.file, r.err
	case <-ctx.Done():
		return File{}, ctx.Err()
	}
}

func open(path string) (File, error) {
	f, err := os.Open(path)
	if err != nil {
		return File{}, fmt.Errorf("cannot read the file: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return File{}, fmt.Errorf("cannot read the file: %w", err)
	}
	onDisk := info.Mode().IsRegular()
	file, err := read(f, info)
	file.OnDisk = onDisk
	return file, err
}

func read(f *os.File, info fs.FileInfo) (File, error) {
	var magic [4]byte
	// A 1PUX file is read in place, since its attachments can be large.
	if info.Mode().IsRegular() {
		if n, _ := f.ReadAt(magic[:], 0); isZip(magic[:n]) {
			if info.Size() > maxArchive {
				return File{}, fmt.Errorf("the file is too large to import: over %d MiB", maxArchive>>20)
			}
			return parse1PUX(f, info.Size())
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, maxData+1))
	if err != nil {
		return File{}, fmt.Errorf("cannot read the file: %w", err)
	}
	return Parse(data)
}

func isZip(data []byte) bool { return bytes.HasPrefix(data, []byte("PK\x03\x04")) }

// Parse reads an export, finding its format from what it holds.
func Parse(data []byte) (File, error) {
	switch {
	// Before the size, since a backup may be larger than an export.
	case bytes.HasPrefix(data, []byte("acred-backup-")):
		return File{}, ErrBackup
	case len(data) > maxData:
		return File{}, errTooLarge
	case isZip(data):
		return parse1PUX(bytes.NewReader(data), int64(len(data)))
	// A KeePass database.
	case bytes.HasPrefix(data, []byte{0x03, 0xd9, 0xa2, 0x9a}):
		return File{}, errEncrypted
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	// Decoding would change what is not UTF-8 without a word.
	if !utf8.Valid(data) {
		return File{}, errUnknown
	}
	if trimmed := bytes.TrimLeft(data, " \t\r\n"); len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		return parseBitwarden(data)
	}
	return parseCSV(data)
}

// parse1PUX reads export.data, and nothing else, of a ZIP file.
func parse1PUX(r io.ReaderAt, size int64) (File, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return File{}, errors.New("the ZIP file is damaged; export it again")
	}
	var export *zip.File
	for _, f := range z.File {
		if f.Name != "export.data" {
			continue
		}
		if export != nil {
			return File{}, errUnknown
		}
		export = f
	}
	if export == nil {
		return File{}, errUnknown
	}
	entry, err := export.Open()
	if err != nil {
		return File{}, errors.New("cannot read export.data of the ZIP file; export it again")
	}
	defer entry.Close()
	// What the ZIP file says of the size is not what is decoded.
	data, err := io.ReadAll(io.LimitReader(entry, maxData+1))
	switch {
	case len(data) > maxData:
		return File{}, fmt.Errorf("export.data unpacks to over %d MiB, which is too large to import", maxData>>20)
	case err != nil:
		return File{}, errors.New("export.data of the ZIP file is damaged; export it again")
	case !utf8.Valid(data):
		return File{}, errUnknown
	}
	return parseExportData(data)
}
