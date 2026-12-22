package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// The markup of a view that declares its component's class is read with
// `$this` typed as that class.
func TestReferencesFromAViewsClassReachItsMarkup(t *testing.T) {
	const view = "<?php\nuse Livewire\\Component;\nnew class extends Component {\n    public function raise(): int { return 1; }\n};\n?>\n<p>{{ $this->raise() }}</p>\n"
	root := t.TempDir()
	rel := filepath.Join("resources", "views", "components", "counter.blade.php")
	for name, content := range map[string]string{
		"artisan":       "",
		"composer.json": `{"require": {"laravel/framework": "^13.0"}}`,
		"Component.php": "<?php\nnamespace Livewire;\nabstract class Component {}\n",
		rel:             view,
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(t.Context(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	class, _ := livewire.ClassSource(view)
	locs := s.Analyzer().FindAllReferences(symbols.PathToURI(filepath.Join(root, rel)), class, positionOf(t, view, "raise", 1), nil)
	if len(locs) != 2 || locs[1].Range.Start.Line != 6 || locs[1].Range.Start.Character != strings.Index("<p>{{ $this->raise", "raise") {
		t.Errorf("references = %+v, want the declaration and the use in the markup", locs)
	}
}
