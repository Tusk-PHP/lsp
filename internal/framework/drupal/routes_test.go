package drupal

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// routeSite is a site whose routes are declared in every way they can be
// read from: YAML, attributes, literal names in PHP, and entity types' links.
var routeSite = map[string]string{
	"core/lib/Drupal.php": "<?php\nclass Drupal {}\n",
	"core/lib/Drupal/Core/routing.php": `<?php
namespace Drupal\Component\Plugin\Attribute { interface AttributeInterface {} class Plugin implements AttributeInterface {} }
namespace Drupal\Component\Annotation { interface AnnotationInterface {} }
namespace Drupal\Core\Entity\Attribute {
class EntityType extends \Drupal\Component\Plugin\Attribute\Plugin {}
class ContentEntityType extends EntityType {}
class ConfigEntityType extends EntityType {} }
namespace Drupal\Core\Entity\Annotation {
class EntityType implements \Drupal\Component\Annotation\AnnotationInterface {}
class ConfigEntityType extends EntityType {} }
namespace Drupal\Core\Entity\Routing { interface EntityRouteProviderInterface {} class DefaultHtmlRouteProvider implements EntityRouteProviderInterface {} }
namespace Drupal\Core\Routing { abstract class RouteSubscriberBase {} }
namespace Drupal\Core\Routing\Attribute { class Route extends \Symfony\Component\Routing\Attribute\Route {} }
`,
	"core/modules/system/system.info.yml": "name: System\ntype: module\n",
	"core/modules/system/system.routing.yml": `# Routes.
system.ajax:
  path: '/system/ajax'
  options:
    path: 'not this'
  defaults:
    _controller: '\Drupal\Core\Form\FormAjaxController::content'
`,
	"core/modules/system/src/Controller/SystemController.php": `<?php
namespace Drupal\system\Controller;
use Symfony\Component\Routing\Attribute\Route;
class SystemController {
  #[Route(path: '/admin', name: 'system.admin')]
  public function overview() {}
  #[Route('/x', 'system.positional')]
  #[Route(path: '/y', name: self::NAME)]
  #[Other(name: 'system.other')]
  public function other() {}
}
#[Route(path: '/prefix', name: 'prefix.')]
class Prefixed {
  #[Route(path: '/a', name: 'a')]
  public function a() {}
}
#[Route(path: '/invoked', name: 'system.invoked')]
class Invoked {
  public function __invoke() {}
}
`,
	"core/modules/system/src/Form/StatusForm.php": `<?php
namespace Drupal\system\Form;
use Drupal\Core\Routing\Attribute\Route;
#[Route(path: '/status', name: 'system.status')]
class StatusForm {}
`,
	"core/modules/system/src/NotRouted.php": `<?php
namespace Drupal\system;
use Symfony\Component\Routing\Attribute\Route;
#[Route(path: '/no', name: 'system.not_discovered')]
class NotRouted {}
`,
	"core/modules/system/tests/modules/fake/src/Form/FakeForm.php": `<?php
namespace Drupal\fake\Form;
use Symfony\Component\Routing\Attribute\Route;
#[Route(path: '/fake', name: 'fake.form')]
class FakeForm {}
`,
	"modules/custom/shop/shop.info.yml": "name: Shop\ntype: module\n",
	"modules/custom/shop/shop.routing.yml": `route_callbacks:
  - '\Drupal\shop\Routing\ShopRoutes::routes'
  - "\\Drupal\\shop\\Routing\\Gone::routes"
shop.settings:
  path: '/admin/config/shop'
'shop.quoted': &quoted # quoted
  path: /quoted
shop.flow: { path: '/flow', defaults: { _title: 'x' } }
shop.scalar: 'no route'
system.ajax:
  alias: shop.settings
`,
	"modules/custom/shop/other.routing.yml": "other.route:\n  path: '/other'\n",
	"modules/custom/shop/src/Routing/ShopRoutes.php": `<?php
namespace Drupal\shop\Routing;
use Symfony\Component\Routing\Route;
class ShopRoutes {
  public function routes() {
    $routes['shop.assigned'] = new Route('/assigned');
    $routes["shop.dynamic_$id"] = new Route('/dynamic');
    $routes['not.a.route'] = 1;
    $this->add('one argument');
    return $routes + ['shop.listed' => new Route($path)];
  }
}
`,
	"modules/custom/shop/src/Routing/Subscriber.php": `<?php
namespace Drupal\shop\Routing;
use Drupal\Core\Routing\RouteSubscriberBase;
class Subscriber extends RouteSubscriberBase {
  protected function alterRoutes($collection) {
    $collection->add('shop.subscribed', $clone);
    $collection->add('entity.' . $type . '.x', $clone);
  }
}
`,
	"modules/custom/shop/src/Entity/OrderRoutes.php": `<?php
namespace Drupal\shop\Entity;
use Drupal\Core\Entity\Routing\DefaultHtmlRouteProvider;
class OrderRoutes extends DefaultHtmlRouteProvider {
  public function getRoutes($type) { $c->add('shop.add_order', $route); }
}
`,
	"modules/custom/shop/src/Entity/Order.php": `<?php
namespace Drupal\shop\Entity;
use Drupal\Core\Entity\Attribute\ContentEntityType;
use Drupal\shop\Form\OrderForm;
#[ContentEntityType(
  id: 'shop_order',
  handlers: [
    'list_builder' => OrderList::class,
    'form' => [, 'default' => OrderForm::class, 'delete' => 'Drupal\shop\Form\OrderDelete', 'odd' => $x],
  ],
  links: [, 'canonical' => '/order/{shop_order}', 'edit-form' => '/order/{shop_order}/edit', 'drupal:content-translation' => '/t', $odd],
)]
class Order {}
#[ContentEntityType(id: 'shop_line', links: self::LINKS, handlers: self::HANDLERS)]
#[Other]
class Line {}
#[ContentEntityType(id: 'shop_plain')]
class Plain {}
`,
	"modules/custom/shop/src/Entity/Voucher.php": `<?php
namespace Drupal\shop\Entity;
/**
 * @ConfigEntityType(
 *   id = "voucher",
 *   label = @Translation("Voucher"),
 *   handlers = {
 *     "list_builder" = "Drupal\shop\VoucherList",
 *     "form" = {
 *       "add" = "Drupal\shop\Form\VoucherForm",
 *     },
 *   },
 *   links = {
 *     "add-form" = "/voucher/add",
 *     "collection" = "/vouchers"
 *   }
 * )
 */
class Voucher {}
`,
}

