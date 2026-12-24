package composer

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestClassPaths(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("composer.json", `{
		"autoload": {"psr-4": {"App\\": ["src/", "lib"]}, "classmap": ["legacy/", "Old.php"], "psr-0": {"Zend_": "zend/"}},
		"autoload-dev": {"psr-4": {"App\\Tests\\": "tests/"}, "classmap": ["tests/maps"]}
	}`)
	write("vendor/composer/installed.json", `{"packages": [
		{"name": "acme/linked", "install-path": "../acme/linked", "autoload": {"psr-4": {"Acme\\": "src/"}, "classmap": ["maps/"]}},
		{"name": "acme/away", "install-path": "../acme/away", "autoload": {"psr-4": {"Away\\": ""}}},
		{"name": "acme/plain", "install-path": "../acme/plain", "autoload": {"psr-4": {"Acme\\": "src/"}, "files": ["helpers.php"]}}
	]}`)
	write("packages/linked/src/A.php", "<?php")
	write("vendor/acme/plain/src/A.php", "<?php")
	elsewhere := t.TempDir()
	for name, target := range map[string]string{"linked": "../../packages/linked", "away": elsewhere} {
		if err := os.Symlink(target, filepath.Join(root, "vendor/acme", name)); err != nil {
			t.Skip("no symbolic links here:", err)
		}
	}

	got := ClassPaths(root, GetAutoloadPaths(root))
	at := func(names ...string) []string {
		for i, name := range names {
			names[i] = filepath.Join(root, name)
		}
		return names
	}
	if got.Root != root {
		t.Errorf("Root = %s", got.Root)
	}
	for ns, want := range map[string][]string{
		"App":       at("src", "lib"),
		`App\Tests`: at("tests"),
		"Acme":      at("packages/linked/src", "vendor/acme/linked/src", "vendor/acme/plain/src"),
		"Away":      {elsewhere, filepath.Join(root, "vendor/acme/away")},
	} {
		if !slices.Equal(got.PSR4[ns], want) {
			t.Errorf("PSR4[%s] = %v, want %v", ns, got.PSR4[ns], want)
		}
	}
	if want := at("legacy", "zend/Zend", "tests/maps", "packages/linked/maps", "vendor/acme/linked/maps"); !slices.Equal(got.Dirs, want) {
		t.Errorf("Dirs = %v, want %v", got.Dirs, want)
	}
	if want := at("Old.php", "zend/Zend.php", "vendor/acme/plain/helpers.php"); !slices.Equal(got.Files, want) {
		t.Errorf("Files = %v, want %v", got.Files, want)
	}
}

func TestClassPathsWithoutAReadableManifest(t *testing.T) {
	root := t.TempDir()
	entries := []AutoloadEntry{
		{Path: filepath.Join(root, "bundled", "x.php"), IsVendor: true, IsFile: true},
		{Path: filepath.Join(root, "vendor", "one.php"), IsVendor: true, IsFile: true},
	}
	for range 2 {
		got := ClassPaths(root, entries)
		if len(got.PSR4) != 0 || len(got.Dirs) != 0 || len(got.Files) != 2 {
			t.Errorf("got %+v", got)
		}
		if err := os.WriteFile(filepath.Join(root, "composer.json"), []byte("{"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A linked package comes before its link in whatever folder composer.json
// has the packages, and in a WordPress plugin's own vendor/.
func TestClassPathsPutsALinkedPackagesSourceFirst(t *testing.T) {
	for _, vendorDir := range []string{"vendor", "packages", "lib/php/deps", "../packages", "."} {
		t.Run(vendorDir, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "app")
			vendor := filepath.Join(root, vendorDir)
			writeProject(t, root, map[string]string{
				"composer.json":                `{"config": {"vendor-dir": "` + vendorDir + `"}}`,
				"pkgsrc/linked/src/Linked.php": "<?php\n",
				vendorDir + "/composer/installed.json": `{"packages": [
					{"name": "acme/linked", "install-path": "../acme/linked", "autoload": {"psr-4": {"Linked\\": "src/"}}},
					{"name": "acme/copied", "install-path": "../acme/copied", "autoload": {"psr-4": {"Copied\\": "src/"}}}]}`,
				vendorDir + "/acme/copied/src/Copied.php": "<?php\n",
			})
			if err := os.Symlink(filepath.Join(root, "pkgsrc/linked"), filepath.Join(vendor, "acme/linked")); err != nil {
				t.Skip(err)
			}
			got := ClassPaths(root, GetAutoloadPaths(root)).PSR4
			if want := []string{filepath.Join(root, "pkgsrc/linked/src"), filepath.Join(vendor, "acme/linked/src")}; !slices.Equal(got["Linked"], want) {
				t.Errorf("linked package = %v, want %v", got["Linked"], want)
			}
			if want := []string{filepath.Join(vendor, "acme/copied/src")}; !slices.Equal(got["Copied"], want) {
				t.Errorf("copied package = %v, want %v", got["Copied"], want)
			}
		})
	}
}

func TestClassPathsPutsAPluginsLinkedPackagesSourceFirst(t *testing.T) {
	root := t.TempDir()
	plugin := filepath.Join(root, "wp-content/plugins/shop")
	writeProject(t, plugin, map[string]string{
		"pkgsrc/linked/src/Linked.php":   "<?php\n",
		"vendor/composer/installed.json": `{"packages": [{"name": "acme/linked", "install-path": "../acme/linked", "autoload": {"psr-4": {"Linked\\": "src/"}}}]}`,
		"vendor/acme/README":             "",
	})
	if err := os.Symlink(filepath.Join(plugin, "pkgsrc/linked"), filepath.Join(plugin, "vendor/acme/linked")); err != nil {
		t.Skip(err)
	}
	got := ClassPaths(root, GetAutoloadPaths(root)).PSR4["Linked"]
	if want := []string{filepath.Join(plugin, "pkgsrc/linked/src"), filepath.Join(plugin, "vendor/acme/linked/src")}; !slices.Equal(got, want) {
		t.Errorf("linked package = %v, want %v", got, want)
	}
}
