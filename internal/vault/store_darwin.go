//go:build darwin

package vault

import "github.com/brettinternet/acred/internal/acrederr"

// newPlatformStore will open the Data Protection keychain (ACRED-4).
func newPlatformStore() (Store, error) {
	return nil, &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "the macOS keychain store is not implemented yet"}
}
