package magento

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestModulesAreReadFromTheConfiguredVendorDir(t *testing.T) {
	for _, vendorDir := range []string{"packages", "../packages"} {
		root := filepath.Join(t.TempDir(), "shop")
		writeFiles(t, root, map[string]string{
			"composer.json":                                           `{"config": {"vendor-dir": "` + vendorDir + `"}}`,
			vendorDir + "/shop/cart/etc/di.xml":                       "<config/>",
			vendorDir + "/shop/cart/etc/frontend/di.xml":              "<config/>",
			vendorDir + "/shop/cart/etc/module.xml":                   "<config/>",
			vendorDir + "/shop/cart/view/frontend/layout/default.xml": "<page/>",
			vendorDir + "/shop/theme/Shop_Cart/layout/default.xml":    "<page/>",
			"app/code/Shop/Own/etc/module.xml":                        "<config/>",
		})
		vendor := filepath.Join(root, vendorDir, "shop")
		for name, c := range map[string]struct{ got, want []string }{
			"DIFiles":     {DIFiles(root), []string{filepath.Join(vendor, "cart/etc/di.xml"), filepath.Join(vendor, "cart/etc/frontend/di.xml")}},
			"LayoutFiles": {LayoutFiles(root), []string{filepath.Join(vendor, "cart/view/frontend/layout/default.xml"), filepath.Join(vendor, "theme/Shop_Cart/layout/default.xml")}},
			"moduleFiles": {moduleFiles(root), []string{filepath.Join(root, "app/code/Shop/Own/etc/module.xml"), filepath.Join(vendor, "cart/etc/module.xml")}},
		} {
			slices.Sort(c.want)
			if !slices.Equal(c.got, c.want) {
				t.Errorf("vendor-dir %s: %s = %v, want %v", vendorDir, name, c.got, c.want)
			}
		}
	}
}
