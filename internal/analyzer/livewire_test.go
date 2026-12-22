package analyzer

import (
	"strings"
	"testing"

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
