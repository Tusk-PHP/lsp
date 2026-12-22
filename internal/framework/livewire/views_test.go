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

const (
	counterURI = "file:///app/app/Livewire/Counter.php"
	formURI    = "file:///app/app/Livewire/PostForm.php"
	viewURI    = "file:///app/resources/views/livewire/counter.blade.php"
)

const counterClass = `<?php
namespace App\Livewire;

use Livewire\Attributes\Computed;
use Livewire\Attributes\Locked;
use Livewire\Component;

class Counter extends Component
{
    use Pages;

    public PostForm $form;
    public int $count = 0;
    #[Locked]
    public int $owner = 0;
    protected string $token = '';
    public static int $made = 0;
    public array $filters = ['status' => '', 'range' => ['from' => null, 'to' => null], 3 => 'x'];
    /** @var array{city: string, geo: array{lat: float}} */
    public array $address = [];
    /** @var PostForm[] */
    public array $forms = [];

    /** Saves the counter. */
    public function save(int $id, string $name = ''): void {}
    public function clear() {}
    protected function guard() {}
    private function secret() {}
    public static function make() {}
    public function mount() {}
    public function updatedCount() {}
    public function render() {}
    public function __invoke() {}
    #[Computed]
    public function total(): int { return 1; }
}
`

func testViews(t testing.TB, component string) *Views {
	t.Helper()
	files := map[string]string{
		"file:///app/vendor/livewire/livewire/src/Component.php": "<?php\nnamespace Livewire;\nabstract class Component { public $fromLivewire; public function skipRender() {} public function __call($m, $p) {} public function __get($p) {} }\n",
		"file:///app/vendor/livewire/livewire/src/Form.php":      "<?php\nnamespace Livewire;\nclass Form { public function validate() {} }\n",
		formURI:                              "<?php\nnamespace App\\Livewire;\nuse Livewire\\Attributes\\Locked;\nclass PostForm extends \\Livewire\\Form {\n    public string $title = '';\n    public array $tags = ['main' => ''];\n    #[Locked] public int $id = 0;\n    protected $hidden;\n}\n",
		"file:///app/app/Livewire/Pages.php": "<?php\nnamespace App\\Livewire;\ntrait Pages { public function nextPage(int $by = 1) {} }\n",
		counterURI:                           component,
	}
	idx := symbols.NewIndex()
	for _, uri := range []string{"file:///app/vendor/livewire/livewire/src/Component.php", "file:///app/vendor/livewire/livewire/src/Form.php", "file:///app/app/Livewire/Pages.php", formURI, counterURI} {
		idx.IndexFile(uri, files[uri])
	}
	return &Views{
		Index: idx,
		Read:  func(uri string) string { return files[uri] },
		Component: func(uri string) (string, bool) {
			if uri == viewURI {
				return `App\Livewire\Counter`, true
			}
			return "", false
		},
		Resolver: resolve.NewEngine(idx).Resolver,
	}
}

// cursor takes the ‸ out of a view and returns its position.
func cursor(t testing.TB, view string) (string, textpos.Position) {
	t.Helper()
	at := strings.Index(view, "‸")
	if at < 0 {
		t.Fatalf("no cursor in %q", view)
	}
	src := strings.Replace(view, "‸", "", 1)
	line, col := blade.NewLines(src).Position(at)
	return src, textpos.Position{Line: line, Character: col}
}

func complete(t testing.TB, uri, view string) (labels []string, replaced string, ok bool) {
	t.Helper()
	v := testViews(t, counterClass)
	src, pos := cursor(t, view)
	found, ok := v.CompletionsAt(uri, src, pos)
	for _, item := range found.Items {
		labels = append(labels, item.Label)
	}
	line := strings.Split(src, "\n")[found.Range.Start.Line]
	return labels, line[found.Range.Start.Character:found.Range.End.Character], ok
}

