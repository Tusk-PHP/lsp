package workspace

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// The data a Symfony project passes to its templates is read as its PHP is
// indexed, and follows each file after.
func TestTwigDataFollowsTheIndex(t *testing.T) {
	root := t.TempDir()
	const source = "<?php\nclass C { function f() { $this->render('a.html.twig', ['a' => 1]); } }\n"
	path := filepath.Join(root, "src", "C.php")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := Build(t.Context(), Options{RootPath: root, Framework: "symfony"})
	if err != nil {
		t.Fatal(err)
	}
	last := ws.TwigData.Generation()
	if last == 0 {
		t.Error("indexing the workspace read no render")
	}
	changed := func(what string, want bool) {
		t.Helper()
		if gen := ws.TwigData.Generation(); (gen != last) != want {
			t.Errorf("%s: changed = %v, want %v", what, gen != last, want)
		} else {
			last = gen
		}
	}
	uri := symbols.PathToURI(path)
	ws.IndexFile(uri, source)
	changed("the same text", false)
	ws.IndexFile(uri, "<?php\nclass C { function f() { $this->render('b.html.twig', ['a' => 1]); } }\n")
	changed("an edit", true)
	ws.RemoveFile(uri)
	changed("removing the file", true)

	if !slices.Contains(ws.WatchGlobs(), "**/*.twig") {
		t.Error("templates created outside the editor aren't watched")
	}
	other := New(Options{RootPath: root, Framework: "laravel"})
	if other.TwigData != nil || slices.Contains(other.WatchGlobs(), "**/*.twig") {
		t.Error("a Laravel app has Twig data")
	}
	if New(Options{RootPath: root, Framework: "shopware"}).TwigData == nil {
		t.Error("a Shopware project has no Twig data")
	}
}
