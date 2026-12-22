package drupal

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const routeAPI = `<?php
namespace Drupal\Core { class Url { public static function fromRoute($route_name) {} public function __construct($route_name) {} public function getRouteName() {} } class Link { public static function createFromRoute($text, $route_name) {} } }
namespace Drupal\Core\Controller { class ControllerBase { protected function redirect($route_name) {} } }
namespace Drupal\Core\Form { class FormBase { protected function redirect($route_name) {} } interface FormStateInterface { public function setRedirect($route_name); } }
namespace Symfony\Component\Routing\Generator { interface UrlGeneratorInterface { public function generate(string $name); } }
namespace Symfony\Component\Routing { class RouteCollection { public function get(string $name) {} } }
namespace Drupal\Core\Routing {
interface UrlGeneratorInterface extends \Symfony\Component\Routing\Generator\UrlGeneratorInterface { public function generateFromRoute(string $name); public function getPathFromRoute(string $name); }
interface RouteProviderInterface { public function getRouteByName($name); }
interface RouteMatchInterface { public function getRouteName(); } }
namespace Drupal\Core\Access { interface AccessManagerInterface { public function checkNamedRoute($route_name); } }
`

const routeUses = `<?php
namespace Drupal\shop;
use Drupal\Core\Access\AccessManagerInterface;
use Drupal\Core\Controller\ControllerBase;
use Drupal\Core\Form\FormStateInterface;
use Drupal\Core\Link;
use Drupal\Core\Routing\RouteMatchInterface;
use Drupal\Core\Routing\RouteProviderInterface;
use Drupal\Core\Routing\UrlGeneratorInterface;
use Drupal\Core\Url;
use Symfony\Component\Routing\RouteCollection;
class ShopUrl extends Url {}
class Page extends ControllerBase {
  function page(FormStateInterface $state, RouteMatchInterface $match, UrlGeneratorInterface $urls, RouteProviderInterface $provider, AccessManagerInterface $access, RouteCollection $routes, $unknown, $route_name) {
    Url::fromRoute('r01');
    \Drupal\Core\Url::fromRoute(route_name: 'r02');
    ShopUrl::fromRoute('r03');
    new Url('r04');
    Link::createFromRoute('n01', 'r05');
    $this->redirect('r06');
    $state->setRedirect('r07', ['n02' => 'n03']);
    $urls->generateFromRoute('r08');
    $urls->generate('r09');
    $urls->getPathFromRoute('r10');
    $provider->getRouteByName('r11');
    $access->checkNamedRoute('r12');
    $routes->get('r13');
    if ($match->getRouteName() == 'r14' || 'r15' !== $match?->getRouteName()) {}
    if (($match->getRouteName() ?? '') === "r16") {}
    if (in_array($match->getRouteName(), ['r17', 'r18'], TRUE)) {}
    switch ($match->getRouteName()) { case 'r19': 'n04'; default: }
    $x = match ($route_name) { 'r20', 'r21' => 'n05', default => 'n06' };
    if ((string) $routeName != 'r22') {}
    Url::fromRoute($x, ['n07']);
    Other::fromRoute('n08');
    $unknown->redirect('n09');
    $unknown->get('n10');
    $match->getRouteName() . 'n11';
    $name == 'n12';
    in_array($name, ['n13']);
    in_array('n14', [$match->getRouteName()]);
    array_search($route_name, ['n15']);
    $match->getParameter('n16') === 'n17';
    $match->getRouteName() === "n18$x";
    switch ($name) { case 'n19': }
    Url::fromRoute(['n20']);
    fromRoute('n21');
    $state->setRedirect(other: 'n22');
    new Link('n23'); new class('no') {};
    match (TRUE) { $route_name == 'r23' => 'n24' };
    in_array($route_name, $names, 'n25');
    Url::fromRoute($a ? 'n26' : 'n27');
  }
}
`

func TestRouteNamesInPHP(t *testing.T) {
	index := symbols.NewIndex()
	index.IndexFile("file:///api.php", routeAPI)
	const uri = "file:///page.php"
	index.IndexFile(uri, routeUses)
	tree := parser.ParseTreeIn(routeUses, index.GrammarOf(uri))
	file := parser.FileNodeOf(routeUses, tree)
	r := resolve.NewResolver(index)
	routes := NewRoutes(NewPlugins())
	seen := 0
	for i := 0; i+3 < len(routeUses); i++ {
		word := routeUses[i : i+3]
		if q := routeUses[i-min(i, 1)]; q != '\'' && q != '"' || word[0] != 'r' && word[0] != 'n' || strings.Trim(word[1:], "0123456789") != "" {
			continue
		}
		seen++
		name, ok := routes.NameAt(r, index, file, uint32(i+2))
		if ok != (word[0] == 'r') || ok && (name.Text != word || name.Partial != word[:2]) {
			t.Errorf("%s: %+v, %v", word, name, ok)
		}
	}
	if seen != 50 {
		t.Errorf("looked at %d names, want 50", seen)
	}
	var none *Routes
	if _, ok := none.NameAt(r, index, file, uint32(strings.Index(routeUses, "r01"))); ok {
		t.Error("a project that isn't Drupal has route names")
	}
}

func TestUnfinishedRouteNames(t *testing.T) {
	index := symbols.NewIndex()
	index.IndexFile("file:///api.php", routeAPI)
	for _, src := range []string{
		"<?php\n\\Drupal\\Core\\Url::fromRoute('sho",
		"<?php\n\\Drupal\\Core\\Url::fromRoute('sho');",
		"<?php\nif ($route_name === 'sho",
	} {
		tree := parser.ParseTreeIn(src, index.GrammarOf("file:///x.php"))
		name, ok := NewRoutes(NewPlugins()).NameAt(resolve.NewResolver(index), index, parser.FileNodeOf(src, tree), uint32(strings.Index(src, "sho")+3))
		if !ok || name.Partial != "sho" {
			t.Errorf("%q: %+v, %v", src, name, ok)
		}
	}
}
