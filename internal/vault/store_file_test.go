//go:build darwin || linux

package vault

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
)

func writeKey(t *testing.T, path string, b byte) {
	t.Helper()
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, keySize)) + "\n"
	if err := os.WriteFile(path, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
}

// newTestFileStore returns a file store with a new key, and no directory yet.
func newTestFileStore(t *testing.T) *fileStore {
	t.Helper()
	root := t.TempDir()
	// Never the user's lock file.
	t.Setenv("HOME", root)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	key := filepath.Join(root, "key")
	writeKey(t, key, 1)
	store, err := Open(Options{Name: StoreFile, Path: filepath.Join(root, "data", "vault"), KeyFile: key})
	if err != nil {
		t.Fatal(err)
	}
	return store.(*fileStore)
}

func TestFileStore(t *testing.T) {
	s := newTestFileStore(t)
	exerciseStore(t, s, "github")
	left, err := os.ReadDir(s.dir)
	if err != nil || len(left) != 0 {
		t.Fatalf("left %v (%v)", left, err)
	}
}

func TestFileStorePrivate(t *testing.T) {
	ctx := context.Background()
	s := newTestFileStore(t)
	// Listing creates nothing.
	if records, err := s.List(ctx); err != nil || len(records) != 0 {
		t.Fatalf("List = %v, %v", records, err)
	}
	if _, err := os.Stat(s.dir); !os.IsNotExist(err) {
		t.Fatalf("List created the directory: %v", err)
	}
	if err := os.Mkdir(filepath.Dir(s.dir), 0o700); err != nil {
		t.Fatal(err)
	}
	old := syscall.Umask(0o277)
	err := s.Put(ctx, "github", meta(1), []byte(testPassword))
	syscall.Umask(old)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.dir, entryName("github"))
	for path, want := range map[string]os.FileMode{s.dir: 0o700, file: 0o600} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != want {
			t.Fatalf("%s: mode %v (%v), want %v", path, info.Mode(), err, want)
		}
	}
	data, err := os.ReadFile(file)
	if err != nil || bytes.Contains(data, []byte(testPassword)) || !bytes.Contains(data, meta(1)) {
		t.Fatalf("file holds the secret or hides its metadata: %q (%v)", data, err)
	}
}

