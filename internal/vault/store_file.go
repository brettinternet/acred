//go:build darwin || linux

package vault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/brettinternet/acred/internal/acrederr"
)

const hasFileStore = true

const (
	// entryMagic names the format and its version.
	entryMagic = "acred-file-1\n"
	// The file of a token is told from that of an account by its suffix, which
	// still says which it is when nothing in the file can be read.
	entrySuffix = ".acred"
	tokenSuffix = ".acred-token"
	tempPrefix  = ".tmp-"
	entryLimit  = 1 << 20
	keySize     = 32
	// staleTemp is how old a temporary file is before its save is taken to have
	// been interrupted. A save holds one for moments.
	staleTemp = time.Hour
)

// fileStore keeps one file per account in a directory only its user can enter.
//
// A file is entryMagic, the alias, the metadata, and the sealed secret. The
// alias and metadata each follow their length as 4 big-endian bytes. The secret
// is sealed with AES-256-GCM, whose 12-byte random nonce precedes it, and
// everything before the nonce is its associated data.
type fileStore struct {
	saveLock
	dir     string
	keyFile string // empty if none is configured
}

func fileStoreInfo() StoreInfo {
	return StoreInfo{
		Name:           StoreFile,
		SameUserAccess: "allowed to any process that can read the key file",
		AtomicReplace:  true,
		MetadataAtRest: "readable",
	}
}

func newFileStore(path, keyFile string) (Store, error) {
	if path == "" {
		return nil, fileError(acrederr.StoreUnavailable, "the file store has no directory, since neither XDG_DATA_HOME nor HOME is an absolute path",
			"set store.path or ACRED_STORE_PATH to a directory", nil)
	}
	s := &fileStore{}
	var err error
	if s.dir, err = filepath.Abs(path); err == nil && keyFile != "" {
		s.keyFile, err = filepath.Abs(keyFile)
	}
	if err != nil {
		return nil, osError("cannot resolve the file store's paths", err)
	}
	return s, nil
}

func fileError(code, problem, fix string, cause error) error {
	remedy := &Remedy{Problem: problem, Fix: fix, Cause: cause}
	return &acrederr.Error{Code: code, Message: remedy.Error(), Err: remedy}
}

// osError reports a failed system call, whose text holds paths and no content.
func osError(problem string, err error) error {
	code, fix := acrederr.StoreUnavailable, "check that the path is on a working file system with free space"
	if errors.Is(err, fs.ErrPermission) {
		code, fix = acrederr.StoreDenied, "give your user permission to use that path"
	}
	return fileError(code, problem+": "+err.Error(), fix, err)
}

// itemKind is what the item of an alias is called.
func itemKind(alias string) string {
	if strings.HasPrefix(alias, tokenPrefix) {
		return "token"
	}
	return "account"
}

// damaged reports the file at path, naming the account or token if alias is the
// one it is named for. Its fix is then the rm command, if the name can be typed
// as it is, and else to delete the file.
func damaged(path, alias string) error {
	kind, of := itemKind(alias), ""
	if filepath.Ext(path) == tokenSuffix {
		kind = "token"
	}
	remove := "delete " + ShellQuote(path)
	if entryName(alias) == filepath.Base(path) {
		name := strings.TrimPrefix(alias, tokenPrefix)
		of = fmt.Sprintf(" of %s %q", kind, name)
		reached := kind == "token" && ReachableTokenName(name) || kind == "account" && ValidateAlias(name) == nil
		typed := reached && !strings.ContainsFunc(name, func(c rune) bool { return !unicode.IsPrint(c) })
		if typed {
			remove = "remove it with " + AccountCommand("acred "+kind+" rm --store file", name, "")
		}
	}
	return fileError(acrederr.StoreDenied, "cannot open the "+kind+" file "+path+of+": it is damaged, was changed, or was sealed with another key",
		"use the key it was saved with, or "+remove+" and add the "+kind+" again",
		&fs.PathError{Op: "open", Path: path, Err: ErrDamaged})
}

