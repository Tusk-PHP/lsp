//go:build !wasip1

package main

import (
	"os"
	"runtime/debug"
)

// defaultGCPercent is the garbage collector's target for the native build: the
// heap may grow this far past what is live before the next collection. Go's own
// 100 lets indexing, which allocates several times what it keeps, double the
// heap between collections. 50 lowers peak RSS by a fifth to a quarter on the
// reference apps for about 15% more GC CPU, with no change in time to ready or
// request latency. A memory limit is not set by default: one below a project's
// live index makes indexing slower without lowering memory.
const defaultGCPercent = 50

func init() {
	applyGCDefault(os.Getenv)
}

// applyGCDefault sets defaultGCPercent unless the user tunes the collector
// through GOGC or GOMEMLIMIT, and reports whether it did.
func applyGCDefault(getenv func(string) string) bool {
	if getenv("GOGC") != "" || getenv("GOMEMLIMIT") != "" {
		return false
	}
	debug.SetGCPercent(defaultGCPercent)
	return true
}