var (
	actions    = []string{"save", "clear", "nextPage"}
	properties = []string{"form", "count", "owner", "filters", "address", "forms"}
)

func TestCompletionInAttributes(t *testing.T) {
	for _, tt := range []struct {
		view     string
		want     []string // all listed
		not      []string
		replaced string
	}{
		{`<button wire:click="‸">`, append([]string{"$refresh", "$set", "$toggle", "$dispatch", "$parent"}, actions...),
			[]string{"guard", "secret", "make", "mount", "updatedCount", "render", "__invoke", "skipRender", "total", "token"}, ""},
		{`<button wire:click="sa‸ve(1)">`, []string{"save"}, []string{"guard"}, "save"},
		{`<form wire:submit.prevent='sa‸'>`, actions, nil, "sa"},
		{`<input wire:keydown.enter.debounce.500ms="‸clear">`, actions, nil, "clear"},
		{`<button wire:click=cl‸>`, actions, nil, "cl"},
		{"<button class=\"x\"\n  wire:click = \"cl‸", actions, nil, "cl"},
		{"<button wire:click=\"cl‸\n<p class=\"x\">text</p>", actions, nil, "cl"},
		{`<button wire:click="save(1), cl‸">`, actions, nil, "cl"},
		{`<div wire:target="save, ‸">`, append([]string{"count"}, actions...), []string{"$refresh"}, ""},
		{`<button wire:click="$set('‸', 1)">`, properties, []string{"token", "made", "save", "fromLivewire"}, ""},
		{`<button wire:click="$set('co‸">`, properties, nil, "co"},
		{`<button wire:click="$toggle('form.‸')">`, []string{"title", "id"}, []string{"hidden", "count"}, ""},
		{`<button wire:click="$to‸">`, []string{"$toggle"}, nil, "$to"},
		{`<button wire:click="save(co‸)">`, properties, nil, "co"},
		{`<input wire:model="‸">`, properties, []string{"token", "made", "save", "total", "fromLivewire"}, ""},
		{`<input wire:model.live.debounce.250ms="cou‸nt">`, properties, nil, "count"},
		{`<input wire:model="form.ti‸">`, []string{"title", "tags", "id"}, []string{"hidden", "validate"}, "ti"},
		{`<input wire:model="form.tags.‸">`, []string{"main"}, nil, ""},
		{`<input wire:model="filters.‸">`, []string{"status", "range"}, []string{"3"}, ""},
		{`<input wire:model="filters.range.‸">`, []string{"from", "to"}, nil, ""},
		{`<input wire:model="address.‸">`, []string{"city", "geo"}, nil, ""},
		{`<input wire:model="address.geo.‸">`, []string{"lat"}, nil, ""},
		{`<input wire:model="forms.{{ $i }}.‸">`, []string{"title"}, nil, ""},
		{`<input wire:model="forms.0.‸">`, []string{"title"}, nil, ""},
		{`<input {{ $attributes->class(['a "b"']) }} @if($x) wire:model="‸" @endif>`, properties, nil, ""},
		{`<livewire:child wire:model="‸">`, properties, nil, ""},
		{`<x-input wire:model="‸" />`, properties, nil, ""},
		{`<div x-data="{ open: false }" @click="$wire.‸">`, append([]string{"count", "$refresh", "$set", "set"}, actions...), []string{"guard", "token"}, ""},
		{`<div x-init="await $wire.sa‸()">`, actions, nil, "sa"},
		{`<div x-on:click.outside="$wire.set('co‸', 1)">`, properties, nil, "co"},
		{`<div x-on:click="$wire.$set('co‸', 1)">`, properties, nil, "co"},
		{`<div @click="$wire.form.‸">`, []string{"title"}, []string{"hidden"}, ""},
		{`<div @click="$wire.call('‸')">`, actions, []string{"count", "$refresh"}, ""},
		{`<div @click="$wire?.‸">`, actions, nil, ""},
		{"<div x-data=\"{\n  // don't stop\n  /* it's fine */\n  go() { return /'/.test(x) && this.$wire.‸ }\n}\">", actions, nil, ""},
		{"<div x-data=\"{ a: `it's ${x}`, go() { $wire.‸ } }\">", actions, nil, ""},
		{`<button wire:click="in‸">`, actions, nil, "in"},
		{`<button wire:click="/[/']\/x/.test(a) && ‸">`, actions, nil, ""},
		{`<button wire:click="save(1 / 2), '\'', ‸">`, actions, nil, ""},
		{"<button wire:click=\"`it's {{ $a }}` + ‸\">", properties, nil, ""},
		{`<div @click="$wire['x' + 1], $wire.‸">`, actions, nil, ""},
		{`<div :class="$wire.‸">`, []string{"count"}, nil, ""},
		{`<x-foo ::class="$wire.‸">`, []string{"count"}, nil, ""},
	} {
		labels, replaced, ok := complete(t, viewURI, tt.view)
		if !ok {
			t.Errorf("%s: not Livewire's to complete", tt.view)
			continue
		}
		for _, w := range tt.want {
			if !slices.Contains(labels, w) {
				t.Errorf("%s: want %s in %v", tt.view, w, labels)
			}
		}
		for _, n := range tt.not {
			if slices.Contains(labels, n) {
				t.Errorf("%s: don't want %s", tt.view, n)
			}
		}
		if replaced != tt.replaced {
			t.Errorf("%s: replaces %q, want %q", tt.view, replaced, tt.replaced)
		}
	}
}

