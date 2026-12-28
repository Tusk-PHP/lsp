package workspace

import (
	"io/fs"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/indexing"
)

// vendorWalkAhead is how many files the walk of the Composer dependencies may
// be ahead of their indexing: more than nearly any project has, so that the
// walk is over, and every class known by name, long before the files are read.
const vendorWalkAhead = 1 << 16

// A vendorWalk is the files in the Composer dependencies' autoload folders,
// listed on a goroutine of its own. "" ends each folder's.
type vendorWalk struct {
	paths chan string
}

// walkVendor lists the files isSource accepts in each vendor folder of
// entries, and then calls named with the classes PSR-4 expects in them.
func walkVendor(entries []composer.AutoloadEntry, isSource func(path string) bool, named func(classes []string)) *vendorWalk {
	w := &vendorWalk{paths: make(chan string, vendorWalkAhead)}
	go func() {
		defer close(w.paths)
		var classes []string
		for _, entry := range entries {
			if !entry.IsVendor || entry.IsFile {
				continue
			}
			indexing.WalkFiles(entry.Path, indexing.Workers(), func(path string, _ fs.DirEntry) {
				if !isSource(path) {
					return
				}
				w.paths <- path
				if class := entry.ClassName(path); class != "" {
					classes = append(classes, class)
				}
			})
			w.paths <- ""
		}
		named(classes)
	}()
	return w
}

// next calls visit for each file of the next vendor folder, in the order
// WalkFiles gives them.
func (w *vendorWalk) next(visit func(path string)) {
	for path := range w.paths {
		if path == "" {
			return
		}
		visit(path)
	}
}

// walkVendorClasses walks the Composer dependencies in entries, and has the
// index find their classes by name as soon as they are all listed.
func (ws *Bootstrapped) walkVendorClasses(entries []composer.AutoloadEntry) *vendorWalk {
	return walkVendor(entries, func(path string) bool {
		return strings.HasSuffix(path, ".php") || ws.Sources.Has(path) && !indexing.IsTemplate(path)
	}, ws.Index.SetLoadableClasses)
}
