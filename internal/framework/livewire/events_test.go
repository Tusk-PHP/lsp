package livewire

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

// eventsOf lists the events a file names, as `> saved` for a dispatch and
// `< saved` for a listener, with who a dispatch is for and what hears it.
func eventsOf(uri, src string) []string {
	var out []string
	lines := strings.Split(src, "\n")
	for _, e := range readEvents(uri, src) {
		text := "> " + e.name
		if e.listens {
			text = "< " + e.name
		}
		if e.method != "" {
			text += " " + e.method + "()"
		}
		if e.to != "" {
			text += " to " + e.to
		}
		if e.self {
			text += " to itself"
		}
		if r := e.at.Range; !strings.EqualFold(strings.NewReplacer("-", "", ".", "").Replace(lines[r.Start.Line][r.Start.Character:r.End.Character]), strings.NewReplacer("-", "", ".", "").Replace(e.name)) {
			text += " AT " + lines[r.Start.Line][r.Start.Character:r.End.Character]
		}
		out = append(out, text)
	}
	return out
}

func TestEventsOfPHP(t *testing.T) {
	const head = "<?php\nnamespace App\\Livewire;\nuse Livewire\\Attributes\\On;\nuse Livewire\\Attributes as L;\nuse App\\Other\\Cart;\n"
	for _, tt := range []struct{ body, want string }{
		{`function f() { $this->dispatch('saved'); }`, "> saved"},
		{`function f() { $this->dispatch("post-saved", id: 1); }`, "> post-saved"},
		{`function f() { $this->dispatch(event: 'saved'); }`, "> saved"},
		{`function f() { $this->dispatch('saved')->to(Cart::class); }`, `> saved to \App\Other\Cart`},
		{`function f() { $this->dispatch('saved')->to(Menu::class); }`, `> saved to \App\Livewire\Menu`},
		{`function f() { $this->dispatch('saved')->to('cart.menu'); }`, `> saved to cart.menu`},
		{`function f() { $this->dispatch('saved')->to(component: \App\Cart::class); }`, `> saved to \App\Cart`},
		{`function f() { $this->dispatch('saved')->component(Cart::class); }`, `> saved to \App\Other\Cart`},
		{`function f() { $this->dispatch('saved', to: Cart::class); }`, `> saved to \App\Other\Cart`},
		{`function f() { $this->dispatch('saved')->to($cart); }`, `> saved`},
		{`function f() { $this->dispatch('saved')->to($cart::class); }`, `> saved`},
		{`function f() { $this->dispatch('saved')->self(); }`, `> saved to itself`},
		{`function f() { $this->dispatch('saved')->to(self: true); }`, `> saved to itself`},
		{`function f() { $this->dispatch('saved', self: true); }`, `> saved to itself`},
		{`function f() { Action::make('x')->action(fn ($livewire) => $livewire->dispatch('saved')); }`, "> saved"},
		{`function f() { $this->emit('a'); $this->emitUp('b'); $this->emitSelf('c'); $this->emitTo('cart', 'd'); $this->dispatchBrowserEvent('e'); }`, "> a|> b|> c to itself|> d to cart|> e"},
		{`#[On('saved')] function refresh() {}`, "< saved refresh()"},
		{`#[On(['saved', "deleted", $x])] function refresh() {}`, "< saved refresh()|< deleted refresh()"},
		{`#[\Livewire\Attributes\On(event: 'saved')] #[On('b')] function refresh() {}`, "< saved refresh()|< b refresh()"},
		{`#[L\On('saved')] function refresh() {}`, "< saved refresh()"},
		{`protected $listeners = ['saved' => 'refresh', 'deleted'];`, "< saved refresh()|< deleted deleted()"},
		{`protected function getListeners() { return ['saved' => 'refresh']; }`, "< saved refresh()"},
		{`protected function getListeners() { return array_merge(parent::getListeners(), ['saved' => '$refresh']); }`, "< saved $refresh()"},
		// Not an event, or not one whose name can be read.
		{`function f() { $this->dispatch(new Job('saved')); }`, ""},
		{`function f() { $this->dispatch($name); $this->dispatch("post.{$id}"); $this->dispatch('a' . $b); $this->dispatch(); }`, ""},
		{`function f() { $dispatcher->dispatch('saved'); $this->bus->dispatch('saved'); }`, ""},
		{`#[On('post.{post.id}')] function refresh() {}`, ""},
		{`#[On('echo:orders,Paid')] #[On('echo-private:orders')] function refresh() {}`, ""},
		{`#[Other('saved')] function refresh() {} public $on = 'On(';`, ""},
		{`#[On] function refresh() {}`, ""},
		{`protected $listeners; protected $other = ['saved' => 'x'];`, ""},
		{`abstract function getListeners(); function g() { return $this->to('x'); }`, ""},
		{`function f() { $this->dispatch('sav`, ""},
		{`function () { } function getListeners() { return ; } protected $listeners = [, 'a'];`, "< a a()"},
	} {
		if got := strings.Join(eventsOf("file:///app/A.php", head+"class A {\n"+tt.body+"\n}\n"), "|"); got != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", tt.body, got, tt.want)
		}
	}
	if got := eventsOf("file:///app/A.php", head+"#[On('saved')]\nclass A { }\n$listeners = ['x'];\n"); strings.Join(got, "|") != "< saved $refresh()" {
		t.Errorf("on a class: %v", got)
	}
}

