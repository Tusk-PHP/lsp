package completion

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// drupalShopRoutes are the routes of a module on disk.
func drupalShopRoutes(t *testing.T, idx *symbols.Index) *frameworkdrupal.Routes {
	t.Helper()
	root := t.TempDir()
	for name, text := range map[string]string{
		"shop.info.yml":    "name: Shop\ntype: module\n",
		"shop.routing.yml": "shop.settings:\n  path: '/admin/shop'\nshop.cart:\n  path: '/cart'\nother.page:\n  path: '/other'\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	routes := frameworkdrupal.NewRoutes(frameworkdrupal.DiscoverPlugins(idx))
	routes.Scan(root, idx)
	return routes
}

func TestDrupalRouteCompletion(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///url.php", "<?php\nnamespace Drupal\\Core;\nclass Url { public static function fromRoute($route_name) {} }\n")
	const src = "<?php\n\\Drupal\\Core\\Url::fromRoute('shop.');\n"
	const uri = "file:///page.php"
	idx.IndexFile(uri, src)
	p := NewProvider(idx, nil, "drupal")
	pos := afterText(t, src, "fromRoute('shop.")
	if items := p.GetCompletions(uri, src, pos); slices.ContainsFunc(items, func(i protocol.CompletionItem) bool { return i.Label == "shop.cart" }) {
		t.Error("offered routes before it was given any")
	}
	p.SetDrupalRoutes(drupalShopRoutes(t, idx))
	items := p.GetCompletions(uri, src, pos)
	if len(items) != 2 || items[0].Label != "shop.cart" || items[1].Label != "shop.settings" || items[1].Detail != "/admin/shop" {
		t.Fatalf("items = %+v", items)
	}
	want := protocol.TextEdit{Range: protocol.Range{Start: afterText(t, src, "fromRoute('"), End: pos}, NewText: "shop.cart"}
	if items[0].TextEdit == nil || *items[0].TextEdit != want {
		t.Errorf("edit = %+v, want %+v", items[0].TextEdit, want)
	}
}

func TestDrupalRouteCompletionInYAML(t *testing.T) {
	idx := symbols.NewIndex()
	p := NewProvider(idx, nil, "drupal")
	const src = "shop.menu:\n  title: shop.\n  route_name: shop.\n  base_route: \n"
	const uri = "file:///shop.links.menu.yml"
	labels := func(uri, after string) []string {
		var out []string
		for _, item := range p.GetYAMLCompletions(uri, src, afterText(t, src, after)) {
			out = append(out, item.Label)
		}
		return out
	}
	if got := labels(uri, "route_name: shop."); got != nil {
		t.Errorf("offered %v before it was given any routes", got)
	}
	p.SetDrupalRoutes(drupalShopRoutes(t, idx))
	for after, want := range map[string][]string{
		"route_name: shop.": {"shop.cart", "shop.settings"},
		"base_route: ":      {"other.page", "shop.cart", "shop.settings"},
		"title: shop.":      nil,
	} {
		if got := labels(uri, after); !slices.Equal(got, want) {
			t.Errorf("after %q: %v, want %v", after, got, want)
		}
	}
	if got := labels("file:///shop.routing.yml", "route_name: shop."); got != nil {
		t.Errorf("in a routing file: %v", got)
	}
}
