package vault

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
)

// fakeSec is an in-memory secOps that checks the invariants of every call.
type fakeSec struct {
	t     *testing.T
	items map[string]secItem
	ops   []string
}

func (f *fakeSec) check(q secDict) string {
	f.t.Helper()
	alias, _ := q["kSecAttrAccount"].(string)
	base := query(alias)
	want := secDict{
		"kSecClass":                     secConst("kSecClassGenericPassword"),
		"kSecUseDataProtectionKeychain": true,
		"kSecAttrAccessible":            secConst("kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly"),
		"kSecAttrService":               "cloud.brett.acred",
	}
	for key, value := range want {
		if q[key] != value || base[key] != value {
			f.t.Errorf("query %s = %v, want %v", key, q[key], value)
		}
	}
	if _, ok := q["kSecAttrAccessGroup"]; ok {
		f.t.Error("query names an access group")
	}
	return alias
}

func (f *fakeSec) add(attrs secDict) int32 {
	f.ops = append(f.ops, "add")
	alias := f.check(attrs)
	if _, ok := f.items[alias]; ok {
		return errSecDuplicateItem
	}
	f.items[alias] = secItem{account: alias, generic: attrs["kSecAttrGeneric"].([]byte), data: attrs["kSecValueData"].([]byte)}
	return errSecSuccess
}

func (f *fakeSec) update(q, changes secDict) int32 {
	f.ops = append(f.ops, "update")
	alias := f.check(q)
	if _, ok := q["kSecAttrGeneric"]; ok {
		f.t.Error("lookup query holds kSecAttrGeneric")
	}
	if got := slices.Sorted(maps.Keys(changes)); !slices.Equal(got, []secConst{"kSecAttrGeneric", "kSecValueData"}) {
		f.t.Errorf("update changes %v", got)
	}
	if _, ok := f.items[alias]; !ok {
		return errSecItemNotFound
	}
	f.items[alias] = secItem{account: alias, generic: changes["kSecAttrGeneric"].([]byte), data: changes["kSecValueData"].([]byte)}
	return errSecSuccess
}

func (f *fakeSec) copyMatching(q secDict) ([]secItem, int32) {
	f.ops = append(f.ops, "copy")
	alias := f.check(q)
	if _, ok := q["kSecAttrGeneric"]; ok {
		f.t.Error("lookup query holds kSecAttrGeneric")
	}
	if q["kSecReturnAttributes"] != true {
		f.t.Error("query does not return attributes")
	}
	var out []secItem
	for _, name := range slices.Sorted(maps.Keys(f.items)) {
		if alias != "" && name != alias {
			continue
		}
		it := f.items[name]
		if q["kSecReturnData"] != true {
			it.data = nil
		} else if alias == "" || q["kSecMatchLimit"] != nil {
			f.t.Error("secret requested for more than one item")
		}
		out = append(out, it)
	}
	if len(out) == 0 {
		return nil, errSecItemNotFound
	}
	if alias == "" && q["kSecMatchLimit"] != secConst("kSecMatchLimitAll") {
		out = out[:1]
	}
	return out, errSecSuccess
}

func (f *fakeSec) delete(q secDict) int32 {
	f.ops = append(f.ops, "delete")
	alias := f.check(q)
	if alias == "" {
		f.t.Error("delete without an account would remove every item")
	}
	if _, ok := f.items[alias]; !ok {
		return errSecItemNotFound
	}
	delete(f.items, alias)
	return errSecSuccess
}