func TestCompletionIsQuiet(t *testing.T) {
	for _, view := range []string{
		`<button wire:click="save('‸')">`,
		`<button wire:click="$dispatch('‸')">`,
		`<button wire:click="$set('count', '‸')">`,
		`<button wire:click="$parent.‸">`,
		`<button wire:click="save(1) ‸">`,
		`<button wire:click="save(1‸)">`,
		`<button wire:click="save().‸">`,
		`<button wire:click="count.‸">`,
		`<input wire:model="{{ $name }}.‸">`,
		`<input wire:model="nope.‸">`,
		`<input wire:model="count.‸">`,
		`<input wire:model="$parent.‸">`,
		`<div wire:loading.class="‸">`,
		`<div wire:key="‸">`,
		`<div @click="‸">`,
		`<div @click="other.‸">`,
		`<div @click="$wire.count.‸">`,
		`<livewire:child wire:click="‸">`,
	} {
		if labels, _, _ := complete(t, viewURI, view); len(labels) > 0 {
			t.Errorf("%s: %v", view, labels)
		}
	}
	// Not Livewire's at all, so what answered before still does.
	for _, view := range []string{
		`<button wire:click="save({{ $post->‸ }})">`,
		`<button wire:click="save(@js($post->‸))">`,
		`<button wire:click="{{ $a->‸">`,
		`<button wire:click="save({!! $a->‸">`,
		`<input wire:model="form.{{ $a->‸">`,
		`<button wire:click="save(@j‸)">`,
		`<button wire:click="@‸">`,
		`<p>wire:click="‸"</p>`,
		`{{-- <button wire:click="‸"> --}}`,
		`<!-- <button wire:click="‸"> -->`,
		`<script>let a = '<b wire:click="‸">'</script>`,
		`<x-input :value="$wire.‸" />`,
		`<div class="‸">`,
		`<div ‸>`,
		`<div cl‸>`,
		`</div wire:‸>`,
		`<x-input w‸>`,
	} {
		if labels, _, ok := complete(t, viewURI, view); ok {
			t.Errorf("%s: answered %v", view, labels)
		}
	}
	other := "file:///app/resources/views/home.blade.php"
	if labels, _, _ := complete(t, other, `<button wire:click="‸">`); len(labels) > 0 {
		t.Errorf("a view with no component: %v", labels)
	}
}

