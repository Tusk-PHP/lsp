//go:build !wasip1

package lsp

import "runtime/debug"

// releaseMemory returns the heap indexing freed to the operating system.
// Indexing allocates several times what the index keeps, and Go hands the
// difference back only gradually, so without this the process stays hundreds
// of megabytes above its live heap long after startup on a large project.
func releaseMemory() {
	debug.FreeOSMemory()
}
