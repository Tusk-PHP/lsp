package completion

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const livewireComponentURI = "file:///app/Livewire/Counter.php"

func TestLivewireCompletions(t *testing.T) {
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
	complete := func(view string) (map[string]protocol.CompletionItem, bool) {
		items, ok := p.GetLivewireCompletions("file:///v.blade.php", view, protocol.Position{Character: len(view)})
		out := map[string]protocol.CompletionItem{}
		for _, item := range items {
			out[item.Label] = item
		}
		return out, ok
	}
	if _, ok := complete(`<a wire:click="`); ok {
		t.Error("answered without Livewire")
	}
	p.SetLivewireViews(&livewire.Views{
		Index:     idx,
		Resolver:  resolve.NewEngine(idx).Resolver,
		Read:      idx.GetFileSource,
		Component: func(string) (string, bool) { return `App\Livewire\Counter`, true },
	})

	got, ok := complete(`<a wire:click="sa`)
	save := got["save"]
	if !ok || save.Kind != protocol.CompletionItemKindMethod || !strings.Contains(save.Detail, "int $id") || !strings.Contains(save.Documentation, "Saves the counter.") {
		t.Errorf("a method: %+v", save)
	}
	if save.InsertTextFormat != 2 || save.TextEdit == nil || save.TextEdit.NewText != "save($1)" || save.TextEdit.Range.Start.Character != len(`<a wire:click="`) {
		t.Errorf("a method with parameters is inserted as a call: %+v", save)
	}
	if set := got["$set"]; set.TextEdit == nil || set.TextEdit.NewText != `\$set('$1')` || set.InsertTextFormat != 2 || set.Detail == "" || set.Documentation == "" {
		t.Errorf("a magic action: %+v", set)
	}
	if refresh := got["$refresh"]; refresh.TextEdit == nil || refresh.TextEdit.NewText != "$refresh" || refresh.InsertTextFormat == 2 {
		t.Errorf("a magic action with no arguments: %+v", refresh)
	}
	if save.SortText >= got["$set"].SortText {
		t.Error("the component's own methods come first")
	}

	got, _ = complete(`<a @click="$wire.`)
	if refresh := got["$refresh"]; refresh.TextEdit == nil || refresh.TextEdit.NewText != "$refresh()" {
		t.Errorf("Alpine calls it itself: %+v", refresh)
	}
	got, _ = complete(`<input wire:model="`)
	if count := got["count"]; count.Kind != protocol.CompletionItemKindProperty || !strings.Contains(count.Detail, "int") || len(got) != 2 {
		t.Errorf("properties: %+v", got)
	}
	got, _ = complete(`<input wire:model="filters.`)
	if len(got) != 1 || got["status"].TextEdit == nil {
		t.Errorf("array keys: %+v", got)
	}
	if _, ok := complete(`<a class="`); ok {
		t.Error("answered in a class")
	}
}
