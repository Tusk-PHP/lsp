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
