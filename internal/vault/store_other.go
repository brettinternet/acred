//go:build !darwin && !linux

package vault

import "github.com/brettinternet/acred/internal/acrederr"

// PlatformStore describes the store Open opens.
func PlatformStore() StoreInfo { return StoreInfo{Name: "none"} }

func newPlatformStore() (Store, error) {
	return nil, &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "acred has no secret store for this operating system"}
}