// checkDir reports whether the directory exists, and refuses one that others
// can reach or its owner cannot search.
func (s *fileStore) checkDir() (bool, error) {
	info, err := os.Lstat(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, osError("cannot use the store directory", err)
	}
	refuse := func(problem, fix string) (bool, error) {
		return false, fileError(acrederr.StoreDenied, "the store directory "+s.dir+" "+problem, fix, nil)
	}
	const elsewhere = "set store.path or ACRED_STORE_PATH to a directory of your own"
	switch stat, ok := info.Sys().(*syscall.Stat_t); {
	case info.Mode()&fs.ModeSymlink != 0:
		return refuse("is a symbolic link", "set store.path or ACRED_STORE_PATH to the directory itself")
	case !info.IsDir():
		return refuse("is not a directory", elsewhere)
	case !ok || int(stat.Uid) != os.Geteuid():
		return refuse("belongs to another user", elsewhere)
	case info.Mode().Perm()&0o077 != 0:
		return refuse("is open to group or others", "run chmod 700 "+ShellQuote(s.dir))
	case info.Mode().Perm()&0o100 == 0:
		// Each file in it would be reported as one that cannot be read.
		return refuse("cannot be searched by its owner", "run chmod 700 "+ShellQuote(s.dir))
	}
	return true, nil
}

// entryName is the file of an alias. A hash, so that no two aliases share a
// file where names fold case or normalize Unicode, however long they are.
func entryName(alias string) string {
	sum := sha256.Sum256([]byte(alias))
	suffix := entrySuffix
	if strings.HasPrefix(alias, tokenPrefix) {
		suffix = tokenSuffix
	}
	return hex.EncodeToString(sum[:]) + suffix
}

func isEntryName(name string) bool {
	suffix := filepath.Ext(name)
	hash := strings.TrimSuffix(name, suffix)
	_, err := hex.DecodeString(hash)
	return (suffix == entrySuffix || suffix == tokenSuffix) && err == nil && len(hash) == 2*sha256.Size
}

type entry struct {
	alias                    string
	metadata, header, sealed []byte
}

func entryHeader(alias string, metadata []byte) []byte {
	header := []byte(entryMagic)
	for _, part := range [][]byte{[]byte(alias), metadata} {
		header = binary.BigEndian.AppendUint32(header, uint32(len(part)))
		header = append(header, part...)
	}
	return header
}

func parseEntry(data []byte) (entry, bool) {
	rest, ok := strings.CutPrefix(string(data), entryMagic)
	if !ok {
		return entry{}, false
	}
	var parts [2]string
	for i := range parts {
		if len(rest) < 4 {
			return entry{alias: parts[0]}, false
		}
		n := binary.BigEndian.Uint32([]byte(rest[:4]))
		rest = rest[4:]
		if uint64(n) > uint64(len(rest)) {
			return entry{alias: parts[0]}, false
		}
		parts[i], rest = rest[:n], rest[n:]
	}
	at := len(data) - len(rest)
	return entry{alias: parts[0], metadata: []byte(parts[1]), header: data[:at], sealed: data[at:]}, true
}

// readFile reads at most limit+1 bytes of a file that check accepts.
func readFile(path string, flag int, limit int64, check func(fs.FileInfo) error) ([]byte, error) {
	// O_NONBLOCK so that opening a FIFO does not wait for a writer.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|flag, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if err := check(info); err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(f, limit+1))
}

var errNotRegular = errors.New("not a regular file")

