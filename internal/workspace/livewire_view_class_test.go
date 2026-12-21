package workspace

import (
	"io"
	"log"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A Livewire 4 single-file component's class is indexed under its view, with
// its computed properties, and dropped once the view no longer declares it.
func TestIndexFileIndexesASingleFileComponentsClass(t *testing.T) {
	root := t.TempDir()
	cfg := config.DefaultConfig()
	off := false
	cfg.DatabaseEnabled = &off
	ws := New(Options{RootPath: root, Framework: "laravel", Config: cfg, Logger: log.New(io.Discard, "", 0), BuiltinProfile: symbols.BuiltinProfile{PHPVersion: "8.3"}})
	ws.Index.IndexFile("file:///vendor/Component.php", "<?php\nnamespace Livewire;\nabstract class Component {}\n")
	uri := symbols.PathToURI(filepath.Join(root, "resources", "views", "components", "counter.blade.php"))

	ws.IndexFile(uri, "<?php\nuse Livewire\\Attributes\\Computed;\nuse Livewire\\Component;\nnew class extends Component {\n    public int $count = 0;\n    #[Computed]\n    public function doubled(): int { return 2; }\n};\n?>\n<div>{{ $count }}</div>\n")
	var class *symbols.Symbol
	for _, sym := range ws.Index.GetFileSymbols(uri) {
		if sym.Kind == symbols.KindClass {
			class = sym
		}
	}
	if class == nil {
		t.Fatal("the view's class should be indexed")
	}
	if ws.Index.Lookup(class.FQN+"::$doubled") == nil {
		t.Error("its computed property should be added")
	}

	ws.IndexFile(uri, "<div>{{ $count }}</div>\n")
	if syms := ws.Index.GetFileSymbols(uri); len(syms) != 0 {
		t.Errorf("a view that no longer declares a class keeps none, got %d symbols", len(syms))
	}
	ws.IndexFile(uri, "<div>{{ $count }}</div>\n") // nothing to drop
}
