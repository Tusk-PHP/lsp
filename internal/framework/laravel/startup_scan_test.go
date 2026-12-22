package laravel

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	phpparser "github.com/Tusk-PHP/parser/parser"
)

func gateProvider(ability string) string {
	return "<?php\nnamespace App\\Providers;\nuse Illuminate\\Support\\Facades\\Gate;\nclass AuthServiceProvider {\n    public function boot() { Gate::define('" + ability + "', fn () => true); }\n}\n"
}

// duringScan returns a grammarOf that runs edit once, when the scan has read
// the file uri from disk and is about to parse it.
func duringScan(uri string, edit func()) func(string) phpparser.GrammarRange {
	done := false
	return func(of string) phpparser.GrammarRange {
		if of == uri && !done {
			done = true
			edit()
		}
		return latestGrammar(of)
	}
}

// A scan reads files from disk, so what an editor or a watched-file refresh
// gave for one, before the scan or during it, is newer and stays.
func TestAuthorizationScanKeepsNewerFiles(t *testing.T) {
	for name, c := range map[string]struct {
		before, during func(a *Authorization, uri string)
		want           []string
	}{
		"untouched": {want: []string{"on-disk"}},
		"unsaved before the scan": {
			before: func(a *Authorization, uri string) { a.IndexFile(uri, gateProvider("unsaved")) },
			want:   []string{"unsaved"},
		},
		"edited during the scan": {
			before: func(a *Authorization, uri string) { a.IndexFile(uri, gateProvider("on-disk")) },
			during: func(a *Authorization, uri string) { a.IndexFile(uri, gateProvider("edited")) },
			want:   []string{"edited"},
		},
		"ability removed during the scan": {
			during: func(a *Authorization, uri string) { a.IndexFile(uri, "<?php\nclass AuthServiceProvider {}\n") },
		},
		"closed during the scan": {
			before: func(a *Authorization, uri string) { a.IndexFile(uri, gateProvider("unsaved")) },
			during: func(a *Authorization, uri string) { a.IndexFile(uri, gateProvider("on-disk")) },
			want:   []string{"on-disk"},
		},
		"deleted during the scan": {
			during: func(a *Authorization, uri string) { a.IndexFile(uri, "") },
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "app", "Providers", "AuthServiceProvider.php")
			writeFile(t, path, gateProvider("on-disk"))
			uri := symbols.PathToURI(path)
			grammarOf := latestGrammar
			a := NewAuthorization(root, symbols.NewIndex(), func(of string) phpparser.GrammarRange { return grammarOf(of) })
			if c.before != nil {
				c.before(a, uri)
			}
			if c.during != nil {
				grammarOf = duringScan(uri, func() { c.during(a, uri) })
			}
			a.ScanWorkspace(nil, []string{path})
			if got := a.AbilityNames(); !slices.Equal(got, c.want) {
				t.Errorf("abilities after the scan = %v, want %v", got, c.want)
			}
			a.IndexFile(uri, gateProvider("later"))
			if got := a.AbilityNames(); !slices.Equal(got, []string{"later"}) {
				t.Errorf("abilities after a later edit = %v", got)
			}
		})
	}
}

// The scan learns the project's namespaces, so a file read before it, when
// they weren't known, is read again: the app's own provider isn't a
// package's, which would leave the abilities open.
func TestAuthorizationScanReadsEarlierFilesWithTheProjectNamespaces(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "composer.json"), `{"autoload": {"psr-4": {"App\\": "app/"}}}`)
	writeFile(t, filepath.Join(root, "vendor", "composer", "installed.json"), `{"packages": []}`)
	path := filepath.Join(root, "bootstrap", "providers.php")
	providers := "<?php\nreturn [\n    App\\Providers\\AppServiceProvider::class,\n];\n"
	writeFile(t, path, providers)
	a := NewAuthorization(root, symbols.NewIndex(), latestGrammar)
	a.IndexFile(symbols.PathToURI(path), providers)
	a.ScanWorkspace(composer.GetAutoloadPaths(root), []string{path})
	if !a.UnknownAbility("missing", ModelArg{}) {
		t.Error("an app that registers only its own providers has a complete list of abilities")
	}
}