func TestAttributeNames(t *testing.T) {
	names := []string{"wire:click", "wire:submit", "wire:model", "wire:key", "wire:loading", "wire:target", "wire:ignore", "wire:poll",
		"wire:navigate", "wire:dirty", "wire:offline", "wire:transition", "wire:replace", "wire:stream", "wire:show", "wire:text", "wire:cloak", "wire:ref"}
	for _, view := range []string{`<div wire:‸>`, `<div w‸>`, `<x-foo wire:‸ />`, `<div class="a" wire:m‸odel="x">`, "<div wire:‸\n<p>"} {
		// Names don't depend on the component.
		labels, _, ok := complete(t, "file:///app/resources/views/home.blade.php", view)
		if !ok {
			t.Errorf("%s: no answer", view)
		}
		for _, n := range names {
			if !slices.Contains(labels, n) {
				t.Errorf("%s: want %s in %v", view, n, labels)
			}
		}
	}
	v := testViews(t, counterClass)
	inserts := func(view string) map[string]string {
		src, pos := cursor(t, view)
		found, _ := v.CompletionsAt(viewURI, src, pos)
		out := map[string]string{}
		for _, item := range found.Items {
			out[item.Label] = item.Insert
			if item.Doc == "" {
				t.Errorf("%s says nothing", item.Label)
			}
		}
		return out
	}
	if got := inserts(`<div wire:‸>`); got["wire:click"] != `wire:click="$1"` || got["wire:cloak"] != "wire:cloak" {
		t.Errorf("inserts: %v", got)
	}
	if got := inserts(`<div wire:‸="x">`); got["wire:click"] != "wire:click" {
		t.Errorf("a value is there already: %v", got)
	}
	// Modifiers aren't names.
	if labels, _, ok := complete(t, viewURI, `<div wire:model.‸>`); !ok || len(labels) > 0 {
		t.Errorf("after a dot: %v %v", labels, ok)
	}
	v.Index = symbols.NewIndex()
	src, pos := cursor(t, `<div wire:‸>`)
	if _, ok := v.CompletionsAt(viewURI, src, pos); ok {
		t.Error("a project without Livewire")
	}
}

