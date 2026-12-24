package composer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// ClassPaths returns where Composer's autoloader finds classes, for the index
// to tell the declarations of one name apart: entries, as GetAutoloadPaths
// gives them, and the project's own classmap and PSR-0 directories, which it
// leaves out. The source of a package linked into the vendor folder comes before the
// link, as it is the file being worked on.
func ClassPaths(rootPath string, entries []AutoloadEntry) symbols.ClassPaths {
	paths := symbols.ClassPaths{Root: rootPath, PSR4: map[string][]string{}}
	links := map[string]string{}
	vendorDir := VendorDir(rootPath) + string(filepath.Separator)
	add := func(e AutoloadEntry, path string) {
		switch {
		case e.IsFile:
			paths.Files = append(paths.Files, path)
		case e.Namespace == "":
			paths.Dirs = append(paths.Dirs, path)
		default:
			paths.PSR4[e.Namespace] = append(paths.PSR4[e.Namespace], path)
		}
	}
	for _, e := range append(rootClassmap(rootPath), entries...) {
		if e.IsVendor {
			if source, linked := linkedSource(e.Path, vendorDir, links); linked {
				add(e, source)
			}
		}
		add(e, filepath.Clean(e.Path))
	}
	return paths
}

func rootClassmap(rootPath string) []AutoloadEntry {
	data, err := os.ReadFile(filepath.Join(rootPath, "composer.json"))
	if err != nil {
		return nil
	}
	var cj composerJSON
	if json.Unmarshal(data, &cj) != nil {
		return nil
	}
	var entries []AutoloadEntry
	for _, block := range []autoloadBlock{cj.Autoload, cj.AutoloadDev} {
		entries = append(entries, parseClassmap(block.Classmap, rootPath)...)
		entries = append(entries, parsePSR0(block.PSR0, rootPath)...)
	}
	for i := range entries {
		entries[i].IsVendor = false
	}
	return entries
}

// linkedSource is path in the directory its package is a symbolic link to, as
// Composer installs a `path` repository. vendorDir, ending in a separator, is
// the project's; a package outside it is in the vendor/ of a WordPress plugin
// or theme. links remembers each package's.
func linkedSource(path, vendorDir string, links map[string]string) (string, bool) {
	rest, ok := strings.CutPrefix(path, vendorDir)
	if !ok {
		const vendor = string(filepath.Separator) + "vendor" + string(filepath.Separator)
		i := strings.LastIndex(path, vendor)
		if i < 0 {
			return "", false
		}
		vendorDir, rest = path[:i+len(vendor)], path[i+len(vendor):]
	}
	parts := strings.SplitN(rest, string(filepath.Separator), 3)
	if len(parts) < 2 {
		return "", false
	}
	pkg := filepath.Join(vendorDir, parts[0], parts[1])
	target, known := links[pkg]
	if !known {
		if to, err := os.Readlink(pkg); err == nil {
			target = to
			if !filepath.IsAbs(to) {
				target = filepath.Join(filepath.Dir(pkg), to)
			}
		}
		links[pkg] = target
	}
	if target == "" {
		return "", false
	}
	return filepath.Join(append([]string{target}, parts[2:]...)...), true
}