func writeSite(t testing.TB, files map[string]string) (string, *symbols.Index) {
	t.Helper()
	root := t.TempDir()
	index := symbols.NewIndex()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(name, ".php") {
			index.IndexFile(symbols.PathToURI(path), text)
		}
	}
	return root, index
}

func scanSite(t testing.TB, files map[string]string) (string, *symbols.Index, *Plugins, *Routes) {
	t.Helper()
	root, index := writeSite(t, files)
	plugins := DiscoverPlugins(index)
	routes := NewRoutes(plugins)
	routes.Scan(root, index)
	return root, index, plugins, routes
}

func TestRoutesAreFoundWhereverTheyAreDeclared(t *testing.T) {
	_, index, _, routes := scanSite(t, routeSite)
	for name, want := range map[string]struct {
		file string
		line int
		path string
	}{
		"system.ajax":                           {"system.routing.yml", 1, "/system/ajax"},
		"shop.settings":                         {"shop.routing.yml", 3, "/admin/config/shop"},
		"shop.quoted":                           {"shop.routing.yml", 5, "/quoted"},
		"shop.flow":                             {"shop.routing.yml", 7, "/flow"},
		"system.admin":                          {"SystemController.php", 5, "/admin"},
		"system.positional":                     {"SystemController.php", 9, "/x"},
		"prefix.a":                              {"SystemController.php", 14, "/prefix/a"},
		"system.invoked":                        {"SystemController.php", 17, "/invoked"},
		"system.status":                         {"StatusForm.php", 4, "/status"},
		"shop.assigned":                         {"ShopRoutes.php", 5, "/assigned"},
		"shop.listed":                           {"ShopRoutes.php", 9, ""},
		"shop.subscribed":                       {"Subscriber.php", 5, ""},
		"shop.add_order":                        {"OrderRoutes.php", 4, ""},
		"entity.shop_order.canonical":           {"Order.php", 12, ""},
		"entity.shop_order.edit_form":           {"Order.php", 12, ""},
		"entity.voucher.collection":             {"Voucher.php", 18, ""},
		"entity.shop_order.content_translation": {"Order.php", 12, ""},
	} {
		route, ok := routes.Find(index, name)
		if !ok {
			t.Errorf("%s: not found", name)
			continue
		}
		if !strings.HasSuffix(route.URI, "/"+want.file) || route.Range.Start.Line != want.line || route.Path != want.path || route.Name != name {
			t.Errorf("%s = %+v, want %+v", name, route, want)
		}
	}
	for _, name := range []string{
		"", "route_callbacks", "shop.scalar", "other.route", "system.other", "system.not_discovered", "fake.form", "not.a.route",
		"one argument", "entity.", "entity.shop_order", "entity.shop_order.delete_form", "entity.node.canonical", "prefix.", "a",
	} {
		if route, ok := routes.Find(index, name); ok {
			t.Errorf("%q found: %+v", name, route)
		}
	}
	route, _ := routes.Find(index, "shop.quoted")
	if route.Range.Start.Character != 1 || route.Range.End.Character != 1+len("shop.quoted") {
		t.Errorf("shop.quoted's range = %+v", route.Range)
	}
}

