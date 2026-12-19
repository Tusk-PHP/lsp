package indexing

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
)

func writeTree(t *testing.T, root string, paths ...string) {
	t.Helper()
	for _, rel := range paths {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("<?php\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func relPaths(t *testing.T, root string, paths []string) []string {
	t.Helper()
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, filepath.ToSlash(rel))
	}
	slices.Sort(out)
	return out
}

func TestScopeSkipsExcludedDirectoriesAndNonSources(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, "src/A.php", "src/view.phtml", "src/notes.txt", "vendor/lib/B.php", "resources/views/home.blade.php")

	paths, counted := Scope(root, Sources{}, NewExclude([]string{"vendor"}), 0)
	want := []string{"resources/views/home.blade.php", "src/A.php", "src/view.phtml"}
	if got := relPaths(t, root, paths); !slices.Equal(got, want) {
		t.Errorf("Scope() = %v, want %v", got, want)
	}
	if counted != 2 {
		t.Errorf("counted = %d, want 2: a Blade view takes no place", counted)
	}
}

func TestScopeStopsAtTheLimit(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, "a/A.php", "b/B.php", "c/C.php")

	paths, counted := Scope(root, Sources{}, Exclude{}, 2)
	if len(paths) != 2 || counted != 2 {
		t.Errorf("Scope(limit 2) = %d paths, %d counted; want 2 and 2", len(paths), counted)
	}
}

func TestWalkScopeReportsWhetherItWalkedEverything(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, "A.php", "B.php")

	var visited []string
	complete := WalkScope(root, Sources{}, Exclude{}, func(string) bool { return true }, func(path string) { visited = append(visited, path) })
	if !complete || len(visited) != 2 {
		t.Errorf("WalkScope admitting everything = %v with %d files, want true with 2", complete, len(visited))
	}
	if WalkScope(root, Sources{}, Exclude{}, func(string) bool { return false }, func(string) {}) {
		t.Error("WalkScope is incomplete once admit refuses a file")
	}
}

func TestScopeChanged(t *testing.T) {
	base := &config.Config{MaxIndexFiles: 10, ExcludePaths: []string{"vendor"}}
	cases := map[string]struct {
		next *config.Config
		want bool
	}{
		"same settings":       {&config.Config{MaxIndexFiles: 10, ExcludePaths: []string{"vendor"}}, false},
		"another limit":       {&config.Config{MaxIndexFiles: 20, ExcludePaths: []string{"vendor"}}, true},
		"another exclude":     {&config.Config{MaxIndexFiles: 10, ExcludePaths: []string{"vendor", "build"}}, true},
		"other settings only": {&config.Config{MaxIndexFiles: 10, ExcludePaths: []string{"vendor"}, PHPBinary: "php8"}, false},
	}
	for name, tc := range cases {
		if got := ScopeChanged(base, tc.next); got != tc.want {
			t.Errorf("%s: ScopeChanged = %v, want %v", name, got, tc.want)
		}
	}
}

func TestWorkersIsBounded(t *testing.T) {
	if n := Workers(); n < 1 || n > 8 {
		t.Errorf("Workers() = %d, want between 1 and 8", n)
	}
}
