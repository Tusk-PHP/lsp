package drupal

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// What isn't a hook or an implementation is skipped: a class or helper in an
// API file, a namespaced function in a .module file, a #[Hook] whose name
// isn't a string, an attribute that isn't #[Hook], a property, and a
// theme-settings.php with no theme next to it.
func TestHooksSkipWhatIsNotAHook(t *testing.T) {
	idx, root := indexTree(t, map[string]string{
		"core/core.api.php": `<?php
function hook_cron() {}
function hook_help() {}
function helper_for_docs() {}
function hook_() {}
class Example {}
`,
		"core/other.api.php":         "<?php\n/** Documented again. */\nfunction hook_cron() {}\n",
		"modules/shop/shop.info.yml": "name: Shop\ntype: module\ncore_version_requirement: ^11\n",
		"modules/shop/shop.module": `<?php
namespace Drupal\shop;
function shop_cron() {}
`,
		"modules/shop/src/Hook/Hooks.php": `<?php
namespace Drupal\shop\Hook;
use Drupal\Core\Hook\Attribute\Hook;
use Other\Attr;

#[Attr('cron')]
#[Hook('help')]
#[Hook('cron', module: 'other')]
class Invoked {
    public $cron;
    public function __invoke(): void {}
}

class Methods {
    #[Hook(self::HOOK)]
    public function constant(): void {}
    #[Hook('cron', 'run', 'node')]
    public function positional(): void {}
}
`,
		"themes/loose/theme-settings.php":  "<?php\nfunction loose_cron() {}\n",
		"themes/broken/theme-settings.php": "<?php\nfunction broken_cron() {}\n",
		"themes/broken/broken.info.yml":    "name: Broken\ntype: library\n",
	})
	hooks := DiscoverHooks(idx)
	names := map[string]bool{}
	for _, decl := range hooks.Declarations() {
		names[decl.Function] = true
	}
	if len(names) != 2 || !names["hook_cron"] || !names["hook_help"] {
		t.Errorf("declarations = %v, want hook_cron and hook_help", names)
	}
	cron, _ := hooks.Declaration("cron")
	if want := symbols.PathToURI(filepath.Join(root, "core/core.api.php")); cron.URI != want {
		t.Errorf("hook_cron is documented in %s, want the first file, core.api.php", cron.URI)
	}
	again := idx.GetFileSymbols(symbols.PathToURI(filepath.Join(root, "core/other.api.php")))
	if len(again) != 1 {
		t.Fatalf("other.api.php declares %v", again)
	}
	if _, ok := hooks.DeclaredBy(again[0]); ok {
		t.Error("the second hook_cron() is taken for the documented one")
	}
	if _, ok := hooks.DeclaredBy(idx.Lookup("helper_for_docs")); ok {
		t.Error("helper_for_docs() is taken for a hook")
	}
	impls := hooks.Implementations(cron)
	if got := implementationNames(impls); got != `Drupal\shop\Hook\Invoked::__invoke Drupal\shop\Hook\Methods::positional` {
		t.Errorf("implementations of hook_cron = %q", got)
	}
	for _, impl := range impls {
		if want := map[string]string{`Drupal\shop\Hook\Invoked::__invoke`: "other", `Drupal\shop\Hook\Methods::positional`: "node"}[impl.Symbol]; impl.Module != want {
			t.Errorf("%s implements cron for %q, want %q", impl.Symbol, impl.Module, want)
		}
	}
	help, _ := hooks.Declaration("help")
	if got := implementationNames(hooks.Implementations(help)); got != `Drupal\shop\Hook\Invoked::__invoke` {
		t.Errorf("implementations of hook_help = %q", got)
	}
}

// A class-level #[Hook] whose method the class doesn't declare implements
// nothing.
func TestClassHookWithMissingMethod(t *testing.T) {
	idx, _ := indexTree(t, map[string]string{
		"core/core.api.php": "<?php\nfunction hook_cron() {}\n",
		"modules/shop/src/Hook/Hooks.php": `<?php
namespace Drupal\shop\Hook;
use Drupal\Core\Hook\Attribute\Hook;
#[Hook('cron', method: 'missing')]
class Hooks {
    public function run(): void {}
}
`,
	})
	hooks := DiscoverHooks(idx)
	cron, _ := hooks.Declaration("cron")
	if impls := hooks.Implementations(cron); len(impls) != 0 {
		t.Errorf("implementations = %v, want none", impls)
	}
}

