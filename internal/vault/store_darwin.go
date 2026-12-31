//go:build darwin

package vault

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/brettinternet/acred/internal/acrederr"
)

// keychainService is the kSecAttrService of every acred item.
const keychainService = "cloud.brett.acred"

// probeAlias is an account ValidateAlias rejects, so no acred item has it.
const probeAlias = "/probe"

// OSStatus values from <Security/SecBase.h>.
const (
	errSecSuccess               int32 = 0
	errSecAllocate              int32 = -108
	errSecUserCanceled          int32 = -128
	errSecNotAvailable          int32 = -25291
	errSecAuthFailed            int32 = -25293
	errSecDuplicateItem         int32 = -25299
	errSecItemNotFound          int32 = -25300
	errSecInteractionNotAllowed int32 = -25308
	errSecMissingEntitlement    int32 = -34018
)

// secConst names a constant exported by Security or CoreFoundation.
type secConst string

// secDict is a CFDictionary before conversion. Values are secConst, string, []byte, or bool.
type secDict map[secConst]any

// secItem is one matched item. A field is empty unless the query returned it.
type secItem struct {
	account       string
	generic, data []byte
}

// secOps is the SecItem API, so tests run without a keychain.
type secOps interface {
	add(attrs secDict) int32
	update(query, changes secDict) int32
	copyMatching(query secDict) ([]secItem, int32)
	delete(query secDict) int32
}

// keychainStore keeps items in the Data Protection keychain.
type keychainStore struct{ sec secOps }

// PlatformStore describes the store Open opens.
func PlatformStore() StoreInfo {
	return StoreInfo{Name: StoreKeychain, SameUserAccess: "denied", AtomicReplace: true, MetadataAtRest: "encrypted"}
}

func newPlatformStore() (Store, error) {
	sec, err := loadSecurity()
	if err != nil {
		return nil, &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "cannot load the macOS Security framework", Err: err}
	}
	return openKeychain(sec)
}

// openKeychain fails unless the process may use the Data Protection keychain.
//
// Without the entitlement, macOS answers reads as if the keychain were empty, so
// an unsigned build would report unknown accounts. A delete does fail with
// errSecMissingEntitlement, and deleting an item that cannot exist changes nothing.
func openKeychain(sec secOps) (Store, error) {
	if status := sec.delete(query(probeAlias)); status != errSecSuccess && status != errSecItemNotFound {
		return nil, keychainError(status)
	}
	return &keychainStore{sec: sec}, nil
}

// query selects acred's items, or one item if alias is not empty.
//
// kSecUseDataProtectionKeychain is on every call: without it macOS would use the
// legacy login keychain, and there is deliberately no fallback to it.
//
// kSecAttrAccessGroup is deliberately omitted (TN3137). The keychain then adds
// items to the app's default access group, the first one in the signed bundle's
// keychain-access-groups entitlement, and searches only the groups it belongs to.
//
// kSecAttrGeneric is never part of a query: it is not part of an item's
// identity, and a mismatch would hide the item.
func query(alias string) secDict {
	q := secDict{
		"kSecClass":                     secConst("kSecClassGenericPassword"),
		"kSecUseDataProtectionKeychain": true,
		"kSecAttrAccessible":            secConst("kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly"),
		"kSecAttrService":               keychainService,
	}
	if alias != "" {
		q["kSecAttrAccount"] = alias
	}
	return q
}

// List returns every item's metadata without reading any secret.
func (k *keychainStore) List(ctx context.Context) ([]Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	q := query("")
	q["kSecMatchLimit"] = secConst("kSecMatchLimitAll")
	q["kSecReturnAttributes"] = true
	items, status := k.sec.copyMatching(q)
	if status == errSecItemNotFound {
		return []Record{}, nil
	}
	if status != errSecSuccess {
		return nil, keychainError(status)
	}
	records := make([]Record, len(items))
	for i, it := range items {
		records[i] = Record{Alias: it.account, Metadata: it.generic}
	}
	return records, nil
}