// A change to any part of a file, or another key, fails the read.
func TestFileStoreTampering(t *testing.T) {
	ctx := context.Background()
	s := newTestFileStore(t)
	if err := s.Put(ctx, "github", meta(1), []byte(testPassword)); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.dir, entryName("github"))
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	fails := func(what string, err error) {
		t.Helper()
		if !acrederr.IsCode(err, acrederr.StoreDenied) || !errors.Is(err, ErrDamaged) {
			t.Errorf("%s: %v, want store_denied", what, err)
		}
		if strings.Contains(err.Error(), testPassword) {
			t.Errorf("%s: error holds the secret", what)
		}
	}
	// Every byte: version, lengths, alias, metadata, nonce, ciphertext, and tag.
	for i := range original {
		changed := slices.Clone(original)
		changed[i] ^= 1
		if err := os.WriteFile(file, changed, 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := s.Get(ctx, "github")
		if err == nil || !errors.Is(err, ErrDamaged) {
			t.Fatalf("byte %d changed: %v", i, err)
		}
	}
	for name, changed := range map[string][]byte{
		"truncated": original[:len(original)-1],
		"extended":  append(slices.Clone(original), 0),
		"empty":     nil,
	} {
		if err := os.WriteFile(file, changed, 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := s.Get(ctx, "github")
		fails(name, err)
		_, err = s.List(ctx)
		if name == "truncated" || name == "extended" {
			continue // only the seal tells
		}
		fails(name, err)
	}
	// A file cut short names its account; a foreign one only itself.
	foreign := filepath.Join(s.dir, entryName("foreign"))
	for path, content := range map[string][]byte{file: original[:len(entryMagic)+4+len("github")+2], foreign: []byte("foreign")} {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := s.List(ctx)
		fails(path, err)
		fix := "delete " + ShellQuote(path)
		if path == file {
			fix = "acred account rm --store file github"
		}
		if !strings.Contains(err.Error(), fix) || strings.Contains(err.Error(), `account "github"`) != (path == file) {
			t.Errorf("List = %v", err)
		}
		// A listing of other accounts passes over one it can tell is not asked for,
		// so that its name is not told.
		others := func(alias string) bool { return alias != "github" }
		listing, err := (&Service{Store: s}).ListOf(ctx, "", others)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := listing.Whole(); (err == nil) != (path == file) {
			t.Errorf("ListOf of the others = %v", err)
		}
		// A backup is not made of what is left.
		if _, err := (&Service{Store: s}).Export(ctx, "", nil); err == nil {
			t.Errorf("Export with %s", path)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	// Metadata that no longer reads is refused before the seal is opened.
	broken := bytes.Replace(original, []byte(`{"saved_at"`), []byte(`["saved_at"`), 1)
	if err := os.WriteFile(file, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	service := &Service{Store: s}
	_, lookupErr := service.Lookup(ctx, "github")
	fails("Lookup of broken metadata", lookupErr)
	_, listErr := listed(ctx, service, "")
	fails("List of broken metadata", listErr)
	// Metadata rewritten with a correct length still breaks the seal.
	forged := bytes.Replace(original, meta(1), meta(2), 1)
	if err := os.WriteFile(file, forged, 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err = s.Get(ctx, "github")
	fails("forged metadata", err)

	// A file moved to another alias's name is refused, listed or read.
	if err := os.WriteFile(filepath.Join(s.dir, entryName("evil")), original, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = s.Metadata(ctx, "evil")
	fails("moved", err)
	_, err = s.List(ctx)
	fails("List", err)
	if err := s.Delete(ctx, "evil"); err != nil {
		t.Fatalf("Delete of a damaged account: %v", err)
	}

	if err := os.WriteFile(file, original, 0o600); err != nil {
		t.Fatal(err)
	}
	writeKey(t, s.keyFile, 2)
	_, _, err = s.Get(ctx, "github")
	fails("wrong key", err)
	// Listing needs no key at all.
	if err := os.Remove(s.keyFile); err != nil {
		t.Fatal(err)
	}
	if records, err := s.List(ctx); err != nil || len(records) != 1 || records[0].Alias != "github" {
		t.Fatalf("List without a key = %v, %v", records, err)
	}
}

// A token's file is called that whatever is left of it, since nothing in a
// damaged one may say what it was.
func TestFileStoreDamagedTokenIsCalledAToken(t *testing.T) {
	ctx := context.Background()
	s := newTestFileStore(t)
	const name = tokenPrefix + "op-work"
	if err := s.Put(ctx, name, meta(1), []byte(testPassword)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, entryName(name)), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, listErr := s.List(ctx)
	_, metaErr := s.Metadata(ctx, name)
	_, _, getErr := s.Get(ctx, name)
	for _, err := range []error{listErr, metaErr, getErr} {
		if err == nil || !strings.Contains(err.Error(), "token file") || strings.Contains(err.Error(), "account") {
			t.Errorf("a garbage token file: %v", err)
		}
	}
}

func TestFileStoreKeyFile(t *testing.T) {
	ctx := context.Background()
	s := newTestFileStore(t)
	good, err := os.ReadFile(s.keyFile)
	if err != nil {
		t.Fatal(err)
	}
	refused := func(what, code, want string) {
		t.Helper()
		err := s.Put(ctx, "github", meta(1), []byte(testPassword))
		if !acrederr.IsCode(err, code) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %s naming %q", what, err, code, want)
		}
		if err != nil && strings.Contains(err.Error(), strings.TrimSpace(string(good))[:8]) {
			t.Errorf("%s: error repeats the key: %v", what, err)
		}
		if _, err := os.Stat(s.dir); !os.IsNotExist(err) {
			t.Errorf("%s: something was saved", what)
		}
	}
	for _, mode := range []os.FileMode{0o640, 0o604, 0o444, 0o620} {
		if err := os.Chmod(s.keyFile, mode); err != nil {
			t.Fatal(err)
		}
		refused(mode.String(), acrederr.StoreDenied, "chmod 600")
	}
	if err := os.Chmod(s.keyFile, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"short":        "c2hvcnQ=\n",
		"huge":         strings.Repeat("A", 1<<20),
		"two newlines": string(good) + "\n",
		"inner break":  string(good[:20]) + "\n" + string(good[21:]),
		"spaced":       " " + string(good),
		"raw bytes":    strings.Repeat("k", keySize),
		"31 bytes":     base64.StdEncoding.EncodeToString(make([]byte, 31)),
		"33 bytes":     base64.StdEncoding.EncodeToString(make([]byte, 33)),
	} {
		if err := os.WriteFile(s.keyFile, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		refused(name, acrederr.StoreUnavailable, "32 bytes in base64")
	}
	if err := os.Remove(s.keyFile); err != nil {
		t.Fatal(err)
	}
	refused("missing", acrederr.StoreUnavailable, "openssl rand")
	if err := syscall.Mkfifo(s.keyFile, 0o600); err != nil {
		t.Fatal(err)
	}
	refused("fifo", acrederr.StoreUnavailable, "not a regular file")

	// A mounted secret is reached through a link, and may lack the newline.
	real := s.keyFile + "-real"
	if err := os.WriteFile(real, bytes.TrimSpace(good), 0o400); err != nil {
		t.Fatal(err)
	}
	s.keyFile += "-link"
	if err := os.Symlink(real, s.keyFile); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, "github", meta(1), []byte(testPassword)); err != nil {
		t.Fatal(err)
	}
}

func TestFileStoreDirectory(t *testing.T) {
	ctx := context.Background()
	s := newTestFileStore(t)
	if err := s.Put(ctx, "github", meta(1), []byte(testPassword)); err != nil {
		t.Fatal(err)
	}
	real := s.dir
	refused := func(what, want string) {
		t.Helper()
		_, listErr := s.List(ctx)
		_, _, getErr := s.Get(ctx, "github")
		for _, err := range []error{listErr, getErr, s.Put(ctx, "github", meta(2), nil), s.Delete(ctx, "github")} {
			if !acrederr.IsCode(err, acrederr.StoreDenied) || !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %v, want store_denied naming %q", what, err, want)
			}
		}
	}
	if err := os.Chmod(real, 0o750); err != nil {
		t.Fatal(err)
	}
	refused("open to the group", "chmod 700")
	if err := os.Chmod(real, 0o700); err != nil {
		t.Fatal(err)
	}
	s.dir = real + "-link"
	if err := os.Symlink(real, s.dir); err != nil {
		t.Fatal(err)
	}
	refused("link", "symbolic link")
}

// What an interrupted save leaves is not an account, keeps the old one whole,
// and is removed once it is too old to belong to a running save.
func TestFileStoreInterruptedSave(t *testing.T) {
	ctx := context.Background()
	s := newTestFileStore(t)
	if err := s.Put(ctx, "github", meta(1), []byte("one")); err != nil {
		t.Fatal(err)
	}
	half := filepath.Join(s.dir, tempPrefix+"interrupted")
	fresh := filepath.Join(s.dir, tempPrefix+"running")
	for _, path := range []string{half, fresh} {
		if err := os.WriteFile(path, []byte(entryMagic+"\x00"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stale := time.Now().Add(-2 * staleTemp)
	if err := os.Chtimes(half, stale, stale); err != nil {
		t.Fatal(err)
	}
	records, err := s.List(ctx)
	if err != nil || len(records) != 1 {
		t.Fatalf("List = %v, %v", records, err)
	}
	if _, secret, err := s.Get(ctx, "github"); err != nil || string(secret) != "one" {
		t.Fatalf("Get = %q, %v", secret, err)
	}
	if err := s.Put(ctx, "github", meta(2), []byte("two")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(half); !os.IsNotExist(err) {
		t.Errorf("stale temporary file is left: %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("a running save's file was removed: %v", err)
	}
}

// An origin changed on disk between the check and the read is never filled.
func TestRevealRefusesChangedOrigins(t *testing.T) {
	ctx := context.Background()
	s := newTestFileStore(t)
	service := &Service{Store: s}
	if err := service.Save(ctx, testAccount(t), false); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.dir, entryName("github"))
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, bytes.Replace(original, []byte("github.com"), []byte("evilub.com"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	checked, err := service.Lookup(ctx, "github")
	if err != nil || !strings.Contains(checked.Origins[0], "evilub") {
		t.Fatalf("Lookup = %+v, %v", checked, err)
	}
	if err := os.WriteFile(file, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Reveal(ctx, checked); err == nil {
		t.Fatal("revealed an account under origins it does not have")
	}
}

// A save or removal whose directory cannot be synced has taken all the same.
func TestFileStoreChangeThatCannotBeSynced(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root syncs a directory that its permissions close")
	}
	ctx := context.Background()
	s := newTestFileStore(t)
	if err := s.Put(ctx, "github", meta(1), []byte("v1")); err != nil {
		t.Fatal(err)
	}
	// Files can be made and renamed in it, and it cannot be opened to sync.
	if err := os.Chmod(s.dir, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(s.dir, 0o700) })
	if err := s.Put(ctx, "github", meta(2), []byte("v2")); !errors.Is(err, ErrSaved) ||
		!acrederr.IsCode(err, acrederr.StoreDenied) || !strings.Contains(err.Error(), "the account is saved") {
		t.Fatalf("Put = %v", err)
	}
	if _, secret, err := s.Get(ctx, "github"); err != nil || string(secret) != "v2" {
		t.Fatalf("Get = %s, %v", secret, err)
	}
	if err := s.Delete(ctx, "github"); err == nil || !strings.Contains(err.Error(), "the account is removed") ||
		!acrederr.IsCode(err, acrederr.StoreDenied) {
		t.Fatalf("Delete = %v", err)
	}
	if _, err := s.Metadata(ctx, "github"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Metadata after Delete = %v", err)
	}
}

// A directory that cannot be searched would else have every file in it reported
// as an account that cannot be read.
func TestFileStoreDirectoryNotSearchable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root searches any directory")
	}
	ctx := context.Background()
	s := newTestFileStore(t)
	if err := s.Put(ctx, "github", meta(1), []byte(testPassword)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(s.dir, 0o700) })
	for _, mode := range []os.FileMode{0o600, 0o400} {
		if err := os.Chmod(s.dir, mode); err != nil {
			t.Fatal(err)
		}
		_, listErr := s.List(ctx)
		_, _, getErr := s.Get(ctx, "github")
		for _, err := range []error{listErr, getErr, s.Put(ctx, "github", meta(2), nil), s.Delete(ctx, "github")} {
			if !acrederr.IsCode(err, acrederr.StoreDenied) || !strings.Contains(err.Error(), "the store directory "+s.dir+" cannot be searched by its owner; run chmod 700") {
				t.Errorf("mode %o: %v", mode, err)
			}
		}
	}
}
