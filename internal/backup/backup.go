// Package backup is the encrypted file that holds every account of a store, and
// the making of a new file, which an export uses too. The format of a backup is
// given byte by byte under Backup in docs/design.md.
package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"

	"github.com/brettinternet/acred/internal/vault"
)

const (
	magicPrefix = "acred-backup-"
	// magic names the format and its version.
	magic = magicPrefix + "1\n"

	// What is written: the second recommendation of RFC 9106.
	passes    = 3
	memoryKiB = 64 << 10
	lanes     = 4

	// What a file may ask for.
	maxPasses    = 16
	minMemoryKiB = 64 << 10
	maxMemoryKiB = 1 << 20
	maxLanes     = 16
	maxFile      = 64 << 20

	saltSize   = 32
	keySize    = 32
	headerSize = len(magic) + 4 + 4 + 1 + saltSize
	// The nonce and the tag.
	sealOverhead = 12 + 16
	// block is what the plaintext is padded to a multiple of.
	block = 64 << 10

	// Temp names the temporary file that becomes a backup, and TempExport the one
	// that becomes an export, which holds its secrets in the clear.
	Temp       = ".acred-backup-*"
	TempExport = ".acred-export-*"
)

var (
	// ErrOpen is a wrong passphrase or a damaged file, which it does not tell apart.
	ErrOpen = errors.New("the passphrase is wrong, or the file is damaged; nothing was restored")
	// ErrNotBackup is a file that does not start as a backup does.
	ErrNotBackup = errors.New("the file is not a backup that acred made, or it is damaged; nothing was restored")
	// ErrNewer is a backup of a later format.
	ErrNewer = errors.New("the backup was made by a newer acred; update acred, then restore; nothing was restored")
	// ErrExists is a backup that would replace a file.
	ErrExists   = errors.New("that file exists, and acred replaces none; name another")
	errTooLarge = fmt.Errorf("the accounts are too large for one backup, of at most %d MiB", maxFile>>20)
)

// key derives the key of a file. The parameters are within their bounds.
func key(passphrase string, salt []byte, t, m uint32, p uint8) []byte {
	return argon2.IDKey([]byte(norm.NFC.String(passphrase)), salt, t, m, p, keySize)
}

func aead(key []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("backup: %w", err)
	}
	return cipher.NewGCMWithRandomNonce(b)
}

// Seal is the backup of items under passphrase.
func Seal(items []vault.Item, passphrase string) ([]byte, error) {
	items = slices.Clone(items)
	slices.SortFunc(items, func(a, b vault.Item) int { return strings.Compare(a.Alias, b.Alias) })
	size := 4
	for _, i := range items {
		size += 12 + len(i.Alias) + len(i.Metadata) + len(i.Secret)
	}
	padded := (size + block - 1) / block * block
	if headerSize+sealOverhead+padded > maxFile {
		return nil, errTooLarge
	}
	plain := binary.BigEndian.AppendUint32(make([]byte, 0, padded), uint32(len(items)))
	for _, i := range items {
		for _, part := range [][]byte{[]byte(i.Alias), i.Metadata, i.Secret} {
			plain = binary.BigEndian.AppendUint32(plain, uint32(len(part)))
			plain = append(plain, part...)
		}
	}
	plain = plain[:padded] // the rest is zeros

	header := []byte(magic)
	header = binary.BigEndian.AppendUint32(header, passes)
	header = binary.BigEndian.AppendUint32(header, memoryKiB)
	header = append(header, lanes)
	header = append(header, make([]byte, saltSize)...)
	salt := header[headerSize-saltSize:]
	_, _ = rand.Read(salt) // it cannot fail
	sealer, err := aead(key(passphrase, salt, passes, memoryKiB, lanes))
	if err != nil {
		return nil, err
	}
	return sealer.Seal(slices.Clone(header), nil, plain, header), nil
}

// Check reports, before a passphrase is asked for, that data is not a backup of
// a format this build reads: ErrNotBackup or ErrNewer.
func Check(data []byte) error {
	if strings.HasPrefix(string(data), magic) {
		return nil
	}
	if rest, ok := strings.CutPrefix(string(data[:min(len(data), len(magicPrefix)+10)]), magicPrefix); ok {
		version, _, ended := strings.Cut(rest, "\n")
		if n, err := strconv.ParseUint(version, 10, 32); ended && err == nil && n > 1 {
			return ErrNewer
		}
	}
	return ErrNotBackup
}

