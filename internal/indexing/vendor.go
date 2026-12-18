package indexing

import "sync/atomic"

// VendorFiles is the set of file URIs the last pass over the project's
// Composer dependencies indexed. It is replaced whole after each pass and
// read without a lock.
type VendorFiles struct {
	files atomic.Pointer[map[string]struct{}]
}

// Replace makes files the set and returns the set it replaces, nil before
// the first pass. files must not change afterwards.
func (v *VendorFiles) Replace(files map[string]struct{}) map[string]struct{} {
	previous := v.files.Swap(&files)
	if previous == nil {
		return nil
	}
	return *previous
}

// Has reports whether uri is in the set.
func (v *VendorFiles) Has(uri string) bool {
	files := v.files.Load()
	if files == nil {
		return false
	}
	_, vendor := (*files)[uri]
	return vendor
}
