package vault

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
)

// ErrNotFound is returned by a Store when no item has the alias.
var ErrNotFound = errors.New("vault: no such item")

// Record is an item's alias and metadata.
type Record struct {
	Alias    string
	Metadata []byte
}

// Store keeps one item per alias. Lookup is always by exact alias.
// The stores other than MemoryStore report failures as store_unavailable or store_denied *acrederr.Error.
type Store interface {
	List(ctx context.Context) ([]Record, error)                                 // metadata only
	Metadata(ctx context.Context, alias string) ([]byte, error)                 // metadata only
	Get(ctx context.Context, alias string) (metadata, secret []byte, err error) // one read of one item
	Put(ctx context.Context, alias string, metadata, secret []byte) error       // creates or replaces the whole item
	Delete(ctx context.Context, alias string) error
	// Lock waits to be the only saver among all who share the store, so that a
	// read stays true until the write it decides. It does not block other calls.
	Lock(ctx context.Context) (unlock func(), err error)
	// LockRegistration waits to be the only one registering a passkey, from the
	// save of its key until it is confirmed or taken back, so that none replaces
	// a key still waiting to be. Saves go on meanwhile.
	LockRegistration(ctx context.Context) (unlock func(), err error)
}

// lockWait is how long a save waits for another process's save to finish.
const lockWait = 10 * time.Second

// The names a store is selected by.
const (
	StoreKeychain      = "keychain"
	StoreSecretService = "secret-service"
	StoreFile          = "file"
)

// StoreNames lists every store, on whichever system it is available.
func StoreNames() []string { return []string{StoreKeychain, StoreSecretService, StoreFile} }

// Options selects a store.
type Options struct {
	Name string // empty for the operating system's store
	// Path is the file store's directory and KeyFile the file holding its key.
	// A relative one resolves against the working directory.
	Path, KeyFile string
	// CacheDir holds the locks; empty for the user cache directory.
	CacheDir string
}

// Info describes the store that Open opens for o.
func (o Options) Info() StoreInfo {
	if o.Name == StoreFile {
		return fileStoreInfo()
	}
	return PlatformStore()
}

// Available reports whether this system has the named store.
func Available(name string) bool {
	return name == PlatformStore().Name || name == StoreFile && hasFileStore
}

// Open opens the selected store.
func Open(o Options) (Store, error) {
	store, err := open(o)
	if locked, ok := store.(interface{ useCacheDir(string) }); ok {
		locked.useCacheDir(o.CacheDir)
	}
	return store, err
}

func open(o Options) (Store, error) {
	switch o.Name {
	case "", PlatformStore().Name:
		return newPlatformStore()
	case StoreFile:
		return newFileStore(o.Path, o.KeyFile)
	}
	return nil, &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "this system has no " + o.Name + " store"}
}

// MemoryStore is a Store in memory for tests. It is safe for concurrent use.
// The zero value is ready to use.
type MemoryStore struct {
	saves         sync.Mutex // held from Lock to unlock
	registrations sync.Mutex // held from LockRegistration to unlock
	mu            sync.Mutex
	items         map[string]memoryItem
}

type memoryItem struct{ metadata, secret []byte }

// Lock waits for the other savers of this MemoryStore.
func (m *MemoryStore) Lock(ctx context.Context) (func(), error) {
	return lockMutex(ctx, &m.saves)
}

// LockRegistration waits for the other registrations in this MemoryStore.
func (m *MemoryStore) LockRegistration(ctx context.Context) (func(), error) {
	return lockMutex(ctx, &m.registrations)
}

func lockMutex(ctx context.Context, mu *sync.Mutex) (func(), error) {
	mu.Lock()
	if err := ctx.Err(); err != nil {
		mu.Unlock()
		return nil, err
	}
	return mu.Unlock, nil
}

// List returns every item's metadata, sorted by alias.
func (m *MemoryStore) List(ctx context.Context) ([]Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	records := make([]Record, 0, len(m.items))
	for alias, it := range m.items {
		records = append(records, Record{Alias: alias, Metadata: slices.Clone(it.metadata)})
	}
	slices.SortFunc(records, func(a, b Record) int { return strings.Compare(a.Alias, b.Alias) })
	return records, nil
}

// Metadata returns one item's metadata.
func (m *MemoryStore) Metadata(ctx context.Context, alias string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[alias]
	if !ok {
		return nil, ErrNotFound
	}
	return slices.Clone(it.metadata), nil
}

// Get returns one item's metadata and secret from a single read.
func (m *MemoryStore) Get(ctx context.Context, alias string) ([]byte, []byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[alias]
	if !ok {
		return nil, nil, ErrNotFound
	}
	return slices.Clone(it.metadata), slices.Clone(it.secret), nil
}

// Put creates or replaces a whole item.
func (m *MemoryStore) Put(ctx context.Context, alias string, metadata, secret []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.items == nil {
		m.items = make(map[string]memoryItem)
	}
	m.items[alias] = memoryItem{metadata: slices.Clone(metadata), secret: slices.Clone(secret)}
	return nil
}

// Delete removes an item.
func (m *MemoryStore) Delete(ctx context.Context, alias string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[alias]; !ok {
		return ErrNotFound
	}
	delete(m.items, alias)
	return nil
}