// Metadata returns one item's metadata without reading its secret.
func (k *keychainStore) Metadata(ctx context.Context, alias string) ([]byte, error) {
	it, err := k.one(ctx, alias, false)
	return it.generic, err
}

// Get returns one item's metadata and secret from a single read.
func (k *keychainStore) Get(ctx context.Context, alias string) ([]byte, []byte, error) {
	it, err := k.one(ctx, alias, true)
	return it.generic, it.data, err
}

func (k *keychainStore) one(ctx context.Context, alias string, withSecret bool) (secItem, error) {
	if err := ctx.Err(); err != nil {
		return secItem{}, err
	}
	// An empty alias would drop kSecAttrAccount and match any item.
	if alias == "" {
		return secItem{}, ErrNotFound
	}
	q := query(alias)
	q["kSecReturnAttributes"] = true
	if withSecret {
		q["kSecReturnData"] = true
	}
	items, status := k.sec.copyMatching(q)
	if status != errSecSuccess {
		return secItem{}, keychainError(status)
	}
	if len(items) != 1 {
		return secItem{}, ErrNotFound
	}
	return items[0], nil
}

// Lock orders the saves of this user's acred processes.
func (k *keychainStore) Lock(ctx context.Context) (func(), error) { return lockFile(ctx, lockWait) }

// Put adds the item, or replaces its metadata and secret in one update.
func (k *keychainStore) Put(ctx context.Context, alias string, metadata, secret []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if alias == "" {
		return errors.New("keychain: empty alias")
	}
	attrs := query(alias)
	attrs["kSecAttrGeneric"] = metadata
	attrs["kSecValueData"] = secret
	status := k.sec.add(attrs)
	if status == errSecDuplicateItem {
		status = k.sec.update(query(alias), secDict{"kSecAttrGeneric": metadata, "kSecValueData": secret})
		// Deleted between the two calls: create it again.
		if status == errSecItemNotFound {
			status = k.sec.add(attrs)
		}
	}
	if status != errSecSuccess {
		return keychainError(status)
	}
	return nil
}

// Delete removes an item.
func (k *keychainStore) Delete(ctx context.Context, alias string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// An empty alias would drop kSecAttrAccount and delete every item.
	if alias == "" {
		return ErrNotFound
	}
	if status := k.sec.delete(query(alias)); status != errSecSuccess {
		return keychainError(status)
	}
	return nil
}

// keychainError maps a failed OSStatus. A missing item is ErrNotFound, which
// Service reports as unknown_account.
func keychainError(status int32) error {
	code, message := acrederr.StoreUnavailable, "the macOS keychain failed"
	var cause error
	switch status {
	case errSecItemNotFound:
		return ErrNotFound
	case errSecMissingEntitlement:
		cause = ErrUnsigned
		message = "the macOS Data Protection keychain requires the signed acred.app bundle"
	case errSecNotAvailable:
		cause = ErrNoKeychain
		message = "no macOS keychain is available; sign in to a desktop session"
	case errSecInteractionNotAllowed:
		cause = ErrLocked
		message = "the macOS keychain is locked; unlock it from a desktop session"
	case errSecAuthFailed, errSecUserCanceled:
		cause = ErrAccessDenied
		code, message = acrederr.StoreDenied, "the macOS keychain denied access"
	}
	return &acrederr.Error{Code: code, Message: fmt.Sprintf("%s (OSStatus %d)", message, status), Err: cause}
}

const cfStringEncodingUTF8 uint32 = 0x08000100

