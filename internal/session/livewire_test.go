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

// The Laravel fixture's pages are Livewire 4 single-file components, named by
// its routes and by each other.
func TestLivewireComponentsOfTheLaravelFixture(t *testing.T) {
	root, err := filepath.Abs("../../testdata/laravel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "vendor", "livewire", "livewire")); err != nil {
		t.Skip("testdata/laravel/vendor isn't installed")
	}
	s, err := Open(t.Context(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	routes := filepath.Join(root, "routes", "settings.php")
	src, err := os.ReadFile(routes)
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(src), "\n") {
		for _, page := range []string{"profile", "appearance", "security"} {
			at := strings.Index(line, "'pages::settings."+page+"'")
			if at < 0 {
				continue
			}
			loc := s.Analyzer().FindDefinition(symbols.PathToURI(routes), string(src), textpos.Position{Line: i, Character: at + 3})
			want := symbols.PathToURI(filepath.Join(root, "resources", "views", "pages", "settings", "⚡"+page+".blade.php"))
			if loc == nil || loc.URI != want {
				t.Errorf("%s: %+v", page, loc)
			}
		}
	}
	const uri = "file:///x.blade.php"
	items, _ := s.Completion().GetLivewireCompletions(uri, "<livewire:pages::settings.", textpos.Position{Character: len("<livewire:pages::settings.")})
	var names []string
	for _, item := range items {
		names = append(names, strings.TrimPrefix(item.Label, "pages::settings."))
	}
	if got := strings.Join(names, " "); got != "appearance delete-user-form delete-user-modal profile security two-factor-setup-modal two-factor.recovery-codes" {
		t.Errorf("names: %s", got)
	}
	codes := func(view string) (out []string) {
		for _, d := range s.Analyze(uri, view) {
			out = append(out, d.Code)
		}
		return out
	}
	if got := codes(`<livewire:pages::settings.profile />`); len(got) != 0 {
		t.Errorf("a component that exists: %v", got)
	}
	if got := codes(`<livewire:nothing-here />`); len(got) != 1 || got[0] != "unknown-component" {
		t.Errorf("one that doesn't: %v", got)
	}
}
