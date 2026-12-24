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
