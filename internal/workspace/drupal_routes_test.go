package workspace

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A Drupal project's routes are found when it is built and kept current as
// its files are edited, changed on disk and removed.
func TestDrupalRoutesFollowTheWorkspace(t *testing.T) {
	root := t.TempDir()
	const routing, form = "modules/shop/shop.routing.yml", "modules/shop/src/Form/CartForm.php"
	cart := func(name string) string {
		return "<?php\nnamespace Drupal\\shop\\Form;\nuse Symfony\\Component\\Routing\\Attribute\\Route;\n#[Route(path: '/cart', name: '" + name + "')]\nclass CartForm {}\n"
	}
	writeFiles(t, root, map[string]string{
		"core/lib/Drupal.php":        "<?php\nclass Drupal {}\n",
		"modules/shop/shop.info.yml": "name: Shop\ntype: module\n",
		routing:                      "shop.page:\n  path: '/shop'\n",
		form:                         cart("shop.cart"),
	})
	cfg := config.DefaultConfig()
	cfg.DatabaseEnabled = boolPtr(false)
	ws, err := Build(context.Background(), Options{RootPath: root, Framework: "drupal", Config: cfg, BuiltinProfile: symbols.DefaultBuiltinProfile()})
	if err != nil {
		t.Fatal(err)
	}
	expect := func(when, name string, want bool) {
		t.Helper()
		if _, got := ws.DrupalRoutes.Find(ws.Index, name); got != want {
			t.Errorf("%s, found %q = %v", when, name, got)
		}
	}
	expect("after the build", "shop.page", true)
	expect("after the build", "shop.cart", true)
	formURI := symbols.PathToURI(filepath.Join(root, filepath.FromSlash(form)))
	ws.IndexFile(formURI, cart("shop.basket"))
	expect("after an edit", "shop.cart", false)
	expect("after an edit", "shop.basket", true)
	ws.RemoveFile(formURI)
	expect("after its file was removed", "shop.basket", false)
	path := filepath.Join(root, filepath.FromSlash(routing))
	if err := os.WriteFile(path, []byte("shop.front:\n  path: '/'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Refresh(Refresh{Paths: []string{path}}); err != nil {
		t.Fatal(err)
	}
	expect("after the YAML changed", "shop.page", false)
	expect("after the YAML changed", "shop.front", true)
	if !slices.Contains(ws.WatchGlobs(), "**/*.routing.yml") {
		t.Errorf("globs = %v", ws.WatchGlobs())
	}
}

// Outside Drupal there are no routes to find.
func TestNoDrupalRoutesOutsideDrupal(t *testing.T) {
	ws := New(Options{RootPath: t.TempDir(), Framework: "laravel"})
	ws.ScanDrupalRoutes()
	if ws.DrupalRoutes != nil || slices.Contains(ws.WatchGlobs(), "**/*.routing.yml") {
		t.Error("a Laravel workspace has Drupal routes")
	}
	(*Bootstrapped)(nil).ScanDrupalRoutes()
}
