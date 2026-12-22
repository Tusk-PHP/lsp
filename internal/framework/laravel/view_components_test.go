package laravel

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func renderersOf(files map[string]string, view, variable string) (components, givers string, passed bool) {
	files = withLivewire(files)
	idx, data := symbols.NewIndex(), NewViewData("/app")
	for rel, src := range files {
		uri := "file:///app/" + rel
		data.IndexFile(uri, src)
		if class, ok := livewire.ClassSource(src); ok {
			idx.IndexFile(uri, class)
		} else if !strings.HasSuffix(rel, ".blade.php") {
			idx.IndexFile(uri, src)
		}
	}
	types := &ViewTypes{Index: idx, Data: data, Read: func(uri string) string { return files[strings.TrimPrefix(uri, "file:///app/")] }}
	names := func(classes []*symbols.Symbol) string {
		var out []string
		for _, c := range classes {
			name := c.Name
			if strings.HasSuffix(c.URI, ".blade.php") {
				name = c.URI[strings.LastIndexByte(c.URI, '/')+1:]
			}
			out = append(out, name)
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	uri := "file:///app/resources/views/" + view + ".blade.php"
	given, passed := types.Given(uri, variable)
	return names(types.Components(uri)), names(given), passed
}

func TestComponentsThatRenderAView(t *testing.T) {
	class := func(name, body string) string {
		return "<?php\nnamespace App\\Livewire;\nclass " + name + " extends " + body + "\n"
	}
	files := map[string]string{
		"app/Livewire/A.php":                        class("A", `\Livewire\Component { public $n; public function render() { return view('shared'); } }`),
		"app/Livewire/B.php":                        class("B", `\Livewire\Component { public $n; public function render() { return view('shared', ['n' => 1]); } }`),
		"app/Livewire/Heir.php":                     class("Heir", `A { }`),
		"app/Livewire/Own.php":                      class("Own", `A { public function render() { return view('own'); } }`),
		"app/Livewire/With.php":                     class("With", `\Livewire\Component { public function render() { return view('with'); } public function with() { return ['n' => 1]; } }`),
		"app/Http/C.php":                            "<?php\nnamespace App\\Http;\nclass C { function show() { return view('shared'); } }\n",
		"app/Providers/P.php":                       "<?php\nnamespace App\\Providers;\nclass P { function boot() { \\Illuminate\\Support\\Facades\\View::composer('composed', function ($view) { $view->with('n', 1); }); } }\n",
		"resources/views/shared.blade.php":          "@include('part')@include('told', ['n' => 1])@each('each', $items, 'item')",
		"resources/views/own.blade.php":             "@include('own')",
		"resources/views/with.blade.php":            "",
		"resources/views/part.blade.php":            "@include('part')",
		"resources/views/told.blade.php":            "",
		"resources/views/each.blade.php":            "",
		"resources/views/single-part.blade.php":     "",
		"resources/views/alone.blade.php":           "",
		"resources/views/composed.blade.php":        "",
		"resources/views/livewire/single.blade.php": "<?php\nnew class extends \\Livewire\\Component { public $n; };\n?>\n@include('single-part')",
	}
	for view, want := range map[string]struct {
		components, given string
		passed            bool
	}{
		"shared":          {"A B Heir", "A Heir", true},
		"own":             {"Own", "Own", false},
		"part":            {"A B Heir", "A Heir", true},
		"told":            {"A B Heir", "", true},
		"each":            {"", "", false},
		"with":            {"With", "", true},
		"alone":           {"", "", false},
		"composed":        {"", "", true},
		"livewire/single": {"single.blade.php", "single.blade.php", false},
		"single-part":     {"single.blade.php", "single.blade.php", false},
	} {
		components, given, passed := renderersOf(files, view, "n")
		if components != want.components || given != want.given || passed != want.passed {
			t.Errorf("%s: %q, $n from %q, %v; want %+v", view, components, given, passed, want)
		}
	}
	var none *ViewTypes
	if c, passed := none.Given("", ""); c != nil || passed || none.Components("") != nil {
		t.Error("without view data")
	}
	// A view in no directory of views has the component it declares.
	if o := NewViewData("/app").origins("file:///x.blade.php", "n"); !slices.Equal(o.views, []string{"file:///x.blade.php"}) || o.classes != nil {
		t.Errorf("a view elsewhere: %+v", o)
	}
}

// A partial of a component whose class is in its view is that component's.
func TestPartialOfASingleFileComponent(t *testing.T) {
	in := typedView(withLivewire(map[string]string{
		"resources/views/livewire/single.blade.php": "<?php\nnew class extends \\Livewire\\Component { public int $n = 0; };\n?>\n@include('part')",
		"resources/views/part.blade.php":            "{{ $n }}",
	}), "resources/views/part.blade.php")
	if in.This == "" || in.ThisOnly || typeOf(in, "n") != "int" {
		t.Errorf("%+v", in)
	}
}
