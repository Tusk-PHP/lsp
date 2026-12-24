package shopware

import (
	"path/filepath"
	"testing"
)

func TestConfigIsReadFromTheConfiguredVendorDir(t *testing.T) {
	root := t.TempDir()
	vendor := filepath.Join(root, "packages")
	writeFile(t, filepath.Join(root, "composer.json"), `{"config": {"vendor-dir": "packages"}}`)
	writeFile(t, filepath.Join(vendor, "composer", "installed.json"), `{"packages": [{
		"type": "shopware-platform-plugin",
		"install-path": "../store/paypal",
		"autoload": {"psr-4": {"Store\\PayPal\\": "src/"}},
		"extra": {"shopware-plugin-class": "Store\\PayPal\\StorePayPal"}
	}]}`)
	writeFile(t, filepath.Join(vendor, "store", "paypal", "src", "Resources", "config", "config.xml"),
		`<config><card><input-field><name>secret</name></input-field></card></config>`)
	keys := NewConfigKeys(root)
	if keys.Find("StorePayPal.config.secret") == nil {
		t.Error("the installed plugin's settings aren't read")
	}
	core := filepath.Join(vendor, "shopware", "core", "System", "Resources", "config", "cart.xml")
	writeFile(t, core, `<config><card><input-field><name>maxQuantity</name></input-field></card></config>`)
	keys.FilesChanged([]string{core})
	if keys.Find("core.cart.maxQuantity") == nil {
		t.Error("a new core config file isn't read")
	}
}
