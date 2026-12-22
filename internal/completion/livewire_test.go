package completion

import (
	"path/filepath"
	"strings"
	"testing"

	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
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

func TestLivewireComponentCompletions(t *testing.T) {
	idx := symbols.NewIndex()
	p := NewProvider(idx, nil, "laravel")
	p.SetLivewireViews(livewireNames(idx))
	complete := func(view string) []protocol.CompletionItem {
		items, _ := p.GetLivewireCompletions("file:///v.blade.php", view, protocol.Position{Character: len(view)})
		return items
	}
	names := complete(`<livewire:`)
	if len(names) != 2 || names[0].Label != "counter" || names[0].Kind != protocol.CompletionItemKindClass || names[0].Detail != `App\Livewire\Counter` || names[1].Label != "menu" {
		t.Errorf("names: %+v", names)
	}
	attributes := complete(`<livewire:counter `)
	if len(attributes) != 2 || attributes[0].Label != ":open" || attributes[0].Detail != "bool = false" || attributes[0].InsertTextFormat != 2 ||
		attributes[1].TextEdit.NewText != `:count="$1"` || !strings.Contains(attributes[1].Detail, "int") {
		t.Errorf("attributes: %+v", attributes)
	}

	const route = "<?php\nRoute::livewire('/x', 'cou"
	at := protocol.Position{Line: 1, Character: len(route) - len("<?php\n")}
	items := p.GetCompletions("file:///routes/web.php", route, at)
	if len(items) != 1 || items[0].TextEdit == nil || items[0].TextEdit.NewText != "counter" || items[0].TextEdit.Range.Start.Character != at.Character-len("cou") {
		t.Errorf("a route: %+v", items)
	}
}

func TestLivewireLayoutCompletion(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "laravel"))
	if err != nil {
		t.Fatal(err)
	}
	p := NewProvider(symbols.NewIndex(), nil, "laravel")
	p.SetViewResolver(frameworklaravel.NewViews(root))
	for class, want := range map[string]bool{"Layout": true, "Title": false} {
		src := "<?php\nuse Livewire\\Attributes\\{Layout, Title};\n#["
		line := class + "('layouts.au')] class A {}"
		items := p.GetCompletions("file:///app/A.php", src+line, protocol.Position{Line: 2, Character: len("#[") + strings.Index(line, "')")})
		if got := collectLabels(items)["layouts.auth"]; got != want {
			t.Errorf("#[%s]: %v", class, got)
		}
	}
}

const livewireEventsComponent = `<?php
namespace App\Livewire;
use Livewire\Attributes\On;
class Counter extends \Livewire\Component {
    #[On('post-saved')] public function refresh() {}
    public function save() { $this->dispatch(''); }
}
`

// Event names complete where a component dispatches or listens for one.
func TestLivewireEventCompletions(t *testing.T) {
	idx := symbols.NewIndex()
	views := livewireNames(idx)
	views.Events = livewire.NewEvents()
	views.Events.IndexFile(livewireComponentURI, livewireEventsComponent)
	p := NewProvider(idx, nil, "laravel")
	p.SetLivewireViews(views)
	const head = "<?php\nnamespace App\\Livewire;\nuse Livewire\\Attributes\\On;\n"
	for _, tt := range []struct {
		body string
		want bool
	}{
		{`class A extends \Livewire\Component { function f() { $this->dispatch('‸'); } }`, true},
		{`class A extends \Livewire\Component { function f() { $this->dispatch('post-‸'); } }`, true},
		{`class A extends \Livewire\Component { function f() { $this->dispatch(event: '‸'); } }`, true},
		{`class A extends \Livewire\Component { function f() { $this->emitTo('counter', '‸'); } }`, true},
		{`trait T { function f() { $this->dispatch('‸'); } }`, true},
		{`class A extends \Livewire\Component { #[On('‸')] function f() {} }`, true},
		{`class A extends \Livewire\Component { #[On(['post-saved', '‸'])] function f() {} }`, true},
		{`class A extends \Livewire\Component { function f() { $this->dispatch('x', '‸'); } }`, false},
		{`class A extends \Livewire\Component { function f() { $this->dispatch('x', id: '‸'); } }`, false},
		{`class A extends \Livewire\Component { function f() { $this->other('‸'); } }`, false},
		{`class A { function f() { $this->dispatch('‸'); } }`, false},
		{`class A extends \Livewire\Component { #[Other('‸')] function f() {} }`, false},
	} {
		src := head + tt.body
		at := strings.Index(src, "‸")
		src = strings.Replace(src, "‸", "", 1)
		line := src[strings.LastIndex(src[:at], "\n")+1 : at]
		pos := protocol.Position{Line: strings.Count(src[:at], "\n"), Character: len(line)}
		found := false
		idx.IndexFile("file:///app/Livewire/A.php", src)
		for _, item := range p.GetCompletions("file:///app/Livewire/A.php", src, pos) {
			if item.Label != "post-saved" {
				continue
			}
			found = true
			typed := line[strings.LastIndex(line, "'")+1:]
			if item.Kind != protocol.CompletionItemKindEvent || item.TextEdit == nil || item.TextEdit.Range.Start.Character != len(line)-len(typed) || !strings.Contains(item.Detail, "Counter::refresh()") {
				t.Errorf("%s: %+v", tt.body, item)
			}
		}
		if found != tt.want {
			t.Errorf("%s: offered %v", tt.body, found)
		}
	}
}
