package laravel

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

// readLivewire reads the sources of an app whose provider's boot() is
// body, and of any other files.
func readLivewire(t *testing.T, body string, files map[string]string) (string, *Registrations) {
	t.Helper()
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"composer.json": `{"autoload": {"psr-4": {"App\\": "app/"}}}`,
		"app/Providers/AppServiceProvider.php": "<?php\nnamespace App\\Providers;\nuse App\\Http\\Stats;\nuse Livewire\\Livewire;\nuse Livewire\\Volt\\Volt;\nclass AppServiceProvider {\n    public function boot(): void {\n" +
			body + "\n    }\n}\n",
	})
	writeFiles(t, root, files)
	return root, NewProviders(root, symbols.NewIndex()).read()
}

func TestLivewireRegistrations(t *testing.T) {
	root, regs := readLivewire(t, `
        Livewire::component('stats', Stats::class);
        \Livewire\Livewire::component('old', 'App\\Old\\Thing');
        Livewire::component(name: 'named', class: Stats::class);
        Livewire::component(Stats::class);
        Livewire::addComponent('sfc', viewPath: resource_path('views/sfc.blade.php'));
        Livewire::addComponent('mfc', base_path('mfc'));
        Livewire::addLocation(resource_path('views/extra'));
        Livewire::addLocation(classNamespace: 'App\\Widgets');
        Livewire::addNamespace('admin', viewPath: resource_path('views/admin'));
        Livewire::addNamespace('shop', classNamespace: 'Shop\\Livewire', classPath: $path);
        $this->callAfterResolving('livewire', fn ($livewire) => $livewire->component('late', Stats::class));
        app('livewire')->component('app', Stats::class);
        Livewire::listen('component.hydrate', fn () => 1);
        Volt::mount([resource_path('views/livewire')]);`, nil)
	s := regs.Livewire
	at := func(rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	for name, want := range map[string]string{"stats": `App\Http\Stats`, "old": `App\Old\Thing`, "named": `App\Http\Stats`, "late": `App\Http\Stats`, "app": `App\Http\Stats`} {
		if s.Classes[name] != want {
			t.Errorf("%s: %q, want %q", name, s.Classes[name], want)
		}
	}
	if len(s.Classes) != 5 || len(s.Files) != 2 || s.Files["sfc"] != at("resources/views/sfc.blade.php") || s.Files["mfc"] != at("mfc") {
		t.Errorf("classes %v, files %v", s.Classes, s.Files)
	}
	if !slices.Equal(s.Locations, []string{at("resources/views/extra"), at("resources/views/livewire")}) || !slices.Equal(s.ClassNamespaces, []string{`App\Livewire`, `App\Widgets`}) {
		t.Errorf("locations: %+v", s)
	}
	if s.Namespaces["admin"] != (livewire.Namespace{Views: at("resources/views/admin")}) || s.Namespaces["shop"] != (livewire.Namespace{Classes: `Shop\Livewire`}) {
		t.Errorf("namespaces: %+v", s.Namespaces)
	}
	if !s.Complete || s.App != at("app") {
		t.Errorf("everything here can be read: %+v", s)
	}
	// None of it is Blade's.
	if len(regs.ComponentAliases) != 0 || len(regs.ViewNamespaces) != 0 || regs.UnknownComponents {
		t.Errorf("taken for Blade components: %+v", regs)
	}
}

// Volt finds its components in the directories it's mounted with.
func TestVoltMount(t *testing.T) {
	for body, want := range map[string]string{
		`Volt::mount();`: "resources/views/livewire resources/views/pages",
		`Volt::mount([config('livewire.view_path', resource_path('views/livewire')), resource_path('views/pages')]);`: "resources/views/wire resources/views/pages",
		`Volt::mount(resource_path('views/a'), uses: [X::class]);`:                                                    "resources/views/a",
		`Volt::mount(paths: [base_path('b')]);`:                                                                       "b",
		`\Livewire\Volt\Volt::mount(__DIR__);`:                                                                        "app/Providers",
		`Volt::mount([$dir, config('x.y'), resource_path('views')]);`:                                                 "resources/views !",
		`Volt::mount($dirs);`: "!",
		`$volt->mount('x'); Other::mount('y'); self::mount();`: "",
	} {
		root, regs := readLivewire(t, body, map[string]string{"config/livewire.php": "<?php\nreturn ['view_path' => resource_path('views/wire'), 'component_locations' => []];\n"})
		var got []string
		for _, dir := range regs.Livewire.Locations {
			rel, _ := filepath.Rel(root, dir)
			got = append(got, filepath.ToSlash(rel))
		}
		if !regs.Livewire.Complete {
			got = append(got, "!")
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %v, want %s", body, got, want)
		}
	}
}

func TestLivewireSourcesAreIncompleteWhenARegistrationCantBeRead(t *testing.T) {
	for _, body := range []string{
		`foreach ($all as $name => $class) { Livewire::component($name, $class); }`,
		`Livewire::component('x', $class);`,
		`Livewire::component($class);`,
		`Livewire::addComponent('x', viewPath: $path);`,
		`Livewire::addComponent('x', class: $class);`,
		`Livewire::addLocation($path);`,
		`Livewire::addLocation(classNamespace: $ns);`,
		`Livewire::resolveMissingComponent(fn ($name) => null);`,
	} {
		if _, regs := readLivewire(t, body, nil); regs.Livewire.Complete {
			t.Errorf("%s: complete", body)
		}
	}
	for name, files := range map[string]map[string]string{
		"a location in the config": {
			"vendor/livewire/livewire/config/livewire.php": "<?php\nreturn ['component_locations' => [$dir]];\n",
		},
		"another place for App": {"composer.json": `{"autoload": {"psr-4": {"App\\": "src/"}}}`},
		"a package's provider that isn't indexed": {
			"vendor/composer/installed.json": `{"packages": [{"name": "acme/x", "extra": {"laravel": {"providers": ["Acme\\XServiceProvider"]}}}]}`,
		},
	} {
		if _, regs := readLivewire(t, "", files); regs.Livewire.Complete {
			t.Errorf("%s: complete", name)
		}
	}
	// A namespace that can't be read only hides its own names.
	if _, regs := readLivewire(t, `Livewire::addNamespace($ns, $path);`, nil); !regs.Livewire.Complete || len(regs.Livewire.Namespaces) != 0 {
		t.Errorf("an unreadable namespace: %+v", regs.Livewire)
	}
}

func TestLivewireSourcesBeforeTheIndexIsReady(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"config/livewire.php": "<?php\nreturn ['class_namespace' => 'App\\\\Wire'];\n"})
	if s := NewProviders(root, symbols.NewIndex()).Livewire(); s.Complete || !slices.Equal(s.ClassNamespaces, []string{`App\Wire`}) {
		t.Errorf("sources: %+v", s)
	}
}

