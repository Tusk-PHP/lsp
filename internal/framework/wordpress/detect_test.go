package wordpress

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Headers are matched as WordPress's get_file_data matches them: at the start
// of a line after comment characters, in any case, with a value, in the first
// 8 KiB.
func TestHasHeader(t *testing.T) {
	cases := []struct {
		name, body string
		want       bool
	}{
		{"docblock", "<?php\n/**\n * Plugin Name: Hello\n */\n", true},
		{"same line as the open tag", "<?php // Plugin Name: Hello\n", true},
		{"hash comment", "<?php\n# Plugin Name: Hello\n", true},
		{"lowercase", "<?php\n/* plugin name: Hello */\n", true},
		{"CR line endings", "<?php\r/*\r * Plugin Name: Hello\r */\r", true},
		{"closing comment only", "<?php\n/* Plugin Name: */\n", false},
		{"in code", "<?php\n$header = 'Plugin Name: Hello';\n", false},
		{"past 8 KiB", "<?php\n/*" + strings.Repeat(" ", headerBytes) + "\nPlugin Name: Hello\n*/\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "plugin.php")
			if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := hasHeader(path, "Plugin Name"); got != tc.want {
				t.Errorf("hasHeader = %v, want %v", got, tc.want)
			}
		})
	}
}

// Only a plugin file at the top level counts: one in a subfolder, such as a
// bundled library or vendor package, doesn't make the project a plugin.
func TestIsPluginOrThemeReadsTheTopLevelOnly(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "lib", "plugin.php")
	if err := os.MkdirAll(filepath.Dir(nested), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nested, []byte("<?php\n/* Plugin Name: Nested */\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if IsPluginOrTheme(root) {
		t.Error("a plugin header in a subfolder made the root a plugin")
	}
}

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, name)
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// A site has WordPress's own files at its top level, or in src/ in a
// wordpress-develop checkout; both of them, and as files.
func TestIsSite(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  bool
	}{
		{"site", map[string]string{"wp-settings.php": "<?php\n", "wp-includes/version.php": "<?php\n"}, true},
		{"wordpress-develop", map[string]string{"src/wp-settings.php": "<?php\n", "src/wp-includes/version.php": "<?php\n"}, true},
		{"no version.php", map[string]string{"wp-settings.php": "<?php\n"}, false},
		{"no wp-settings.php", map[string]string{"wp-includes/version.php": "<?php\n"}, false},
		{"folders by those names", map[string]string{"wp-settings.php/": "", "wp-includes/version.php/": ""}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsSite(writeTree(t, tc.files)); got != tc.want {
				t.Errorf("IsSite = %v, want %v", got, tc.want)
			}
		})
	}
}

// A plugin has a plugin header in a top-level PHP file, a theme a theme
// header in style.css; anything else, or a root that can't be read, is
// neither.
func TestIsPluginOrTheme(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  bool
	}{
		{"plugin", map[string]string{"readme.txt": "Plugin Name: no", "index.php": "<?php\n", "acme.PHP": "<?php\n/* Plugin Name: Acme */\n"}, true},
		{"theme", map[string]string{"style.css": "/*\nTheme Name: Acme\n*/\n"}, true},
		{"plain project", map[string]string{"index.php": "<?php\necho 'hi';\n", "src/": ""}, false},
		{"style.css without a theme header", map[string]string{"style.css": "body { margin: 0; }\n"}, false},
		{"style.css that is a folder", map[string]string{"style.css/": ""}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsPluginOrTheme(writeTree(t, tc.files)); got != tc.want {
				t.Errorf("IsPluginOrTheme = %v, want %v", got, tc.want)
			}
		})
	}
	if IsPluginOrTheme(filepath.Join(t.TempDir(), "missing")) {
		t.Error("a root that doesn't exist is a plugin or theme")
	}
}

// GlobalType gives the globals core sets up their fully qualified types, and
// nothing for one it doesn't list.
func TestGlobalType(t *testing.T) {
	for name, want := range map[string]string{
		"$wpdb":            `\wpdb`,
		"$wp_filter":       `array<string, \WP_Hook>`,
		"$wp_version":      "string",
		"$wp_object_cache": "",
		"$status":          "",
	} {
		if got := GlobalType(name); got != want {
			t.Errorf("GlobalType(%q) = %q, want %q", name, got, want)
		}
	}
}