func TestEventsKnowTheirClass(t *testing.T) {
	src := "<?php\nnamespace App;\nclass A { function f() { $this->dispatch('a'); return new class { function g() { $this->dispatch('b'); } }; } function h() { $this->dispatch('c'); $livewire->dispatch('d'); } }\ntrait T { function f() { $this->dispatch('e'); } }\n$this->dispatch('f');\n"
	var got []string
	for _, e := range readEvents("file:///app/A.php", src) {
		got = append(got, e.name+" "+e.class)
	}
	if want := `a App\A|b class@anonymous@|c App\A|d |e App\T|f `; strings.Join(got, "|") != want {
		t.Errorf("got %s\nwant %s", strings.Join(got, "|"), want)
	}
	if got := readEvents("file:///app/B.php", "<?php\nclass B { function f() { $this->dispatch('a'); } }"); len(got) != 1 || got[0].class != "B" {
		t.Errorf("with no namespace: %+v", got)
	}
}

func TestEventsOfViews(t *testing.T) {
	for _, tt := range []struct{ view, want string }{
		{`<a wire:click="$dispatch('saved', { id: 1 })">`, "> saved"},
		{`<a @click="$dispatch('saved')" x-on:click="$wire.dispatch('b'); $wire.$dispatch('c')">`, "> saved|> b|> c"},
		{`<a wire:click="$dispatchSelf('a')" @click="$wire.dispatchTo('cart.menu', 'b')">`, "> a to itself|> b to cart.menu"},
		{`<a onclick="Livewire.dispatch('saved')">`, "> saved"},
		{`<a wire:click="$emit('a'), $emitUp('b'), $emitTo('cart', 'c')">`, "> a|> b|> c to cart"},
		{`<div x-init="$wire.on('saved', () => {}); $wire.$on('b', go); Livewire.on('c', go)">`, "< saved|< b|< c"},
		{`<div @saved.window="open = true" x-on:post-saved="x" wire:deleted="refresh">`, "< saved|< post-saved|< deleted"},
		{`<div @post-saved.camel="x" @post-saved.dot.window="y">`, "< postSaved|< post.saved"},
		{`<livewire:child @saved="$refresh" />`, "< saved"},
		{"<p>me@example.com @if ($x) @click</p><div\n@saved\n=\n'x'>", "< saved"},
		{"<?php\nnew class extends Livewire\\Component { function f() { $this->dispatch('a'); } };\n?>\n<i @b='x'></i>", "> a|< b"},
		{"<?php\nuse function Livewire\\Volt\\on;\non(['a' => 'go', 'b' => function () {}]);\non(fn () => ['c' => 'go']); on(); other(['d' => 'x']);\n?>", "< a go()|< b|< c go()"},
		// Not events, or not ones whose name can be read.
		{`<a @click="go()" wire:click="go" @click.outside="x" wire:model="a" wire:loading="b" wire:sort:item="1" wire:poll="x">`, ""},
		{`<a wire:click="$dispatch('{{ $name }}')" @click="$dispatch('a' + b), $dispatch(c), $dispatch(), $dispatchTo(c, 'd'), dispatch('e'), this.dispatch('f'), $on('g')">`, ""},
		{`<a @click="$dispatchTo('cart')">`, ""},
		{`<p>@click $dispatch('saved')</p> {{-- <a @saved="x"> --}} <a @saved @{{ $x }}="y" @saved="open>`, ""},
		{`<a :x="1" wire:click="$dispatch('sav`, ""},
		{"plain text", ""},
	} {
		if got := strings.Join(eventsOf(viewURI, tt.view), "|"); got != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", tt.view, got, tt.want)
		}
	}
}