// Providers are read wherever the project keeps them.
func TestProvidersOutsideAppProviders(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"composer.json":                        `{"autoload": {"psr-4": {"App\\": "app/", "Modules\\": "modules/"}}}`,
		"modules/Shop/ShopServiceProvider.php": "<?php\nnamespace Modules\\Shop;\nuse Livewire\\Livewire;\nclass ShopServiceProvider extends \\Illuminate\\Support\\ServiceProvider {\n    public function boot(): void { Livewire::component('cart', Cart::class); }\n}\n",
	}
	writeFiles(t, root, files)
	idx := symbols.NewIndex()
	idx.IndexFileWithSource("file:///vendor/ServiceProvider.php", "<?php\nnamespace Illuminate\\Support;\nabstract class ServiceProvider {}\n", symbols.SourceVendor)
	idx.IndexFileWithSource("file:///vendor/Unused.php", "<?php\nnamespace Acme;\nclass Unused extends \\Illuminate\\Support\\ServiceProvider {}\n", symbols.SourceVendor)
	const module = "modules/Shop/ShopServiceProvider.php"
	idx.IndexFile(symbols.PathToURI(filepath.Join(root, filepath.FromSlash(module))), files[module])
	idx.MarkReady()
	if s := NewProviders(root, idx).Livewire(); s.Classes["cart"] != `Modules\Shop\Cart` || !s.Complete {
		t.Errorf("sources: %+v", s)
	}
}

