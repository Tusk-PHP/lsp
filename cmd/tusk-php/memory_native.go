//go:build !wasip1

package main

import (
	"os"
	"runtime"
	"runtime/debug"
)

// defaultGCPercent is the garbage collector's target for the native build: the
// heap may grow this far past what is live before the next collection. Go's own
// 100 lets indexing, which allocates several times what it keeps, double the
// heap between collections. 50 lowers peak RSS by a fifth to a quarter on the
// reference apps for about 15% more GC CPU, with no change in request latency.
// A memory limit is not set by default: one below a project's live index makes
// indexing slower without lowering memory.
const defaultGCPercent = 50

// minProcsForGCDefault is the fewest CPUs the default applies on. The extra GC
// work runs on otherwise idle cores; with two or fewer it competes with
// indexing and makes startup about 15% slower, so Go's own default stays.
const minProcsForGCDefault = 3

func init() {
	applyGCDefault(os.Getenv, runtime.GOMAXPROCS(0))
}

// applyGCDefault sets defaultGCPercent unless the user tunes the collector
// through GOGC or GOMEMLIMIT or the process has fewer than
// minProcsForGCDefault CPUs, and reports whether it did. procs is GOMAXPROCS,
// which follows a container's CPU limit and the user's own GOMAXPROCS.
func applyGCDefault(getenv func(string) string, procs int) bool {
	if getenv("GOGC") != "" || getenv("GOMEMLIMIT") != "" || procs < minProcsForGCDefault {
		return false
	}
	debug.SetGCPercent(defaultGCPercent)
	return true
}
