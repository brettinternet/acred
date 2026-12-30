package vault

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

// ErrNotFound is returned by a Store when no item has the alias.
var ErrNotFound = errors.New("vault: no such item")

// Record is an item's alias and metadata.
type Record struct {
	Alias    string
	Metadata []byte
}

// Store keeps one item per alias. Lookup is always by exact alias.
// Platform stores report failures as store_unavailable or store_denied *acrederr.Error.
type Store interface {
	List(ctx context.Context) ([]Record, error)                                 // metadata only
	Metadata(ctx context.Context, alias string) ([]byte, error)                 // metadata only
	Get(ctx context.Context, alias string) (metadata, secret []byte, err error) // one read of one item
	Put(ctx context.Context, alias string, metadata, secret []byte) error       // creates or replaces the whole item
	Delete(ctx context.Context, alias string) error
	// Lock waits to be the only saver among all who share the store, so that a
	// read stays true until the write it decides. It does not block other calls.
	Lock(ctx context.Context) (unlock func(), err error)
}

// lockWait is how long a save waits for another process's save to finish.
const lockWait = 10 * time.Second

// Open opens the operating system's secret store.
func Open() (Store, error) { return newPlatformStore() }

// MemoryStore is a Store in memory for tests. It is safe for concurrent use.
// The zero value is ready to use.
type MemoryStore struct {
	saves sync.Mutex // held from Lock to unlock
	mu    sync.Mutex
	items map[string]memoryItem
}

type memoryItem struct{ metadata, secret []byte }

// Lock waits for the other savers of this MemoryStore.
func (m *MemoryStore) Lock(ctx context.Context) (func(), error) {
	m.saves.Lock()
	if err := ctx.Err(); err != nil {
		m.saves.Unlock()
		return nil, err
	}
	return m.saves.Unlock, nil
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
