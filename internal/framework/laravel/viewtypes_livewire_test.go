package laravel

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const livewireVendor = "<?php\nnamespace Livewire;\nabstract class Component { public $fromLivewire; }\n"

// A view a Livewire component renders gets the component as `$this`, its
// public properties first, then the data render() passes; a controller
// rendering it too adds its data, not its properties. Data a Blade view
// passes on to a view it includes is typed as that view received it.
func TestLivewireViewIsTypedFromItsComponent(t *testing.T) {
	component := "file:///app/app/Livewire/Counter.php"
	componentSrc := `<?php
namespace App\Livewire;

use App\Models\Post;
use Livewire\Component;

class Counter extends Component
{
    public Post $post;
    public int $count = 0;
    public static int $made = 0;
    protected string $secret = '';

    public function render()
    {
        return view('livewire.counter', ['total' => 3]);
    }
}
`
	controller := "file:///app/app/Http/Controllers/CounterController.php"
	controllerSrc := `<?php
namespace App\Http\Controllers;

class CounterController
{
    public $ignored;

    public function show()
    {
        return view('livewire.counter', ['label' => 'Counter']);
    }
}
`
	view := "file:///app/resources/views/livewire/counter.blade.php"
	viewSrc := "<div>{{ $count }}</div>\n@include('partials.total', ['sum' => $total])\n"
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/vendor/livewire/livewire/src/Component.php", livewireVendor)
	idx.IndexFile("file:///app/app/Models/Post.php", "<?php\nnamespace App\\Models;\nclass Post {}\n")
	idx.IndexFile(component, componentSrc)
	idx.IndexFile(controller, controllerSrc)
	data := NewViewData("/app")
	data.IndexFile(component, componentSrc)
	data.IndexFile(controller, controllerSrc)
	data.IndexFile(view, viewSrc)
	types := &ViewTypes{Index: idx, Data: data, Resolver: resolve.NewEngine(idx).Resolver, Read: func(uri string) string {
		if uri == view {
			return viewSrc
		}
		return ""
	}}

	in := types.For(view)
	if in.This != `App\Livewire\Counter` {
		t.Errorf("$this: %q", in.This)
	}
	if in.ThisOnly {
		t.Error("a controller renders the view too")
	}
	if in.Complete {
		t.Error("a Livewire view's data is never complete")
	}
	var names []string
	for _, v := range in.Vars {
		names = append(names, v.Name)
	}
	if len(names) != 4 || names[0] != "post" || names[1] != "count" {
		t.Errorf("the public properties first, then the data passed: %v", names)
	}
	for name, want := range map[string]string{"post": `App\Models\Post`, "count": "int", "total": "int", "label": "string"} {
		if got := typeOf(in, name); got != want {
			t.Errorf("$%s = %q, want %q", name, got, want)
		}
	}

	if got := typeOf(types.For("file:///app/resources/views/partials/total.blade.php"), "sum"); got != "int" {
		t.Errorf("$sum, passed on from the Livewire view: %q", got)
	}

	vars := in.BladeVars()
	if len(vars) == 0 || vars[0] != (blade.Var{Name: "this", Type: `\App\Livewire\Counter`}) {
		t.Errorf("BladeVars should declare $this first: %v", vars)
	}
}

// A component with no public properties of its own still types `$this`;
// a single-file component's view is linked through the index.
func TestLivewireViewOfAComponentWithoutPropertiesAndOfASingleFileComponent(t *testing.T) {
	component := "file:///app/app/Livewire/Ping.php"
	componentSrc := "<?php\nnamespace App\\Livewire;\nclass Ping extends \\Livewire\\Component {}\n"
	single := "file:///app/resources/views/components/clock.blade.php"
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/vendor/livewire/livewire/src/Component.php", livewireVendor)
	idx.IndexFile(component, componentSrc)
	idx.IndexFile(single, "<?php\nnew class extends Livewire\\Component {\n    public int $hour = 0;\n};\n?>")
	data := NewViewData("/app")
	data.IndexFile(component, componentSrc)
	types := &ViewTypes{Index: idx, Data: data}

	if in := types.For("file:///app/resources/views/livewire/ping.blade.php"); in.This != `App\Livewire\Ping` || !in.ThisOnly || len(in.Vars) != 0 {
		t.Errorf("a component with no properties: %+v", in)
	}
	in := types.For(single)
	if in.This == "" || !in.ThisOnly || typeOf(in, "hour") != "int" {
		t.Errorf("a single-file component: %+v", in)
	}
}

func TestBladeVarsLeavesOutAVariableNamedThis(t *testing.T) {
	in := TypedInputs{Vars: []TypedVar{{Name: "this", Type: "int"}, {Name: "a", Type: "string"}}}
	if got := in.BladeVars(); len(got) != 1 || got[0].Name != "a" {
		t.Errorf("BladeVars: %v", got)
	}
}

func TestParseViewFileWithoutConventions(t *testing.T) {
	f := parseViewFile("file:///app/app/Livewire/Counter.php", "<?php\nnamespace App\\Livewire;\nclass Counter extends \\Livewire\\Component {}\n", nil)
	if len(f.renders) != 0 {
		t.Errorf("no convention, no render: %+v", f.renders)
	}
}

// A view is surely its component's only when nothing else renders it,
// includes it or names it.
func TestLivewireViewThatIsOnlyItsComponents(t *testing.T) {
	const view = "file:///app/resources/views/livewire/ping.blade.php"
	only := func(other, src string) bool {
		t.Helper()
		files := map[string]string{
			"file:///app/app/Livewire/Ping.php": "<?php\nnamespace App\\Livewire;\nclass Ping extends \\Livewire\\Component { public function render() { return view('livewire.ping'); } }\n",
			other:                               src,
		}
		idx, data := symbols.NewIndex(), NewViewData("/app")
		idx.IndexFile("file:///app/vendor/livewire/livewire/src/Component.php", livewireVendor)
		for uri, src := range files {
			idx.IndexFile(uri, src)
			data.IndexFile(uri, src)
		}
		in := (&ViewTypes{Index: idx, Data: data, Resolver: resolve.NewEngine(idx).Resolver, Read: func(uri string) string { return files[uri] }}).For(view)
		if in.This == "" {
			t.Errorf("%s: no component", src)
		}
		return in.ThisOnly
	}
	if !only("file:///app/app/Other.php", "<?php\nclass Other { public $a = 'something.else'; }\n") {
		t.Error("nothing else renders the view")
	}
	for uri, src := range map[string]string{
		"file:///app/app/Livewire/Pong.php":             "<?php\nnamespace App\\Livewire;\nclass Pong extends \\Livewire\\Component { public function render() { return view('livewire.ping'); } }\n",
		"file:///app/app/Other.php":                     "<?php\nclass Other { public $view = 'livewire.ping'; }\n",
		"file:///app/resources/views/home.blade.php":    "@include('livewire.ping')\n",
		"file:///app/resources/views/wrapped.blade.php": "@extends('livewire.ping')\n",
	} {
		if only(uri, src) {
			t.Errorf("only its component's, with %s", src)
		}
	}
	if (*ViewData)(nil).RenderedOnlyBy("a", "B") {
		t.Error("no view data")
	}
}
