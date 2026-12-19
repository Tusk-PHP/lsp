package container

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A shop's plugins under custom/ register services from their
// Resources/config like the bundles config/bundles.php enables; a plugin
// opened on its own registers its own.
func TestShopwarePluginsRegisterServices(t *testing.T) {
	const pluginClass = "<?php\nnamespace Acme\\Swag;\nclass SwagPlugin {}\n"
	const services = "services:\n    acme.swag.sync:\n        class: Acme\\Swag\\Sync\n"
	const composerJSON = `{"name":"acme/swag","type":"shopware-platform-plugin","extra":{"shopware-plugin-class":"Acme\\Swag\\SwagPlugin"}}`

	t.Run("shop", func(t *testing.T) {
		root := t.TempDir()
		writeProjectFile(t, root, "composer.json", `{"require":{"shopware/core":"~6.7.0"}}`)
		writeProjectFile(t, root, "config/bundles.php", "<?php\nreturn [];\n")
		writeProjectFile(t, root, "custom/plugins/AcmeSwag/composer.json", composerJSON)
		writeProjectFile(t, root, "custom/plugins/AcmeSwag/src/Resources/config/services.yaml", services)
		// A folder under custom/ that isn't a plugin is left alone.
		writeProjectFile(t, root, "custom/plugins/notes/README.md", "")
		idx := symbols.NewIndex()
		path := writeProjectFile(t, root, "custom/plugins/AcmeSwag/src/SwagPlugin.php", pluginClass)
		idx.IndexFile(symbols.PathToURI(path), pluginClass)

		ca := NewContainerAnalyzer(idx, root, "shopware")
		if err := ca.Analyze(); err != nil {
			t.Fatal(err)
		}
		if got := concreteOf(ca, "acme.swag.sync"); got != `Acme\Swag\Sync` {
			t.Errorf("acme.swag.sync = %q, want the plugin's Acme\\Swag\\Sync", got)
		}
		// The same project read as plain Symfony doesn't know the plugin.
		plain := NewContainerAnalyzer(idx, root, "symfony")
		if err := plain.Analyze(); err != nil {
			t.Fatal(err)
		}
		if got := concreteOf(plain, "acme.swag.sync"); got != "" {
			t.Errorf("a Symfony app without the plugin in bundles.php found acme.swag.sync = %q", got)
		}
	})

	t.Run("plugin on its own", func(t *testing.T) {
		root := t.TempDir()
		writeProjectFile(t, root, "composer.json", composerJSON)
		writeProjectFile(t, root, "src/Resources/config/services.yaml", services)
		idx := symbols.NewIndex()
		path := writeProjectFile(t, root, "src/SwagPlugin.php", pluginClass)
		idx.IndexFile(symbols.PathToURI(path), pluginClass)

		ca := NewContainerAnalyzer(idx, root, "shopware")
		if err := ca.Analyze(); err != nil {
			t.Fatal(err)
		}
		if got := concreteOf(ca, "acme.swag.sync"); got != `Acme\Swag\Sync` {
			t.Errorf("acme.swag.sync = %q, want the plugin's Acme\\Swag\\Sync", got)
		}
	})
}