// Test modules are told by where they are in the site, not where it is.
func TestRoutesOfASiteInATestsFolder(t *testing.T) {
	files := make(map[string]string)
	for name, text := range routeSite {
		files["tests/site/"+name] = text
	}
	parent, index := writeSite(t, files)
	root := filepath.Join(parent, "tests", "site")
	routes := NewRoutes(DiscoverPlugins(index))
	routes.Scan(root, index)
	expect := func(when string) {
		t.Helper()
		for name, want := range map[string]bool{"system.ajax": true, "system.status": true, "fake.form": false} {
			if _, ok := routes.Find(index, name); ok != want {
				t.Errorf("%s: %s found = %v", when, name, ok)
			}
		}
	}
	expect("once scanned")
	for _, name := range []string{"core/modules/system/src/Form/StatusForm.php", "core/modules/system/tests/modules/fake/src/Form/FakeForm.php"} {
		routes.UpdateFile(index, symbols.PathToURI(filepath.Join(root, name)))
	}
	routes.FilesChanged(index, []string{filepath.Join(root, "core/modules/system/system.routing.yml")})
	expect("once updated")
}

func names(routes []Route) []string {
	out := make([]string, len(routes))
	for i, r := range routes {
		out[i] = r.Name
	}
	return out
}

func TestRoutesStartingWith(t *testing.T) {
	_, index, _, routes := scanSite(t, routeSite)
	for partial, want := range map[string][]string{
		"shop.a":             {"shop.add_order", "shop.assigned"},
		"SYSTEM.A":           {"system.admin", "system.ajax"},
		"entity.shop_order.": {"entity.shop_order.canonical", "entity.shop_order.content_translation", "entity.shop_order.edit_form"},
		"entity.v":           {"entity.voucher.add_form", "entity.voucher.collection"},
		"nothing":            {},
	} {
		if got := names(routes.StartingWith(index, partial, "file:///x.php")); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", partial, got, want)
		}
	}
	all := names(routes.StartingWith(index, "", "file:///x.php"))
	if !slices.Contains(all, "entity.voucher.collection") || !slices.Contains(all, "shop.flow") || !slices.IsSorted(all) {
		t.Errorf("all routes = %v", all)
	}
}

