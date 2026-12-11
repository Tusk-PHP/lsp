package composer

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestGetAutoloadPathsWordPressVendors(t *testing.T) {
	root := t.TempDir()
	write := func(t *testing.T, path, content string) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	const pluginVendor = "wp-content/plugins/woocommerce/vendor/"
	const themeVendor = "wp-content/themes/storefront/vendor/"
	write(t, pluginVendor+"composer/installed.json", `{"packages": [{
		"name": "automattic/jetpack-constants", "install-path": "../automattic/jetpack-constants",
		"autoload": {"psr-4": {"Automattic\\Jetpack\\Constants\\": "src/"}}
	}]}`)
	write(t, pluginVendor+"automattic/jetpack-constants/src/Constants.php", `<?php namespace Automattic\Jetpack\Constants; class Constants {}`)
	write(t, themeVendor+"composer/installed.json", `[{"name": "acme/theme-lib", "install-path": "../acme/theme-lib", "autoload": {"psr-4": {"ThemeLib\\": "src/"}}}]`)
	write(t, themeVendor+"acme/theme-lib/src/Helper.php", `<?php namespace ThemeLib; class Helper {}`)

	plugin := AutoloadEntry{Namespace: `Automattic\Jetpack\Constants`, Path: filepath.Join(root, pluginVendor, "automattic/jetpack-constants/src"), IsVendor: true}
	theme := AutoloadEntry{Namespace: "ThemeLib", Path: filepath.Join(root, themeVendor, "acme/theme-lib/src"), IsVendor: true}
	t.Run("no root manifest", func(t *testing.T) {
		entries := GetAutoloadPaths(root)
		for _, want := range []AutoloadEntry{plugin, theme} {
			if !slices.Contains(entries, want) {
				t.Errorf("missing vendor autoload entry for %s in %+v", want.Namespace, entries)
			}
		}
	})
	t.Run("generated maps", func(t *testing.T) {
		const vendor = "wp-content/plugins/generated/vendor/"
		write(t, vendor+"composer/installed.json", `{broken`)
		write(t, vendor+"composer/autoload_psr4.php", `<?php return array(
			'Generated\\' => array($vendorDir . '/acme/lib/src', $baseDir . '/vendor/acme/lib/extra'),
			'Plugin\\' => array($baseDir . '/src'),
		);`)
		write(t, vendor+"composer/autoload_namespaces.php", `<?php return array('Legacy_' => array($vendorDir . '/acme/lib'));`)
		write(t, vendor+"composer/autoload_classmap.php", `<?php return array('Mapped' => $vendorDir . '/acme/lib/Mapped.php');`)
		write(t, vendor+"composer/autoload_files.php", `<?php return array('helper' => $vendorDir . '/acme/lib/helpers.php');`)
		write(t, vendor+"composer/ClassLoader.php", `<?php namespace Composer\Autoload; class ClassLoader {}`)

		entries := GetAutoloadPaths(root)
		for _, want := range []AutoloadEntry{
			{Namespace: "Generated", Path: filepath.Join(root, vendor, "acme/lib/src"), IsVendor: true},
			{Namespace: "Generated", Path: filepath.Join(root, vendor, "acme/lib/extra"), IsVendor: true},
			{Path: filepath.Join(root, vendor, "acme/lib/Legacy"), IsVendor: true},
			{Path: filepath.Join(root, vendor, "acme/lib/Legacy.php"), IsVendor: true, IsFile: true},
			{Path: filepath.Join(root, vendor, "acme/lib/Mapped.php"), IsVendor: true, IsFile: true},
			{Path: filepath.Join(root, vendor, "acme/lib/helpers.php"), IsVendor: true, IsFile: true},
			{Path: filepath.Join(root, vendor, "composer/ClassLoader.php"), IsVendor: true, IsFile: true},
		} {
			if !slices.Contains(entries, want) {
				t.Errorf("missing generated vendor autoload entry for %s", want.Path)
			}
		}
		for _, entry := range entries {
			if entry.Namespace == "Plugin" {
				t.Errorf("unexpected autoload entry for the plugin's own source: %+v", entry)
			}
		}
	})
	t.Run("root manifest", func(t *testing.T) {
		write(t, "composer.json", `{"autoload": {"psr-4": {"Site\\": "src/"}}}`)
		want := []AutoloadEntry{{Namespace: "Site", Path: filepath.Join(root, "src")}}
		if entries := GetAutoloadPaths(root); !slices.Equal(entries, want) {
			t.Errorf("GetAutoloadPaths = %+v, want %+v", entries, want)
		}
	})
}
