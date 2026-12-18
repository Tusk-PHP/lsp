//go:build !wasip1

package indexing

import (
	"os"
	"path/filepath"
)

// UserCacheDir is where the server keeps the vendor cache: tusk-php/vendor in
// the user's cache directory, or "" when there is none.
func UserCacheDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "tusk-php", "vendor")
}