// security is secOps on Security.framework, called without cgo.
type security struct {
	secItemAdd          func(attrs uintptr, result *uintptr) int32
	secItemUpdate       func(query, changes uintptr) int32
	secItemCopyMatching func(query uintptr, result *uintptr) int32
	secItemDelete       func(query uintptr) int32

	release          func(ref uintptr)
	typeID           func(ref uintptr) uint
	arrayTypeID      func() uint
	arrayCount       func(array uintptr) int
	arrayValue       func(array uintptr, i int) uintptr
	dictCreate       func(alloc uintptr, keys, values *uintptr, n int, keyCallbacks, valueCallbacks uintptr) uintptr
	dictValue        func(dict, key uintptr) uintptr
	dataCreate       func(alloc uintptr, b *byte, n int) uintptr
	dataLength       func(data uintptr) int
	dataBytes        func(data uintptr) *byte
	stringCreate     func(alloc uintptr, chars *uint16, n int) uintptr
	stringToExternal func(alloc, str uintptr, encoding uint32, lossByte uint8) uintptr

	keyCallbacks, valueCallbacks uintptr
	consts                       map[secConst]uintptr
}

var loadSecurity = sync.OnceValues(func() (*security, error) {
	open := func(name string) (uintptr, error) {
		return purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	}
	cf, err := open("CoreFoundation")
	if err != nil {
		return nil, err
	}
	sf, err := open("Security")
	if err != nil {
		return nil, err
	}
	s := &security{consts: map[secConst]uintptr{}}
	purego.RegisterLibFunc(&s.secItemAdd, sf, "SecItemAdd")
	purego.RegisterLibFunc(&s.secItemUpdate, sf, "SecItemUpdate")
	purego.RegisterLibFunc(&s.secItemCopyMatching, sf, "SecItemCopyMatching")
	purego.RegisterLibFunc(&s.secItemDelete, sf, "SecItemDelete")
	purego.RegisterLibFunc(&s.release, cf, "CFRelease")
	purego.RegisterLibFunc(&s.typeID, cf, "CFGetTypeID")
	purego.RegisterLibFunc(&s.arrayTypeID, cf, "CFArrayGetTypeID")
	purego.RegisterLibFunc(&s.arrayCount, cf, "CFArrayGetCount")
	purego.RegisterLibFunc(&s.arrayValue, cf, "CFArrayGetValueAtIndex")
	purego.RegisterLibFunc(&s.dictCreate, cf, "CFDictionaryCreate")
	purego.RegisterLibFunc(&s.dictValue, cf, "CFDictionaryGetValue")
	purego.RegisterLibFunc(&s.dataCreate, cf, "CFDataCreate")
	purego.RegisterLibFunc(&s.dataLength, cf, "CFDataGetLength")
	purego.RegisterLibFunc(&s.dataBytes, cf, "CFDataGetBytePtr")
	purego.RegisterLibFunc(&s.stringCreate, cf, "CFStringCreateWithCharacters")
	purego.RegisterLibFunc(&s.stringToExternal, cf, "CFStringCreateExternalRepresentation")

	if s.keyCallbacks, err = purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks"); err != nil {
		return nil, err
	}
	if s.valueCallbacks, err = purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks"); err != nil {
		return nil, err
	}
	for lib, names := range map[uintptr][]secConst{
		cf: {"kCFBooleanTrue", "kCFBooleanFalse"},
		sf: {
			"kSecClass", "kSecClassGenericPassword", "kSecUseDataProtectionKeychain",
			"kSecAttrAccessible", "kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly",
			"kSecAttrService", "kSecAttrAccount", "kSecAttrGeneric", "kSecValueData",
			"kSecMatchLimit", "kSecMatchLimitAll", "kSecReturnAttributes", "kSecReturnData",
		},
	} {
		for _, name := range names {
			addr, err := purego.Dlsym(lib, string(name))
			if err != nil {
				return nil, err
			}
			// The symbol is a variable holding the CFTypeRef. Reading through
			// &addr avoids a uintptr to unsafe.Pointer conversion.
			s.consts[name] = **(**uintptr)(unsafe.Pointer(&addr))
		}
	}
	return s, nil
})

