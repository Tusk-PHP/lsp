package livewire

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

func diagnose(t *testing.T, component, view string) []string {
	t.Helper()
	v := testViews(t, component)
	var out []string
	for _, d := range v.Diagnose(viewURI, view) {
		if d.Severity != rule.SeverityWarning {
			t.Errorf("severity of %+v", d)
		}
		out = append(out, string(d.Code)+" "+view[d.Span.Start:d.Span.End]+": "+d.Message)
	}
	return out
}

func TestDiagnoseReports(t *testing.T) {
	for view, want := range map[string]string{
		`<button wire:click="svae(1)">`:               "invalid-wire-action svae: Method `svae` not found on Livewire component `App\\Livewire\\Counter`",
		`<button wire:click="svae">`:                  "invalid-wire-action svae: ",
		`<form wire:submit.prevent="guard">`:          "invalid-wire-action guard: Method `App\\Livewire\\Counter::guard` is protected, so a view can't call it",
		`<form wire:keydown.enter="secret()">`:        "invalid-wire-action secret: Method `App\\Livewire\\Counter::secret` is private",
		`<a wire:click="make()">`:                     "invalid-wire-action make: Method `App\\Livewire\\Counter::make` is static",
		`<a wire:click="clear, svae({{ $x }}, 'a')">`: "invalid-wire-action svae: ",
		`<input wire:model="cuont">`:                  "invalid-wire-model cuont: Property `$cuont` not found on Livewire component `App\\Livewire\\Counter`",
		`<input wire:model.live="cuont.{{ $i }}">`:    "invalid-wire-model cuont: ",
		`<input wire:model="token">`:                  "invalid-wire-model token: Property `App\\Livewire\\Counter::$token` is protected, so a view can't bind it",
		`<input wire:model="made">`:                   "invalid-wire-model made: Property `App\\Livewire\\Counter::$made` is static",
		`<input wire:model="owner">`:                  "invalid-wire-model owner: Property `App\\Livewire\\Counter::$owner` is `#[Locked]`, so a view can't change it",
		`<input wire:model="form.titel">`:             "invalid-wire-model titel: Property `$titel` not found on Livewire form `App\\Livewire\\PostForm`",
		`<input wire:model="form.id">`:                "invalid-wire-model id: Property `App\\Livewire\\PostForm::$id` is `#[Locked]`",
		`<input wire:model="form.hidden">`:            "invalid-wire-model hidden: Property `App\\Livewire\\PostForm::$hidden` is protected",
	} {
		got := diagnose(t, counterClass, view)
		if len(got) != 1 || !strings.HasPrefix(got[0], want) {
			t.Errorf("%s:\n got %q\nwant %q", view, got, want)
		}
	}
}

func TestDiagnoseIsQuiet(t *testing.T) {
	for _, view := range []string{
		`<button wire:click="save(1)">`, `<button wire:click="SAVE">`, `<button wire:click="nextPage">`, `<button wire:click="clear, clear">`,
		`<button wire:click="$refresh">`, `<button wire:click="$set('nope', 1)">`, `<button wire:click="$parent.nope()">`, `<button wire:click="$js.nope">`,
		`<button wire:click="mount">`, `<button wire:click="count">`, `<button wire:click="set('a', 1)">`,
		`<button wire:click="nope = 1">`, `<button wire:click="nope.x()">`, `<button wire:click="a ? nope() : b">`, `<button wire:click="nope(">`, `<button wire:click="nope())">`,
		`<button wire:click="{{ $action }}">`, `<button wire:click="nope{{ $x }}">`, `<button wire:click="{{ $x }}nope()">`,
		`<button wire:click="@if($a) nope @endif">`, `<button wire:click="">`, `<button wire:click>`, `<button wire:click="nope`,
		`<button wire:custom="nope">`, `<div wire:target="nope">`, `<div wire:show="nope">`, `<div @click="$wire.nope()">`,
		`<livewire:child wire:click="nope">`,
		`<div x-data="{ nope() {} }"><button wire:click="nope()"></div>`,
		`<div x-data="menu"><button wire:click="nope()"></div>`,
		`<div x-data="menu()"><button wire:click="nope()"></div>`,
		`<div x-data="{ ...menu() }"><button wire:click="nope()"></div>`,
		`<div x-data="{ {{ $more }} }"><button wire:click="nope()"></div>`,
		`<div x-data="{ a: 1, @include('more') }"><button wire:click="nope()"></div>`,
		`<div x-data="{ a: {{ "><button wire:click="nope()"></div>`,
		`<div x-data="{ 'nope': 1 }"><button wire:click="nope()"></div>`,
		`<ul><template x-for="nope in items"><button wire:click="nope()"></template></ul>`,
		`{{-- <button wire:click="nope"> --}}`,
		`<input wire:model="count">`, `<input wire:model="form.title">`, `<input wire:model="filters.nope">`, `<input wire:model="forms.0.nope">`,
		`<input wire:model="{{ $name }}">`, `<input wire:model="form.{{ $name }}">`, `<input wire:model="no{{ $name }}">`, `<input wire:model="$parent.nope">`,
		`<input wire:model="fromLivewire">`, `<input wire:model="">`, `<input wire:model="a b">`, `<input wire:model="nope`,
	} {
		if got := diagnose(t, counterClass, view); len(got) != 0 {
			t.Errorf("%s: %q", view, got)
		}
	}
	// An x-data the rule can read, and that doesn't say the name, hides nothing.
	if got := diagnose(t, counterClass, `<div x-data="{ open: false }"><button wire:click="nope()"></div>`); len(got) != 1 {
		t.Errorf("a plain x-data: %q", got)
	}
}

