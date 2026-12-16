package symfony

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// bundleProject writes an app enabling a vendor bundle laid out the classic
// way (class beside Resources/) and a plugin laid out the modern way (class
// in src/, config/ beside it), and indexes their classes.
func bundleProject(t *testing.T, files map[string]string) (string, *symbols.Index) {
	t.Helper()
	root := t.TempDir()
	classes := map[string]string{
		"src/Kernel.php": "<?php\nnamespace App;\nclass Kernel {}\n",
		"vendor/acme/shop-bundle/AcmeShopBundle.php": "<?php\nnamespace Acme\\ShopBundle;\nclass AcmeShopBundle {}\n",
		"vendor/acme/plugin/src/AcmePlugin.php":      "<?php\nnamespace Acme\\Plugin;\nclass AcmePlugin {}\n",
	}
	mustWriteFile(t, filepath.Join(root, "composer.json"), "{}\n")
	mustWriteFile(t, filepath.Join(root, "config", "bundles.php"), "<?php\nreturn [\n    Acme\\ShopBundle\\AcmeShopBundle::class => ['all' => true],\n    Acme\\Plugin\\AcmePlugin::class => ['all' => true],\n];\n")
	for rel, content := range files {
		mustWriteFile(t, filepath.Join(root, filepath.FromSlash(rel)), content)
	}
	idx := symbols.NewIndex()
	for rel, content := range classes {
		path := filepath.Join(root, filepath.FromSlash(rel))
		mustWriteFile(t, path, content)
		source := symbols.SourceProject
		if rel[:7] == "vendor/" {
			source = symbols.SourceVendor
		}
		idx.IndexFileWithSource(symbols.PathToURI(path), content, source)
	}
	return root, idx
}

func TestRoutesImportedFromBundles(t *testing.T) {
	root, idx := bundleProject(t, map[string]string{
		"config/routes/acme_shop.yaml":   "acme_shop:\n    resource: \"@AcmeShopBundle/Resources/config/routing.yml\"\n    prefix: /{_locale}\n",
		"config/routes/acme_plugin.yaml": "acme_plugin:\n    resource: '@AcmePlugin/config/routes.yaml'\n",
		"config/routes/dev/tools.yaml":   "tools:\n    resource: '@AcmeShopBundle/Resources/config/routing/tools.php'\n    prefix: /_tools\n",
		"config/routes/web_profiler.yaml": `when@dev:
    acme_controllers:
        resource: '@AcmeShopBundle/Controller/'
        type: attribute
        prefix: /admin
`,
		"vendor/acme/shop-bundle/Resources/config/routing.yml": `acme_shop_homepage:
    path: /

acme_shop_security:
    resource: "@AcmeShopBundle/Resources/config/routing/security.yml"
    prefix: /account
`,
		"vendor/acme/shop-bundle/Resources/config/routing/security.yml": "acme_shop_login:\n    path: /login\n    methods: [GET]\n",
		"vendor/acme/shop-bundle/Resources/config/routing/tools.php": `<?php
use Symfony\Component\Routing\Loader\Configurator\RoutingConfigurator;

return static function (RoutingConfigurator $routes): void {
    $routes->add('acme_tools', '/{token}')
        ->controller('acme.tools::show');
    $routes->import('security.yml')->prefix('/again')->namePrefix('again_');
};
`,
		"vendor/acme/shop-bundle/Controller/AdminController.php": `<?php
namespace Acme\ShopBundle\Controller;

use Symfony\Component\Routing\Attribute\Route;

class AdminController
{
    #[Route('/dashboard', name: 'acme_admin_dashboard')]
    public function dashboard(): void {}
}
`,
		"vendor/acme/plugin/config/routes.yaml": "acme_plugin_checkout:\n    path: /checkout\n",
	})

	if routes := DiscoverRoutes(idx, nil); len(routes) != 0 {
		t.Errorf("without a scanned catalog, found %v", routes)
	}

	catalog := NewBundleCatalog()
	catalog.Scan(root, idx)
	got := map[string]Route{}
	for _, route := range DiscoverRoutes(idx, catalog) {
		got[route.Name] = route
	}
	for name, path := range map[string]string{
		"acme_shop_homepage":    "/{_locale}/",
		"acme_shop_login":       "/{_locale}/account/login",
		"acme_plugin_checkout":  "/checkout",
		"acme_tools":            "/_tools/{token}",
		"again_acme_shop_login": "/_tools/again/login",
		"acme_admin_dashboard":  "/admin/dashboard",
	} {
		route, ok := got[name]
		if !ok {
			t.Errorf("route %s not found; have %v", name, got)
			continue
		}
		if route.Path != path {
			t.Errorf("%s path = %q, want %q", name, route.Path, path)
		}
	}

	login := FindRoute(idx, catalog, "acme_shop_login")
	if login == nil {
		t.Fatal("acme_shop_login not found")
	}
	if want := symbols.PathToURI(filepath.Join(root, "vendor/acme/shop-bundle/Resources/config/routing/security.yml")); login.URI != want || login.DeclRange.Start.Line != 0 {
		t.Errorf("acme_shop_login defined at %s:%d, want %s:0", login.URI, login.DeclRange.Start.Line, want)
	}
	tools := got["acme_tools"]
	if tools.DeclRange.Start.Line != 4 || tools.DeclRange.Start.Character != 18 || tools.DeclRange.End.Character != 28 {
		t.Errorf("acme_tools declared at %+v, want line 4, columns 18-28", tools.DeclRange)
	}
}

