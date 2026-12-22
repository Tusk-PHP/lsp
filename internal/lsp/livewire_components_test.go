package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const livewirePage = `<div>é
    <livewire:counter :count="1" />
    <livewire:pages::settings.profile />
    @livewire('banner')
    <livewire:conter />
    <livewire:cart />
</div>
`

// awaitDiagnostics waits until the findings published for uri are the ones
// wanted, each given by a part of it.
func awaitDiagnostics(t *testing.T, h *lspHarness, uri string, want ...string) {
	t.Helper()
	var got []string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		got = publishedNext(h, uri)
		matched := len(got) == len(want)
		for i := 0; matched && i < len(want); i++ {
			matched = strings.Contains(got[i], want[i])
		}
		if matched {
			return
		}
	}
	t.Fatalf("published %q, want %q", got, want)
}

// Components named in a view and in a route complete, navigate and are
// checked, and follow the files that declare and register them.
func TestLivewireComponentsInOtherViews(t *testing.T) {
	t.Parallel()
	const page, routes = "resources/views/page.blade.php", "routes/web.php"
	const provider = "app/Providers/AppServiceProvider.php"
	const routesText = "<?php\nuse Illuminate\\Support\\Facades\\Route;\nRoute::livewire('/profile', 'pages::settings.profile');\n"
	registering := func(body string) string {
		return "<?php\nnamespace App\\Providers;\nuse Livewire\\Livewire;\nclass AppServiceProvider {\n    public function boot(): void { " + body + " }\n}\n"
	}
	const profile = "resources/views/pages/settings/⚡profile.blade.php"
	h, root := livewireApp(t, map[string]string{
		"vendor/livewire/livewire/src/Finder/Finder.php": "<?php\nnamespace Livewire\\Finder;\nclass Finder {}\n",
		"config/livewire.php":                            strings.Replace(livewire4Config, "return [", "return [\n    'component_namespaces' => ['pages' => resource_path('views/pages')],", 1),
		"app/Livewire/Counter.php":                       livewireCounter,
		"app/Banner.php":                                 "<?php\nnamespace App;\nclass Banner extends \\Livewire\\Component {}\n",
		provider:                                         registering(`Livewire::component('banner', \App\Banner::class);`),
		profile:                                          livewireSingleFile,
		page:                                             livewirePage,
		"resources/views/livewire/counter.blade.php": livewireCounterView,
		routes: routesText,
	}, page, routes)
	defer h.close()
	uri := livewireURI(root, page)
	awaitDiagnostics(t, h, uri, "`conter` not found", "`cart` not found")

	names := labels(livewireCompletion(t, h, uri, livewirePage, "conter", 1))
	if len(names) != 1 || names["counter"] != `App\Livewire\Counter` {
		t.Errorf("names starting with c: %v", names)
	}
	if got := labels(livewireCompletion(t, h, uri, livewirePage, "/>", 0)); len(got) != 0 {
		t.Errorf("attributes already given: %v", got)
	}
	if v := livewireHover(t, h, uri, livewirePage, "counter", 2); !strings.Contains(v, `App\Livewire\Counter`) || !strings.Contains(v, "resources/views/livewire/counter.blade.php") {
		t.Errorf("hover: %q", v)
	}
	for needle, want := range map[string]string{"counter": "app/Livewire/Counter.php", "pages::": profile, "banner": "app/Banner.php", ":count=": "app/Livewire/Counter.php"} {
		if locs := livewireDefinition(t, h, uri, livewirePage, needle, 2); len(locs) != 1 || locs[0].URI != livewireURI(root, want) {
			t.Errorf("%s: %+v", needle, locs)
		}
	}

	routesURI := livewireURI(root, routes)
	if locs := livewireDefinition(t, h, routesURI, routesText, "pages::", 2); len(locs) != 1 || locs[0].URI != livewireURI(root, profile) {
		t.Errorf("a route: %+v", locs)
	}
	if got := labels(livewireCompletion(t, h, routesURI, routesText, "pages::", len("pages::"))); got["pages::settings.profile"] == "" {
		t.Errorf("a route's completion: %v", got)
	}

	change := func(kind int, rel, text string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if kind == 3 {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		h.notify("workspace/didChangeWatchedFiles", map[string]interface{}{"changes": []map[string]interface{}{{"uri": livewireURI(root, rel), "type": kind}}})
	}
	const cart = "app/Livewire/Cart.php"
	change(1, cart, "<?php\nnamespace App\\Livewire;\nclass Cart extends \\Livewire\\Component {}\n")
	awaitDiagnostics(t, h, uri, "`conter` not found")
	change(3, cart, "")
	awaitDiagnostics(t, h, uri, "`conter` not found", "`cart` not found")
	change(2, provider, registering(`Livewire::component('cart', \App\Banner::class);`))
	awaitDiagnostics(t, h, uri, "`banner` not found", "`conter` not found")
	change(2, provider, registering(`Livewire::component($name, $class);`))
	awaitDiagnostics(t, h, uri)
}

func TestAffectsComponents(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{
		"/p/app/Providers/A.php":                    true,
		"/p/app/View/Components/A.php":              true,
		"/p/resources/views/components/a.blade.php": true,
		"/p/modules/Shop/ShopServiceProvider.php":   true,
		"/p/config/livewire.php":                    true,
		"/p/config/app.php":                         false,
		"/p/app/Livewire/A.php":                     false,
		"/q/app/Providers/A.php":                    false,
	} {
		if got := affectsComponents("/p", symbols.PathToURI(path)); got != want {
			t.Errorf("%s: %v", path, got)
		}
	}
}
