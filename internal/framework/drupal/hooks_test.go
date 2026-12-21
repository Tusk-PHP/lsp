package drupal

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const hooksAPI = `<?php
/**
 * Perform periodic actions.
 */
function hook_cron() {}
function hook_form_alter(&$form, $form_state, $form_id) {}
function hook_form_FORM_ID_alter(&$form, $form_state, $form_id) {}
function hook_form_BASE_FORM_ID_alter(&$form, $form_state, $form_id) {}
function hook_ENTITY_TYPE_insert($entity) {}
function hook_help($route_name, $route_match) {}
function hook_install($is_syncing) {}
function hook_update_N(&$sandbox) {}
function hook_form_system_theme_settings_alter(&$form, $form_state) {}
`

// indexTree writes files under a new root and indexes them, returning the
// index and the root.
func indexTree(t *testing.T, files map[string]string) (*symbols.Index, string) {
	t.Helper()
	root := writeTree(t, files)
	idx := symbols.NewIndex()
	for name, body := range files {
		if strings.HasSuffix(name, ".yml") {
			continue
		}
		idx.IndexFile(symbols.PathToURI(filepath.Join(root, name)), body)
	}
	return idx, root
}

func implementationNames(impls []HookImplementation) string {
	var out []string
	for _, impl := range impls {
		out = append(out, impl.Symbol)
	}
	return strings.Join(out, " ")
}

var hookSite = map[string]string{
	"core/lib/Drupal/Core/Form/form.api.php": hooksAPI,
	"modules/custom/shop/shop.info.yml":      "name: Shop\ntype: module\ncore_version_requirement: ^11\n",
	"modules/custom/shop/shop.module": `<?php
function shop_cron() {}
function shop_form_alter(&$form, $form_state, $form_id) {}
function shop_form_user_login_form_alter(&$form, $form_state) {}
function shop_node_insert($node) {}
function shop_helper() {}
function other_cron() {}
`,
	"modules/custom/shop/shop.install": `<?php
function shop_install($is_syncing) {}
function shop_update_10001(&$sandbox) {}
`,
	"modules/custom/shop/includes/shop.inc": "<?php\nfunction shop_help($route_name, $route_match) {}\n",
	"modules/custom/shop/src/Hook/ShopHooks.php": `<?php
namespace Drupal\shop\Hook;

use Drupal\Core\Hook\Attribute\Hook;

#[Hook('help', method: 'help')]
class ShopHooks {
    #[Hook('cron')]
    public function cron(): void {}
    #[Hook(hook: 'form_node_form_alter')]
    public function nodeForm(&$form): void {}
    public function help(): string { return ''; }
}
`,
	"modules/custom/shop/src/Controller/Cart.php": `<?php
namespace Drupal\shop\Controller;
use Drupal\Core\Hook\Attribute\Hook;
class Cart {
    #[Hook('cron')]
    public function notDiscovered(): void {}
}
`,
	"orphan/orphan.module":              "<?php\nfunction orphan_cron() {}\n",
	"themes/olivero/olivero.info.yml":   "name: Olivero\ntype: theme\ncore: 8.x\n",
	"themes/olivero/theme-settings.php": "<?php\nfunction olivero_form_system_theme_settings_alter(&$form, $form_state) {}\n",
}

func TestHooksLinkImplementationsToDeclarations(t *testing.T) {
	idx, _ := indexTree(t, hookSite)
	hooks := DiscoverHooks(idx)
	cases := []struct {
		hook string
		want string
	}{
		{"cron", `shop_cron Drupal\shop\Hook\ShopHooks::cron`},
		{"form_alter", "shop_form_alter"},
		{"form_FORM_ID_alter", `shop_form_user_login_form_alter Drupal\shop\Hook\ShopHooks::nodeForm`},
		{"ENTITY_TYPE_insert", "shop_node_insert"},
		{"help", `Drupal\shop\Hook\ShopHooks::help`},
		{"install", "shop_install"},
		{"update_N", "shop_update_10001"},
		{"form_system_theme_settings_alter", "olivero_form_system_theme_settings_alter"},
	}
	for _, tc := range cases {
		decl, ok := hooks.Declaration(tc.hook)
		if !ok {
			t.Errorf("%s isn't documented", tc.hook)
			continue
		}
		if got := implementationNames(hooks.Implementations(decl)); got != tc.want {
			t.Errorf("implementations of hook_%s = %q, want %q", tc.hook, got, tc.want)
		}
	}
}

