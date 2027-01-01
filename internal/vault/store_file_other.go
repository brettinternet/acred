//go:build !darwin && !linux

package vault

import (
	"context"
	"errors"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
)

// LockFile locks nothing here.
func LockFile(context.Context, string, time.Duration) (func(), error) {
	return nil, errors.New("acred locks no file on this operating system")
}

// The file store's privacy checks and lock are written for Unix.
const hasFileStore = false

// IsKey reports that value is a key; nothing here reads one.
func IsKey(string) bool { return false }

func fileStoreInfo() StoreInfo { return StoreInfo{Name: StoreFile} }

func newFileStore(string, string) (Store, error) {
	return nil, &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "acred has no file store for this operating system"}
}