func TestEventsFollowTheirFiles(t *testing.T) {
	x := NewEvents()
	const a, b = "file:///a.blade.php", "file:///b.blade.php"
	x.IndexFile(a, `<a @click="$dispatch('saved')">`)
	x.IndexFile(b, `<a @click="$dispatch('saved'), $dispatch('gone')">`)
	x.IndexFile(b, `<a @click="$dispatch('saved'), $dispatch('gone')">`)
	if got := x.names(); !slices.Equal(got, []string{"gone", "saved"}) || len(x.named("saved")) != 2 {
		t.Errorf("both files: %v, %v", got, x.named("saved"))
	}
	x.IndexFile(b, `<a @click="$dispatch('other')">`)
	if got := x.names(); !slices.Equal(got, []string{"other", "saved"}) || len(x.named("saved")) != 1 {
		t.Errorf("after an edit: %v", got)
	}
	x.IndexFile(b, "")
	x.IndexFile(a, "")
	if len(x.files)+len(x.byName) != 0 {
		t.Errorf("after both are deleted: %v %v", x.files, x.byName)
	}
	var none *Events
	none.IndexFile(a, "x")
	none.AddVendorListeners(symbols.NewIndex())
	if none.names() != nil || none.named("x") != nil {
		t.Error("no index")
	}
}

const (
	cartURI  = "file:///app/app/Livewire/Cart.php"
	otherURI = "file:///app/resources/views/other.blade.php"
	bellURI  = "file:///app/vendor/acme/bell/src/Bell.php"
)

// eventViews are the views of an app where Counter and Cart talk.
func eventViews(t testing.TB) (*Views, map[string]string) {
	files := map[string]string{
		counterURI: "<?php\nnamespace App\\Livewire;\nuse Livewire\\Attributes\\On;\nclass Counter extends \\Livewire\\Component {\n" +
			"function a() { $this->dispatch('saved'); $this->dispatch('saved')->to(Cart::class); $this->dispatch('ping')->self(); $this->dispatch('saved')->to('counter'); }\n" +
			"#[On('ping')] function pong() {}\n#[On('saved')] function counted() {}\n}\n",
		cartURI:                         "<?php\nnamespace App\\Livewire;\nuse Livewire\\Attributes\\On;\nclass Cart extends \\Livewire\\Component {\nuse Hears;\n#[On('ping')] function ping() {}\n}\ntrait Hears {\n#[On('saved')] function heard() {}\n}\n",
		viewURI:                         `<a wire:click="$dispatchSelf('ping')" @click="$dispatch('bell-rang'), $dispatch('saved')">`,
		otherURI:                        `<div @saved.window="x" @resize="y"><livewire:cart @ping="z" /></div>`,
		"file:///app/app/Http/Home.php": "<?php\nnamespace App\\Http;\nclass Home { function f() { $this->dispatch('saved'); $this->dispatch('mine'); } }\n",
	}
	v := testViews(t, files[counterURI])
	v.Index.IndexFileWithSource(bellURI, "<?php\nnamespace Acme;\nuse Livewire\\Attributes\\On;\nclass Bell extends \\Livewire\\Component {\n#[On('bell-rang')] #[On(self::RING)] function ring() {}\nfunction quiet() {}\n}\n", symbols.SourceVendor)
	v.Events = NewEvents()
	for uri, src := range files {
		if !strings.HasSuffix(uri, ".blade.php") {
			v.Index.IndexFile(uri, src)
		}
		v.Events.IndexFile(uri, src)
	}
	v.Events.AddVendorListeners(v.Index)
	v.Sources = func() Sources { return Sources{ClassNamespaces: []string{`App\Livewire`}} }
	return v, files
}

