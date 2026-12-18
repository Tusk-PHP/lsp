//go:build pgoprofile

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/pprof"
	"time"
)

// A build with -tags pgoprofile records CPU profiles for default.pgo (see
// `make pgo`): when TUSK_PHP_CPUPROFILE_DIR is set, the process profiles
// itself into that directory, one file per two seconds, until it exits. The
// server leaves through os.Exit on the LSP exit notification, which skips
// deferred calls, so the profile is cut into chunks instead of being stopped
// once; only the last chunk, after the bench's final request, is lost.
func init() {
	dir := os.Getenv("TUSK_PHP_CPUPROFILE_DIR")
	if dir == "" {
		return
	}
	go func() {
		for chunk := 0; ; chunk++ {
			name := filepath.Join(dir, fmt.Sprintf("cpu-%d-%04d.pprof", os.Getpid(), chunk))
			f, err := os.Create(name)
			if err != nil {
				return
			}
			if err := pprof.StartCPUProfile(f); err != nil {
				f.Close()
				return
			}
			time.Sleep(2 * time.Second)
			pprof.StopCPUProfile()
			f.Close()
		}
	}()
}
