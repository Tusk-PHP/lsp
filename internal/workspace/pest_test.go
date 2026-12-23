package workspace

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// What Pest tests are bound to is read with the project, and follows an edit
// or the deletion of tests/Pest.php, as do the answers worked out from it.
func TestPestBindingsFollowTheProject(t *testing.T) {
	root := t.TempDir()
	write := func(name, src string) string {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return symbols.PathToURI(path)
	}
	config := write("tests/Pest.php", "<?php pest()->extend(A::class)->in('Feature');")
	test := write("tests/Feature/ATest.php", "<?php it('x', function () {});")
	// Read through Composer's autoloader only.
	write("composer.json", `{"autoload-dev": {"files": ["more/Pest.php"]}}`)
	write(".tusk-php.json", `{"excludePaths": ["more"]}`)
	write("more/Pest.php", "<?php pest()->extend(M::class)->in('Feature');")
	more := write("more/Feature/BTest.php", "<?php it('x', function () {});")

	ws := New(Options{RootPath: root, Framework: "none"})
	ws.IndexWorkspace()
	if got := ws.Pest.For(test); !slices.Equal(got, []string{"A"}) {
		t.Fatalf("after indexing: %v", got)
	}
	ws.IndexComposerDependencies()
	if got := ws.Pest.For(more); !slices.Equal(got, []string{"M"}) {
		t.Errorf("a file Composer loads: %v", got)
	}

	before := ws.Index.Generation()
	ws.IndexFile(config, "<?php pest()->extend(B::class)->in('Feature');")
	if got := ws.Pest.For(test); !slices.Equal(got, []string{"B"}) || ws.Index.Generation() == before {
		t.Errorf("after an edit: %v", got)
	}
	ws.RemoveFile(config)
	if got := ws.Pest.For(test); got != nil {
		t.Errorf("after deleting it: %v", got)
	}
}
