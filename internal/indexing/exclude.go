package indexing

import (
	"path"
	"path/filepath"
	"strings"
)

// Exclude holds the excludePaths setting: an entry with a slash, or one
// starting with / or ./, names a directory from the root; any other entry
// names a directory wherever it is.
type Exclude struct {
	names map[string]struct{}
	paths map[string]struct{}
}

// NewExclude reads the excludePaths entries.
func NewExclude(entries []string) Exclude {
	rules := Exclude{names: map[string]struct{}{}, paths: map[string]struct{}{}}
	for _, entry := range entries {
		slashed := filepath.ToSlash(entry)
		anchored := strings.HasPrefix(slashed, "/") || strings.HasPrefix(slashed, "./")
		cleaned := strings.TrimPrefix(path.Clean(slashed), "/")
		switch {
		case cleaned == "" || cleaned == ".":
		case anchored || strings.Contains(cleaned, "/"):
			rules.paths[cleaned] = struct{}{}
		default:
			rules.names[cleaned] = struct{}{}
		}
	}
	return rules
}

// Excludes reports whether the directory rel, slash-separated and relative
// to the root, is excluded.
func (r Exclude) Excludes(rel string) bool {
	if _, ok := r.paths[rel]; ok {
		return true
	}
	_, ok := r.names[path.Base(rel)]
	return ok
}

// ExcludesDir reports whether dir, a directory under root, is excluded.
func (r Exclude) ExcludesDir(root, dir string) bool {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == "." {
		return false
	}
	return r.Excludes(filepath.ToSlash(rel))
}

// Reaches reports whether a walk from the root reaches the file rel,
// slash-separated and relative to the root: no directory above it is
// excluded.
func (r Exclude) Reaches(rel string) bool {
	for dir := path.Dir(rel); dir != "."; dir = path.Dir(dir) {
		if r.Excludes(dir) {
			return false
		}
	}
	return true
}