// at names places by their file and line.
func at(locs []Location) string {
	var out []string
	for _, l := range locs {
		out = append(out, l.URI[strings.LastIndex(l.URI, "/")+1:]+":"+strconv.Itoa(l.Range.Start.Line+1))
	}
	return strings.Join(out, " ")
}

func TestEventTargets(t *testing.T) {
	v, files := eventViews(t)
	for _, tt := range []struct {
		uri, needle string // the cursor is on the `|`
		want        string
	}{
		{counterURI, `$this->dispatch('sa|ved');`, "Cart.php:9 Counter.php:7 other.blade.php:1"},
		{counterURI, `$this->dispatch('sa|ved')->to(Cart`, "Cart.php:9"},
		{counterURI, `$this->dispatch('sa|ved')->to('counter')`, "Counter.php:7"},
		{counterURI, `$this->dispatch('|ping')`, "Counter.php:6"},
		{counterURI, `On('ping|')`, "Counter.php:5 counter.blade.php:1"},
		{cartURI, `On('ping|')`, ""},
		{cartURI, `On('sa|ved')`, "Counter.php:5 Counter.php:5 counter.blade.php:1"},
		{viewURI, `$dispatchSelf('pi|ng')`, "Counter.php:6"},
		{viewURI, `$dispatch('bell|-rang')`, "Bell.php:5"},
		{viewURI, `$dispatch('sa|ved')`, "Cart.php:9 Counter.php:7 other.blade.php:1"},
		{otherURI, `@sa|ved`, "Counter.php:5 counter.blade.php:1"},
	} {
		src := files[tt.uri]
		needle := strings.Replace(tt.needle, "|", "", 1)
		line, col := blade.NewLines(src).Position(strings.Index(src, needle) + strings.Index(tt.needle, "|"))
		target, ok := v.EventAt(tt.uri, src, textpos.Position{Line: line, Character: col})
		if !ok || at(target.Definitions) != tt.want {
			t.Errorf("%s: %v, got %q, want %q", tt.needle, ok, at(target.Definitions), tt.want)
		}
	}
	src := files[counterURI]
	line, col := blade.NewLines(src).Position(strings.Index(src, "saved"))
	target, _ := v.EventAt(counterURI, src, textpos.Position{Line: line, Character: col})
	if at(target.Listeners) != "Cart.php:9 Counter.php:7 other.blade.php:1" || at(target.Dispatches) != "Counter.php:5 Counter.php:5 Counter.php:5 counter.blade.php:1" {
		t.Errorf("every place: %s; %s", at(target.Listeners), at(target.Dispatches))
	}
	want := "Livewire event `saved`\n\nHeard by:\n\n- `App\\Livewire\\Hears::heard()`\n- `App\\Livewire\\Counter::counted()`\n- `resources/views/other.blade.php`\n\nDispatched from:\n\n- `App\\Livewire\\Counter`\n- `resources/views/livewire/counter.blade.php`"
	if target.Doc != want {
		t.Errorf("doc:\n%s", target.Doc)
	}
	if target.Name != "saved" || target.Range.End.Character-target.Range.Start.Character != len("saved") {
		t.Errorf("name and range: %+v", target)
	}
}

