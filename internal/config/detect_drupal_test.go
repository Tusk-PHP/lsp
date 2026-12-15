package config

import "testing"

// A Drupal site in any of its layouts, an extension opened on its own and a
// project requiring Drupal core are Drupal; a Symfony app that also requires a
// Drupal component stays Symfony, and a Drupal site that requires a WordPress
// package stays Drupal.
func TestDetectFrameworkDrupal(t *testing.T) {
	const info = "name: My Module\ntype: module\ncore_version_requirement: ^10 || ^11\n"
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"recommended-project", map[string]string{
			"composer.json":           `{"require":{"drupal/core-recommended":"^11.1","composer/installers":"^2.0"}}`,
			"web/core/lib/Drupal.php": "<?php\n",
		}, "drupal"},
		{"core at the top level, no composer.json", map[string]string{
			"core/lib/Drupal.php": "<?php\n",
			"index.php":           "<?php\n",
		}, "drupal"},
		{"Acquia docroot, not installed yet", map[string]string{
			"docroot/core/lib/Drupal.php": "<?php\n",
		}, "drupal"},
		{"Drupal CMS", map[string]string{
			"composer.json": `{"require":{"drupal/cms":"^2.0"}}`,
		}, "drupal"},
		{"module opened on its own", map[string]string{
			"my_module.info.yml": info,
			"my_module.module":   "<?php\n",
		}, "drupal"},
		{"module by its Composer type", map[string]string{
			"composer.json": `{"name":"drupal/my_module","type":"drupal-module"}`,
		}, "drupal"},
		{"module requiring core-dev", map[string]string{
			"composer.json": `{"require-dev":{"drupal/core-dev":"^11"}}`,
		}, "drupal"},
		{"symfony requiring a drupal component", map[string]string{
			"composer.json":       `{"require":{"symfony/framework-bundle":"^7.0","drupal/core-utility":"^11","drupal/core":"^11"}}`,
			"bin/console":         "#!/usr/bin/env php\n",
			"config/packages/.gk": "",
		}, "symfony"},
		{"drupal requiring WordPress stubs", map[string]string{
			"composer.json": `{"require":{"drupal/core-recommended":"^11"},"require-dev":{"php-stubs/wordpress-stubs":"^6.7"}}`,
		}, "drupal"},
		{"info.yml of something else", map[string]string{
			"thing.info.yml": "name: Thing\ntype: library\n",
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
