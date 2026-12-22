package analyzer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

var drupalRouteFiles = map[string]string{
	"core/lib/Drupal.php": "<?php\nclass Drupal {}\n",
	"core/lib/Drupal/Core/stubs.php": `<?php
namespace Drupal\Component\Plugin\Attribute { interface AttributeInterface {} }
namespace Drupal\Core\Entity\Attribute { class EntityType implements \Drupal\Component\Plugin\Attribute\AttributeInterface {} }
namespace Drupal\Core { class Url { public static function fromRoute($route_name) {} } }
`,
	"modules/shop/shop.info.yml":     "name: Shop\ntype: module\n",
	"modules/shop/shop.services.yml": "services:\n  shop.access:\n    class: Drupal\\shop\\Access\n  shop.gone:\n    class: Drupal\\shop\\Gone\n",
	"modules/shop/src/Access.php":    "<?php\nnamespace Drupal\\shop;\nclass Access {\n  public function check() {}\n}\n",
	"modules/shop/src/Base.php":      "<?php\nnamespace Drupal\\shop;\nclass Base {\n  public function inherited() {}\n}\n",
	"modules/shop/src/Page.php":      "<?php\nnamespace Drupal\\shop;\nclass Page extends Base {\n  public $view;\n\n  public function view() {}\n}\n",
	"modules/shop/src/OrderForm.php": "<?php\nnamespace Drupal\\shop;\n\n\nclass OrderForm {}\n",
	"modules/shop/src/Orders.php":    "<?php\nnamespace Drupal\\shop;\n\n\n\nclass Orders {}\n",
	"modules/shop/src/Entity/Order.php": `<?php
namespace Drupal\shop\Entity;
use Drupal\Core\Entity\Attribute\EntityType;
#[EntityType(id: 'shop_order', handlers: ['list_builder' => \Drupal\shop\Orders::class, 'form' => ['edit' => \Drupal\shop\OrderForm::class]], links: ['canonical' => '/order'])]
class Order {}
`,
	"modules/shop/shop.routing.yml": `shop.page:
  path: '/shop'
  defaults:
    _controller: '\Drupal\shop\Page::view'
    _title_callback: '\Drupal\shop\Page::inherited'
    _custom_access: 'shop.access:check'
    _form: '\Drupal\shop\Page::missing'
    _entity_form: 'shop_order.edit'
    _entity_list: 'shop_order'
shop.other:
  defaults:
    _controller: '\Drupal\nowhere\Page::other'
    _custom_access: 'shop.gone:gone'
    _title_callback: 'shop.unknown:unknown'
    _entity_form: 'shop_order.delete'
    _entity_list: 'node'
`,
	"modules/shop/shop.links.menu.yml": "shop.menu:\n  route_name: shop.page\n  base_route: shop.nothing\n",
}

func TestDrupalRouteDefinition(t *testing.T) {
	root := t.TempDir()
	idx := symbols.NewIndex()
	for name, text := range drupalRouteFiles {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(name, ".php") {
			idx.IndexFile(symbols.PathToURI(path), text)
		}
	}
	const routing, menu = "modules/shop/shop.routing.yml", "modules/shop/shop.links.menu.yml"
	find := func(a *Analyzer, file, after string) string {
		src := drupalRouteFiles[file]
		loc := a.FindYAMLDefinition(symbols.PathToURI(filepath.Join(root, file)), src, afterText(t, src, after))
		if loc == nil {
			return ""
		}
		return strings.Join(locationLines([]protocol.Location{*loc}), "")
	}
	a := NewAnalyzer(idx, nil)
	if got := find(a, routing, `_controller: '\Drupal\shop\Pa`); got != "" {
		t.Errorf("without Drupal's routes, went to %s", got)
	}
	plugins := frameworkdrupal.DiscoverPlugins(idx)
	routes := frameworkdrupal.NewRoutes(plugins)
	routes.Scan(root, idx)
	a.SetDrupalPlugins(plugins)
	a.SetDrupalRoutes(routes)
	if got := find(a, routing, "'shop.access:ch"); got != "" {
		t.Errorf("a service without a container went to %s", got)
	}
	services := container.NewContainerAnalyzer(idx, root, "drupal")
	if err := services.Analyze(); err != nil {
		t.Fatal(err)
	}
	a.container = services
	for _, c := range []struct{ file, after, want string }{
		{routing, `_controller: '\Drupal\shop\Pa`, "Page.php:2"},
		{routing, `Page::vi`, "Page.php:5"},
		{routing, `Page::inh`, "Base.php:3"},
		{routing, `Page::miss`, ""},
		{routing, `'shop.acc`, "Access.php:2"},
		{routing, `'shop.access:ch`, "Access.php:3"},
		{routing, `'shop_order.ed`, "OrderForm.php:4"},
		{routing, `_entity_list: 'shop`, "Orders.php:5"},
		{routing, `'\Drupal\nowhere\Pa`, ""},
		{routing, `'shop.gone:go`, ""},
		{routing, `'shop.unknown:un`, ""},
		{routing, `'shop_order.del`, "Order.php:4"},
		{routing, `'no`, ""},
		{menu, "route_name: shop", "shop.routing.yml:0"},
		{menu, "base_route: shop", ""},
	} {
		if got := find(a, c.file, c.after); got != c.want {
			t.Errorf("%s: went to %q, want %q", c.after, got, c.want)
		}
	}
	const uri = "file:///page.php"
	const src = "<?php\n\\Drupal\\Core\\Url::fromRoute('shop.page');\n\\Drupal\\Core\\Url::fromRoute('entity.shop_order.canonical');\n\\Drupal\\Core\\Url::fromRoute('nothing');\nfunction nothing() {}\nstrlen('shop.page not');\n"
	idx.IndexFile(uri, src)
	for after, want := range map[string]string{"fromRoute('shop": "shop.routing.yml:0", "fromRoute('entity": "Order.php:4", "fromRoute('noth": "", "strlen('shop": ""} {
		got := ""
		if loc := a.FindDefinition(uri, src, afterText(t, src, after)); loc != nil {
			got = strings.Join(locationLines([]protocol.Location{*loc}), "")
		}
		if got != want {
			t.Errorf("%s: went to %q, want %q", after, got, want)
		}
	}
}
