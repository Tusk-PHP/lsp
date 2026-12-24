package composer

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestVendorDirIsTheOneComposerJSONConfigures(t *testing.T) {
	elsewhere := t.TempDir()
	for _, tt := range []struct {
		name, manifest, want string
	}{
		{"none configured", `{"name": "app/app"}`, "vendor"},
		{"a folder of the project", `{"config": {"vendor-dir": "lib/vendor"}}`, "lib/vendor"},
		{"a trailing slash", `{"config": {"vendor-dir": "lib/vendor/"}}`, "lib/vendor"},
		{"a folder outside the project", `{"config": {"vendor-dir": "../vendor"}}`, "../vendor"},
		{"an absolute path", `{"config": {"vendor-dir": "` + filepath.ToSlash(elsewhere) + `"}}`, elsewhere},
		{"a folder on another machine", `{"config": {"vendor-dir": "\\\\elsewhere\\share"}}`, "vendor"},
		{"an empty one", `{"config": {"vendor-dir": ""}}`, "vendor"},
		{"not a string", `{"config": {"vendor-dir": 3}}`, "vendor"},
		{"malformed", `{"config": {`, "vendor"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "composer.json"), []byte(tt.manifest), 0o644); err != nil {
				t.Fatal(err)
			}
			want := tt.want
			if !filepath.IsAbs(want) {
				want = filepath.Join(root, want)
			}
			if got := VendorDir(root); got != want {
				t.Errorf("VendorDir = %q, want %q", got, want)
			}
		})
	}
}

func TestVendorDirWithoutAManifest(t *testing.T) {
	root := t.TempDir()
	if got, want := VendorDir(root), filepath.Join(root, "vendor"); got != want {
		t.Errorf("VendorDir = %q, want %q", got, want)
	}
}

func writeProject(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPackagesAreReadFromTheConfiguredVendorDir(t *testing.T) {
	for _, vendorDir := range []string{"packages", "lib/deep/packages", "../packages"} {
		t.Run(vendorDir, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "app")
			writeProject(t, root, map[string]string{
				"composer.json": `{"config": {"vendor-dir": "` + vendorDir + `"}, "autoload": {"files": ["src/own.php"]},
					"suggest": {"acme/lib": "installed", "other/thing": "not installed"}}`,
				vendorDir + "/composer/installed.json": `{"packages": [{"name": "acme/lib", "version": "1.2.0", "install-path": "../acme/lib",
					"autoload": {"psr-4": {"Acme\\": "src/"}}, "extra": {"laravel": {"providers": ["Acme\\Provider"]}}}]}`,
				vendorDir + "/composer/ClassLoader.php":    "<?php\n",
				vendorDir + "/composer/autoload_files.php": "<?php\nreturn array(\n 'a' => $vendorDir . '/acme/lib/helpers.php',\n 'b' => $baseDir . '/src/generated.php',\n);\n",
				vendorDir + "/acme/lib/helpers.php":        "<?php\n",
				// A folder that isn't the project's vendor-dir.
				"vendor/composer/installed.json": `{"packages": [{"name": "stale/lib", "install-path": "../stale/lib", "autoload": {"psr-4": {"Stale\\": ""}}}]}`,
			})
			vendor := filepath.Join(root, vendorDir)
			want := []AutoloadEntry{
				{Path: filepath.Join(root, "src/own.php"), IsFile: true},
				{Namespace: "Acme", Path: filepath.Join(vendor, "acme/lib/src"), IsVendor: true},
				{Path: filepath.Join(vendor, "composer/ClassLoader.php"), IsVendor: true, IsFile: true},
				{Path: filepath.Join(vendor, "acme/lib/helpers.php"), IsVendor: true, IsFile: true},
				{Path: filepath.Join(root, "src/generated.php"), IsFile: true},
			}
			if got := GetAutoloadPaths(root); !slices.Equal(got, want) {
				t.Errorf("GetAutoloadPaths = %+v\nwant %+v", got, want)
			}
			if got := InstalledPackages(root); len(got) != 1 || got[0].Name != "acme/lib" || got[0].Dir != filepath.Join(vendor, "acme/lib") {
				t.Errorf("InstalledPackages = %+v", got)
			}
			if got := LaravelPackageProviders(root); !slices.Equal(got, []string{`Acme\Provider`}) {
				t.Errorf("LaravelPackageProviders = %v", got)
			}
			if got := SuggestedNamespaces(root); !slices.Equal(got, []string{`other\thing\`, `thing\`}) {
				t.Errorf("SuggestedNamespaces = %v, want none for the installed package", got)
			}
		})
	}
}

// A WordPress plugin that bundles its packages can keep them elsewhere too;
// without an installed.json its generated class maps are read.
func TestABundledPluginsConfiguredVendorDirIsRead(t *testing.T) {
	root := t.TempDir()
	plugin := "wp-content/plugins/shop"
	writeProject(t, root, map[string]string{
		plugin + "/composer.json":                           `{"config": {"vendor-dir": "lib/packages"}}`,
		plugin + "/lib/packages/composer/autoload_psr4.php": "<?php\nreturn array(\n 'Acme\\\\' => array($vendorDir . '/acme/lib/src'),\n 'Shop\\\\' => array($baseDir . '/src'),\n);\n",
	})
	want := []AutoloadEntry{{Namespace: "Acme", Path: filepath.Join(root, plugin, "lib/packages/acme/lib/src"), IsVendor: true}}
	if got := GetAutoloadPaths(root); !slices.Equal(got, want) {
		t.Errorf("GetAutoloadPaths = %+v, want %+v", got, want)
	}
}

// With the packages in the project's root or above it, the project's own
// files are still its own.
func TestAVendorDirThatContainsTheProjectLeavesItsFilesItsOwn(t *testing.T) {
	for _, vendorDir := range []string{".", ".."} {
		t.Run(vendorDir, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "app")
			writeProject(t, root, map[string]string{
				"composer.json":                            `{"config": {"vendor-dir": "` + vendorDir + `"}}`,
				vendorDir + "/composer/installed.json":     `{"packages": [{"name": "acme/lib", "install-path": "../acme/lib", "autoload": {"files": ["lib.php"]}}]}`,
				vendorDir + "/composer/autoload_files.php": "<?php\nreturn array(\n 'a' => $vendorDir . '/acme/lib/lib.php',\n 'b' => $baseDir . '/src/own.php',\n);\n",
			})
			want := []AutoloadEntry{
				{Path: filepath.Join(root, vendorDir, "acme/lib/lib.php"), IsVendor: true, IsFile: true},
				{Path: filepath.Join(root, "src/own.php"), IsFile: true},
			}
			if got := GetAutoloadPaths(root); !slices.Equal(got, want) {
				t.Errorf("GetAutoloadPaths = %+v, want %+v", got, want)
			}
		})
	}
}
