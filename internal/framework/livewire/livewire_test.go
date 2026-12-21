package livewire

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadConfigDefaults(t *testing.T) {
	root := t.TempDir()
	c := ReadConfig(root)
	if c.ClassNamespace != `App\Livewire` || c.ViewPath != filepath.Join(root, "resources", "views", "livewire") || !c.LocationsKnown || len(c.Locations) != 0 {
		t.Fatalf("defaults: %+v", c)
	}
}

func TestReadConfigFromTheApp(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"vendor/livewire/livewire/composer.json": "{}",
		"config/livewire.php": `<?php
return [
    'class_namespace' => 'App\\Http\\Wire',
    'view_path' => resource_path('views/wire'),
    'component_locations' => [resource_path('views/components'), app_path('Pages'), base_path('modules')],
];
`,
	})
	c := ReadConfig(root)
	if c.ClassNamespace != `App\Http\Wire` || c.ViewPath != filepath.Join(root, "resources", "views", "wire") {
		t.Fatalf("class_namespace and view_path: %+v", c)
	}
	want := []string{filepath.Join(root, "resources", "views", "components"), filepath.Join(root, "app", "Pages"), filepath.Join(root, "modules")}
	if !c.LocationsKnown || len(c.Locations) != len(want) {
		t.Fatalf("component_locations: %+v", c)
	}
	for i := range want {
		if c.Locations[i] != want[i] {
			t.Errorf("location %d: %q, want %q", i, c.Locations[i], want[i])
		}
	}
}

func TestReadConfigFallsBackToLivewiresOwnAndKnowsWhatItCantRead(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"vendor/livewire/livewire/config/livewire.php": "<?php\nreturn ['component_locations' => [resource_path('views/components')]];\n",
	})
	if c := ReadConfig(root); len(c.Locations) != 1 || !c.LocationsKnown {
		t.Fatalf("Livewire's own config: %+v", c)
	}

	for _, config := range []string{
		"<?php\nreturn ['component_locations' => [$dir]];\n",
		"<?php\nreturn ['component_locations' => [storage_path('x')]];\n",
		"<?php\nreturn ['component_locations' => [resource_path($dir)]];\n",
		"<?php\nreturn ['component_locations' => ['a' => resource_path('x')]];\n",
		"<?php\nreturn ['component_locations' => $locations];\n",
		"<?php\n$config = [];\nreturn $config;\n",
	} {
		write(t, root, map[string]string{"config/livewire.php": config})
		if c := ReadConfig(root); c.LocationsKnown {
			t.Errorf("%q should leave the locations unknown, got %+v", config, c)
		}
	}
}

func TestConventionView(t *testing.T) {
	c := Config{ClassNamespace: `App\Livewire`, ViewPath: "/app/resources/views/livewire"}
	for class, want := range map[string]string{
		`App\Livewire\Counter`:                 "/app/resources/views/livewire/counter.blade.php",
		`App\Livewire\Comments\CommentSection`: "/app/resources/views/livewire/comments/comment-section.blade.php",
		`app\livewire\Posts\ShowHTML`:          "/app/resources/views/livewire/posts/show-h-t-m-l.blade.php",
	} {
		if got, ok := c.ConventionView(class); !ok || got != filepath.FromSlash(want) {
			t.Errorf("ConventionView(%s) = %q, %v; want %q", class, got, ok, want)
		}
	}
	for _, class := range []string{`App\Http\Controllers\Home`, `App\Livewire`, `App\LivewireX\Counter`} {
		if got, ok := c.ConventionView(class); ok {
			t.Errorf("ConventionView(%s) = %q, want none", class, got)
		}
	}
}

func TestClassSource(t *testing.T) {
	view := "<?php\nuse Livewire\\Component;\nnew class extends Component {};\n?>\n<div>{{ $x }}</div>\n"
	if got, ok := ClassSource(view); !ok || got != "<?php\nuse Livewire\\Component;\nnew class extends Component {};\n?>" {
		t.Errorf("ClassSource: %q, %v", got, ok)
	}
	if got, ok := ClassSource("\n<?php\nnew class extends Component {};\n"); !ok || got != "\n<?php\nnew class extends Component {};\n" {
		t.Errorf("a block left open: %q, %v", got, ok)
	}
	if _, ok := ClassSource("<?php\nnew #[Title('Profile')] class extends Component {};\n?>\n<div></div>\n"); !ok {
		t.Error("a class with attributes")
	}
	for _, other := range []string{
		"<div>{{ $x }}</div>\n",
		"<div>@php $a = new class {}; @endphp</div>\n",
		"<?php $a = 1; ?>\n<div>{{ new class {} }}</div>\n",
	} {
		if _, ok := ClassSource(other); ok {
			t.Errorf("%q declares no component", other)
		}
	}
}

const components = `<?php
namespace App\Livewire;

use Livewire\Attributes\Computed;
use Livewire\Component;

class Counter extends Component
{
    public int $count = 0;
    public static int $made = 0;
    protected int $hidden = 0;

    /** @var int[] */
    public $total;

    #[Computed]
    public function doubled(): int { return 2; }

    #[Computed]
    public function total(): int { return 1; }

    public function getLabelProperty(): string { return ''; }

    public function getproperty(): string { return ''; }

    public function getlowerProperty(): string { return ''; }

    public function getProperty(): string { return ''; }

    public static function getStaticProperty(): string { return ''; }

    public function increment(): void {}
}

class Plain
{
    #[Computed]
    public function doubled(): int { return 2; }
}
`