// readEntry reads the file named name, or returns an error matching
// fs.ErrNotExist. With the error for a damaged file comes the name it shows.
func (s *fileStore) readEntry(name string) (entry, error) {
	path := filepath.Join(s.dir, name)
	data, err := readFile(path, syscall.O_NOFOLLOW, entryLimit, func(info fs.FileInfo) error {
		if !info.Mode().IsRegular() {
			return errNotRegular
		}
		return nil
	})
	switch {
	case errors.Is(err, errNotRegular), errors.Is(err, syscall.ELOOP):
		return entry{}, damaged(path, "")
	case errors.Is(err, fs.ErrNotExist):
		return entry{}, err
	case err != nil:
		kind := "an account"
		if filepath.Ext(name) == tokenSuffix {
			kind = "a token"
		}
		return entry{}, osError("cannot read "+kind, err)
	}
	e, ok := parseEntry(data)
	if !ok || len(data) > entryLimit || entryName(e.alias) != name {
		return entry{alias: e.alias}, damaged(path, e.alias)
	}
	return e, nil
}

func (s *fileStore) find(ctx context.Context, alias string) (entry, error) {
	if err := ctx.Err(); err != nil {
		return entry{}, err
	}
	if _, err := s.checkDir(); err != nil {
		return entry{}, err
	}
	e, err := s.readEntry(entryName(alias))
	if errors.Is(err, fs.ErrNotExist) {
		return entry{}, ErrNotFound
	}
	return e, err
}

// List returns every account's metadata, sorted by alias. It needs no key.
func (s *fileStore) List(ctx context.Context) ([]Record, error) {
	records, unreadable, err := s.listOf(ctx, func(string) bool { return true })
	// A Store's listing is everything or an error.
	if err == nil && len(unreadable) > 0 {
		return nil, &UnreadableError{unreadable[0].Err}
	}
	return records, err
}

// listOf is List of the accounts whose name keep accepts. A file that cannot be
// read is returned beside them if it is one of those, or does not show whose it
// is.
func (s *fileStore) listOf(ctx context.Context, keep func(alias string) bool) ([]Record, []Unreadable, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	exists, err := s.checkDir()
	if err != nil || !exists {
		return nil, nil, err
	}
	names, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, nil, osError("cannot list accounts", err)
	}
	var records []Record
	var unreadable []Unreadable
	for _, name := range names {
		if !isEntryName(name.Name()) {
			continue
		}
		e, err := s.readEntry(name.Name())
		if errors.Is(err, fs.ErrNotExist) {
			continue // removed since the directory was read
		}
		shows := entryName(e.alias) == name.Name()
		if shows && !keep(e.alias) {
			continue
		}
		// One that names no token is still a token's by its suffix.
		token := filepath.Ext(name.Name()) == tokenSuffix
		if err != nil && token && !keep(tokenPrefix) {
			continue
		}
		if err != nil {
			u := Unreadable{Token: token, File: filepath.Join(s.dir, name.Name()), Err: err}
			if shows {
				u.Name = strings.TrimPrefix(e.alias, tokenPrefix)
			}
			unreadable = append(unreadable, u)
			continue
		}
		records = append(records, Record{Alias: e.alias, Metadata: e.metadata})
	}
	slices.SortFunc(records, func(a, b Record) int { return strings.Compare(a.Alias, b.Alias) })
	return records, unreadable, nil
}

// Metadata returns one account's metadata. It needs no key, so it is not yet
// checked against the seal.
func (s *fileStore) Metadata(ctx context.Context, alias string) ([]byte, error) {
	e, err := s.find(ctx, alias)
	return e.metadata, err
}

// Get opens the seal, which also checks the alias and metadata.
func (s *fileStore) Get(ctx context.Context, alias string) ([]byte, []byte, error) {
	e, err := s.find(ctx, alias)
	if err != nil {
		return nil, nil, err
	}
	aead, err := s.cipher()
	if err != nil {
		return nil, nil, err
	}
	secret, err := aead.Open(nil, nil, e.sealed, e.header)
	if err != nil {
		// Whoever asked for one account knows which it is, but not which of its
		// tokens.
		named := ""
		if strings.HasPrefix(alias, tokenPrefix) {
			named = alias
		}
		return nil, nil, damaged(filepath.Join(s.dir, entryName(alias)), named)
	}
	return e.metadata, secret, nil
}