func TestTargets(t *testing.T) {
	for view, want := range map[string]string{
		`<button wire:click="sa‸ve(1)">`:                           `App\Livewire\Counter::save`,
		`<button wire:click="save‸">`:                              `App\Livewire\Counter::save`,
		`<button wire:click="SAVE‸">`:                              `App\Livewire\Counter::save`,
		`<button wire:click="clear, sa‸ve(1)">`:                    `App\Livewire\Counter::save`,
		`<button wire:click="next‸Page">`:                          `App\Livewire\Pages::nextPage`,
		`<button wire:click="open ? save‸(1) : clear()">`:          `App\Livewire\Counter::save`,
		`<button wire:click="save('a)b', {{ $x["y"] }}), cle‸ar">`: `App\Livewire\Counter::clear`,
		`<button wire:click="save(cou‸nt)">`:                       `App\Livewire\Counter::$count`,
		`<button wire:click="count‸ = 3">`:                         `App\Livewire\Counter::$count`,
		`<button wire:click="$set('cou‸nt', 1)">`:                  `App\Livewire\Counter::$count`,
		`<button wire:click="$set('form.ti‸tle', 1)">`:             `App\Livewire\PostForm::$title`,
		`<button wire:click="$wire.sa‸ve(1)">`:                     `App\Livewire\Counter::save`,
		`<div wire:target="save, cou‸nt">`:                         `App\Livewire\Counter::$count`,
		`<div wire:poll.5s="cle‸ar">`:                              `App\Livewire\Counter::clear`,
		`<div wire:show="cou‸nt > 1">`:                             `App\Livewire\Counter::$count`,
		`<input wire:model="fo‸rm.title">`:                         `App\Livewire\Counter::$form`,
		`<input wire:model="form.tit‸le">`:                         `App\Livewire\PostForm::$title`,
		`<input wire:model="form['tit‸le']">`:                      `App\Livewire\PostForm::$title`,
		`<input wire:model="forms.{{ $i }}.tit‸le">`:               `App\Livewire\PostForm::$title`,
		`<input wire:model="address.ci‸ty">`:                       `App\Livewire\Counter::$address`,
		`<div @click="$wire.sa‸ve(1)">`:                            `App\Livewire\Counter::save`,
		`<div x-show="$wire.cou‸nt === 1">`:                        `App\Livewire\Counter::$count`,
		`<div x-init="$wire['cou‸nt'] = 1">`:                       `App\Livewire\Counter::$count`,
		`<div x-init="$wire.get('cou‸nt')">`:                       `App\Livewire\Counter::$count`,
		`<div x-init="$wire.$watch('cou‸nt', v => v)">`:            `App\Livewire\Counter::$count`,
		`<div x-init="$wire.$call('sa‸ve')">`:                      `App\Livewire\Counter::save`,
		`<div x-data="{ a: $wire.entangle('cou‸nt').live }">`:      `App\Livewire\Counter::$count`,
		`<div x-data="{ a: [...$wire.fil‸ters] }">`:                `App\Livewire\Counter::$filters`,
	} {
		v := testViews(t, counterClass)
		src, pos := cursor(t, view)
		got, ok := v.TargetAt(viewURI, src, pos)
		if !ok || got.Symbol == nil || got.Symbol.FQN != want {
			t.Errorf("%s: %+v, want %s", view, got.Symbol, want)
		}
	}
	for _, view := range []string{
		`<button wire:click="gua‸rd">`,
		`<button wire:click="sec‸ret()">`,
		`<button wire:click="ma‸ke()">`,
		`<button wire:click="skip‸Render()">`,
		`<button wire:click="nope‸()">`,
		`<button wire:click="cou‸nt()">`,
		`<button wire:click="$parent.sa‸ve()">`,
		`<button wire:click="save({ na‸me: 1 })">`,
		`<button wire:click="save('sa‸ve')">`,
		`<button wire:click="save(` + "`sa‸ve`" + `)">`,
		`<button wire:click="save(x.cou‸nt)">`,
		`<button wire:click="tr‸ue">`,
		`<button wire:click="save({{ $sa‸ve }})">`,
		`<input wire:model="tok‸en">`,
		`<input wire:model="ma‸de">`,
		`<input wire:model="form.hid‸den">`,
		`<input wire:model="form.{{ $x }}‸">`,
		`<input wire:model="$parent.cou‸nt">`,
		`<div @click="sa‸ve()">`,
		`<div @click="// $wire.sa‸ve()">`,
		`<div class="sa‸ve">`,
		`<div @click="$wire‸">`,
		`<livewire:child wire:click="sa‸ve">`,
		`<script>'<a wire:click="sa‸ve">'`,
		`<div wire:key="cou‸nt">`,
		`wire:click="sa‸ve"`,
	} {
		v := testViews(t, counterClass)
		src, pos := cursor(t, view)
		if got, ok := v.TargetAt(viewURI, src, pos); ok {
			t.Errorf("%s: %+v", view, got)
		}
	}
}

func TestTargetOfAnArrayKeyIsWhereItIsDeclared(t *testing.T) {
	v := testViews(t, counterClass)
	src, pos := cursor(t, `<input wire:model="filters.range.t‸o">`)
	got, ok := v.TargetAt(viewURI, src, pos)
	if !ok || got.Declared == nil || got.Declared.URI != counterURI {
		t.Fatalf("%+v", got)
	}
	lines := strings.Split(counterClass, "\n")
	rng := got.Declared.Range
	if key := lines[rng.Start.Line][rng.Start.Character:rng.End.Character]; key != "'to'" {
		t.Errorf("declared at %q", key)
	}
	if got.Symbol == nil || got.Symbol.Name != "$filters" {
		t.Errorf("symbol: %+v", got.Symbol)
	}
}

