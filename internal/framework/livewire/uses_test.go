package livewire

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

const usedClasses = `<?php
namespace App\Livewire;

use Livewire\Attributes\Computed;

class Counter extends \Livewire\Component
{
    use Saves;
    public PostForm $form;
    public int $count = 0;
    public int $openAll = 0;
    public int $id = 0;
    public string $message = '';
    public array $filters = ['count' => ''];
    public $owner;
    protected int $secret = 0;
    public function mount(int $owner, int $start = 0) {}
    public function delete() {}
    public function updatedCount() {}
    public function updatingFilters() {}
    #[Computed]
    public function total(): int { return 1; }
    public function getHeadingProperty() {}
}

class Other extends \Livewire\Component
{
    public int $count = 0;
    public int $only = 0;
    public function save() {}
}

class Child extends Counter { public $count = 1; public function updatedOpenAll() {} }

trait Saves
{
    public function save(int $by = 1) {}
    #[Computed]
    public function shared() {}
}

class PostForm extends \Livewire\Form { public string $title = ''; public function updatedTitle() {} }

class Helper { public $count; public function save() {} }
`

// usedBy are the views of usedClasses, each rendered by the components given.
func usedBy(t testing.TB, passed bool, components ...string) *Views {
	t.Helper()
	idx := symbols.NewIndex()
	idx.IndexFileWithSource("file:///vendor/Component.php", "<?php\nnamespace Livewire;\nabstract class Component { public function reset(...$p) {} }\nclass Form {}\n", symbols.SourceVendor)
	idx.IndexFile("file:///app/Counter.php", usedClasses)
	AddAllMembers(idx)
	renderers := func() []*symbols.Symbol {
		var found []*symbols.Symbol
		for _, c := range components {
			found = append(found, idx.Lookup(`App\Livewire\`+c))
		}
		return found
	}
	return &Views{
		Index: idx, Resolver: resolve.NewEngine(idx).Resolver, Read: idx.GetFileSource,
		Component: func(string) (string, bool) { return `App\Livewire\` + components[0], true },
		Renderers: func(string) []*symbols.Symbol { return renderers() },
		Given:     func(string, string) ([]*symbols.Symbol, bool) { return renderers(), passed },
		Sources:   func() Sources { return Sources{ClassNamespaces: []string{`App\Livewire`}} },
	}
}

func memberOf(t testing.TB, v *Views, name string) Member {
	t.Helper()
	name, parameter, _ := strings.Cut(name, "/")
	sym := v.Index.Lookup(`App\Livewire\` + name)
	if sym == nil {
		t.Fatalf("no %s", name)
	}
	if parameter != "" {
		return Member{Symbol: sym, Family: []*symbols.Symbol{sym}, Parameter: parameter}
	}
	return Member{Symbol: sym, Family: v.Index.MemberFamily(sym)}
}

// marked splits a text into itself and the places between « and ».
func marked(text string) (src string, places []string) {
	at := 0
	for {
		open := strings.Index(text[at:], "«")
		if open < 0 {
			slices.Sort(places)
			return text, places
		}
		open += at
		end := open + strings.Index(text[open:], "»")
		name := text[open+len("«") : end]
		text = text[:open] + name + text[end+len("»"):]
		line, col := blade.NewLines(text).Position(open)
		places = append(places, place3(line, col, name))
		at = open + len(name)
	}
}

func place3(line, col int, text string) string {
	return strings.Join([]string{string(rune('a' + line)), strings.Repeat("0", 3-len(itoa(col))) + itoa(col), text}, ":")
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func placesOf(src string, uses []Use) []string {
	lines := strings.Split(src, "\n")
	var places []string
	for _, u := range uses {
		places = append(places, place3(u.Range.Start.Line, u.Range.Start.Character, lines[u.Range.Start.Line][u.Range.Start.Character:u.Range.End.Character]))
	}
	slices.Sort(places)
	return places
}

func TestUsesInAView(t *testing.T) {
	for _, c := range []struct{ member, view string }{
		// Actions.
		{"Saves::save", `<b wire:click="«save»" wire:submit="«save»(1), «SAVE»" wire:keydown.enter="open ? «save»() : clear()">`},
		{"Saves::save", `<b wire:target="«save», count" @click="$wire.«save»(); $wire.call('«save»'); save(); $wire.$call('«save»')">`},
		{"Saves::save", `<b x-on:click="x.save()" class="save" wire:key="save" wire:click="$parent.save()">save</b>`},
		{"Saves::save", "<b :class=\"`a ${$wire.«save»({ a: `${$wire.«save»()}` })} save ${1} $wire.save`\" wire:click=\"run(`save`)\">"},
		{"Saves::save", `<b onclick="save()"><livewire:child wire:click="save" /><x-button wire:click="«save»" />`},
		{"Saves::save", `{{-- wire:click="save" --}}<!-- wire:click="save" -->{{ $this->«save»(1) }}{{ $this?->«Save»() }}{{ $x->save() }}{{ $this->save }}`},
		{"Saves::save", "<script>\n// it's $wire.x\n$wire.«save»(); @this.«save»(); @this.call('«save»'); save(); '$wire.save()'</script><style>a { b: $wire }</style><script></script>"},
		{"Saves::save", `<flux:modal @close="«save»" @cancel="«save»(1)" @open="save"><b @close="save"><x-a @close="save">`},
		{"Counter::delete", `<b wire:click="«delete»" wire:click="«delete»(1)" wire:target="«delete»" wire:click="x, «delete»; delete x.y; y = delete">`},
		{"Saves::save", "<?php\nnew class extends \\Livewire\\Component { function x() { $this->save(); } };\n?>\n{{ $this->«save»() }}{{ $this"},
		{"Saves::save", "<b @click=\"`\\`{{ $x }}${$wire.«save»()}` + `$wire.save()\">"},
		// Properties.
		{"Counter::$count", `<b wire:model.live.debounce="«count»" wire:model="«count».x" wire:model="filters.count" wire:model="x.count" wire:target="«count»">`},
		{"Counter::$count", `<b x-data="{ a: $wire.entangle('«count»').live, b: @entangle('«count»'), c: $wire.$entangle('«count»') }" x-init="$wire['«count»'] = $wire.count2">`},
		{"Counter::$count", `<b @click="$wire.set('«count»', 'count'); $wire.$toggle('«count»')" wire:click="$set('«count»', 1)" wire:show="«count» > 1">`},
		{"PostForm::$title", `<b wire:model="form.«title»" wire:model="title" @click="$wire.form.«title» = $wire.set('form.«title»', 1)">@error('form.«title»') @enderror`},
		{"Counter::$form", `<b wire:model="«form».title">@error("«form».title")@enderror {{ $errors->first('«form».title') }}{{ $errors->x('form') }}{{ $errors->has($x) }}`},
		{"Counter::$count", `@error('«count»', 'bag') @enderror @error($count) @enderror @entangle() @entangle(=) @error('nope') @enderror`[:0] + `@error('«count»', 'bag') @enderror @entangle() @entangle(=) @error('nope') @enderror @entangle('count`},
		{"Counter::$secret", `<b wire:model="secret">{{ $this->«secret» }} {{ $secret }}`},
		// Variables.
		{"Counter::$count", `{{ «$count» }}{!! "a «$count» {«$count»} ${«count»}" !!}@if («$count» > 1) @endif <x-a :b="«$count»" b="{{ «$count» }}" :«$count» />`},
		{"Counter::$count", `{{ «$count» }}@foreach ($a as $count) {{ $count }} {{ fn () => $count }} @endforeach`},
		{"Counter::$count", `{{ collect()->map(fn ($x) => $x + «$count») }}{{ collect()->map(function ($x) use («$count») { return «$count»; }) }}{{ collect()->map(fn ($count) => $count) }}`},
		{"Counter::$count", `{{ «$count» }}@php($count = 1){{ $count }} {{ $counts }} $count`},
		{"Counter::$count", `{{ «$count» }}@php(«$count» += 1){{ «$count» }}`},
		{"Counter::$message", `{{ «$message» }}@error('x') {{ $message }} @error('y') {{ $message }} @enderror {{ $message }} @enderror {{ «$message» }} @enderror`},
		{"Counter::$message", "@php\n$f = fn () => «$message»;\n@endphp\n@error('x') {{ $message }} @enderror {{ «$message» }}"},
		// What a tag gives.
		{"Counter::$count", `<livewire:counter :«count»="1" /><livewire:counter «count»="1" wire:model="«count»" /><livewire:other :count="1" /><livewire:gone :count="1" /><x-a :count="1" />`},
		{"Counter::$openAll", `<livewire:counter :«open-all»="1" :«openAll»="2" ::open-all="1" />@livewire('counter', ['«open-all»' => 1, '«openAll»' => 2, ...$x])`},
		{"Counter::$count", `<livewire:dynamic-component component="counter" :«count»="1" /><livewire:dynamic-component :is="$x" :count="1" />`},
		{"Counter::$count", `@livewire('counter', ['«count»' => 1, 'count2' => 1], key('count'))@livewire(\App\Livewire\Counter::class, ['«count»' => 1])@livewire($x, ['count' => 1])@livewire('other', ['count' => 1])@livewire('counter', $count2)@livewire('counter')`},
		{"Counter::$owner", `<livewire:counter :owner="1" /> {{ «$owner» }}`},
		{"Counter::mount/owner", `<livewire:counter :«owner»="1" /><livewire:child :«owner»="1" /> {{ $owner }} <b wire:model="owner">`},
		{"Counter::mount/start", `<livewire:counter «start»="1" :$start2 /> @livewire('counter', ['«start»' => 1]) $wire.start`},
	} {
		v := usedBy(t, false, "Counter")
		src, want := marked(c.view)
		m := memberOf(t, v, c.member)
		uses := v.Uses("file:///v.blade.php", src, m)
		got := placesOf(src, uses)
		if !slices.Equal(got, want) {
			t.Errorf("%s in %s:\n got %v\nwant %v", c.member, c.view, got, want)
		}
		for _, u := range uses {
			if u.Unsure != "" {
				t.Errorf("%s in %s: unsure: %s", c.member, c.view, u.Unsure)
			}
		}
	}
}

// replace is a view after a rename.
func replace(src string, uses []Use, name string) string {
	lines := blade.NewLines(src)
	slices.SortFunc(uses, func(a, b Use) int {
		return lines.Offset(b.Range.Start.Line, b.Range.Start.Character) - lines.Offset(a.Range.Start.Line, a.Range.Start.Character)
	})
	for _, u := range uses {
		src = src[:lines.Offset(u.Range.Start.Line, u.Range.Start.Character)] + u.Write(name) + src[lines.Offset(u.Range.End.Line, u.Range.End.Character):]
	}
	return src
}

func TestUsesAreWrittenAsTheyWere(t *testing.T) {
	for _, c := range []struct{ member, name, before, after string }{
		{"Counter::$count", "totalSum", `{{ $count }} {{ "${count}" }} {{ $this->count }} <b wire:model="count.x">`, `{{ $totalSum }} {{ "${totalSum}" }} {{ $this->totalSum }} <b wire:model="totalSum.x">`},
		{"Counter::$count", "totalSum", `<livewire:counter :count="1" />@livewire('counter', ['count' => 1])`, `<livewire:counter :total-sum="1" />@livewire('counter', ['totalSum' => 1])`},
		{"Counter::$openAll", "shut", `<livewire:counter :open-all="1" />@livewire('counter', ['open-all' => 1])`, `<livewire:counter :shut="1" />@livewire('counter', ['shut' => 1])`},
		// `:$count` is short for `:count="$count"`.
		{"Counter::$count", "total", `<x-card :$count /><livewire:other :$count />`, `<x-card :count="$total" /><livewire:other :count="$total" />`},
		{"Counter::$openAll", "total", `<x-card :$openAll />`, `<x-card :open-all="$total" />`},
		{"Counter::$count", "total", `<livewire:counter :$count />`, `<livewire:counter :$total />`},
		{"Counter::mount/start", "first", `<livewire:counter :$start />`, `<livewire:counter :first="$start" />`},
	} {
		v := usedBy(t, false, "Counter")
		if got := replace(c.before, v.Uses("file:///v.blade.php", c.before, memberOf(t, v, c.member)), c.name); got != c.after {
			t.Errorf("%s to %s:\n got %s\nwant %s", c.member, c.name, got, c.after)
		}
	}
}

func TestUsesThatMayBeSomethingElse(t *testing.T) {
	for _, c := range []struct {
		member, view string
		passed       bool
		components   []string
		why          string // of the uses that are unsure
		unsure, sure int
	}{
		{member: "Counter::$count", view: `<b wire:model="count">{{ $count }}{{ $this->count }}</b>`, components: []string{"Counter", "Other"}, why: "another component", unsure: 3},
		{member: "Counter::$count", view: `<b wire:model="count">{{ $count }}{{ $this->count }}</b>`, components: []string{"Other", "Counter"}, why: "another component", unsure: 3},
		{member: "Counter::$count", view: `<b wire:model="count">{{ $count }}</b>`, components: []string{"Counter", "Child"}, sure: 2},
		{member: "Other::$only", view: `<b wire:model="only">{{ $only }}</b>`, components: []string{"Counter", "Other"}, sure: 2},
		{member: "Other::$count", view: `<b wire:model="count">{{ $count }}{{ $this->count }}</b>`, components: []string{"Counter"}},
		{member: "Counter::$count", view: `<b wire:model="count">{{ $count }}</b>`, components: []string{"Counter"}, passed: true, why: "passes it", unsure: 1, sure: 1},
		{member: "Counter::$count", view: `@if ($x) @php($count = 1) @endif {{ $count }}`, components: []string{"Counter"}, why: "another value", unsure: 1},
		{member: "Counter::$count", view: `@php($count ??= 1)`, components: []string{"Counter"}, why: "another value", unsure: 1},
		{member: "Counter::$count", view: `@include('x', compact('a', 'count'))`, components: []string{"Counter"}, why: "compact()", unsure: 1},
		{member: "Saves::save", view: `<b x-data="{ save() {}, b: 1 }" wire:click="save" @click="$wire.save()">`, components: []string{"Counter"}, why: "Alpine", unsure: 1, sure: 1},
		{member: "Counter::$count", view: `<b x-data="{ get count() {} }" wire:click="save(count)">`, components: []string{"Counter"}, why: "Alpine", unsure: 1},
		{member: "Counter::$count", view: `<b x-data="{ a: $wire.count, b: 'count', c: { count: 1 } }" wire:click="save(count)">`, components: []string{"Counter"}, sure: 2},
		{member: "Counter::$count", view: `<template x-for="(count, i) in count"><b wire:click="save(count)">`, components: []string{"Counter"}, why: "Alpine", unsure: 1},
		{member: "Counter::$count", view: strings.Repeat("<x-a>", maxEnclosing+1) + `<b wire:click="save(count)">`, components: []string{"Counter"}, why: "Alpine", unsure: 1},
		{member: "Counter::$count", view: `<x-gone><b wire:click="save(count)"></x-gone>`, components: []string{"Counter"}, sure: 1},
		{member: "Counter::$count", view: `<x-menu><b wire:click="save(count)"></x-menu>`, components: []string{"Counter"}, why: "Alpine", unsure: 1},
	} {
		v := usedBy(t, c.passed, c.components...)
		v.Components = templates{views: map[string]string{"menu": ""}}
		read := v.Read
		v.Read = func(uri string) string {
			if uri == "component:menu" {
				return `<div x-data="{ count: 1 }">{{ $slot }}</div>`
			}
			return read(uri)
		}
		unsure, sure := 0, 0
		for _, u := range v.Uses("file:///v.blade.php", c.view, memberOf(t, v, c.member)) {
			if u.Unsure == "" {
				sure++
			} else if unsure++; !strings.Contains(u.Unsure, c.why) {
				t.Errorf("%s: %q, want %q", c.view, u.Unsure, c.why)
			}
		}
		if unsure != c.unsure || sure != c.sure {
			t.Errorf("%s in %s of %v: %d unsure and %d sure, want %d and %d", c.member, c.view, c.components, unsure, sure, c.unsure, c.sure)
		}
	}
}

func TestNamesAUseCantTake(t *testing.T) {
	const view = `<b x-data="{ open: 1 }" wire:click="save(count)" @click="$wire.count">{{ $count }} {{ $sum }}</b><i wire:click="delete">`
	for _, c := range []struct{ member, name, why string }{
		{"Counter::$count", "total", ""},
		{"Counter::$count", "open", "Alpine"},
		{"Counter::$count", "sum", "already used in the view"},
		{"Counter::$count", "refs", "Livewire's own"},
		{"Counter::$count", "true", "word of JavaScript"},
		{"Counter::$count", "new", "word of JavaScript"},
		{"Counter::delete", "new", ""},
		{"Counter::delete", "set", "Livewire's own"},
	} {
		v := usedBy(t, false, "Counter")
		why := ""
		for _, u := range v.Uses("file:///v.blade.php", view, memberOf(t, v, c.member)) {
			if w := u.Taken(c.name); why == "" {
				why = w
			}
		}
		if (why == "") != (c.why == "") || !strings.Contains(why, c.why) {
			t.Errorf("%s to %s: %q, want %q", c.member, c.name, why, c.why)
		}
	}
}

func TestUsesInAViewNothingRenders(t *testing.T) {
	v := usedBy(t, false, "Counter")
	const view = `<b wire:click="save">{{ $this->save() }}</b><livewire:counter :count="1" />`
	v.Renderers = func(string) []*symbols.Symbol { return nil }
	if uses := v.Uses("file:///v.blade.php", view, memberOf(t, v, "Saves::save")); len(uses) != 0 {
		t.Errorf("a method: %+v", uses)
	}
	if uses := v.Uses("file:///v.blade.php", view, memberOf(t, v, "Counter::$count")); len(uses) != 1 {
		t.Errorf("a tag's attribute: %+v", uses)
	}
	v = usedBy(t, false, "Counter")
	v.Given = nil
	v.Custom = func() *blade.Custom { return nil }
	if uses := v.Uses("file:///v.blade.php", `{{ $count }}{{ $this->count }}`, memberOf(t, v, "Counter::$count")); len(uses) != 1 {
		t.Errorf("a variable from anywhere: %+v", uses)
	}
	v.Renderers, v.Sources = nil, nil
	if uses := v.Uses("file:///v.blade.php", view+`@livewire('counter', ['count' => 1])`, memberOf(t, v, "Counter::$count")); len(uses) != 0 {
		t.Errorf("with nothing known: %+v", uses)
	}
}

func TestMayUse(t *testing.T) {
	v := usedBy(t, false, "Counter")
	for member, want := range map[string]bool{"Counter::$openAll": true, "Counter::$count": false} {
		if got := memberOf(t, v, member).MayUse(`<livewire:counter :open-all="1" :count="1" />`); got != want {
			t.Errorf("%s: %v", member, got)
		}
	}
}

func TestPHPUses(t *testing.T) {
	for _, c := range []struct{ member, body string }{
		{"Counter::$count", `protected $rules = ['«count»' => 'required', '«count».*' => 'count', 'filters.count' => '', "«count»" => '', $x => '', 'x'];`},
		{"Counter::$count", `protected $messages = ['«count».required' => 'count']; protected $queryString = ['«count»', 'x' => 'count', '«count»' => ['as' => 'count']];`},
		{"Counter::$count", `public function rules() { if ($a) { return ['«count»' => 'x']; } $f = function () { return ['count' => 1]; }; return $x; } public function other() { return ['count' => 1]; }`},
		{"Counter::$count", `public function x() { $this->reset('«count»', ['«count»', 'x' => 'count']); $this->validateOnly('«count»', ['«count»' => '']); $this->addError('«count»', 'count'); }`},
		{"Counter::$count", `public function x() { $this->validate(['«count»' => ''], ['«count».required' => '']); $this->fill(['«count»' => 1]); $this->other('count'); $this->reset(); $this->reset($count); $x->reset('count'); }`},
		{"Counter::$count", `#[\Livewire\Attributes\Validate(['«count»' => 'x', '«count».*' => 'y'])] public $y; #[Other(['count' => 1])] #[Other] public $z;`},
		{"PostForm::$title", `public function x() { $this->form->reset('«title»'); $this->reset('form.«title»', 'title'); (new Helper)->reset('title'); $this->x()->form->reset('title'); $h = new Helper; $h->reset('title'); } protected $rules = ['form.«title»' => ''];`},
		{"Saves::save", `protected $listeners = ['saved' => '«save»', 'save', 'x' => 'Save2']; public function getListeners() { return ['a' => '«save»']; }`},
		{"Counter::$count", `public function x() { $data = $this->validate(['«count»' => '']); $data['«count»']; $data['x']['count']; $data[0]; $data = $x->all(); $data['count']; }`},
		{"Counter::$count", `public function x() { $data = $this->validate(); $f = fn () => $data['«count»']; $this->only(['«count»'])['«count»']; [$a] = $this->all(); $this->reset()['count']; } public function y($data) { $data['count']; }`},
		{"PostForm::$title", `public function x() { $data = $this->form->validate(); $data['«title»']; $this->validate()['form']['title']; $data['count']; }`},
		{"Counter::$secret", `protected $rules = ['secret' => ''];`},
	} {
		v := usedBy(t, false, "Counter")
		text := "<?php\nnamespace App\\Livewire;\n$rules = ['count' => 1];\nclass Counter extends \\Livewire\\Component { " + c.body + " }\nclass Helper { public $rules = ['count' => 1]; }\n"
		src, want := marked(text)
		if got := placesOf(src, v.PHPUses(src, memberOf(t, v, c.member))); !slices.Equal(got, want) {
			t.Errorf("%s in %s:\n got %v\nwant %v", c.member, c.body, got, want)
		}
	}
	// In a trait, and in the class a view starts with.
	v := usedBy(t, false, "Counter")
	src, want := marked("<?php\nnamespace App\\Livewire;\ntrait Saves { protected $listeners = ['a' => '«save»']; }")
	if got := placesOf(src, v.PHPUses(src, memberOf(t, v, "Saves::save"))); !slices.Equal(got, want) {
		t.Errorf("a trait: %v, want %v", got, want)
	}
}

func TestLinks(t *testing.T) {
	v := usedBy(t, false, "Counter")
	for name, want := range map[string]string{
		"Counter::$count":             "$count updatedCount",
		"Child::$count":               "$count updatedCount",
		"Counter::$openAll":           "$openAll updatedOpenAll",
		"Counter::$filters":           "$filters updatingFilters",
		"PostForm::$title":            "$title updatedTitle",
		"Counter::$secret":            "$secret",
		"Counter::delete":             "delete",
		"Counter::updatedCount":       "updatedCount",
		"Counter::total":              "total $total",
		"Counter::$total":             "total $total",
		"Counter::$heading":           "$heading getHeadingProperty",
		"Counter::getHeadingProperty": "$heading getHeadingProperty (it is read as `$this->heading`: rename that instead)",
		"Saves::shared":               "shared (`$this->shared`, which shared() is read as, can't be followed from here)",
	} {
		member, links, blocked := v.Links(v.Index.Lookup(`App\Livewire\` + name))
		got := member.Name
		for _, l := range links {
			got += " " + l.Symbol.Name
		}
		if blocked != "" {
			got += " (" + blocked + ")"
		}
		if got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	_, links, _ := v.Links(v.Index.Lookup(`App\Livewire\Counter::$count`))
	at := textpos.Range{Start: textpos.Position{Character: 10}, End: textpos.Position{Character: 22}}
	if part := links[0].Part(at); part.Start.Character != 17 || part.End.Character != 22 || links[0].Write("total_sum") != "TotalSum" {
		t.Errorf("updatedCount: %+v, %s", part, links[0].Write("total_sum"))
	}
	if got := links[0].Renamed("total_sum"); got != "updatedTotalSum" {
		t.Errorf("updatedCount follows $total_sum as %s", got)
	}
	_, links, _ = v.Links(v.Index.Lookup(`App\Livewire\Counter::$heading`))
	if part := links[0].Part(textpos.Range{End: textpos.Position{Character: len("getHeadingProperty")}}); part.Start.Character != 3 || part.End.Character != 10 {
		t.Errorf("getHeadingProperty: %+v", part)
	}
	if got := links[0].Renamed("title"); got != "getTitleProperty" {
		t.Errorf("getHeadingProperty follows $title as %s", got)
	}
	_, links, _ = v.Links(v.Index.Lookup(`App\Livewire\Counter::total`))
	if links[0].Write("total_sum") != "total_sum" {
		t.Errorf("$this->total: %s", links[0].Write("total_sum"))
	}
	if got := links[0].Renamed("total_sum"); got != "total_sum" {
		t.Errorf("$this->total follows total_sum() as %s", got)
	}
	orphan := &symbols.Symbol{Name: "$x", Kind: symbols.KindProperty, ParentFQN: `App\Livewire\Counter`, Flags: symbols.FlagVirtual}
	if member, links, blocked := v.Links(orphan); member != orphan || links != nil || blocked != "" {
		t.Errorf("a virtual property that isn't computed: %v %v %q", member, links, blocked)
	}
}

func TestIsMember(t *testing.T) {
	v := usedBy(t, false, "Counter")
	for name, want := range map[string]bool{
		"Counter::$count": true, "Saves::save": true, "PostForm::$title": true, "Helper::save": false, "Counter": false,
	} {
		if got := v.IsMember(v.Index.Lookup(`App\Livewire\` + name)); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if (*Views)(nil).IsMember(v.Index.Lookup(`App\Livewire\Counter::$count`)) || v.IsMember(nil) || v.IsMember(&symbols.Symbol{Kind: symbols.KindMethod, ParentFQN: "Gone"}) {
		t.Error("a member of nothing")
	}
	if !v.NamesItsMembers("file:///app/Counter.php") || v.NamesItsMembers("file:///gone.php") {
		t.Error("NamesItsMembers")
	}
}

func TestMemberAt(t *testing.T) {
	for view, want := range map[string]string{
		`<b wire:click="sa‸ve">`:                            `App\Livewire\Saves::save save`,
		`<b wire:model="form.ti‸tle">`:                      `App\Livewire\PostForm::$title title`,
		`<livewire:counter :co‸unt="1" />`:                  `App\Livewire\Counter::$count count`,
		`{{ $co‸unt }}`:                                     `App\Livewire\Counter::$count $count`,
		`{{ ‸$count }}`:                                     `App\Livewire\Counter::$count $count`,
		`{{ $count‸ }}`:                                     `App\Livewire\Counter::$count $count`,
		`@foreach ($a as $count) {{ $co‸unt }} @endforeach`: "",
		`<b wire:model="filters.co‸unt">`:                   "",
		`<b wire:click="$ref‸resh">`:                        "",
		`<livewire:counter :ow‸ner="1" />`:                  "",
		`{{ $no‸pe }}`:                                      "",
		`{{ co‸unt() }}`:                                    "",
		`<p>$co‸unt</p>`:                                    "",
		`‸`:                                                 "",
	} {
		v := usedBy(t, false, "Counter")
		src, pos := cursor(t, view)
		sym, at, ok := v.MemberAt("file:///v.blade.php", src, pos)
		got := ""
		if ok {
			got = sym.FQN + " " + src[at.Start.Character:at.End.Character]
		}
		if got != want {
			t.Errorf("%s: %q, want %q", view, got, want)
		}
	}
	if _, _, ok := (*Views)(nil).MemberAt("", "", textpos.Position{}); ok {
		t.Error("without Livewire")
	}
	if _, ok := variableAt("$a", 9); ok {
		t.Error("past the end")
	}
}

// Two new components say the same, so their classes share a name: each has
// its own members.
func TestUsesOfComponentsThatAreAlike(t *testing.T) {
	const view = "<?php\nnew class extends \\Livewire\\Component { public int $count = 0; };\n?>\n<b wire:model=\"count\">{{ $count }}</b>"
	v := usedBy(t, false, "Counter")
	class, _ := ClassSource(view)
	const a, b = "file:///views/a.blade.php", "file:///views/b.blade.php"
	v.Index.IndexFile(a, class)
	v.Index.IndexFile(b, class)
	own := func(uri string) []*symbols.Symbol { return []*symbols.Symbol{ViewComponentClass(v.Index, uri)} }
	v.Renderers = own
	v.Given = func(uri, _ string) ([]*symbols.Symbol, bool) { return own(uri), false }
	var m Member
	for _, sym := range v.Index.GetFileSymbols(a) {
		if sym.Name == "$count" {
			m = Member{Symbol: sym, Family: v.Index.MemberFamily(sym)}
		}
	}
	if uses := v.Uses(a, view, m); len(uses) != 2 || !v.RendersFor(a, m) || !m.Unnamed() {
		t.Errorf("its own view: %+v", uses)
	}
	if uses := v.Uses(b, view, m); len(uses) != 0 || v.RendersFor(b, m) {
		t.Errorf("the other: %+v", uses)
	}
	if memberOf(t, v, "Counter::$count").Unnamed() {
		t.Error("a class with a name")
	}
}