func TestHookDeclarationOfAName(t *testing.T) {
	idx, _ := indexTree(t, hookSite)
	hooks := DiscoverHooks(idx)
	for name, want := range map[string]string{
		"cron":                       "hook_cron",
		"form_alter":                 "hook_form_alter",
		"form_user_login_form_alter": "hook_form_FORM_ID_alter",
		"node_insert":                "hook_ENTITY_TYPE_insert",
		"update_9001":                "hook_update_N",
		"unknown":                    "",
		"insert":                     "",
	} {
		decl, _ := hooks.Declaration(name)
		if decl.Function != want {
			t.Errorf("Declaration(%q) = %q, want %q", name, decl.Function, want)
		}
	}
}

func TestHookImplementationAt(t *testing.T) {
	idx, root := indexTree(t, hookSite)
	hooks := DiscoverHooks(idx)
	module := symbols.PathToURI(filepath.Join(root, "modules/custom/shop/shop.module"))
	if impl, decl, ok := hooks.ImplementationAt(module, "shop_cron"); !ok || decl.Function != "hook_cron" || impl.Module != "shop" {
		t.Errorf("shop_cron implements %q (%v)", decl.Function, ok)
	}
	if _, _, ok := hooks.ImplementationAt(module, "shop_helper"); ok {
		t.Error("shop_helper isn't a hook implementation")
	}
	class := symbols.PathToURI(filepath.Join(root, "modules/custom/shop/src/Hook/ShopHooks.php"))
	if _, decl, ok := hooks.ImplementationAt(class, `Drupal\shop\Hook\ShopHooks::cron`); !ok || decl.Function != "hook_cron" {
		t.Errorf("ShopHooks::cron implements %q (%v)", decl.Function, ok)
	}
}

func TestHooksUpdateFile(t *testing.T) {
	idx, root := indexTree(t, hookSite)
	hooks := DiscoverHooks(idx)
	module := symbols.PathToURI(filepath.Join(root, "modules/custom/shop/shop.module"))
	idx.IndexFile(module, "<?php\nfunction shop_form_alter(&$form, $form_state, $form_id) {}\n")
	hooks.UpdateFile(idx, module)
	cron, _ := hooks.Declaration("cron")
	if got := implementationNames(hooks.Implementations(cron)); got != `Drupal\shop\Hook\ShopHooks::cron` {
		t.Errorf("after the edit, implementations of hook_cron = %q", got)
	}

	api := symbols.PathToURI(filepath.Join(root, "core/lib/Drupal/Core/Form/form.api.php"))
	idx.RemoveFile(api)
	hooks.UpdateFile(idx, api)
	if _, ok := hooks.Declaration("cron"); ok {
		t.Error("hook_cron is still documented after its file was removed")
	}
	idx.IndexFile(api, hooksAPI)
	hooks.UpdateFile(idx, api)
	if got := implementationNames(hooks.Implementations(cron)); got != `Drupal\shop\Hook\ShopHooks::cron` {
		t.Errorf("after the API file came back, implementations of hook_cron = %q", got)
	}
}

func TestHookDeclarations(t *testing.T) {
	idx, _ := indexTree(t, hookSite)
	hooks := DiscoverHooks(idx)
	decls := hooks.Declarations()
	if len(decls) != 9 || decls[0].Name != "ENTITY_TYPE_insert" {
		t.Errorf("Declarations() = %v", decls)
	}
	fn := idx.Lookup("hook_cron")
	if decl, ok := hooks.DeclaredBy(fn); !ok || decl.Name != "cron" {
		t.Errorf("DeclaredBy(hook_cron) = %v, %v", decl, ok)
	}
	shopCron := idx.Lookup("shop_cron")
	if _, ok := hooks.DeclaredBy(shopCron); ok {
		t.Error("shop_cron documents no hook")
	}
}