func TestBundleTranslations(t *testing.T) {
	root, idx := bundleProject(t, map[string]string{
		"vendor/acme/shop-bundle/Resources/translations/messages.en.yml": "acme:\n    shop:\n        title: Shop\n        cart: Cart\n",
		"vendor/acme/shop-bundle/Resources/translations/messages.fr.yml": "acme:\n    shop:\n        title: Boutique\n        french_only: Seulement\n",
		"vendor/acme/plugin/translations/validators.de.yaml":             "acme.plugin.invalid: Ungültig\n",
		"translations/messages.en.yaml":                                  "acme.shop.cart: My cart\napp.title: App\n",
	})
	catalog := NewBundleCatalog()
	catalog.Scan(root, idx)
	resolver := NewTranslationResolver(root)
	resolver.SetBundles(catalog)

	for key, file := range map[string]string{
		"acme.shop.title":       "vendor/acme/shop-bundle/Resources/translations/messages.en.yml",
		"acme.shop.cart":        "translations/messages.en.yaml",
		"acme.plugin.invalid":   "vendor/acme/plugin/translations/validators.de.yaml",
		"app.title":             "translations/messages.en.yaml",
		"acme.shop.french_only": "",
	} {
		entry := resolver.Definition(key)
		if file == "" {
			if entry != nil {
				t.Errorf("%s defined in %s, want nothing: only English is read where a domain has it", key, entry.URI)
			}
			continue
		}
		if want := symbols.PathToURI(filepath.Join(root, filepath.FromSlash(file))); entry == nil || entry.URI != want {
			t.Errorf("%s defined in %v, want %s", key, entry, want)
		}
	}
	if entry := resolver.DefinitionInDomain("acme.plugin.invalid", "validators"); entry == nil {
		t.Error("acme.plugin.invalid not found in validators")
	}
	if entry := resolver.DefinitionInDomain("acme.plugin.invalid", "messages"); entry != nil {
		t.Errorf("acme.plugin.invalid found in messages: %v", entry)
	}

	seen := map[string]int{}
	for _, entry := range resolver.Matching(&TranslationContext{Partial: "acme.shop."}) {
		seen[entry.Key]++
	}
	if seen["acme.shop.title"] != 1 || seen["acme.shop.cart"] != 1 || len(seen) != 2 {
		t.Errorf("completion offers %v, want acme.shop.title and acme.shop.cart once each", seen)
	}
}
