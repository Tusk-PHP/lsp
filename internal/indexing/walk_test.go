//go:build !wasm

package indexing

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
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
		WalkSources(root, dir, Sources{}, Exclude{}, func(path string, _ fs.FileInfo) error {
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

// WalkFiles visits what filepath.WalkDir visits, in the same order, however
// many goroutines list the directories: files and links (a linked directory
// is not followed, nor a linked root), but not directories.
func TestWalkFilesMatchesWalkDir(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	for _, path := range []string{
		"a.php", "b/c.php", "b/d/e.txt", "b/d/f/g.php", "b/h.php", "ba/i.php",
		"empty/", "z/y/x/w/v.php", "z/y/u.php", "z/t.php",
	} {
		full := filepath.Join(root, filepath.FromSlash(path))
		if path[len(path)-1] == '/' {
			if err := os.MkdirAll(full, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("<?php\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "out.php"), []byte("<?php\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkedRoot := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(outside, filepath.Join(root, "b", "linked")); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	if err := os.Symlink(root, linkedRoot); err != nil {
		t.Fatal(err)
	}

	for _, start := range []string{root, filepath.Join(root, "b"), filepath.Join(root, "a.php"), linkedRoot, filepath.Join(root, "missing")} {
		var want []string
		_ = filepath.WalkDir(start, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				want = append(want, path)
			}
			return nil
		})
		for _, workers := range []int{1, 2, 8} {
			var got []string
			WalkFiles(start, workers, func(path string, d fs.DirEntry) {
				if d.IsDir() {
					t.Errorf("visited directory %s", path)
				}
				got = append(got, path)
			})
			if !slices.Equal(got, want) {
				t.Errorf("WalkFiles(%s, %d) = %v, want %v", start, workers, got, want)
			}
		}
	}
}

// A panic in visit reaches the caller, and the goroutines listing
// directories stop.
func TestWalkFilesPanicStopsListing(t *testing.T) {
	root := t.TempDir()
	for i := range 50 {
		dir := filepath.Join(root, string(rune('a'+i%26)), string(rune('a'+i/26)))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "f.php"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before := runtime.NumGoroutine()
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("panic in visit didn't reach the caller")
			}
		}()
		WalkFiles(root, 4, func(string, fs.DirEntry) { panic("visit") })
	}()
	for deadline := time.Now().Add(2 * time.Second); runtime.NumGoroutine() > before; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines still running, want %d", runtime.NumGoroutine(), before)
		}
	}
}
