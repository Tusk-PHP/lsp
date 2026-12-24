package symbols

import (
	"path/filepath"
	"strings"
)

// VendorDir is the folder a project's Composer packages are in, and the one
// place that says which files are in it. When composer.json has the packages
// in the project's root or above it, the project's files aren't theirs: only
// what is outside the root is. The zero value contains nothing.
type VendorDir struct {
	paths, uris prefixes
}

// prefixes are what the path or URI of a file in the folder starts with and,
// when the folder contains the project, what a project file's starts with.
type prefixes struct {
	dir, project string
}

// NewVendorDir is the folder dir of the project at root.
func NewVendorDir(root, dir string) VendorDir {
	v := VendorDir{paths: prefixes{dir: inside(dir)}, uris: prefixes{dir: uriInside(dir)}}
	if strings.HasPrefix(inside(root), v.paths.dir) {
		v.paths.project, v.uris.project = inside(root), uriInside(root)
	}
	return v
}

// Contains reports whether path is in the packages' folder.
func (v VendorDir) Contains(path string) bool {
	return v.paths.contains(path)
}

func (p prefixes) contains(file string) bool {
	return p.dir != "" && strings.HasPrefix(file, p.dir) && (p.project == "" || !strings.HasPrefix(file, p.project))
}

// inside is what the paths inside dir start with.
func inside(dir string) string {
	const separator = string(filepath.Separator)
	return strings.TrimSuffix(filepath.Clean(dir), separator) + separator
}

func uriInside(dir string) string {
	return strings.TrimSuffix(PathToURI(filepath.Join(dir, "x")), "x")
}
