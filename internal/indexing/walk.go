package indexing

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/Tusk-PHP/lsp/internal/config"
)

// WalkSources calls visit for every PHP source under dir, a directory inside
// the project at root, skipping the directories exclude excludes.
func WalkSources(root, dir string, exclude Exclude, visit func(path string, info fs.FileInfo) error) {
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
		if !IsPHPSource(path) {
			return nil
		}
		return visit(path, info)
	})
}

// WalkScope walks the project's sources in the order they are indexed,
// calling visit for each one admit admits; Blade views take no place. It
// stops at the first file admit refuses and reports whether it walked every
// source.
func WalkScope(root string, exclude Exclude, admit func(path string) bool, visit func(path string)) bool {
	complete := true
	WalkSources(root, root, exclude, func(path string, _ fs.FileInfo) error {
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
func Scope(root string, exclude Exclude, limit int) (paths []string, counted int) {
	WalkScope(root, exclude, func(string) bool {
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
