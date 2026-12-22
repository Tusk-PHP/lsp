package hover

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const livewireComponentURI = "file:///app/Livewire/Counter.php"

func TestLivewireHover(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/livewire/src/Component.php", "<?php\nnamespace Livewire;\nabstract class Component {}\n")
	idx.IndexFile(livewireComponentURI, `<?php
namespace App\Livewire;
class Counter extends \Livewire\Component {
    public int $count = 0;
    public array $filters = ['status' => ''];
    /** Saves the counter. */
    public function save(int $id, string $name = ''): void {}
}
`)
	p := NewProvider(idx, nil, "laravel")
	const view = `<button wire:click="save(1)" class="save" wire:model="count" @click="$wire.$refresh()">`
	at := func(needle string) protocol.Position {
		return protocol.Position{Character: strings.Index(view, needle) + 2}
	}
	if _, ok := p.GetLivewireHover("file:///v.blade.php", view, at("save(1)")); ok {
		t.Error("answered without Livewire")
	}
	p.SetLivewireViews(&livewire.Views{
		Index:     idx,
		Resolver:  resolve.NewEngine(idx).Resolver,
		Read:      idx.GetFileSource,
		Component: func(string) (string, bool) { return `App\Livewire\Counter`, true },
	})
	for needle, want := range map[string][]string{
		"save(1)":  {"int $id, string $name", "Saves the counter."},
		"count":    {"int", "$count"},
		"wire:cl":  {"wire:click", "Calls an action"},
		"$refresh": {"$refresh()", "Renders the component again"},
	} {
		h, ok := p.GetLivewireHover("file:///v.blade.php", view, at(needle))
		if !ok {
			t.Errorf("%s: no hover", needle)
			continue
		}
		for _, w := range want {
			if !strings.Contains(h.Contents.Value, w) {
				t.Errorf("%s: want %q in %q", needle, w, h.Contents.Value)
			}
		}
		if h.Range == nil || h.Range.Start.Character != strings.Index(view, needle) {
			t.Errorf("%s: range %+v", needle, h.Range)
		}
	}
	if _, ok := p.GetLivewireHover("file:///v.blade.php", view, at(`save" wire`)); ok {
		t.Error("answered in a class")
	}
}

// livewireNames has one class component, `counter`, and one in a view, `menu`.
func livewireNames(idx *symbols.Index) *livewire.Views {
	idx.IndexFile("file:///vendor/livewire/src/Component.php", "<?php\nnamespace Livewire;\nabstract class Component {}\n")
	idx.IndexFile(livewireComponentURI, "<?php\nnamespace App\\Livewire;\nclass Counter extends \\Livewire\\Component {\n    public int $count = 0;\n    public function mount(bool $open = false) {}\n}\n")
	idx.IndexFile("file:///views/menu.blade.php", "<?php\nnew class extends \\Livewire\\Component {};\n?>")
	return &livewire.Views{
		Index:     idx,
		Resolver:  resolve.NewEngine(idx).Resolver,
		Read:      idx.GetFileSource,
		Component: func(string) (string, bool) { return "", false },
		Sources: func() livewire.Sources {
			return livewire.Sources{ClassNamespaces: []string{`App\Livewire`}, Locations: []string{"/views"}}
		},
	}
}

func TestLivewireComponentHover(t *testing.T) {
	idx := symbols.NewIndex()
	p := NewProvider(idx, nil, "laravel")
	p.SetLivewireViews(livewireNames(idx))
	const view = `<livewire:counter :open="true" />`
	for needle, want := range map[string]string{"counter": `App\Livewire\Counter`, "open": "bool $open = false"} {
		h, ok := p.GetLivewireHover("file:///v.blade.php", view, protocol.Position{Character: strings.Index(view, needle) + 1})
		if !ok || !strings.Contains(h.Contents.Value, want) {
			t.Errorf("%s: %+v", needle, h)
		}
	}
	const route = "Route::livewire('/x', 'counter'); Route::livewire('/y', 'nothing');"
	at := func(needle string) *protocol.Hover {
		return p.GetHover("file:///routes/web.php", "<?php\n"+route, protocol.Position{Line: 1, Character: strings.Index(route, needle) + 1})
	}
	if h := at("counter"); h == nil || !strings.Contains(h.Contents.Value, "Livewire component `counter`") {
		t.Errorf("a route: %+v", h)
	}
	for _, needle := range []string{"nothing", "/x"} {
		if h := at(needle); h != nil {
			t.Errorf("%s: %+v", needle, h)
		}
	}
}

func TestLivewireEventHover(t *testing.T) {
	idx := symbols.NewIndex()
	views := livewireNames(idx)
	views.Events = livewire.NewEvents()
	const src = "<?php\nnamespace App\\Livewire;\nclass Counter extends \\Livewire\\Component { function f() { $this->dispatch('saved'); } }\n"
	const view = `<div @saved.window="x">`
	views.Events.IndexFile(livewireComponentURI, src)
	views.Events.IndexFile("file:///v.blade.php", view)
	p := NewProvider(idx, nil, "laravel")
	p.SetLivewireViews(views)
	line := strings.Split(src, "\n")[2]
	for uri, at := range map[string]struct {
		src string
		pos protocol.Position
	}{
		livewireComponentURI:  {src, protocol.Position{Line: 2, Character: strings.Index(line, "saved") + 2}},
		"file:///v.blade.php": {view, protocol.Position{Character: 7}},
	} {
		h, ok := p.GetLivewireHover(uri, at.src, at.pos)
		if !ok || !strings.Contains(h.Contents.Value, "Livewire event `saved`") || h.Range.End.Character-h.Range.Start.Character != len("saved") {
			t.Errorf("%s: %+v", uri, h)
		}
	}
	if h, ok := p.GetLivewireHover(livewireComponentURI, src, protocol.Position{Line: 2, Character: 8}); ok {
		t.Errorf("on a class's name in PHP: %+v", h)
	}
}
