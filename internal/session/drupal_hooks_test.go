package session

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const drupalHookAttribute = `<?php
namespace Drupal\Core\Hook\Attribute;
#[\Attribute(\Attribute::TARGET_CLASS | \Attribute::TARGET_METHOD | \Attribute::IS_REPEATABLE)]
class Hook {
    public function __construct(public string $hook, public string $method = '', public ?string $module = null) {}
}
`

const drupalModuleHandler = `<?php
namespace Drupal\Core\Extension;
interface ModuleHandlerInterface {
    public function invokeAll($hook, array $args = []);
    public function invoke($module, $hook, array $args = []);
    public function alter($type, &$data, &$context1 = null, &$context2 = null);
}
`

const drupalStatic = `<?php
class Drupal {
    public static function moduleHandler(): \Drupal\Core\Extension\ModuleHandlerInterface {}
}
`

const drupalCoreAPI = `<?php
/**
 * Perform periodic actions.
 *
 * Modules that require some commands to be executed periodically can
 * implement hook_cron().
 */
function hook_cron() {}

/**
 * Perform alterations before a form is rendered.
 */
function hook_form_alter(array &$form, $form_state, $form_id) {}

/**
 * Provide a form-specific alteration instead of the global hook_form_alter().
 */
function hook_form_FORM_ID_alter(array &$form, $form_state, $form_id) {}

/**
 * Provide online user help.
 */
function hook_help($route_name, $route_match) {}
`

const drupalShopModule = `<?php

/**
 * Implements hook_cron().
 */
function shop_cron() {
}

function shop_form_alter(array &$form, $form_state, $form_id) {}

function shop_form_user_login_form_alter(array &$form, $form_state, $form_id) {}

function shop_total() {}
`

const drupalShopHooks = `<?php
namespace Drupal\shop\Hook;

use Drupal\Core\Hook\Attribute\Hook;

class ShopHooks {
    #[Hook('cron')]
    public function cron(): void {}

    #[Hook('form_alter')]
    public function formAlter(array &$form): void {}
}
`

const drupalShopCron = `<?php
namespace Drupal\shop\Controller;

class CronController {
    public function run(): void {
        \Drupal::moduleHandler()->invokeAll('cron');
        \Drupal::moduleHandler()->invoke('shop', 'help');
        \Drupal::moduleHandler()->alter('form', $form);
        \Drupal::moduleHandler()->alter(['form', 'form_user_login_form'], $form);
    }
}
`

var drupalHookSite = map[string]string{
	"core/lib/Drupal.php":                                       drupalStatic,
	"core/lib/Drupal/Core/Hook/Attribute/Hook.php":              drupalHookAttribute,
	"core/lib/Drupal/Core/Extension/ModuleHandlerInterface.php": drupalModuleHandler,
	"core/core.api.php":                                         drupalCoreAPI,
	"modules/custom/shop/shop.info.yml":                         "name: Shop\ntype: module\ncore_version_requirement: ^11\n",
	"modules/custom/shop/shop.module":                           drupalShopModule,
	"modules/custom/shop/src/Hook/ShopHooks.php":                drupalShopHooks,
	"modules/custom/shop/src/Controller/CronController.php":     drupalShopCron,
}

func siteURI(root, name string) string {
	return symbols.PathToURI(filepath.Join(root, filepath.FromSlash(name)))
}

func locationNames(t *testing.T, root string, locs []protocol.Location) []string {
	t.Helper()
	var out []string
	for _, loc := range locs {
		path, err := symbols.URIToPath(loc.URI)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, path)
		out = append(out, filepath.ToSlash(rel)+":"+strconv.Itoa(loc.Range.Start.Line))
	}
	slices.Sort(out)
	return out
}

// Hovering a hook implementation, a #[Hook] method or a <module>_<hook>()
// function, shows the hook's documentation, and go to definition on its
// name leads to hook_<name>().
func TestDrupalHookImplementationHoverAndDefinition(t *testing.T) {
	s, root := openProject(t, drupalHookSite)
	apiURI := siteURI(root, "core/core.api.php")
	cases := []struct {
		file, anchor string
		offset       int
	}{
		{"modules/custom/shop/src/Hook/ShopHooks.php", "function cron", 10},
		{"modules/custom/shop/src/Hook/ShopHooks.php", "Hook('cron')", 7},
		{"modules/custom/shop/shop.module", "function shop_cron", 10},
		{"modules/custom/shop/src/Controller/CronController.php", "invokeAll('cron')", 12},
	}
	for _, tc := range cases {
		uri, src := siteURI(root, tc.file), drupalHookSite[tc.file]
		pos := positionOf(t, src, tc.anchor, tc.offset)
		h := s.Hover().GetHover(uri, src, pos)
		if h == nil || !strings.Contains(h.Contents.Value, "Perform periodic actions.") {
			t.Errorf("%s %q: hover = %v, want hook_cron()'s documentation", tc.file, tc.anchor, h)
		}
		loc := s.Analyzer().FindDefinition(uri, src, pos)
		if loc == nil || loc.URI != apiURI || loc.Range.Start.Line != 7 {
			t.Errorf("%s %q: definition = %v, want hook_cron() in core.api.php", tc.file, tc.anchor, loc)
		}
	}
}

