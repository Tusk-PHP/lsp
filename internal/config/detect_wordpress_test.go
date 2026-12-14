package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A WordPress site, a plugin or theme opened on its own, and a project that
// requires a WordPress package are WordPress; a Laravel or Symfony project
// that also requires one stays itself.
func TestDetectFrameworkWordPress(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"site", map[string]string{
			"wp-settings.php":         "<?php\n",
			"wp-includes/version.php": "<?php\n$wp_version = '6.7';\n",
		}, "wordpress"},
		{"wordpress-develop checkout", map[string]string{
			"src/wp-settings.php":         "<?php\n",
			"src/wp-includes/version.php": "<?php\n$wp_version = '6.7';\n",
		}, "wordpress"},
		{"plugin", map[string]string{
			"my-plugin.php": "<?php\n/**\n * Plugin Name: My Plugin\n * Version: 1.0\n */\n",
		}, "wordpress"},
		{"theme", map[string]string{
			"style.css":     "/*\nTheme Name: Twenty Something\nAuthor: Someone\n*/\n",
			"functions.php": "<?php\n",
		}, "wordpress"},
		{"stubs in require-dev", map[string]string{
			"composer.json": `{"require-dev":{"php-stubs/wordpress-stubs":"^6.7"}}`,
		}, "wordpress"},
		{"site from composer", map[string]string{
			"composer.json": `{"require":{"roots/wordpress":"^6.7"}}`,
		}, "wordpress"},
		{"laravel requiring WordPress stubs", map[string]string{
			"composer.json": `{"require":{"laravel/framework":"^11.0"},"require-dev":{"php-stubs/wordpress-stubs":"^6.7"}}`,
		}, "laravel"},
		{"symfony requiring WordPress", map[string]string{
			"composer.json":       `{"require":{"symfony/framework-bundle":"^7.0","johnpbloch/wordpress-core":"^6.7"}}`,
			"bin/console":         "#!/usr/bin/env php\n",
			"config/packages/.gk": "",
		}, "symfony"},
		{"plugin header without a name", map[string]string{
			"index.php": "<?php\n// Plugin Name:\n",
		}, "none"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectFramework(writeFiles(t, tc.files)); got != tc.want {
				t.Errorf("DetectFramework = %q, want %q", got, tc.want)
			}
		})
	}
}