func TestEventTargetsAreQuiet(t *testing.T) {
	v, files := eventViews(t)
	for _, tt := range []struct{ uri, src, needle string }{
		{"file:///app/app/Http/Home.php", files["file:///app/app/Http/Home.php"], "saved"}, // no component
		{otherURI, files[otherURI], "resize"},                                              // no component names it
		{otherURI, files[otherURI], "div"},
		{viewURI, `<a class="saved">`, "saved"},
		{viewURI, `<a wire:model="saved">`, "saved"},
	} {
		if target, ok := v.EventAt(tt.uri, tt.src, textpos.Position{Line: strings.Count(tt.src[:strings.Index(tt.src, tt.needle)], "\n"), Character: strings.Index(tt.src, tt.needle) - 1 - strings.LastIndex(tt.src[:strings.Index(tt.src, tt.needle)], "\n") + 1}); ok {
			t.Errorf("%s in %s: %+v", tt.needle, tt.uri, target)
		}
	}
	if _, ok := v.EventAt(viewURI, "x", textpos.Position{Line: 4}); ok {
		t.Error("past the end")
	}
	v.Events = nil
	if _, ok := v.EventAt(viewURI, files[viewURI], textpos.Position{Character: strings.Index(files[viewURI], "ping")}); ok {
		t.Error("with no index")
	}
}

func TestEventHoverIsShort(t *testing.T) {
	v, _ := eventViews(t)
	for i := range maxDescribed + 2 {
		v.Events.IndexFile("file:///app/resources/views/v"+strconv.Itoa(i)+".blade.php", `<a @click="$dispatch('busy')">`)
	}
	src := `<a @click="$dispatch('busy')">`
	target, ok := v.EventAt("file:///app/resources/views/v0.blade.php", src, textpos.Position{Character: strings.Index(src, "busy")})
	if !ok || strings.Count(target.Doc, "\n- ") != maxDescribed+1 || !strings.HasSuffix(target.Doc, "- and more") || strings.Contains(target.Doc, "Heard") {
		t.Errorf("%v: %s", ok, target.Doc)
	}
}

func TestEventCompletion(t *testing.T) {
	v, _ := eventViews(t)
	all := "bell-rang ping saved"
	for _, tt := range []struct{ uri, view, want, replaced string }{
		{viewURI, `<a wire:click="$dispatch('‸')">`, all, ""},
		{viewURI, `<a wire:click="$dispatch('sa‸ved')">`, all, "saved"},
		{viewURI, `<a @click="$wire.dispatch('bell-‸rang', { a: 1 })">`, all, "bell-rang"},
		{viewURI, `<a @click="$dispatchTo('cart', 'p‸">`, all, "p"},
		{viewURI, `<a @click="$dispatchTo('c‸')">`, "cart counter", "c"},
		{viewURI, `<div x-init="$wire.on('‸')">`, all, ""},
		{otherURI, `<a @click="$dispatch('‸')">`, all, ""}, // in any view
	} {
		src, pos := cursor(t, tt.view)
		found, ok := v.CompletionsAt(tt.uri, src, pos)
		var labels []string
		for _, item := range found.Items {
			labels = append(labels, item.Label)
		}
		if got := strings.Join(labels, " "); !ok || got != tt.want {
			t.Errorf("%s: %v, got %q, want %q", tt.view, ok, got, tt.want)
		}
		if got := src[found.Range.Start.Character:found.Range.End.Character]; got != tt.replaced {
			t.Errorf("%s: replaces %q", tt.view, got)
		}
	}
	for _, view := range []string{`<a wire:click="$dispatch('saved', '‸')">`, `<a wire:click="save('‸')">`} {
		src, pos := cursor(t, view)
		if found, _ := v.CompletionsAt(viewURI, src, pos); len(found.Items) != 0 {
			t.Errorf("%s: %+v", view, found.Items)
		}
	}
	items := v.EventItems()
	if len(items) != 3 || !items[0].Event || items[1].Detail != `App\Livewire\Cart::ping()` {
		t.Errorf("items: %+v", items)
	}
	if (*Views)(nil).EventItems() != nil {
		t.Error("no views")
	}
}