// A helper in a .module file that implements no documented hook is left
// alone: its hover has no hook, its definition is itself.
func TestDrupalNonHookFunction(t *testing.T) {
	s, root := openProject(t, drupalHookSite)
	file := "modules/custom/shop/shop.module"
	uri, src := siteURI(root, file), drupalHookSite[file]
	pos := positionOf(t, src, "function shop_total", 10)
	if h := s.Hover().GetHover(uri, src, pos); h == nil || strings.Contains(h.Contents.Value, "Implements") {
		t.Errorf("hover of shop_total = %v", h)
	}
	if loc := s.Analyzer().FindDefinition(uri, src, pos); loc == nil || loc.URI != uri {
		t.Errorf("definition of shop_total = %v, want itself", loc)
	}
}

// Find references on hook_cron() lists its implementations, procedural and
// #[Hook] alike; go to implementation lists them alone.
func TestDrupalHookReferences(t *testing.T) {
	s, root := openProject(t, drupalHookSite)
	api := "core/core.api.php"
	uri, src := siteURI(root, api), drupalHookSite[api]
	pos := positionOf(t, src, "function hook_cron", 10)
	refs := locationNames(t, root, s.Analyzer().FindReferences(uri, src, pos))
	for _, want := range []string{"modules/custom/shop/shop.module:5", "modules/custom/shop/src/Hook/ShopHooks.php:7"} {
		if !slices.Contains(refs, want) {
			t.Errorf("references of hook_cron() = %v, want %s among them", refs, want)
		}
	}
	impls := locationNames(t, root, s.Analyzer().FindImplementation(uri, src, pos))
	if want := []string{"modules/custom/shop/shop.module:5", "modules/custom/shop/src/Hook/ShopHooks.php:7"}; !slices.Equal(impls, want) {
		t.Errorf("implementations of hook_cron() = %v, want %v", impls, want)
	}
}

// alter('form') invokes hook_form_alter: definition leads to it and go to
// implementation to its implementations; a form ID's alter type leads to
// hook_form_FORM_ID_alter.
func TestDrupalAlterReachesFormAlter(t *testing.T) {
	s, root := openProject(t, drupalHookSite)
	file := "modules/custom/shop/src/Controller/CronController.php"
	uri, src := siteURI(root, file), drupalHookSite[file]
	apiURI := siteURI(root, "core/core.api.php")

	pos := positionOf(t, src, "alter('form'", 8)
	if loc := s.Analyzer().FindDefinition(uri, src, pos); loc == nil || loc.URI != apiURI || loc.Range.Start.Line != 12 {
		t.Errorf("definition of alter('form') = %v, want hook_form_alter()", loc)
	}
	impls := locationNames(t, root, s.Analyzer().FindImplementation(uri, src, pos))
	if want := []string{"modules/custom/shop/shop.module:8", "modules/custom/shop/src/Hook/ShopHooks.php:10"}; !slices.Equal(impls, want) {
		t.Errorf("implementations of alter('form') = %v, want %v", impls, want)
	}

	pos = positionOf(t, src, "'form_user_login_form'", 2)
	if loc := s.Analyzer().FindDefinition(uri, src, pos); loc == nil || loc.URI != apiURI || loc.Range.Start.Line != 17 {
		t.Errorf("definition of the form_user_login_form alter type = %v, want hook_form_FORM_ID_alter()", loc)
	}
	pos = positionOf(t, src, "'help'", 2)
	if loc := s.Analyzer().FindDefinition(uri, src, pos); loc == nil || loc.URI != apiURI || loc.Range.Start.Line != 22 {
		t.Errorf("definition of invoke('shop', 'help') = %v, want hook_help()", loc)
	}
}

// #[Hook('…')] completes the documented hooks' names.
func TestDrupalHookNameCompletion(t *testing.T) {
	s, root := openProject(t, drupalHookSite)
	file := "modules/custom/shop/src/Hook/ShopHooks.php"
	uri := siteURI(root, file)
	src := strings.Replace(drupalHookSite[file], "#[Hook('cron')]", "#[Hook('fo')]", 1)
	var labels []string
	for _, item := range s.Completion().GetCompletions(uri, src, positionOf(t, src, "Hook('fo", 8)) {
		labels = append(labels, item.Label)
	}
	if want := []string{"form_FORM_ID_alter", "form_alter"}; !slices.Equal(labels, want) {
		t.Errorf("completions in #[Hook('fo')] = %v, want %v", labels, want)
	}
}
