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
