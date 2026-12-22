package workspace

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// BenchmarkIndexLivewireApp measures the project pass over an app of 500
// Livewire components with their views, a quarter of them dispatching an
// event, and 1,000 other classes; and an edit of one of its views.
func BenchmarkIndexLivewireApp(b *testing.B) {
	root := b.TempDir()
	files := map[string]string{}
	view := strings.Repeat("<div wire:key=\"row-{{ $row->id }}\" @click.outside=\"open = false\">\n    <button wire:click=\"save({{ $row->id }})\">{{ __('Save') }}</button>\n    <x-icon name=\"check\" />\n</div>\n", 25)
	for i := range 500 {
		id := strconv.Itoa(i)
		body := "$this->count++;"
		if i%4 == 0 {
			body = "$this->dispatch('saved-" + id + "');"
		}
		files["app/Livewire/C"+id+".php"] = "<?php\nnamespace App\\Livewire;\nuse Livewire\\Component;\nclass C" + id + " extends Component\n{\n    public int $count = 0;\n    public function save(int $id): void { " + body + " }\n}\n"
		files["resources/views/livewire/c"+id+".blade.php"] = view
	}
	for i := range 1000 {
		id := strconv.Itoa(i)
		files["app/Services/S"+id+".php"] = "<?php\nnamespace App\\Services;\nclass S" + id + "\n{\n    public function run(array $items): array { return $items; }\n}\n"
	}
	for name, src := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	cfg := config.DefaultConfig()
	off := false
	cfg.DatabaseEnabled = &off
	index := func() *Bootstrapped {
		ws := New(Options{RootPath: root, Framework: "laravel", Config: cfg, Logger: log.New(io.Discard, "", 0), BuiltinProfile: symbols.BuiltinProfile{PHPVersion: "8.3"}})
		ws.IndexWorkspace()
		return ws
	}
	b.Run("project", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			index()
		}
	})
	b.Run("edit of a view", func(b *testing.B) {
		ws := index()
		uri := symbols.PathToURI(filepath.Join(root, "resources", "views", "livewire", "c0.blade.php"))
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			ws.IndexFile(uri, view+strings.Repeat(" ", i%2))
		}
	})
}
