package session

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func openProject(t *testing.T, files map[string]string) (*Session, string) {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return s, root
}

const drupalCaller = `<?php
namespace Drupal\shop\Controller;

class CartController {
    public function show(): string {
        return shop_cart_total() . shop_helper_format() . shop_schema_version();
    }
}
`

// A Drupal module keeps its PHP in .module, .inc and .install files: their
// functions are indexed, so a class calling them resolves and isn't warned.
func TestDrupalModuleFilesAreIndexed(t *testing.T) {
	s, root := openProject(t, map[string]string{
		"core/lib/Drupal.php":                         "<?php\nclass Drupal {}\n",
		"modules/custom/shop/shop.info.yml":           "name: Shop\ntype: module\ncore_version_requirement: ^11\n",
		"modules/custom/shop/shop.module":             "<?php\nfunction shop_cart_total(): string { return '0'; }\n",
		"modules/custom/shop/includes/helpers.inc":    "<?php\nfunction shop_helper_format(): string { return ''; }\n",
		"modules/custom/shop/shop.install":            "<?php\nfunction shop_schema_version(): string { return '1'; }\n",
		"modules/custom/shop/src/Controller/Cart.php": drupalCaller,
	})
	uri := symbols.PathToURI(filepath.Join(root, "modules/custom/shop/src/Controller/Cart.php"))
	for _, d := range s.Analyze(uri, drupalCaller) {
		if d.Code == string(rule.UnknownFunction) {
			t.Errorf("unexpected %s: %s", d.Code, d.Message)
		}
	}
	loc := s.Analyzer().FindDefinition(uri, drupalCaller, positionOf(t, drupalCaller, "shop_cart_total", 2))
	if want := symbols.PathToURI(filepath.Join(root, "modules/custom/shop/shop.module")); loc == nil || loc.URI != want {
		t.Errorf("definition of shop_cart_total = %v, want shop.module", loc)
	}
	if !s.ws.Sources.Has("x.theme") {
		t.Error("a Drupal project doesn't read .theme files")
	}
}

// Outside Drupal, .inc and .install are other things: they aren't read.
func TestIncFilesAreNotPHPOutsideDrupal(t *testing.T) {
	s, root := openProject(t, map[string]string{
		"composer.json":   `{"require":{"php":"^8.2"}}`,
		"lib/helpers.inc": "<?php\nfunction shop_helper_format(): string { return ''; }\n",
		"src/Cart.php":    "<?php\nshop_helper_format();\n",
	})
	if s.ws.Index.HasFile(symbols.PathToURI(filepath.Join(root, "lib/helpers.inc"))) {
		t.Error("lib/helpers.inc was indexed outside a Drupal project")
	}
}
