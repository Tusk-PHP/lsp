//go:build !wasm

package workspace

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// A root opened through a symbolic link is walked through it, with paths that
// keep the link; a linked directory below the root is not followed, even when
// a walk starts at it, so no walk leaves the project through one.
func TestWalkSourcesFollowsOnlyALinkedRoot(t *testing.T) {
	project := t.TempDir()
	outside := t.TempDir()
	for _, path := range []string{filepath.Join(project, "src", "A.php"), filepath.Join(outside, "B.php")} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("<?php\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(t.TempDir(), "app")
	if err := os.Symlink(project, root); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(project, "linked")); err != nil {
		t.Fatal(err)
	}

	walk := func(dir string) []string {
		var paths []string
		walkSources(root, dir, excludeRules{}, func(path string, _ fs.FileInfo) error {
			paths = append(paths, path)
			return nil
		})
		return paths
	}
	if got, want := walk(root), filepath.Join(root, "src", "A.php"); len(got) != 1 || got[0] != want {
		t.Errorf("walk of the linked root = %v, want [%s]", got, want)
	}
	if got := walk(filepath.Join(root, "linked")); len(got) != 0 {
		t.Errorf("walk of a linked directory below the root = %v, want nothing", got)
	}
}