func (s *fileStore) noneOpen() error {
	return fileError(acrederr.StoreDenied, "no account opens with the key file "+s.keyFile+": it is not the key they were saved with, or every account file is damaged",
		"set store.key-file or ACRED_STORE_KEY_FILE to the key they were saved with", ErrDamaged)
}

// CheckKey reports why the key file cannot be used, if it cannot.
func (s *fileStore) CheckKey() error {
	_, err := s.cipher()
	return err
}

// decodeKey reads a key: 32 bytes in base64 with an optional newline.
func decodeKey(data string) ([]byte, bool) {
	// The decoder skips line breaks, so the length is checked first.
	text := strings.TrimSuffix(data, "\n")
	if len(text) != base64.StdEncoding.EncodedLen(keySize) || strings.ContainsAny(text, "\r\n") {
		return nil, false
	}
	key, err := base64.StdEncoding.Strict().DecodeString(text)
	return key, err == nil && len(key) == keySize
}

// IsKey reports that value, given where a path belongs, looks to be a key, so
// that it is neither used nor repeated. It is looser than decodeKey, since a
// pasted key may be quoted, padded with space, unpadded, or URL-safe.
func IsKey(value string) bool {
	text := strings.TrimFunc(value, func(r rune) bool { return unicode.IsSpace(r) || r == '"' || r == '\'' })
	text = strings.TrimRight(text, "=")
	if len(text) != base64.RawStdEncoding.EncodedLen(keySize) {
		return false
	}
	// A path can be spelled like a key: one that starts where something exists,
	// other than at /, which always does.
	if first := strings.IndexByte(text[1:], '/') + 1; first > 0 && text[:first] != "/" {
		if _, err := os.Lstat(text[:first]); err == nil {
			return false
		}
	}
	for _, encoding := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		if key, err := encoding.DecodeString(text); err == nil && len(key) == keySize {
			return true
		}
	}
	return false
}

// undecodable reports metadata that was listed but cannot be read, which only a
// change to the file leaves.
func (s *fileStore) undecodable(alias string) error {
	return damaged(filepath.Join(s.dir, entryName(alias)), alias)
}

