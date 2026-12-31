//go:build !darwin && !linux

package vault

import "github.com/brettinternet/acred/internal/acrederr"

// The file store's privacy checks and lock are written for Unix.
const hasFileStore = false

func fileStoreInfo() StoreInfo { return StoreInfo{Name: StoreFile} }

func newFileStore(string, string) (Store, error) {
	return nil, &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "acred has no file store for this operating system"}
}
