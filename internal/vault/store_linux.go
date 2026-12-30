//go:build linux

package vault

import "github.com/brettinternet/acred/internal/acrederr"

// newPlatformStore will open the Secret Service (ACRED-5).
func newPlatformStore() (Store, error) {
	return nil, &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "the Linux Secret Service store is not implemented yet"}
}