// cipher reads the key file anew, so that a running server follows it.
func (s *fileStore) cipher() (cipher.AEAD, error) {
	// It makes the directory too, and needs the file not to exist.
	makeKey := func() string {
		return "make one with (umask 077; mkdir -p " + ShellQuote(filepath.Dir(s.keyFile)) + " && openssl rand -base64 32 > " + ShellQuote(s.keyFile) + ")"
	}
	if s.keyFile == "" {
		return nil, fileError(acrederr.StoreUnavailable, "the file store has no key file",
			"set store.key-file or ACRED_STORE_KEY_FILE to a file of your own; make one with (umask 077; openssl rand -base64 32 > FILE)", nil)
	}
	refuse := func(code, problem, fix string) error {
		return fileError(code, "the key file "+s.keyFile+" "+problem, fix, nil)
	}
	// Links are followed, since mounted secrets are reached through them.
	data, err := readFile(s.keyFile, 0, 64, func(info fs.FileInfo) error {
		switch {
		case !info.Mode().IsRegular():
			return refuse(acrederr.StoreUnavailable, "is not a regular file", "name the file that holds the key")
		case info.Mode().Perm()&0o077 != 0:
			return refuse(acrederr.StoreDenied, "is open to group or others",
				"run chmod 600 "+ShellQuote(s.keyFile)+", or copy a mounted secret into a file only your user can read")
		}
		return nil
	})
	switch {
	case acrederr.CodeOf(err) != "":
		return nil, err
	case errors.Is(err, fs.ErrNotExist):
		return nil, refuse(acrederr.StoreUnavailable, "does not exist",
			"restore it, or if no account is saved yet "+makeKey())
	case err != nil:
		return nil, osError("cannot read the key file", err)
	}
	key, ok := decodeKey(string(data))
	if !ok {
		return nil, refuse(acrederr.StoreUnavailable, "does not hold 32 bytes in base64",
			"restore the key, or if no account is saved yet, delete "+ShellQuote(s.keyFile)+" and "+makeKey())
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("vault: %w", err)
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Put writes a temporary file and renames it over the account's, so a
// replacement is whole or not at all.
func (s *fileStore) Put(ctx context.Context, alias string, metadata, secret []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	aead, err := s.cipher()
	if err != nil {
		return err
	}
	header := entryHeader(alias, metadata)
	data := aead.Seal(slices.Clone(header), nil, secret, header)
	if len(data) > entryLimit {
		return fileError(acrederr.StoreUnavailable, "the "+itemKind(alias)+" is too large to store", "shorten its values or commands", nil)
	}
	if err := s.makeDir(); err != nil {
		return err
	}
	s.sweep()

	f, err := os.CreateTemp(s.dir, tempPrefix+"*") // mode 0600
	if err != nil {
		return osError("cannot save the "+itemKind(alias), err)
	}
	_, err = f.Write(data)
	// The umask may have taken the owner's permission too.
	err = errors.Join(err, f.Chmod(0o600), f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(s.dir, entryName(alias)))
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return osError("cannot save the "+itemKind(alias), err)
	}
	// The item has its name by now, and is read as it was written.
	if err := syncDir(s.dir); err != nil {
		return saved(prefixed("the "+itemKind(alias)+" is saved, though the save may not outlast a crash", err))
	}
	return nil
}

// saved is err, a failure after the item was written, marked with ErrSaved.
func saved(err error) error {
	if coded, ok := errors.AsType[*acrederr.Error](err); ok {
		marked := *coded
		marked.Err = fmt.Errorf("%w: %w", ErrSaved, coded)
		return &marked
	}
	return fmt.Errorf("%w: %w", ErrSaved, err)
}

// makeDir creates the directory if it is missing, and checks it.
func (s *fileStore) makeDir() error {
	exists, err := s.checkDir()
	if err != nil || exists {
		return err
	}
	parent := filepath.Dir(s.dir)
	err = os.MkdirAll(parent, 0o700)
	if err == nil {
		switch err = os.Mkdir(s.dir, 0o700); {
		case err == nil:
			err = os.Chmod(s.dir, 0o700) // whatever the umask
		case errors.Is(err, fs.ErrExist):
			err = nil
		}
	}
	if err != nil {
		return osError("cannot create the store directory", err)
	}
	if err := syncDir(parent); err != nil {
		return err
	}
	_, err = s.checkDir()
	return err
}

func syncDir(path string) error {
	d, err := os.Open(path)
	if err == nil {
		err = errors.Join(d.Sync(), d.Close())
	}
	if err != nil {
		return osError("cannot write the store directory to disk", err)
	}
	return nil
}

// sweep removes what interrupted saves left. A failure leaves them for later.
func (s *fileStore) sweep() {
	names, _ := os.ReadDir(s.dir)
	for _, name := range names {
		if !strings.HasPrefix(name.Name(), tempPrefix) {
			continue
		}
		if info, err := name.Info(); err == nil && time.Since(info.ModTime()) > staleTemp {
			_ = os.Remove(filepath.Join(s.dir, name.Name()))
		}
	}
}

// Delete removes an item. It needs no key, and removes a damaged one too.
func (s *fileStore) Delete(ctx context.Context, alias string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	exists, err := s.checkDir()
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	err = os.Remove(filepath.Join(s.dir, entryName(alias)))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return osError("cannot remove the "+itemKind(alias), err)
	}
	s.sweep()
	if err := syncDir(s.dir); err != nil {
		return prefixed("the "+itemKind(alias)+" is removed, though the removal may not outlast a crash", err)
	}
	return nil
}