func argAt(t *testing.T, src string) (ast.CallArg, bool) {
	t.Helper()
	at := strings.Index(src, "‸")
	src = strings.Replace(src, "‸", "", 1)
	tree := phpparser.Parse(src, token.Latest)
	if arg, ok := ast.CallArgAt(tree, src, uint32(at)); ok {
		return arg, true
	}
	return ast.AttributeArgAt(tree, src, uint32(at))
}

func TestLivewireNameArguments(t *testing.T) {
	for src, want := range map[string]bool{
		`<?php Route::livewire('/x', 'pages::‸a');`:    true,
		`<?php Route::livewire('/‸x', 'a');`:           false,
		`<?php Route::livewire('/x', ['‸a']);`:         false,
		`<?php Route::livewire('/x', ‸);`:              false,
		`<?php Route::view('/x', '‸a');`:               false,
		`<?php Route::prefix('x')->livewire('/', '‸`:   true,
		`<?php Volt::route('/', '‸x');`:                true,
		`<?php \Livewire\Volt\Volt::route('/', '‸x');`: true,
		`<?php Other::route('/', '‸x');`:               false,
	} {
		arg, ok := argAt(t, src)
		if got := ok && IsLivewireNameArg(arg); got != want {
			t.Errorf("%s: %v", src, got)
		}
	}
	resolve := func(name string) string {
		if name == "Layout" {
			return `Livewire\Attributes\Layout`
		}
		return strings.TrimPrefix(name, `\`)
	}
	for src, want := range map[string]string{
		`<?php #[Layout('layouts.‸app')] class A {}`:                      "layouts.app",
		`<?php #[Layout('layouts.‸app', ['a' => 1])] class A {}`:          "layouts.app",
		`<?php #[Layout(params: [], name: 'layouts.‸app')] class A {}`:    "layouts.app",
		`<?php #[\Livewire\Attributes\Layout('layouts.‸app')] class A {}`: "layouts.app",
		`<?php #[Layout('layouts.app', ['a' => '‸x'])] class A {}`:        "",
		`<?php #[Layout(params: '‸x')] class A {}`:                        "",
		`<?php #[Title('My ‸page')] class A {}`:                           "",
		`<?php #[Layout('x')] class A { function b() { view('‸a'); } }`:   "",
	} {
		arg, _ := argAt(t, src)
		ctx, ok := LayoutViewArg(arg, resolve)
		if ok != (want != "") || ok && ctx.Name != want {
			t.Errorf("%s: %+v %v", src, ctx, ok)
		}
	}
}

func TestLivewireRouteToAClass(t *testing.T) {
	const src = "<?php\nuse App\\Livewire\\Counter;\nRoute::livewire('/a', Counter::class)->name('a');\nRoute::get('/b', Counter::class)->name('b');\n"
	routes := parseRouteDefinitions("file:///p/routes/web.php", src, latestGrammar(""))
	if len(routes) != 2 {
		t.Fatalf("routes: %+v", routes)
	}
	for i, kind := range []string{"livewire", "controller"} {
		if r := routes[i]; r.TargetKind != kind || r.HandlerFQN != `App\Livewire\Counter` || r.HandlerMethod != "__invoke" {
			t.Errorf("route %s: %+v", r.Name, r)
		}
	}
	if r := routes[0]; r.Target != `App\Livewire\Counter` {
		t.Errorf("target: %q", r.Target)
	}
}

func TestViewOfAClass(t *testing.T) {
	root := t.TempDir()
	d := NewViewData(root)
	const uri = "file:///app/Livewire/A.php"
	d.IndexFile(uri, "<?php\nnamespace App\\Livewire;\nclass Counter extends \\Livewire\\Component {}\nclass Other extends \\Livewire\\Component { function render() { return view('other.view'); } }\n")
	for class, want := range map[string]string{`App\Livewire\Counter`: "livewire.counter", `App\Livewire\Other`: "other.view", `App\Livewire\None`: ""} {
		if got := d.ViewOf(uri, class); got != want {
			t.Errorf("%s renders %q, want %q", class, got, want)
		}
	}
	if (*ViewData)(nil).ViewOf(uri, `App\Livewire\Counter`) != "" {
		t.Error("no index, no view")
	}
}