func TestDocumentedNames(t *testing.T) {
	v := testViews(t, counterClass)
	for view, want := range map[string]string{
		`<button wire:cl‸ick="save">`:           "wire:click",
		`<button wire:model.li‸ve="count">`:     "wire:model",
		`<button wire:igno‸re.self>`:            "wire:ignore",
		`<button wire:mouse‸enter="save">`:      "mouseenter",
		`<button wire:click="$refr‸esh">`:       "$refresh",
		`<button wire:click="$par‸ent.x()">`:    "$parent",
		`<div @click="$wire.s‸et('count', 1)">`: "$set",
		`<div @click="$wire.$dis‸patch('x')">`:  "$dispatch",
	} {
		src, pos := cursor(t, view)
		got, ok := v.TargetAt(viewURI, src, pos)
		if !ok || !strings.Contains(got.Doc, want) || got.Symbol != nil {
			t.Errorf("%s: %+v", view, got)
		}
	}
	for _, view := range []string{`<div cla‸ss="x">`, `<div wire:‸>`, `<div @cl‸ick="x">`, `<div @click="$wire.$no‸pe">`} {
		src, pos := cursor(t, view)
		if got, ok := v.TargetAt(viewURI, src, pos); ok {
			t.Errorf("%s: %+v", view, got)
		}
	}
}

func TestCalls(t *testing.T) {
	for view, want := range map[string]int{
		`<button wire:click="save(‸)">`:                      0,
		`<button wire:click="save(1, ‸)">`:                   1,
		`<button wire:click="save(1, ‸`:                      1,
		`<button wire:click="save('a,b', ‸)">`:               1,
		`<button wire:click="save([1, 2], { a: 1, b: ‸ })">`: 1,
		`<button wire:click="save({{ $a, $b }}, ‸)">`:        1,
		`<button wire:click="clear(), save(1, ‸)">`:          1,
		`<div @click="if (x) { $wire.save(x(1, 2), ‸) }">`:   1,
	} {
		v := testViews(t, counterClass)
		src, pos := cursor(t, view)
		m, arg, ok := v.CallAt(viewURI, src, pos)
		if !ok || m.Name != "save" || arg != want {
			t.Errorf("%s: %v argument %d %v, want %d", view, m, arg, ok, want)
		}
	}
	for _, view := range []string{
		`<button wire:click="save‸(1)">`,
		`<button wire:click="save(1)‸">`,
		`<button wire:click="save(other(‸))">`,
		`<button wire:click="guard(‸)">`,
		`<button wire:click="$set(‸)">`,
		`<button wire:click="[‸]">`,
		`<input wire:model="save(‸)">`,
		`<div @click="save(‸)">`,
		`<div wire:cl‸ick="save()">`,
		`<p>save(‸)</p>`,
	} {
		v := testViews(t, counterClass)
		src, pos := cursor(t, view)
		if m, _, ok := v.CallAt(viewURI, src, pos); ok {
			t.Errorf("%s: %v", view, m)
		}
	}
}

func TestNoViews(t *testing.T) {
	var v *Views
	if _, ok := v.CompletionsAt(viewURI, "", textpos.Position{}); ok {
		t.Error("completion")
	}
	if _, ok := v.TargetAt(viewURI, "", textpos.Position{}); ok {
		t.Error("target")
	}
	if _, _, ok := v.CallAt(viewURI, "", textpos.Position{}); ok {
		t.Error("call")
	}
	if got := v.Diagnose(viewURI, `<a wire:click="x">`); got != nil {
		t.Error("diagnose")
	}
	v = testViews(t, counterClass)
	if _, ok := v.CompletionsAt(viewURI, "<a>", textpos.Position{Line: 9}); ok {
		t.Error("a position past the end")
	}
}
