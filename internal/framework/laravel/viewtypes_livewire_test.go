package laravel

import (
	"maps"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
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
	in := TypedInputs{Vars: []TypedVar{{Name: "this", Type: resolve.ResolvedType{FQN: "int"}}, {Name: "a", Type: resolve.ResolvedType{FQN: "string"}}}}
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

// typedView types a view of an app made of files, by their path in it.
func typedView(files map[string]string, view string) TypedInputs {
	idx, data := symbols.NewIndex(), NewViewData("/app")
	for rel, src := range files {
		uri := "file:///app/" + rel
		data.IndexFile(uri, src)
		if class, block := livewire.FunctionalClass(uri, src); class != nil {
			idx.IndexFile(uri, block)
			idx.DeclareClass(uri, class)
		} else if class, ok := livewire.ClassSource(src); ok {
			idx.IndexFile(uri, class)
		} else if !strings.HasSuffix(rel, ".blade.php") {
			idx.IndexFile(uri, src)
		}
	}
	types := &ViewTypes{Index: idx, Data: data, Resolver: resolve.NewEngine(idx).Resolver, Read: func(uri string) string {
		return files[strings.TrimPrefix(uri, "file:///app/")]
	}}
	return types.For("file:///app/" + view)
}

var livewireFiles = map[string]string{
	"vendor/livewire/livewire/src/Component.php": livewireVendor,
	"vendor/livewire/volt/src/Component.php":     "<?php\nnamespace Livewire\\Volt;\nabstract class Component extends \\Livewire\\Component {}\n",
	"vendor/laravel/LengthAwarePaginator.php":    "<?php\nnamespace Illuminate\\Pagination;\nclass LengthAwarePaginator { public function render($view = null) {} }\n",
	"vendor/laravel/Paginator.php":               "<?php\nnamespace Illuminate\\Pagination;\nclass Paginator { public function render($view = null) {} }\n",
	"app/Models/Post.php":                        "<?php\nnamespace App\\Models;\nclass Post { public static function first(): self {} }\n",
}

func withLivewire(files map[string]string) map[string]string {
	all := maps.Clone(livewireFiles)
	maps.Copy(all, files)
	return all
}

// The view gets what the component's with() returns, wherever it is written.
func TestLivewireWithIsTyped(t *testing.T) {
	const method = "public function with(): array { $f = function () { return ['no' => 1]; }; if ($x) { return ['post' => Post::first()]; } return ['size' => 3, 'a-b' => 1, ...$more]; }"
	for name, files := range map[string]map[string]string{
		"in the view":     {"resources/views/x.blade.php": "<?php\nuse App\\Models\\Post;\nnew class extends Livewire\\Component {\n" + method + "\n};\n?>\n<p></p>"},
		"in a class":      {"app/Livewire/X.php": "<?php\nnamespace App\\Livewire;\nuse App\\Models\\Post;\nclass Other { public function with() { return ['no' => 1]; } }\nclass X extends \\Livewire\\Component { public function render() { return view('x'); }\n" + method + "\n}\n"},
		"Volt's array":    {"resources/views/x.blade.php": "<?php\nuse App\\Models\\Post;\nuse function Livewire\\Volt\\{state, with};\nstate('a');\nwith(['post' => fn () => Post::first(), 'size' => 3]);\n?>\n"},
		"Volt's closure":  {"resources/views/x.blade.php": "<?php\nuse App\\Models\\Post;\nuse function Livewire\\Volt\\{state, with};\nstate('a');\nwith(fn () => ['post' => Post::first(), 'size' => 3]);\n?>\n"},
		"Volt's function": {"resources/views/x.blade.php": "<?php\nuse App\\Models\\Post;\nuse function Livewire\\Volt\\{state, with};\nstate('a');\nwith(function () { return ['post' => Post::first(), 'size' => 3]; });\n?>\n"},
		"Volt's names":    {"resources/views/x.blade.php": "<?php\nuse App\\Models\\Post;\nuse function Livewire\\Volt\\{state, with};\nstate('a');\nwith(post: Post::first(), size: 3);\n?>\n"},
		"Volt's pair":     {"resources/views/x.blade.php": "<?php\nuse App\\Models\\Post;\nuse function Livewire\\Volt\\{state, with};\nstate('a');\nwith('post', Post::first());\nwith('size', 3);\n?>\n"},
	} {
		in := typedView(withLivewire(files), "resources/views/x.blade.php")
		if post, size := typeOf(in, "post"), typeOf(in, "size"); in.This == "" || post != `App\Models\Post` || size != "int" {
			t.Errorf("%s: $this %q, $post %q, $size %q", name, in.This, post, size)
		}
		for _, v := range in.Vars {
			if v.Name == "no" || v.Name == "a-b" {
				t.Errorf("%s: $%s", name, v.Name)
			}
			if v.Name == "size" {
				site := v.Sites[0]
				src := withLivewire(files)[strings.TrimPrefix(site.URI, "file:///app/")]
				if line := strings.Split(src, "\n")[site.Line]; line[site.Col:site.EndCol] != "size" {
					t.Errorf("%s: $size is at %q", name, line[site.Col:site.EndCol])
				}
			}
		}
	}
}

// A property a file input is bound to holds what Livewire uploads.
func TestUploadsAreTyped(t *testing.T) {
	const file = `Livewire\Features\SupportFileUploads\TemporaryUploadedFile`
	in := typedView(withLivewire(map[string]string{
		"resources/views/x.blade.php": `<?php
new class extends Livewire\Component {
    public $photo;
    public $photos = [];
    public array $docs = [];
    public ?string $path;
    public $title;
    public $avatar;
    /** @var int */
    public $size;
};
?>
<input type="file" wire:model="photo"><input wire:model.live="photos" type="file" multiple><x-input type="file" multiple wire:model="docs" />
<input type="file" wire:model="path"><input type="text" wire:model="title"><input type="file" wire:model="form.x"><input type="file">
<input type="file" wire:model="size"><flux:input type="file" wire:model="avatar" />`,
	}), "resources/views/x.blade.php")
	for name, want := range map[string]string{
		"photo": "?" + file, "photos": "array<int, " + file + ">", "docs": "array<int, " + file + ">", "path": "?string", "title": "", "avatar": "?" + file, "size": "",
	} {
		if got := typeOf(in, name); got != want {
			t.Errorf("$%s is %q, want %q", name, got, want)
		}
	}
}

// Edits of a view change what it uploads.
func TestUploadsFollowTheView(t *testing.T) {
	data := NewViewData("/app")
	const uri = "file:///app/resources/views/x.blade.php"
	data.IndexFile(uri, `<input type="file" wire:model="photo">`)
	before := data.Generation()
	if got := data.uploadsOf(uri); len(got) != 1 || got["photo"] {
		t.Errorf("uploads: %v", got)
	}
	data.IndexFile(uri, `<input type="text" wire:model="photo" class="file">`)
	if got := data.uploadsOf(uri); len(got) != 0 || data.Generation() == before {
		t.Errorf("after the edit: %v", got)
	}
}

// The pagination views an app publishes get the paginator.
func TestPaginationViewsAreTyped(t *testing.T) {
	files := withLivewire(map[string]string{})
	for view, want := range map[string]string{
		"vendor/livewire/tailwind":        `Illuminate\Pagination\LengthAwarePaginator, array`,
		"vendor/pagination/bootstrap-5":   `Illuminate\Pagination\LengthAwarePaginator, array`,
		"vendor/livewire/simple-tailwind": `Illuminate\Pagination\Paginator, `, // CursorPaginator isn't indexed here
		"vendor/other/tailwind":           ", ",
		"tailwind":                        ", ",
	} {
		in := typedView(files, "resources/views/"+view+".blade.php")
		if got := typeOf(in, "paginator") + ", " + typeOf(in, "elements"); got != want {
			t.Errorf("%s: %s, want %s", view, got, want)
		}
		if len(in.Vars) > 0 && !strings.HasPrefix(in.Vars[0].Sites[0].URI, "file:///app/vendor/laravel/") {
			t.Errorf("%s is given from %+v", view, in.Vars[0].Sites)
		}
	}
}

// A component's public methods are closures in its view, and a variable a view
// passes on keeps the type it was given.
func TestVariablesPassedOnByAViewKeepTheirType(t *testing.T) {
	files := map[string]string{
		"vendor/laravel/Component.php":              "<?php\nnamespace Illuminate\\View;\nabstract class Component {}\n",
		"app/View/Components/Card.php":              "<?php\nnamespace App\\View\\Components;\nclass Card extends \\Illuminate\\View\\Component {\n    public ?int $count;\n    public function isWide(): bool { return true; }\n    public function render() { return view('components.card'); }\n}\n",
		"resources/views/components/card.blade.php": "@include('partials.row', ['total' => $count, 'other' => $missing, 'sum' => $count + 1])",
		"resources/views/partials/row.blade.php":    "{{ $total }}",
	}
	if got := typeOf(typedView(files, "resources/views/components/card.blade.php"), "isWide"); got != "Closure" {
		t.Errorf("$isWide is %q", got)
	}
	in := typedView(files, "resources/views/partials/row.blade.php")
	for name, want := range map[string]string{"total": "?int", "other": "", "sum": ""} {
		if got := typeOf(in, name); got != want {
			t.Errorf("$%s is %q, want %q", name, got, want)
		}
	}
}