func TestKeychainStore(t *testing.T) {
	ctx := context.Background()
	sec := &fakeSec{t: t, items: map[string]secItem{}}
	store, err := openKeychain(sec)
	if err != nil {
		t.Fatal(err)
	}

	if records, err := store.List(ctx); err != nil || len(records) != 0 {
		t.Fatalf("List of an empty keychain = %v, %v", records, err)
	}
	for _, alias := range []string{"a", "b"} {
		if err := store.Put(ctx, alias, []byte("meta-"+alias), []byte("secret-"+alias)); err != nil {
			t.Fatal(err)
		}
	}
	sec.ops = nil
	if err := store.Put(ctx, "a", []byte("meta-new"), []byte("secret-new")); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sec.ops, []string{"add", "update"}) {
		t.Errorf("replace ran %v", sec.ops)
	}

	meta, secret, err := store.Get(ctx, "a")
	if err != nil || string(meta) != "meta-new" || string(secret) != "secret-new" {
		t.Fatalf("Get = %q, %q, %v", meta, secret, err)
	}
	// fakeSec returns the secret only if asked, so these check what was asked for.
	if it, err := store.(*keychainStore).one(ctx, "a", false); err != nil || it.data != nil || string(it.generic) != "meta-new" {
		t.Fatalf("metadata read = %+v, %v", it, err)
	}
	if meta, err := store.Metadata(ctx, "a"); err != nil || string(meta) != "meta-new" {
		t.Fatalf("Metadata = %q, %v", meta, err)
	}
	records, err := store.List(ctx)
	if err != nil || len(records) != 2 || records[0].Alias != "a" || records[1].Alias != "b" || string(records[1].Metadata) != "meta-b" {
		t.Fatalf("List = %v, %v", records, err)
	}

	if err := store.Delete(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	_, metaErr := store.Metadata(ctx, "a")
	_, _, getErr := store.Get(ctx, "a")
	for _, err := range []error{metaErr, getErr, store.Delete(ctx, "a"), store.Delete(ctx, "")} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	}
	if _, err := (&Service{Store: store}).Lookup(ctx, "a"); !acrederr.IsCode(err, acrederr.UnknownAccount) {
		t.Errorf("Lookup = %v, want unknown_account", err)
	}
	if _, ok := sec.items["b"]; !ok {
		t.Error("Delete removed another item")
	}
}

// statusSec fails every call with one status.
type statusSec int32

func (s statusSec) add(secDict) int32                       { return int32(s) }
func (s statusSec) update(_, _ secDict) int32               { return int32(s) }
func (s statusSec) copyMatching(secDict) ([]secItem, int32) { return nil, int32(s) }
func (s statusSec) delete(secDict) int32                    { return int32(s) }

func TestKeychainErrorCodes(t *testing.T) {
	ctx := context.Background()
	for status, want := range map[int32]struct {
		code  string
		cause error
	}{
		errSecMissingEntitlement:    {acrederr.StoreUnavailable, ErrUnsigned},
		errSecNotAvailable:          {acrederr.StoreUnavailable, ErrNoKeychain},
		errSecInteractionNotAllowed: {acrederr.StoreUnavailable, ErrLocked},
		errSecAuthFailed:            {acrederr.StoreDenied, ErrAccessDenied},
		errSecUserCanceled:          {acrederr.StoreDenied, ErrAccessDenied},
		-50:                         {acrederr.StoreUnavailable, nil}, // errSecParam: any other failure
	} {
		store := &keychainStore{sec: statusSec(status)}
		_, openErr := openKeychain(statusSec(status))
		_, listErr := store.List(ctx)
		_, metaErr := store.Metadata(ctx, "a")
		_, _, getErr := store.Get(ctx, "a")
		for name, err := range map[string]error{
			"open": openErr, "List": listErr, "Metadata": metaErr, "Get": getErr,
			"Put": store.Put(ctx, "a", nil, nil), "Delete": store.Delete(ctx, "a"),
		} {
			if !acrederr.IsCode(err, want.code) || want.cause != nil && !errors.Is(err, want.cause) {
				t.Errorf("%s with OSStatus %d = %v, want %s from %v", name, status, err, want.code, want.cause)
			}
		}
	}
}

// go test binaries are unsigned, so the real keychain must refuse them. Opening
// only deletes an account no item can have, so this cannot change the keychain.
func TestUnsignedBuildHasNoStore(t *testing.T) {
	store, err := Open(Options{})
	if store != nil || !acrederr.IsCode(err, acrederr.StoreUnavailable) {
		t.Fatalf("Open = %v, %v, want store_unavailable", store, err)
	}
}

// The conversions to and from CoreFoundation need no keychain, and otherwise run
// only in the signed bundle.
func TestCoreFoundationRoundTrip(t *testing.T) {
	sec, err := loadSecurity()
	if err != nil {
		t.Fatal(err)
	}
	// A dropped leading U+FEFF would make one alias replace or delete another.
	for _, alias := range []string{"héllo", "\ufeffwork", "😀"} {
		dict := sec.dictionary(secDict{
			"kSecAttrAccount": alias,
			"kSecAttrGeneric": []byte("meta"),
			"kSecValueData":   []byte{},
		})
		if dict == 0 {
			t.Fatal("no dictionary")
		}
		if it := sec.item(dict); it.account != alias || string(it.generic) != "meta" || len(it.data) != 0 {
			t.Errorf("item = %+v, want account %q", it, alias)
		}
		sec.release(dict)
	}
}