func indexOf(t *testing.T, files map[string]string) *symbols.Index {
	t.Helper()
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/vendor/livewire/livewire/src/Component.php", "<?php\nnamespace Livewire;\nabstract class Component { public $exposed; }\n")
	for uri, text := range files {
		idx.IndexFile(uri, text)
	}
	return idx
}

func TestComputedProperties(t *testing.T) {
	uri := "file:///app/app/Livewire/Counter.php"
	idx := indexOf(t, map[string]string{uri: components})
	AddComputedProperties(idx, uri)
	AddComputedProperties(idx, uri) // twice adds nothing more

	for name, typ := range map[string]string{"$doubled": "int", "$label": "string"} {
		sym := idx.Lookup(`App\Livewire\Counter::` + name)
		if sym == nil || sym.Type != typ || !sym.IsVirtual() || sym.Kind != symbols.KindProperty {
			t.Errorf("%s: %+v", name, sym)
		}
	}
	// A property the class declares wins; getProperty() and static methods
	// aren't computed properties; a class that isn't a component has none.
	if sym := idx.Lookup(`App\Livewire\Counter::$total`); sym == nil || sym.IsVirtual() {
		t.Errorf("$total should stay the declared property: %+v", sym)
	}
	for _, fqn := range []string{`App\Livewire\Counter::$`, `App\Livewire\Counter::$static`, `App\Livewire\Counter::$lower`, `App\Livewire\Plain::$doubled`} {
		if sym := idx.Lookup(fqn); sym != nil {
			t.Errorf("%s shouldn't exist: %+v", fqn, sym)
		}
	}

	idx = indexOf(t, map[string]string{uri: components})
	AddAllComputedProperties(idx)
	if idx.Lookup(`App\Livewire\Counter::$doubled`) == nil {
		t.Error("AddAllComputedProperties should add $doubled")
	}
	AddComputedProperties(nil, uri)
	AddAllComputedProperties(nil)
	if ComputedProperties(nil) != nil {
		t.Error("ComputedProperties(nil)")
	}
}

func TestIsViewProperty(t *testing.T) {
	uri := "file:///app/app/Livewire/Counter.php"
	idx := indexOf(t, map[string]string{uri: components})
	AddComputedProperties(idx, uri)
	got := map[string]bool{}
	for _, m := range idx.GetClassMembers(`App\Livewire\Counter`) {
		if IsViewProperty(m) {
			got[m.Name] = true
		}
	}
	if len(got) != 2 || !got["$count"] || !got["$total"] {
		t.Errorf("the view's properties: %v", got)
	}
}

func TestViewComponent(t *testing.T) {
	single := "file:///app/resources/views/components/%E2%9A%A1counter.blade.php"
	multiClass := "file:///app/resources/views/components/%E2%9A%A1toggle/toggle.php"
	multiView := "file:///app/resources/views/components/%E2%9A%A1toggle/toggle.blade.php"
	anon := "<?php\nuse Livewire\\Component;\nnew class extends Component {\n    public bool $open = false;\n};\n"
	idx := indexOf(t, map[string]string{single: anon, multiClass: anon})

	class := ViewComponent(idx, single)
	if class == "" || !IsComponent(idx, class) {
		t.Errorf("a single-file component: %q", class)
	}
	if class := ViewComponent(idx, multiView); class == "" || !IsComponent(idx, class) {
		t.Errorf("a multi-file component: %q", class)
	}
	for _, other := range []string{
		"file:///app/resources/views/components/%E2%9A%A1toggle/other.blade.php",
		"file:///app/resources/views/welcome.blade.php",
		"not a uri",
	} {
		if class := ViewComponent(idx, other); class != "" {
			t.Errorf("%s has no component, got %q", other, class)
		}
	}
	if ViewComponent(nil, single) != "" || IsComponent(nil, class) || IsComponent(idx, "") {
		t.Error("nil index")
	}
}

// Livewire installed with neither the app's config nor its own: the
// defaults. Entries that can't be read keep them.
func TestReadConfigKeepsDefaultsForWhatItCantRead(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{"vendor/livewire/livewire/composer.json": "{}"})
	if c := ReadConfig(root); c.ClassNamespace != `App\Livewire` || !c.LocationsKnown {
		t.Fatalf("installed without a config: %+v", c)
	}
	write(t, root, map[string]string{"config/livewire.php": `<?php
return [
    'first',
    0 => 'zero',
    'class_namespace' => '',
    'view_path' => $paths('views/wire'),
    'component_locations' => [resource_path(path: 'views/components')],
];
`})
	c := ReadConfig(root)
	if c.ClassNamespace != `App\Livewire` || c.ViewPath != filepath.Join(root, "resources", "views", "livewire") {
		t.Errorf("unreadable entries keep the defaults: %+v", c)
	}
	if c.LocationsKnown {
		t.Errorf("a location passed by name can't be read: %+v", c)
	}
}