func TestDiagnoseNeedsTheWholeComponent(t *testing.T) {
	const view = `<button wire:click="nope"><input wire:model="nope"><button wire:click="guard">`
	class := func(header, body string) string {
		return "<?php\nnamespace App\\Livewire;\n" + header + " {\n" + body + "\nprotected function guard() {}\n}\n"
	}
	if got := diagnose(t, class(`class Counter extends \Livewire\Component`, ""), view); len(got) != 3 {
		t.Errorf("a component read in full: %q", got)
	}
	for name, src := range map[string]string{
		"a parent not indexed":   class(`class Counter extends \Vendor\Base`, ""),
		"a trait not indexed":    class(`class Counter extends \Livewire\Component`, `use \Vendor\Missing;`),
		"a trait's trait":        class(`class Counter extends \Livewire\Component`, `use Outer;`) + "trait Outer { use \\Vendor\\Missing; }\n",
		"a subclass renders too": class(`class Counter extends \Livewire\Component`, "") + "class Other extends Counter {}\n",
		"an abstract component":  class(`abstract class Counter extends \Livewire\Component`, ""),
	} {
		if got := diagnose(t, src, view); len(got) != 0 {
			t.Errorf("%s: %q", name, got)
		}
	}
	magic := class(`class Counter extends \Livewire\Component`, "public function __call($m, $a) {}\npublic function __set($p, $v) {}")
	if got := diagnose(t, magic, view); len(got) != 0 {
		t.Errorf("__call and __set: %q", got)
	}
	form := class(`class Counter extends \Livewire\Component`, "public F $f;") + "class F extends \\Livewire\\Form { public function __get($p) {} }\nclass G extends \\Vendor\\Form {}\n"
	if got := diagnose(t, form, `<input wire:model="f.nope">`); len(got) != 0 {
		t.Errorf("a form with __get: %q", got)
	}
	v := testViews(t, counterClass)
	v.Component = func(string) (string, bool) { return `App\Livewire\Counter`, false }
	if got := v.Diagnose(viewURI, view); len(got) != 0 {
		t.Errorf("a component that isn't certain: %+v", got)
	}
}

// A computed property is read through `$this` only, and which of its methods
// may set it isn't known here.
func TestDiagnoseLeavesComputedPropertiesAlone(t *testing.T) {
	v := testViews(t, counterClass)
	AddComputedProperties(v.Index, counterURI)
	if got := v.Diagnose(viewURI, `<input wire:model="total">`); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	v.Custom = func() *blade.Custom { return &blade.Custom{Directives: map[string]bool{"money": true}} }
	if got := v.Diagnose(viewURI, `<a wire:click="save(@money($a)), svae">`); len(got) != 1 {
		t.Errorf("a directive of the project's: %+v", got)
	}
}

// A trait used by two of a component's classes is read once.
func TestDiagnoseWithATraitUsedTwice(t *testing.T) {
	src := "<?php\nnamespace App\\Livewire;\nabstract class Base extends \\Livewire\\Component { use Pages; }\nclass Counter extends Base { use Pages; }\n"
	if got := diagnose(t, src, `<a wire:click="nextPage"><a wire:click="nope">`); len(got) != 1 {
		t.Errorf("%q", got)
	}
}

