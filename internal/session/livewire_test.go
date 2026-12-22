package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// Completion, hover, definition, signature help and diagnostics answer a
// Livewire view's `wire:` attributes from one component.
func TestLivewireAttributesThroughTheSession(t *testing.T) {
	root := t.TempDir()
	const view = `<div><button wire:click="save(1)"></button><input wire:model="titel"></div>`
	for rel, content := range map[string]string{
		"artisan":                        "",
		"composer.json":                  `{"require": {"laravel/framework": "^12.0", "livewire/livewire": "^4.0"}, "autoload": {"psr-4": {"App\\": "app/"}}}`,
		"vendor/composer/installed.json": `{"packages": [{"name": "livewire/livewire", "install-path": "../livewire/livewire", "autoload": {"psr-4": {"Livewire\\": "src/"}}}]}`,
		"vendor/livewire/livewire/src/Component.php": "<?php\nnamespace Livewire;\nabstract class Component {}\n",
		"app/Livewire/Editor.php":                    "<?php\nnamespace App\\Livewire;\nclass Editor extends \\Livewire\\Component {\n    public string $title = '';\n    public function save(int $id): void {}\n}\n",
		"resources/views/livewire/editor.blade.php":  view,
		"resources/views/components/menu.blade.php":  `<div x-data="{ close() {} }">{{ $slot }}</div>`,
	} {
		path := filepath.Join(root, rel)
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
	uri := symbols.PathToURI(filepath.Join(root, "resources", "views", "livewire", "editor.blade.php"))
	at := textpos.Position{Character: strings.Index(view, "save") + 2}
	if items, ok := s.Completion().GetLivewireCompletions(uri, view, at); !ok || len(items) == 0 || items[0].Label != "save" {
		t.Errorf("completion: %+v", items)
	}
	if h, ok := s.Hover().GetLivewireHover(uri, view, at); !ok || !strings.Contains(h.Contents.Value, "int $id") {
		t.Errorf("hover: %+v", h)
	}
	if locs, ok := s.Analyzer().FindLivewireDefinition(uri, view, at); !ok || len(locs) != 1 || !strings.HasSuffix(locs[0].URI, "app/Livewire/Editor.php") {
		t.Errorf("definition: %+v", locs)
	}
	if help, ok := s.Analyzer().GetLivewireSignatureHelp(uri, view, textpos.Position{Character: strings.Index(view, "1")}); !ok || help.Signatures[0].Label != "save(int $id): void" {
		t.Errorf("signature help: %+v", help)
	}
	found := s.Analyze(uri, view)
	if len(found) != 1 || found[0].Code != "invalid-wire-model" {
		t.Errorf("diagnostics: %+v", found)
	}
	// The project's Blade components say what they define for Alpine.
	inMenu := `<x-menu><a wire:click="close()"></a><a wire:click="closed()"></a></x-menu>`
	if found := s.Analyze(uri, inMenu); len(found) != 1 || !strings.Contains(found[0].Message, "`closed`") {
		t.Errorf("inside a component with an x-data: %+v", found)
	}
}