func TestVendorListenersFollowThePackages(t *testing.T) {
	v, _ := eventViews(t)
	if len(v.Events.named("bell-rang")) != 2 {
		t.Fatalf("a package's listener and a dispatch: %+v", v.Events.named("bell-rang"))
	}
	v.Index.RemoveFile(bellURI)
	v.Events.AddVendorListeners(v.Index)
	if got := v.Events.named("bell-rang"); len(got) != 1 || got[0].listens {
		t.Errorf("after the package is gone: %+v", got)
	}
}

func TestIsEventArg(t *testing.T) {
	v, _ := eventViews(t)
	for _, tt := range []struct {
		call string // the cursor is on the `‸`
		of   string // what the receiver is
		want bool
	}{
		{`$this->dispatch('a‸')`, `App\Livewire\Cart`, true},
		{`$this->dispatch(event: 'a‸')`, `App\Livewire\Cart`, true},
		{`$this->emitTo('cart', 'a‸')`, `App\Livewire\Cart`, true},
		{`$this->dispatch('a‸')`, `App\Livewire\Hears`, true},  // a trait
		{`$this->dispatch('a‸')`, `class@anonymous@3@x`, true}, // a single-file component's
		{`$this->emitTo('a‸', 'b')`, `App\Livewire\Cart`, false},
		{`$this->dispatch('b', 'a‸')`, `App\Livewire\Cart`, false},
		{`$this->dispatch('b', id: 'a‸')`, `App\Livewire\Cart`, false},
		{`$this->dispatch(['a‸'])`, `App\Livewire\Cart`, false},
		{`$this->dispatch(a‸)`, `App\Livewire\Cart`, false},
		{`$this->send('a‸')`, `App\Livewire\Cart`, false},
		{`$this->dispatch('a‸')`, `App\Http\Home`, false},
		{`$this->dispatch('a‸')`, `App\Gone`, false},
		{`Cart::dispatch('a‸')`, `App\Livewire\Cart`, false},
	} {
		src := "<?php\n" + tt.call + ";"
		at := strings.Index(src, "‸")
		src = strings.Replace(src, "‸", "", 1)
		arg, ok := ast.CallArgAt(phpparser.Parse(src, token.Latest), src, uint32(at))
		if got := ok && IsEventArg(v.Index, arg, func(ast.Expr) []string { return []string{tt.of} }); got != tt.want {
			t.Errorf("%s on %s: %v", tt.call, tt.of, got)
		}
	}
}

func TestIsListenerArg(t *testing.T) {
	for src, want := range map[string]bool{
		`#[On('a‸')] class A {}`:        true,
		`#[On(['b', 'a‸'])] class A {}`: true,
		`#[Title('a‸')] class A {}`:     false,
		`#[On(self::A‸)] class A {}`:    false,
	} {
		src = "<?php\n" + src
		at := strings.Index(src, "‸")
		src = strings.Replace(src, "‸", "", 1)
		arg, ok := ast.AttributeArgAt(phpparser.Parse(src, token.Latest), src, uint32(at))
		if got := ok && IsListenerArg(arg, func(name string) string { return `Livewire\Attributes\` + name }); got != want {
			t.Errorf("%s: %v", src, got)
		}
	}
}

// A dispatch to a component that can't be found may reach any listener.
func TestEventForAnUnknownComponent(t *testing.T) {
	v, _ := eventViews(t)
	src := `<a @click="$dispatchTo('no-such', 'saved')">`
	target, ok := v.EventAt(otherURI, src, textpos.Position{Character: strings.Index(src, "saved")})
	if !ok || at(target.Definitions) != "Cart.php:9 Counter.php:7 other.blade.php:1" {
		t.Errorf("%v %s", ok, at(target.Definitions))
	}
}
