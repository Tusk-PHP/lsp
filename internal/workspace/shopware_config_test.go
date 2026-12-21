package workspace

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeShopwareFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A Shopware workspace reads its plugins' settings, and NamesChanged reads
// them again after a config.xml edit or a Composer install.
func TestShopwareConfigKeysFollowChanges(t *testing.T) {
	root := t.TempDir()
	plugin := filepath.Join(root, "custom", "plugins", "SwagExample")
	writeShopwareFile(t, filepath.Join(plugin, "composer.json"), `{"extra": {"shopware-plugin-class": "Swag\\Example\\SwagExample"}}`)
	configXML := filepath.Join(plugin, "src", "Resources", "config", "config.xml")
	writeShopwareFile(t, configXML, `<config><card><input-field><name>apiKey</name></input-field></card></config>`)

	if New(Options{RootPath: root, Framework: "symfony"}).ShopwareConfig != nil {
		t.Fatal("a Symfony workspace reads Shopware settings")
	}
	ws := New(Options{RootPath: root, Framework: "shopware"})
	if ws.ShopwareConfig.Find("SwagExample.config.apiKey") == nil {
		t.Fatal("apiKey isn't read")
	}

	writeShopwareFile(t, configXML, `<config><card><input-field><name>token</name></input-field></card></config>`)
	ws.NamesChanged([]string{configXML})
	if ws.ShopwareConfig.Find("SwagExample.config.token") == nil {
		t.Fatal("a config.xml edit isn't read")
	}

	vendor := filepath.Join(root, "vendor")
	writeShopwareFile(t, filepath.Join(vendor, "store", "paypal", "src", "Resources", "config", "config.xml"),
		`<config><card><input-field><name>secret</name></input-field></card></config>`)
	installed := filepath.Join(vendor, "composer", "installed.json")
	writeShopwareFile(t, installed, `{"packages": [{"type": "shopware-platform-plugin", "install-path": "../store/paypal",
		"extra": {"shopware-plugin-class": "Store\\PayPal\\StorePayPal"}}]}`)
	if !slices.Contains(ws.VendorStatePaths(), installed) {
		t.Fatalf("vendor state files = %v, want installed.json among them", ws.VendorStatePaths())
	}
	ws.NamesChanged([]string{installed})
	if ws.ShopwareConfig.Find("StorePayPal.config.secret") == nil {
		t.Error("a plugin Composer installed isn't read")
	}
}