// Of two patterns with as many placeholders, the first by name documents a
// hook both match.
func TestHookPatternTieBreak(t *testing.T) {
	idx, _ := indexTree(t, map[string]string{
		"core/core.api.php": "<?php\nfunction hook_form_FORM_ID_alter() {}\nfunction hook_form_BASE_ID_alter() {}\n",
	})
	decl, ok := DiscoverHooks(idx).Declaration("form_node_form_alter")
	if !ok || decl.Name != "form_BASE_ID_alter" {
		t.Errorf("Declaration(form_node_form_alter) = %v, %v; want form_BASE_ID_alter", decl, ok)
	}
}

// Nil hooks, as outside a Drupal site, answer nothing.
func TestNilHooks(t *testing.T) {
	var h *Hooks
	h.Scan(symbols.NewIndex())
	h.UpdateFile(symbols.NewIndex(), "file:///a.module")
	if _, ok := h.Declaration("cron"); ok {
		t.Error("nil hooks document cron")
	}
	if _, ok := h.DeclaredBy(&symbols.Symbol{Kind: symbols.KindFunction, FQN: "hook_cron", URI: "file:///a.api.php"}); ok {
		t.Error("nil hooks know hook_cron()")
	}
	if h.Implementations(HookDeclaration{Name: "cron"}) != nil || h.Declarations() != nil {
		t.Error("nil hooks list something")
	}
	if _, _, ok := h.ImplementationAt("file:///a.module", "a_cron"); ok {
		t.Error("nil hooks know an implementation")
	}
	if _, ok := NewHooks().Declaration(""); ok {
		t.Error("an empty name is documented")
	}
}

// A file that neither documents nor implements a hook, before or after an
// edit, changes nothing; a URI that isn't a file is no hook file.
func TestHooksUpdateFileWithoutHooks(t *testing.T) {
	idx, _ := indexTree(t, hookSite)
	hooks := DiscoverHooks(idx)
	idx.IndexFile("file:///plain.php", "<?php\nfunction plain() {}\n")
	hooks.UpdateFile(idx, "file:///plain.php")
	idx.IndexFile("untitled:Untitled-1.module", "<?php\nfunction shop_cron() {}\n")
	hooks.UpdateFile(idx, "untitled:Untitled-1.module")
	cron, _ := hooks.Declaration("cron")
	if got := implementationNames(hooks.Implementations(cron)); got != `shop_cron Drupal\shop\Hook\ShopHooks::cron` {
		t.Errorf("implementations of hook_cron = %q", got)
	}
}

// Scan reads every indexed file, but one updated meanwhile stays current.
func TestHooksScan(t *testing.T) {
	idx, root := indexTree(t, hookSite)
	hooks := NewHooks()
	if _, ok := hooks.Declaration("cron"); ok {
		t.Fatal("empty hooks document cron")
	}
	hooks.Scan(idx)
	cron, ok := hooks.Declaration("cron")
	if !ok || len(hooks.Implementations(cron)) != 2 {
		t.Errorf("after a scan, hook_cron = %v, %v, implementations %v", cron, ok, hooks.Implementations(cron))
	}

	// Nothing kept yet, as at startup.
	hooks = NewHooks()
	uri := symbols.PathToURI(filepath.Join(root, "modules/custom/shop/shop.module"))
	scan := hooks.scans.Begin(&hooks.mu)
	found := DiscoverHooks(idx)
	idx.IndexFile(uri, "<?php\nfunction shop_help() {}\n")
	hooks.UpdateFile(idx, uri)
	hooks.finishScan(scan, found, idx)
	cron, _ = hooks.Declaration("cron")
	if got := implementationNames(hooks.Implementations(cron)); got != `Drupal\shop\Hook\ShopHooks::cron` {
		t.Errorf("implementations after an edit during a scan = %q", got)
	}
}

// A theme-settings.php whose folder can't be read is no hook file.
func TestThemeSettingsInMissingFolder(t *testing.T) {
	idx, root := indexTree(t, hookSite)
	hooks := DiscoverHooks(idx)
	uri := symbols.PathToURI(filepath.Join(root, "gone/theme-settings.php"))
	idx.IndexFile(uri, "<?php\nfunction gone_form_system_theme_settings_alter() {}\n")
	hooks.UpdateFile(idx, uri)
	decl, _ := hooks.Declaration("form_system_theme_settings_alter")
	if got := implementationNames(hooks.Implementations(decl)); got != "olivero_form_system_theme_settings_alter" {
		t.Errorf("implementations = %q", got)
	}
}
