//go:build wasip1

package indexing

// UserCacheDir is "" on WebAssembly, which has no disk that outlives a run:
// the vendor cache is skipped.
func UserCacheDir() string { return "" }
