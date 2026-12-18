//go:build darwin || freebsd || netbsd || openbsd

package indexing

import (
	"os"
	"syscall"
)

// changeTime returns the inode change time, in nanoseconds, of info, which
// os.Stat returned: a file written again gets a new one, even when its
// modification time is set back.
func changeTime(info os.FileInfo) int64 {
	return info.Sys().(*syscall.Stat_t).Ctimespec.Nano()
}

// composerStateKey is nothing here: change times tell a file Composer
// extracted again from the old one, so the cache outlives a Composer change.
func composerStateKey(string) []string { return nil }
