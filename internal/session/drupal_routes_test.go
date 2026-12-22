package session

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

const drupalRoutePage = `<?php
namespace Drupal\shop\Controller;
use Drupal\Core\Controller\ControllerBase;
use Drupal\Core\Form\FormStateInterface;
use Drupal\Core\Link;
use Drupal\Core\Url;

class ShopController extends ControllerBase {
    public function page(FormStateInterface $form_state) {
        Url::fromRoute('shop.settings');
        Link::createFromRoute('Ajax', 'system.ajax');
        $form_state->setRedirect('system.status');
        if (\Drupal::routeMatch()->getRouteName() === 'shop.settings') {}
        return $this->redirect('shop.added');
    }
}
`

const drupalRouting = `route_callbacks:
  - '\Drupal\shop\Routes::routes'
shop.settings:
  path: '/admin/config/shop'
  defaults:
    _controller: '\Drupal\shop\Controller\ShopController::page'
    _custom_access: 'shop.access:check'
    _entity_form: 'coupon.add'
`

const drupalLinks = "shop.settings:\n  title: Shop\n  route_name: system.ajax\n"

var drupalRouteSite = map[string]string{
	"core/lib/Drupal.php": "<?php\nclass Drupal {\n    /** @return \\Drupal\\Core\\Routing\\RouteMatchInterface */\n    public static function routeMatch() {}\n}\n",
	"core/lib/Drupal/Core/stubs.php": `<?php
namespace Drupal\Core\Controller { class ControllerBase { protected function redirect($route_name) {} } }
namespace Drupal\Core\Form { interface FormStateInterface { public function setRedirect($route_name); } }
namespace Drupal\Core\Routing { interface RouteMatchInterface { public function getRouteName(); } }
namespace Drupal\Core { class Url { public static function fromRoute($route_name) {} } class Link { public static function createFromRoute($text, $route_name) {} } }
namespace Drupal\Core\Entity\Annotation { class EntityType {} class ConfigEntityType extends EntityType {} }
`,
	"core/modules/system/system.info.yml":            "name: System\ntype: module\n",
	"core/modules/system/system.routing.yml":         "system.ajax:\n  path: '/system/ajax'\n",
	"core/modules/system/src/Form/StatusForm.php":    "<?php\nnamespace Drupal\\system\\Form;\nuse Symfony\\Component\\Routing\\Attribute\\Route;\n#[Route(path: '/status', name: 'system.status')]\nclass StatusForm {}\n",
	"modules/shop/shop.info.yml":                     "name: Shop\ntype: module\n",
	"modules/shop/shop.routing.yml":                  drupalRouting,
	"modules/shop/shop.links.menu.yml":               drupalLinks,
	"modules/shop/shop.services.yml":                 "services:\n  shop.access:\n    class: Drupal\\shop\\Access\n",
	"modules/shop/src/Access.php":                    "<?php\nnamespace Drupal\\shop;\nclass Access {\n    public function check() {}\n}\n",
	"modules/shop/src/Routes.php":                    "<?php\nnamespace Drupal\\shop;\nclass Routes {\n    public function routes() { return ['shop.added' => new \\Symfony\\Component\\Routing\\Route('/added')]; }\n}\n",
	"modules/shop/src/Entity/Coupon.php":             "<?php\nnamespace Drupal\\shop\\Entity;\n/**\n * @ConfigEntityType(\n *   id = \"coupon\",\n *   handlers = { \"form\" = { \"add\" = \"Drupal\\shop\\Form\\CouponForm\" } },\n * )\n */\nclass Coupon {}\n",
	"modules/shop/src/Form/CouponForm.php":           "<?php\nnamespace Drupal\\shop\\Form;\nclass CouponForm {}\n",
	"modules/shop/src/Controller/ShopController.php": drupalRoutePage,
}

// Go to definition on a route's name reaches where it's declared, and on a
// routing file's handlers their class, method or form.
func TestDrupalRoutes(t *testing.T) {
	s, root := openProject(t, drupalRouteSite)
	const page, routing, links = "modules/shop/src/Controller/ShopController.php", "modules/shop/shop.routing.yml", "modules/shop/shop.links.menu.yml"
	for _, c := range []struct{ file, anchor, want string }{
		{page, "fromRoute('shop", routing + ":2"},
		{page, "'Ajax', 'system", "core/modules/system/system.routing.yml:0"},
		{page, "setRedirect('sys", "core/modules/system/src/Form/StatusForm.php:4"},
		{page, "=== 'shop", routing + ":2"},
		{page, "redirect('shop", "modules/shop/src/Routes.php:3"},
		{routing, "ShopController::pa", page + ":8"},
		{routing, "shop.access:ch", "modules/shop/src/Access.php:3"},
		{routing, "'coupon.a", "modules/shop/src/Form/CouponForm.php:2"},
		{routing, "Routes::rou", "modules/shop/src/Routes.php:3"},
		{links, "route_name: sys", "core/modules/system/system.routing.yml:0"},
	} {
		src := drupalRouteSite[c.file]
		find := s.Analyzer().FindDefinition
		if c.file != page {
			find = s.Analyzer().FindYAMLDefinition
		}
		loc := find(siteURI(root, c.file), src, positionOf(t, src, c.anchor, len(c.anchor)))
		if loc == nil {
			t.Errorf("%s: no definition", c.anchor)
		} else if got := locationNames(t, root, []protocol.Location{*loc}); got[0] != c.want {
			t.Errorf("%s: definition = %s, want %s", c.anchor, got[0], c.want)
		}
	}
}

func TestDrupalRouteNameCompletion(t *testing.T) {
	s, root := openProject(t, drupalRouteSite)
	labels := func(items []protocol.CompletionItem) []string {
		var out []string
		for _, item := range items {
			out = append(out, item.Label)
		}
		return out
	}
	want := []string{"system.ajax", "system.status"}
	pos := positionOf(t, drupalRoutePage, "'Ajax', 'sys", len("'Ajax', 'sys"))
	if got := labels(s.Completion().GetCompletions(siteURI(root, "modules/shop/src/Controller/ShopController.php"), drupalRoutePage, pos)); !slices.Equal(got, want) {
		t.Errorf("in PHP: %v, want %v", got, want)
	}
	pos = positionOf(t, drupalLinks, "route_name: sys", len("route_name: sys"))
	if got := labels(s.Completion().GetYAMLCompletions(siteURI(root, "modules/shop/shop.links.menu.yml"), drupalLinks, pos)); !slices.Equal(got, want) {
		t.Errorf("in YAML: %v, want %v", got, want)
	}
}
