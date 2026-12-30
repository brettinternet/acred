//go:build !darwin && !linux

package vault

import "github.com/brettinternet/acred/internal/acrederr"

func newPlatformStore() (Store, error) {
	return nil, &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "acred has no secret store for this operating system"}
}