// Open returns the items of a backup. Nothing of the file is taken as true
// before the passphrase has opened it, and what it asks for is bounded before
// any memory is taken for its key.
func Open(data []byte, passphrase string) ([]vault.Item, error) {
	if err := Check(data); err != nil {
		return nil, err
	}
	sealed := len(data) - headerSize - sealOverhead
	if len(data) > maxFile || sealed < block || sealed%block != 0 {
		return nil, ErrOpen
	}
	header := data[:headerSize]
	t := binary.BigEndian.Uint32(header[len(magic):])
	m := binary.BigEndian.Uint32(header[len(magic)+4:])
	p := header[len(magic)+8]
	if t < 1 || t > maxPasses || m < minMemoryKiB || m > maxMemoryKiB || p < 1 || p > maxLanes {
		return nil, ErrOpen
	}
	opener, err := aead(key(passphrase, header[headerSize-saltSize:], t, m, p))
	if err != nil {
		return nil, err
	}
	plain, err := opener.Open(nil, nil, data[headerSize:], header)
	if err != nil {
		return nil, ErrOpen
	}
	return parse(plain)
}

// parse reads the plaintext strictly: only a file that Seal could have written.
func parse(plain []byte) ([]vault.Item, error) {
	rest := plain
	next := func() (uint32, bool) {
		if len(rest) < 4 {
			return 0, false
		}
		n := binary.BigEndian.Uint32(rest)
		rest = rest[4:]
		return n, true
	}
	count, ok := next()
	var items []vault.Item
	for n := uint32(0); ok && n < count; n++ {
		var parts [3][]byte
		for i := range parts {
			size, read := next()
			if !read || uint64(size) > uint64(len(rest)) {
				return nil, ErrOpen
			}
			parts[i], rest = rest[:size:size], rest[size:]
		}
		item := vault.Item{Alias: string(parts[0]), Metadata: parts[1], Secret: parts[2]}
		if len(items) > 0 && items[len(items)-1].Alias >= item.Alias {
			return nil, ErrOpen
		}
		items = append(items, item)
	}
	if !ok || len(rest) >= block || slices.ContainsFunc(rest, func(b byte) bool { return b != 0 }) {
		return nil, ErrOpen
	}
	return items, nil
}

// Read returns a file to restore from, no larger than a backup may be.
func Read(path string) (data []byte, err error) {
	defer func() {
		if err != nil && !errors.Is(err, ErrNotBackup) {
			err = fmt.Errorf("cannot read the backup: %w", err)
		}
	}()
	// Before it is opened, so that a FIFO is not waited on.
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("that is not a file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err = io.ReadAll(io.LimitReader(f, maxFile+1))
	if err == nil && len(data) > maxFile {
		err = ErrNotBackup
	}
	return data, err
}

// CanWrite reports why no new file can be given the name path, before anything is
// asked: ErrExists if anything, a link to nothing included, has it, or why no
// file can be made and named in its directory.
func CanWrite(path string) error {
	switch _, err := os.Lstat(path); {
	case err == nil:
		return ErrExists
	case !errors.Is(err, fs.ErrNotExist):
		return cannotCreate(path, err)
	}
	// Only doing what Write does tells whether it can be done.
	f, err := os.CreateTemp(filepath.Dir(path), Temp)
	if err != nil {
		return cannotCreate(path, err)
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_ = f.Close()
	probe := f.Name() + "-link"
	if err := link(f.Name(), probe); err != nil {
		return err
	}
	_ = os.Remove(probe)
	return nil
}

// cannotCreate is the failure to make a file where it is to be.
func cannotCreate(path string, err error) error {
	return fmt.Errorf("cannot write a file in %s: %w; name a file in a directory that you can write to",
		filepath.Dir(path), cause(err))
}

// cause is err without the name of the file it happened to, which is a temporary
// one that says nothing to a person.
func cause(err error) error {
	if e, ok := errors.AsType[*fs.PathError](err); ok {
		return e.Err
	}
	if e, ok := errors.AsType[*os.LinkError](err); ok {
		return e.Err
	}
	return err
}

// link gives the file another name, which unlike a rename fails if the name is
// taken.
func link(file, name string) error {
	switch err := os.Link(file, name); {
	case errors.Is(err, fs.ErrExist):
		return ErrExists
	case err != nil:
		return fmt.Errorf("cannot give the file its name, as on a drive without hard links; "+
			"write it to a local disk and copy it: %w", cause(err))
	}
	return nil
}

// Write makes the file at path, with mode 0600, out of data, by way of a file
// beside it that temp names: Temp or TempExport. It appears only when it is
// complete, and replaces nothing.
func Write(path string, data []byte, temp string) (err error) {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, temp) // mode 0600
	if err != nil {
		return cannotCreate(path, err)
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(data)
	// The umask may have taken the owner's permission too.
	if err = errors.Join(err, f.Chmod(0o600), f.Sync(), f.Close()); err != nil {
		return fmt.Errorf("cannot write the file in %s: %w; free some space, or name a file on another disk",
			filepath.Dir(path), cause(err))
	}
	if err := link(f.Name(), path); err != nil {
		return err
	}
	// The file is there and complete; a directory that cannot be synced changes
	// neither.
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
