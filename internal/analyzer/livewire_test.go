package analyzer

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const livewireComponentURI = "file:///app/Livewire/Counter.php"

func TestLivewireDefinitionAndSignatureHelp(t *testing.T) {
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
	a := NewAnalyzer(idx, nil)
	const uri = "file:///v.blade.php"
	const view = `<a wire:click="save(1, 'x', 2)" wire:model="filters.status" class="save(1)" @click="$wire.count">`
	at := func(needle string, offset int) protocol.Position {
		return protocol.Position{Character: strings.Index(view, needle) + offset}
	}
	if _, ok := a.FindLivewireDefinition(uri, view, at("save(1", 1)); ok {
		t.Error("a definition without Livewire")
	}
	if _, ok := a.GetLivewireSignatureHelp(uri, view, at("save(1", 5)); ok {
		t.Error("signature help without Livewire")
	}
	a.SetLivewireViews(&livewire.Views{
		Index:     idx,
		Resolver:  resolve.NewEngine(idx).Resolver,
		Read:      idx.GetFileSource,
		Component: func(string) (string, bool) { return `App\Livewire\Counter`, true },
	})

	for needle, line := range map[string]int{"save(1": 6, "count": 3, "filters": 4, "status": 4} {
		locs, ok := a.FindLivewireDefinition(uri, view, at(needle, 1))
		if !ok || len(locs) != 1 || locs[0].URI != livewireComponentURI || locs[0].Range.Start.Line != line {
			t.Errorf("%s: %+v", needle, locs)
		}
	}
	if locs, ok := a.FindLivewireDefinition(uri, view, at("wire:click", 6)); !ok || len(locs) != 0 {
		t.Errorf("an attribute's name is Livewire's, and is declared nowhere: %+v %v", locs, ok)
	}
	if _, ok := a.FindLivewireDefinition(uri, view, at(`class="save`, 8)); ok {
		t.Error("answered in a class")
	}

	// The third argument is one too many: the last parameter stays active.
	for offset, want := range map[int]int{len("save("): 0, len("save(1, "): 1, len("save(1, 'x', "): 1} {
		help, ok := a.GetLivewireSignatureHelp(uri, view, at("save(1", offset))
		if !ok || help.ActiveParameter != want || help.Signatures[0].Label != "save(int $id, string $name): void" || len(help.Signatures[0].Parameters) != 2 {
			t.Errorf("at %d: %+v", offset, help)
		}
	}
	if _, ok := a.GetLivewireSignatureHelp(uri, view, at("save(1", 1)); ok {
		t.Error("signature help on the name")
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

func TestLivewireComponentDefinition(t *testing.T) {
	idx := symbols.NewIndex()
	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, "", "laravel"))
	a.SetLivewireViews(livewireNames(idx))
	const view = `<livewire:counter :open="true" /><livewire:menu />`
	for needle, want := range map[string]protocol.Location{
		"counter": {URI: livewireComponentURI, Range: protocol.Range{Start: protocol.Position{Line: 2}}},
		"open":    {URI: livewireComponentURI, Range: protocol.Range{Start: protocol.Position{Line: 4}}},
		"menu":    {URI: "file:///views/menu.blade.php", Range: protocol.Range{Start: protocol.Position{Line: 1}}},
	} {
		locs, ok := a.FindLivewireDefinition("file:///v.blade.php", view, protocol.Position{Character: strings.Index(view, needle) + 1})
		if !ok || len(locs) != 1 || locs[0].URI != want.URI || locs[0].Range.Start.Line != want.Range.Start.Line {
			t.Errorf("%s: %+v", needle, locs)
		}
	}
	const route = "Route::livewire('/x', 'menu'); Route::livewire('/y', 'nothing');"
	at := func(needle string) *protocol.Location {
		return a.FindDefinition("file:///routes/web.php", "<?php\n"+route, protocol.Position{Line: 1, Character: strings.Index(route, needle) + 1})
	}
	if loc := at("menu"); loc == nil || loc.URI != "file:///views/menu.blade.php" {
		t.Errorf("a route: %+v", loc)
	}
	if loc := at("nothing"); loc != nil {
		t.Errorf("a component that isn't there: %+v", loc)
	}
}

func TestLivewireLayoutDefinition(t *testing.T) {
	root := laravelViewTestdataPath()
	idx := symbols.NewIndex()
	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, root, "laravel"))
	a.SetViewResolver(frameworklaravel.NewViews(root))
	for attribute, want := range map[string]string{
		"Layout('layouts.auth')": "/resources/views/layouts/auth.blade.php",
		"Layout('layouts::app')": "/resources/views/layouts/app.blade.php",
		"Layout('layouts.none')": "",
		"Title('layouts.auth')":  "",
	} {
		src := "<?php\nuse Livewire\\Attributes\\{Layout, Title};\n#[" + attribute + "] class A {}"
		loc := a.FindDefinition("file:///app/A.php", src, protocol.Position{Line: 2, Character: strings.Index("#["+attribute, "layouts") + 2})
		if (loc != nil) != (want != "") || loc != nil && !strings.HasSuffix(loc.URI, want) {
			t.Errorf("#[%s]: %+v", attribute, loc)
		}
	}
}

func TestLivewireEventNavigation(t *testing.T) {
	idx := symbols.NewIndex()
	views := livewireNames(idx)
	views.Events = livewire.NewEvents()
	const src = "<?php\nnamespace App\\Livewire;\nclass Counter extends \\Livewire\\Component {\n#[\\Livewire\\Attributes\\On('saved')] function g() {} }\n"
	const uri, view = "file:///v.blade.php", `<a wire:click="$dispatch('saved')">`
	views.Events.IndexFile(livewireComponentURI, src)
	views.Events.IndexFile(uri, view)
	a := NewAnalyzer(idx, nil)
	inView, inClass := protocol.Position{Character: strings.Index(view, "saved")}, protocol.Position{Line: 3, Character: 30}
	if _, ok := a.FindLivewireReferences(uri, view, inView, true); ok {
		t.Error("answered without Livewire")
	}
	a.SetLivewireViews(views)
	if locs, ok := a.FindLivewireDefinition(uri, view, inView); !ok || len(locs) != 1 || locs[0].URI != livewireComponentURI || locs[0].Range.Start.Line != 3 {
		t.Errorf("from the dispatch: %+v", locs)
	}
	if locs, ok := a.FindLivewireDefinition(livewireComponentURI, src, inClass); !ok || len(locs) != 1 || locs[0].URI != uri {
		t.Errorf("from the listener: %+v", locs)
	}
	if _, ok := a.FindLivewireDefinition(livewireComponentURI, src, protocol.Position{Line: 2, Character: 8}); ok {
		t.Error("answered on a class's name in PHP")
	}
	for declarations, want := range map[bool]int{true: 2, false: 1} {
		if locs, ok := a.FindLivewireReferences(uri, view, inView, declarations); !ok || len(locs) != want || locs[0].URI != uri {
			t.Errorf("references, declarations %v: %+v", declarations, locs)
		}
	}
	if _, ok := a.FindLivewireReferences(uri, view, protocol.Position{Character: 5}, true); ok {
		t.Error("answered on an attribute")
	}
}
