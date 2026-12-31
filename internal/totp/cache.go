package totp

import (
	"os"
	"path/filepath"
)

// CacheDir is the user cache directory, which holds the queue and the save
// lock: XDG_CACHE_HOME when it is an absolute path, on macOS too, as with
// acred's other XDG directories, and else the system's.
func CacheDir() (string, error) {
	if dir := os.Getenv("XDG_CACHE_HOME"); filepath.IsAbs(dir) {
		return dir, nil
	}
	return os.UserCacheDir()
}
