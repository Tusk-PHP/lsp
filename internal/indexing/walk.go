package indexing

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/config"
)

// WalkSources calls visit for every one of sources under dir, a directory
// inside the project at root, skipping the directories exclude excludes.
func WalkSources(root, dir string, sources Sources, exclude Exclude, visit func(path string, info fs.FileInfo) error) {
	// filepath.Walk doesn't follow a symbolic link it starts at, so a root
	// opened through one would hold no files. Such a root is walked through
	// to its directory, and the paths it reports keep the link, as the
	// editor and the command line name them. Only the root is: a linked
	// directory inside it stays unfollowed, as it is mid-walk, so a walk
	// never leaves the project through one.
	start := dir
	if dir == root {
		if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
			if target, err := filepath.EvalSymlinks(dir); err == nil {
				start = target
			}
		}
	}
	_ = filepath.Walk(start, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if start != dir {
			// Every path the walk reports starts with start.
			path = dir + path[len(start):]
		}
		if info.IsDir() {
			if exclude.ExcludesDir(root, path) {
				return filepath.SkipDir
			}
			return nil
		}
		if !sources.Has(path) {
			return nil
		}
		return visit(path, info)
	})
}

// WalkScope walks the project's sources in the order they are indexed,
// calling visit for each one admit admits; Blade views take no place. It
// stops at the first file admit refuses and reports whether it walked every
// source.
func WalkScope(root string, sources Sources, exclude Exclude, admit func(path string) bool, visit func(path string)) bool {
	complete := true
	WalkSources(root, root, sources, exclude, func(path string, _ fs.FileInfo) error {
		if !IsBlade(path) && !admit(path) {
			complete = false
			return filepath.SkipAll
		}
		visit(path)
		return nil
	})
	return complete
}

// Scope returns the project sources a walk would index with limit files at
// most (0 for no limit), and how many of them count against the limit.
func Scope(root string, sources Sources, exclude Exclude, limit int) (paths []string, counted int) {
	WalkScope(root, sources, exclude, func(string) bool {
		if limit > 0 && counted >= limit {
			return false
		}
		counted++
		return true
	}, func(path string) {
		paths = append(paths, path)
	})
	return paths, counted
}

// ScopeChanged reports whether going from old to cfg changes which project
// files are indexed.
func ScopeChanged(old, cfg *config.Config) bool {
	return old.MaxIndexFiles != cfg.MaxIndexFiles || !slices.Equal(old.ExcludePaths, cfg.ExcludePaths)
}

// WalkFiles calls visit for every entry under root that isn't a directory,
// in the order filepath.WalkDir would, and like it follows no symbolic link,
// root included. Directories are listed on up to workers goroutines ahead of
// the visit, so a walk over many small directories (a vendor tree) isn't
// held up by one read of a directory at a time; visit still runs on the
// caller, one entry at a time. A directory that can't be read is skipped,
// keeping whatever entries it gave.
func WalkFiles(root string, workers int, visit func(path string, d fs.DirEntry)) {
	if workers <= 1 {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				visit(path, d)
			}
			return nil
		})
		return
	}
	info, err := os.Lstat(root)
	if err != nil {
		return
	}
	if !info.IsDir() {
		visit(root, fs.FileInfoToDirEntry(info))
		return
	}

	l := &lister{}
	l.ready = sync.NewCond(&l.mu)
	for range workers {
		go l.work()
	}
	defer l.stop()

	top := &listing{path: root, done: make(chan struct{})}
	l.push([]*listing{top})
	var walk func(dir *listing)
	walk = func(dir *listing) {
		<-dir.done
		for i, entry := range dir.entries {
			if sub := dir.subdirs[i]; sub != nil {
				walk(sub)
				dir.subdirs[i] = nil
				continue
			}
			visit(filepath.Join(dir.path, entry.Name()), entry)
		}
	}
	walk(top)
}

// A listing is one directory of a WalkFiles walk: its entries, sorted by
// name, and for each entry that is a directory the listing of it. done is
// closed once they are filled in.
type listing struct {
	path    string
	entries []fs.DirEntry
	subdirs []*listing
	done    chan struct{}
}

// A lister lists the directories queued on it on a few goroutines. Queued
// directories are taken last in, first out, and a directory's
// subdirectories are queued with the first on top, so listing runs ahead of
// a walk in the order the walk reaches them.
type lister struct {
	mu      sync.Mutex
	ready   *sync.Cond
	queue   []*listing
	stopped bool
}

func (l *lister) push(dirs []*listing) {
	l.mu.Lock()
	for i := len(dirs) - 1; i >= 0; i-- {
		l.queue = append(l.queue, dirs[i])
	}
	l.mu.Unlock()
	l.ready.Broadcast()
}

func (l *lister) stop() {
	l.mu.Lock()
	l.stopped = true
	l.queue = nil
	l.mu.Unlock()
	l.ready.Broadcast()
}

func (l *lister) work() {
	for {
		l.mu.Lock()
		for len(l.queue) == 0 && !l.stopped {
			l.ready.Wait()
		}
		if l.stopped {
			l.mu.Unlock()
			return
		}
		dir := l.queue[len(l.queue)-1]
		l.queue[len(l.queue)-1] = nil
		l.queue = l.queue[:len(l.queue)-1]
		l.mu.Unlock()

		dir.entries, _ = os.ReadDir(dir.path)
		dir.subdirs = make([]*listing, len(dir.entries))
		var subdirs []*listing
		for i, entry := range dir.entries {
			if entry.IsDir() {
				sub := &listing{path: filepath.Join(dir.path, entry.Name()), done: make(chan struct{})}
				dir.subdirs[i] = sub
				subdirs = append(subdirs, sub)
			}
		}
		close(dir.done)
		if len(subdirs) > 0 {
			l.push(subdirs)
		}
	}
}
