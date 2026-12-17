package drupal

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// The web root is the one composer.json gives the scaffold plugin when core is
// there, otherwise the first usual folder that holds core.
func TestDocRoot(t *testing.T) {
	const drupalPHP = "<?php\n"
	cases := []struct {
		name  string
		files map[string]string
		want  string // relative to the root; "-" for not a site
	}{
		{"top level", map[string]string{"core/lib/Drupal.php": drupalPHP}, ""},
		{"web", map[string]string{"web/core/lib/Drupal.php": drupalPHP}, "web"},
		{"docroot", map[string]string{"docroot/core/lib/Drupal.php": drupalPHP}, "docroot"},
		{"scaffold web-root", map[string]string{
			"composer.json":            `{"extra":{"drupal-scaffold":{"locations":{"web-root":"./site/"}}}}`,
			"site/core/lib/Drupal.php": drupalPHP,
		}, "site"},
		{"scaffold web-root wins over web", map[string]string{
			"composer.json":            `{"extra":{"drupal-scaffold":{"locations":{"web-root":"site"}}}}`,
			"site/core/lib/Drupal.php": drupalPHP,
			"web/core/lib/Drupal.php":  drupalPHP,
		}, "site"},
		{"scaffold web-root without core falls back", map[string]string{
			"composer.json":           `{"extra":{"drupal-scaffold":{"locations":{"web-root":"site"}}}}`,
			"web/core/lib/Drupal.php": drupalPHP,
		}, "web"},
		{"scaffold web-root outside the root is ignored", map[string]string{
			"composer.json": `{"extra":{"drupal-scaffold":{"locations":{"web-root":"../elsewhere"}}}}`,
		}, "-"},
		{"core folder without Drupal.php", map[string]string{"web/core/index.php": drupalPHP}, "-"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := writeTree(t, tc.files)
			got, ok := DocRoot(root)
			if tc.want == "-" {
				if ok {
					t.Errorf("DocRoot = %q, want no site", got)
				}
				return
			}
			if want := filepath.Join(root, tc.want); !ok || got != want {
				t.Errorf("DocRoot = %q, %v; want %q", got, ok, want)
			}
		})
	}
}

// An .info.yml describes an extension when its top-level type is module,
// theme or profile and it says which Drupal it is for.
func TestIsExtensionInfo(t *testing.T) {
	cases := []struct {
		name, body string
		want       bool
	}{
		{"module", "name: Foo\ntype: module\ncore_version_requirement: ^10 || ^11\n", true},
		{"theme with quotes and a comment", "name: 'Foo'\ntype: \"theme\" # front end\nbase theme: false\ncore_version_requirement: '^11'\n", true},
		{"profile for Drupal 8", "name: Foo\ntype: profile\ncore: 8.x\n", true},
		{"core's own module", "name: Node\ntype: module\npackage: Core\nversion: VERSION\n", true},
		{"no Drupal version", "name: Foo\ntype: module\n", false},
		{"another type", "name: Foo\ntype: library\ncore_version_requirement: ^11\n", false},
		{"type only nested", "name: Foo\ndependencies:\n  type: module\ncore_version_requirement: ^11\n", false},
		{"commented out", "name: Foo\n# type: module\ncore_version_requirement: ^11\n", false},
		{"CRLF", "name: Foo\r\ntype: module\r\ncore_version_requirement: ^11\r\n", true},
		{"unquoted values with comments", "name: Foo\ntype: module # a module\ncore_version_requirement: ^11 # Drupal 11\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "foo.info.yml")
			if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := isExtensionInfo(path); got != tc.want {
				t.Errorf("isExtensionInfo = %v, want %v", got, tc.want)
			}
		})
	}
}

// Only an .info.yml at the top level counts: a site's modules, or a module's
// test modules, don't make the root an extension.
func TestIsExtensionReadsTheTopLevelOnly(t *testing.T) {
	root := writeTree(t, map[string]string{
		"tests/modules/foo_test/foo_test.info.yml": "name: Foo test\ntype: module\ncore_version_requirement: ^11\n",
	})
	if IsExtension(root) {
		t.Error("an .info.yml in a subfolder made the root an extension")
	}
}

// A module opened on its own is an extension; a site with core in its web root
// is a site, and an empty folder is neither.
func TestIsExtensionAndIsSite(t *testing.T) {
	module := writeTree(t, map[string]string{
		"foo.info.yml": "name: Foo\ntype: module\ncore_version_requirement: ^11\n",
	})
	if !IsExtension(module) {
		t.Error("a top-level foo.info.yml didn't make the root an extension")
	}
	site := writeTree(t, map[string]string{"web/core/lib/Drupal.php": "<?php\n"})
	if !IsSite(site) {
		t.Error("core in web/ didn't make the root a site")
	}
	empty := t.TempDir()
	if IsSite(empty) || IsExtension(empty) {
		t.Error("an empty folder was taken for Drupal")
	}
}