// A single-file component's class is in the view, before the markup, and has
// no name to say.
func TestDiagnoseASingleFileComponent(t *testing.T) {
	view := "<?php\nnew class extends \\Livewire\\Component {\n    public int $n = 0;\n    public function add() {}\n    protected function guard() {}\n};\n?>\n" +
		`<div><button wire:click="add"><button wire:click="ad"><button wire:click="guard"><input wire:model="n"><input wire:model="m"></div>`
	v := testViews(t, counterClass)
	php, ok := ClassSource(view)
	if !ok {
		t.Fatal("no class")
	}
	v.Index.IndexFile(viewURI, php)
	class := ViewComponent(v.Index, viewURI)
	v.Component = func(string) (string, bool) { return class, true }
	var got []string
	for _, d := range v.Diagnose(viewURI, view) {
		got = append(got, d.Message)
	}
	want := []string{
		"Method `ad` not found on this view's Livewire component",
		"Method `guard` is protected, so a view can't call it",
		"Property `$m` not found on this view's Livewire component",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	at := strings.Index(view, `"add"`) + 2
	line, col := blade.NewLines(view).Position(at)
	if target, ok := v.TargetAt(viewURI, view, textpos.Position{Line: line, Character: col}); !ok || target.Symbol.URI != viewURI || target.Symbol.Range.Start.Line != 3 {
		t.Errorf("definition: %+v", target)
	}
}

// Nothing in a value may cost more than its length does: a value ten times
// longer takes about ten times as long, and all of these end at once.
func TestHostileViews(t *testing.T) {
	const n = 60000
	v := testViews(t, counterClass)
	start := time.Now()
	for name, view := range map[string]string{
		"nested brackets":   `<a wire:click="` + strings.Repeat("save(", n) + `">`,
		"nested arrays":     `<a wire:click="save(` + strings.Repeat("[", n) + strings.Repeat("]", n) + `)">`,
		"a long path":       `<input wire:model="form` + strings.Repeat(".title", n) + `">`,
		"many calls":        `<a wire:click="` + strings.Repeat("clear(), ", n) + `clear">`,
		"slashes":           `<a wire:click="` + strings.Repeat("= / ", n) + `">`,
		"strings":           `<a wire:click="` + strings.Repeat("'", n) + `">`,
		"escapes":           `<a wire:click="'` + strings.Repeat(`\\`, n) + `">`,
		"open templates":    `<a wire:click="` + strings.Repeat("`${", n) + `">`,
		"open echoes":       `<a wire:click="` + strings.Repeat("{{ ", n) + `">`,
		"many echoes":       `<a wire:click="` + strings.Repeat("{{ $a }}, ", n/4) + `">`,
		"many attributes":   `<a ` + strings.Repeat(`wire:click="clear({{ $a }})" `, n/4) + `>`,
		"many tags":         strings.Repeat(`<a wire:click="clear">`, n/4),
		"tags never closed": strings.Repeat(`<a wire:click=" `, n),
		"scopes":            strings.Repeat(`<a x-data="{ a: { b: {} } }" wire:click="clear">`, n/8),
		"comments":          `<a @click="` + strings.Repeat("/* ", n) + `">`,
		"scripts":           strings.Repeat("<script></", n),
		"open components":   strings.Repeat(`<x-a wire:click="nope">`, n/4) + strings.Repeat("</x-b>", n/4) + strings.Repeat("</x-a>", n/4),
	} {
		began := time.Now()
		v.Diagnose(viewURI, view)
		end := textpos.Position{Character: len(view) - 2}
		v.CompletionsAt(viewURI, view, end)
		v.TargetAt(viewURI, view, end)
		v.CallAt(viewURI, view, end)
		if took := time.Since(began); took > 5*time.Second {
			t.Errorf("%s: %v", name, took)
		} else if testing.Verbose() {
			t.Logf("%s: %d bytes in %v", name, len(view), took)
		}
	}
	t.Logf("all in %v", time.Since(start))
}

// templates are Blade components by name, each with its view's source; a
// name in classes is a class component's.
type templates struct {
	views   map[string]string
	classes map[string]bool
}

func (c templates) ComponentNames(string) []string { return nil }
func (c templates) ComponentsKnown() bool          { return true }
func (c templates) Component(name string) (blade.Component, bool) {
	if c.classes[name] {
		return blade.Component{Name: name, ClassFQN: "X", ViewURI: "component:" + name}, true
	}
	_, ok := c.views[name]
	return blade.Component{Name: name, ViewURI: "component:" + name}, ok
}

// A Blade component around a button may define what the button calls in an
// x-data of its own, which Livewire reads before the component.
func TestDiagnoseInsideBladeComponents(t *testing.T) {
	known := templates{
		classes: map[string]bool{"classy": true},
		views: map[string]string{
			"card":         `<div class="card"><x-icon /><x-missing-icon class="a" />{{ $slot }}</div>`,
			"documented":   `{{-- Takes an x-data of its own. --}}<div>{{ $slot }}{{-- x-data`,
			"icon":         `<svg></svg>`,
			"menu":         `<div x-data="{ open: false, nope() {} }">{{ $slot }}</div>`,
			"other":        `<div x-data="{ open: false }">{{ $slot }}</div>`,
			"list":         `<template x-for="nope in items">{{ $slot }}</template>`,
			"built":        `<div x-data="menu()">{{ $slot }}</div>`,
			"merged":       `<div {{ $attributes->merge(['x-data' => '{ nope() {} }']) }}>{{ $slot }}</div>`,
			"bound":        `<div x-bind="menu">{{ $slot }}</div>`,
			"wraps-menu":   `<x-menu>{{ $slot }}</x-menu>`,
			"wraps-other":  `<x-other>{{ $slot }}</x-other>`,
			"wraps-lost":   `<x-missing>{{ $slot }}</x-missing>`,
			"passes":       `<x-missing {{ $attributes }} />`,
			"directive":    `@component('menu') {{ $slot }} @endcomponent`,
			"loop":         `<x-loop>{{ $slot }}</x-loop>`,
			"empty":        ``,
			"flux::button": `<button {{ $attributes }}>{{ $slot }}</button>`,
		},
	}
	v := testViews(t, counterClass)
	v.Components = known
	read := v.Read
	v.Read = func(uri string) string {
		if name, ok := strings.CutPrefix(uri, "component:"); ok {
			return known.views[name]
		}
		return read(uri)
	}
	const button = `<button wire:click="nope()">`
	for view, want := range map[string]int{
		`<div>` + button + `</div>`:                                      1,
		`<x-card>` + button + `</x-card>`:                                1,
		`<x-documented>` + button + `</x-documented>`:                    1,
		`<x-other>` + button + `</x-other>`:                              1,
		`<x-wraps-other>` + button + `</x-wraps-other>`:                  1,
		`<x-loop>` + button + `</x-loop>`:                                1,
		`<x-icon wire:click="nope" />`:                                   1,
		`<flux:button wire:click="nope">Go</flux:button>`:                1,
		`<x-menu></x-menu>` + button:                                     1,
		`<x-menu />` + button:                                            1,
		`<x-menu><x-card></x-card></x-menu>` + button:                    1,
		`</x-card></x-menu>` + button:                                    1,
		`<x-menu>` + button + `</x-menu>`:                                0,
		`<x-menu><x-card><p>` + button + `</p></x-card></x-menu>`:        0,
		`<x-menu><x-card></x-menu>` + button:                             1,
		`<x-menu wire:click="nope" />`:                                   0,
		`<x-menu><x-slot:footer>` + button + `</x-slot:footer></x-menu>`: 0,
		`<x-card><x-slot name="footer">` + button + `</x-slot></x-card>`: 1,
		`<x-wraps-menu>` + button + `</x-wraps-menu>`:                    0,
		`<x-list>` + button + `</x-list>`:                                0,
		`<x-built>` + button + `</x-built>`:                              0,
		`<x-merged>` + button + `</x-merged>`:                            0,
		`<x-bound>` + button + `</x-bound>`:                              0,
		`<x-wraps-lost>` + button + `</x-wraps-lost>`:                    0,
		`<x-passes wire:click="nope" />`:                                 0,
		`<x-directive>` + button + `</x-directive>`:                      0,
		`<x-empty>` + button + `</x-empty>`:                              0,
		`<x-missing>` + button + `</x-missing>`:                          0,
		`<x-classy>` + button + `</x-classy>`:                            0,
		`<flux:modal>` + button + `</flux:modal>`:                        0,
		`<livewire:child>` + button + `</livewire:child>`:                0,
		`<vendor:thing>` + button + `</vendor:thing>`:                    0,
		`@component('menu') ` + button + ` @endcomponent`:                0,
		`<div x-bind="menu">` + button + `</div>`:                        0,
		strings.Repeat(`<x-card>`, 100) + button:                         0,
		// The component can shadow a method that is there but protected.
		`<x-missing><button wire:click="guard"></x-missing>`: 0,
		`<x-card><button wire:click="guard"></x-card>`:       1,
		// wire:model names a property, whatever Alpine defines.
		`<x-missing><input wire:model="nope"></x-missing>`: 1,
	} {
		if got := v.Diagnose(viewURI, view); len(got) != want {
			t.Errorf("%s: %d findings, want %d", view, len(got), want)
		}
	}
	v.Components = nil
	if got := v.Diagnose(viewURI, `<x-card>`+button+`</x-card>`); len(got) != 0 {
		t.Errorf("components that can't be looked up: %+v", got)
	}
}
