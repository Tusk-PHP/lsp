//go:build !(darwin || freebsd || netbsd || openbsd || linux)

package indexing

import (
	"crypto/sha256"
	"os"
	"path/filepath"
)

// changeTime is 0: this system's change times aren't read.
func changeTime(os.FileInfo) int64 { return 0 }

// composerStateKey keys the vendor cache by Composer's state: without change
// times a file Composer extracted again can keep its stamp, so the cache
// starts over when the installed packages change.
func composerStateKey(root string) []string {
	var key []string
	for _, name := range VendorStateFiles {
		state, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		sum := sha256.Sum256(state)
		key = append(key, string(sum[:]))
	}
	return key
}
