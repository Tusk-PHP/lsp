//go:build wasip1

package lsp

// releaseMemory does nothing in the WebAssembly build: its linear memory never
// shrinks, so a forced collection would only pause the single thread.
func releaseMemory() {}