// The routes follow the files that declare them.
func TestRoutesFollowTheirFiles(t *testing.T) {
	root, index, plugins, routes := scanSite(t, routeSite)
	at := func(name string) string { return filepath.Join(root, filepath.FromSlash(name)) }
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(at(name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(when string, found map[string]bool) {
		t.Helper()
		for name, want := range found {
			if _, ok := routes.Find(index, name); ok != want {
				t.Errorf("%s: %s found = %v", when, name, ok)
			}
		}
	}
	const yaml = "modules/custom/shop/shop.routing.yml"
	write(yaml, "shop.renamed:\n  path: '/r'\n")
	routes.FilesChanged(index, []string{at(yaml), at("README.md")})
	expect("after the YAML changed", map[string]bool{"shop.renamed": true, "shop.settings": false, "shop.assigned": false, "system.ajax": true})
	write(yaml, "route_callbacks:\n  - '\\Drupal\\shop\\Routing\\ShopRoutes::routes'\n")
	routes.FilesChanged(index, []string{at(yaml)})
	expect("after its callback came back", map[string]bool{"shop.renamed": false, "shop.assigned": true})

	edit := func(name, text string) {
		uri := symbols.PathToURI(at(name))
		index.IndexFile(uri, text)
		plugins.UpdateFile(index, uri)
		routes.UpdateFile(index, uri)
	}
	const callback = "modules/custom/shop/src/Routing/ShopRoutes.php"
	edit(callback, strings.ReplaceAll(routeSite[callback], "shop.assigned", "shop.edited"))
	expect("after the callback's class changed", map[string]bool{"shop.assigned": false, "shop.edited": true})
	const form = "core/modules/system/src/Form/StatusForm.php"
	edit(form, strings.ReplaceAll(routeSite[form], "system.status", "system.report"))
	expect("after an attribute changed", map[string]bool{"system.status": false, "system.report": true})
	uri := symbols.PathToURI(at(form))
	index.RemoveFile(uri)
	routes.UpdateFile(index, uri)
	expect("after the form was removed", map[string]bool{"system.report": false})

	// A folder deleted at once is reported as itself.
	if err := os.RemoveAll(at("core/modules/system")); err != nil {
		t.Fatal(err)
	}
	routes.FilesChanged(index, []string{at("core/modules/system")})
	expect("after its module was deleted", map[string]bool{"system.ajax": false, "system.admin": true})
	if err := os.Remove(at("modules/custom/shop/shop.info.yml")); err != nil {
		t.Fatal(err)
	}
	routes.FilesChanged(index, []string{at("modules/custom/shop/shop.info.yml")})
	expect("after it stopped being an extension", map[string]bool{"shop.edited": false})
	write("modules/custom/shop/shop.info.yml", "name: Shop\ntype: module\n")
	routes.FilesChanged(index, []string{at("modules/custom/shop/shop.info.yml")})
	expect("after it became one again", map[string]bool{"shop.edited": true})
}

func TestRoutesOfNothing(t *testing.T) {
	var none *Routes
	index := symbols.NewIndex()
	none.Scan(t.TempDir(), index)
	none.UpdateFile(index, "file:///x.php")
	none.FilesChanged(index, []string{"x.routing.yml"})
	if _, ok := none.Find(index, "x"); ok || none.StartingWith(index, "", "") != nil {
		t.Error("no routes, yet some were found")
	}
	if !slices.Equal(RoutesWatchGlobs(), []string{"**/*.routing.yml", "**/*.info.yml"}) {
		t.Errorf("globs = %v", RoutesWatchGlobs())
	}
}

func TestEntityHandlers(t *testing.T) {
	_, index, plugins, _ := scanSite(t, routeSite)
	for _, c := range []struct {
		typ, want string
		path      []string
	}{
		{"shop_order", `Drupal\shop\Form\OrderForm`, []string{"form", "default"}},
		{"shop_order", `Drupal\shop\Form\OrderDelete`, []string{"form", "delete"}},
		{"shop_order", `Drupal\shop\Entity\OrderList`, []string{"list_builder"}},
		{"voucher", `Drupal\shop\Form\VoucherForm`, []string{"form", "add"}},
		{"voucher", `Drupal\shop\VoucherList`, []string{"list_builder"}},
		{"shop_order", "", []string{"form", "odd"}},
		{"shop_order", "", []string{"form", "missing"}},
		{"shop_order", "", []string{"form"}},
		{"voucher", "", []string{"form", "missing"}},
		{"shop_line", "", []string{"form", "default"}},
		{"shop_plain", "", []string{"list_builder"}},
	} {
		class, handler, ok := plugins.EntityType(index, c.typ, c.path...)
		if !ok || class == "" || handler != c.want {
			t.Errorf("%s %v = %q, %q, %v; want %q", c.typ, c.path, class, handler, ok, c.want)
		}
	}
	if _, _, ok := plugins.EntityType(index, "node", "list_builder"); ok {
		t.Error("an entity type nothing declares was found")
	}
}

// A file edited during a scan stays current, and is read with the classes
// the scan found that add routes in code.
func TestRoutesScanKeepsFilesUpdatedMeanwhile(t *testing.T) {
	root, index := writeSite(t, routeSite)
	plugins := DiscoverPlugins(index)
	routes := NewRoutes(plugins)
	scan := routes.scans.Begin(&routes.mu)
	found := discoverRoutes(root, index, plugins)
	for name, edit := range map[string][2]string{
		"core/modules/system/src/Controller/SystemController.php": {"system.admin", "system.renamed"},
		"modules/custom/shop/src/Routing/ShopRoutes.php":          {"shop.assigned", "shop.reassigned"},
	} {
		uri := symbols.PathToURI(filepath.Join(root, filepath.FromSlash(name)))
		index.IndexFile(uri, strings.Replace(routeSite[name], edit[0], edit[1], 1))
		routes.UpdateFile(index, uri)
	}
	routes.finishScan(scan, found, index)
	for name, want := range map[string]bool{
		"system.renamed": true, "system.admin": false,
		"shop.reassigned": true, "shop.assigned": false,
		"system.ajax": true,
	} {
		if _, ok := routes.Find(index, name); ok != want {
			t.Errorf("%s found = %v, want %v", name, ok, want)
		}
	}
}