// string converts v exactly, or returns 0. CFStringCreateWithBytes would drop a
// leading U+FEFF, so that two aliases named the same item.
func (s *security) string(v string) uintptr {
	if !utf8.ValidString(v) {
		return 0
	}
	chars := utf16.Encode([]rune(v))
	return s.stringCreate(0, unsafe.SliceData(chars), len(chars))
}

// dictionary converts d. The caller releases the result; 0 means it failed.
func (s *security) dictionary(d secDict) uintptr {
	keys := make([]uintptr, 0, len(d))
	values := make([]uintptr, 0, len(d))
	var owned []uintptr
	// The dictionary retains its values, so ours are released on return.
	defer func() {
		for _, ref := range owned {
			s.release(ref)
		}
	}()
	for key, value := range d {
		var ref uintptr
		switch v := value.(type) {
		case secConst:
			ref = s.consts[v]
		case bool:
			ref = s.consts["kCFBooleanFalse"]
			if v {
				ref = s.consts["kCFBooleanTrue"]
			}
		case string:
			if ref = s.string(v); ref != 0 {
				owned = append(owned, ref)
			}
		case []byte:
			if ref = s.dataCreate(0, unsafe.SliceData(v), len(v)); ref != 0 {
				owned = append(owned, ref)
			}
		}
		if ref == 0 || s.consts[key] == 0 {
			return 0
		}
		keys = append(keys, s.consts[key])
		values = append(values, ref)
	}
	return s.dictCreate(0, unsafe.SliceData(keys), unsafe.SliceData(values), len(keys), s.keyCallbacks, s.valueCallbacks)
}

func (s *security) add(attrs secDict) int32 {
	a := s.dictionary(attrs)
	if a == 0 {
		return errSecAllocate
	}
	defer s.release(a)
	return s.secItemAdd(a, nil)
}

func (s *security) update(query, changes secDict) int32 {
	q := s.dictionary(query)
	if q == 0 {
		return errSecAllocate
	}
	defer s.release(q)
	c := s.dictionary(changes)
	if c == 0 {
		return errSecAllocate
	}
	defer s.release(c)
	return s.secItemUpdate(q, c)
}

func (s *security) delete(query secDict) int32 {
	q := s.dictionary(query)
	if q == 0 {
		return errSecAllocate
	}
	defer s.release(q)
	return s.secItemDelete(q)
}

// copyMatching needs kSecReturnAttributes in query, so each result is a dictionary.
func (s *security) copyMatching(query secDict) ([]secItem, int32) {
	q := s.dictionary(query)
	if q == 0 {
		return nil, errSecAllocate
	}
	defer s.release(q)
	var result uintptr
	status := s.secItemCopyMatching(q, &result)
	if result != 0 {
		defer s.release(result)
	}
	if status != errSecSuccess || result == 0 {
		return nil, status
	}
	// kSecMatchLimitAll returns an array of dictionaries, otherwise one dictionary.
	if s.typeID(result) != s.arrayTypeID() {
		return []secItem{s.item(result)}, status
	}
	items := make([]secItem, s.arrayCount(result))
	for i := range items {
		items[i] = s.item(s.arrayValue(result, i))
	}
	return items, status
}

// item copies a result dictionary into Go memory. Its values are borrowed, not released.
func (s *security) item(dict uintptr) secItem {
	var it secItem
	if ref := s.dictValue(dict, s.consts["kSecAttrAccount"]); ref != 0 {
		if utf8 := s.stringToExternal(0, ref, cfStringEncodingUTF8, 0); utf8 != 0 {
			it.account = string(s.bytes(utf8))
			s.release(utf8)
		}
	}
	it.generic = s.bytes(s.dictValue(dict, s.consts["kSecAttrGeneric"]))
	it.data = s.bytes(s.dictValue(dict, s.consts["kSecValueData"]))
	return it
}

// bytes copies a CFData, which may be absent.
func (s *security) bytes(data uintptr) []byte {
	if data == 0 {
		return nil
	}
	return append([]byte{}, unsafe.Slice(s.dataBytes(data), s.dataLength(data))...)
}
