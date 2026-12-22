package workspace

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A Drupal project's plugins are found when it is built and kept current as
// its files are edited and removed.
func TestDrupalPluginsFollowTheWorkspace(t *testing.T) {
	root := t.TempDir()
	const element = "modules/shop/src/Element/Price.php"
	price := func(id string) string {
		return "<?php\nnamespace Drupal\\shop\\Element;\nuse Drupal\\Core\\Render\\Attribute\\RenderElement;\n#[RenderElement('" + id + "')]\nclass Price {}\n"
	}
	writeFiles(t, root, map[string]string{
		"core/lib/Drupal.php": "<?php\nclass Drupal {}\n",
		"core/lib/Drupal/Core/Render/Attribute/RenderElement.php": "<?php\nnamespace Drupal\\Core\\Render\\Attribute;\nclass RenderElement {}\n",
		element: price("price"),
	})
	cfg := config.DefaultConfig()
	cfg.DatabaseEnabled = boolPtr(false)
	ws, err := Build(context.Background(), Options{RootPath: root, Framework: "drupal", Config: cfg, BuiltinProfile: symbols.DefaultBuiltinProfile()})
	if err != nil {
		t.Fatal(err)
	}
	expect := func(when, id string, want bool) {
		t.Helper()
		if _, got := ws.DrupalPlugins.Find(ws.Index, frameworkdrupal.ElementPlugins, id); got != want {
			t.Errorf("%s, found %q = %v", when, id, got)
		}
	}
	expect("after the build", "price", true)
	uri := symbols.PathToURI(filepath.Join(root, filepath.FromSlash(element)))
	ws.IndexFile(uri, price("amount"))
	expect("after an edit", "price", false)
	expect("after an edit", "amount", true)
	ws.RemoveFile(uri)
	expect("after its file was removed", "amount", false)
}

// Outside Drupal there are no plugins to find.
func TestNoDrupalPluginsOutsideDrupal(t *testing.T) {
	ws := New(Options{RootPath: t.TempDir(), Framework: "laravel"})
	ws.ScanDrupalPlugins()
	if ws.DrupalPlugins != nil {
		t.Error("a Laravel workspace has Drupal plugins")
	}
}