func TestRouteScanKeepsNewerFiles(t *testing.T) {
	route := func(name string) string {
		return "<?php\nuse Illuminate\\Support\\Facades\\Route;\nRoute::get('/x', fn () => 1)->name('" + name + "');\n"
	}
	for name, c := range map[string]struct {
		before, during func(idx *RouteIndex, uri string)
		want           []string
	}{
		"untouched": {want: []string{"on-disk"}},
		"unsaved before the scan": {
			before: func(idx *RouteIndex, uri string) { idx.IndexFile(uri, route("unsaved")) },
			want:   []string{"unsaved"},
		},
		"edited during the scan": {
			during: func(idx *RouteIndex, uri string) { idx.IndexFile(uri, route("edited")) },
			want:   []string{"edited"},
		},
		"closed during the scan": {
			before: func(idx *RouteIndex, uri string) { idx.IndexFile(uri, route("unsaved")) },
			during: func(idx *RouteIndex, uri string) { idx.IndexFile(uri, route("on-disk")) },
			want:   []string{"on-disk"},
		},
		"deleted during the scan": {
			during: func(idx *RouteIndex, uri string) { idx.RemoveFile(uri) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "routes", "web.php")
			writeFile(t, path, route("on-disk"))
			uri := symbols.PathToURI(path)
			grammarOf := latestGrammar
			idx := NewRouteIndex(root, func(of string) phpparser.GrammarRange { return grammarOf(of) })
			if c.before != nil {
				c.before(idx, uri)
			}
			if c.during != nil {
				grammarOf = duringScan(uri, func() { c.during(idx, uri) })
			}
			if err := idx.ScanWorkspace(); err != nil {
				t.Fatal(err)
			}
			if got := idx.Names(); !slices.Equal(got, c.want) {
				t.Errorf("routes after the scan = %v, want %v", got, c.want)
			}
		})
	}
}

// A scan that finds no routes folder still ends: files are followed as usual
// after it, and a second scan reads what is on disk by then.
func TestRouteScanWithoutARoutesFolder(t *testing.T) {
	root := t.TempDir()
	idx := NewRouteIndex(root, latestGrammar)
	uri := symbols.PathToURI(filepath.Join(root, "modules", "routes", "shop.php"))
	idx.IndexFile(uri, "<?php\nRoute::get('/x', fn () => 1)->name('shop');\n")
	if err := idx.ScanWorkspace(); err != nil {
		t.Fatal(err)
	}
	if got := idx.Names(); !slices.Equal(got, []string{"shop"}) {
		t.Errorf("routes after the scan = %v", got)
	}
	if err := os.MkdirAll(filepath.Join(root, "routes"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "routes", "web.php"), "<?php\nRoute::get('/w', fn () => 1)->name('web');\n")
	if err := idx.ScanWorkspace(); err != nil {
		t.Fatal(err)
	}
	if got := idx.Names(); !slices.Equal(got, []string{"shop", "web"}) {
		t.Errorf("routes after a second scan = %v", got)
	}
}

// A later scan reads the disk again, but for files updated during it. Files
// that register nothing, such as views, are skipped.
func TestAuthorizationScansAgain(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "app", "Providers", "AuthServiceProvider.php")
	view := filepath.Join(root, "resources", "views", "gate.blade.php")
	writeFile(t, path, gateProvider("first"))
	writeFile(t, view, gateProvider("in-a-view"))
	grammarOf := latestGrammar
	a := NewAuthorization(root, symbols.NewIndex(), func(of string) phpparser.GrammarRange { return grammarOf(of) })
	uri := symbols.PathToURI(path)
	for _, c := range []struct {
		disk, edit, want string
	}{
		{disk: "first", want: "first"},
		{disk: "second", want: "second"},
		{disk: "third", edit: "edited", want: "edited"},
	} {
		writeFile(t, path, gateProvider(c.disk))
		if c.edit != "" {
			grammarOf = duringScan(uri, func() { a.IndexFile(uri, gateProvider(c.edit)) })
		}
		a.ScanWorkspace(nil, []string{path, view})
		if got := a.AbilityNames(); !slices.Equal(got, []string{c.want}) {
			t.Errorf("abilities with %s on disk = %v, want %s", c.disk, got, c.want)
		}
	}
}
