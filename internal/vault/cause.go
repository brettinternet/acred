package vault

import "errors"

// Causes of a store failure, wrapped by the *acrederr.Error a platform store
// returns, so that a caller can say what to do about each.
var (
	ErrUnsigned     = errors.New("vault: the build has no keychain entitlement")
	ErrNoKeychain   = errors.New("vault: no keychain is available")
	ErrLocked       = errors.New("vault: the keychain is locked")
	ErrAccessDenied = errors.New("vault: the keychain denied access")

	ErrNoBus        = errors.New("vault: no D-Bus session bus")
	ErrNoProvider   = errors.New("vault: no Secret Service provider")
	ErrNoCollection = errors.New("vault: no default Secret Service collection")
	ErrNotUnlocked  = errors.New("vault: the keyring was not unlocked")
	ErrNoAnswer     = errors.New("vault: the Secret Service did not answer")
)

// StoreInfo names the store Open opens and says what it guarantees.
type StoreInfo struct {
	Name string
	// SameUserAccess is whether other processes of the same user can read an item.
	SameUserAccess string
	// AtomicReplace is whether a replacement happens in one step.
	AtomicReplace bool
}
