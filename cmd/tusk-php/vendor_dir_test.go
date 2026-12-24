package main

import (
	"strings"
	"testing"
)

func TestCheckLeavesOutAConfiguredVendorDir(t *testing.T) {
	const undefined = "<?php\nfunction run() { return $missing; }\n"
	root := writeProject(t, map[string]string{
		"composer.json":                    `{"config": {"vendor-dir": "packages"}}`,
		"packages/composer/installed.json": `{"packages": [{"name": "acme/lib", "install-path": "../acme/lib", "autoload": {"files": ["lib.php"]}}]}`,
		"packages/acme/lib/lib.php":        undefined,
		"src/own.php":                      "<?php\nfunction own() { return 1; }\n",
	})
	if code, out, _ := check(t, "--root", root); code != 0 || out != "" {
		t.Errorf("the project's packages are checked: exit %d, output %q", code, out)
	}
	if code, _, _ := check(t, "--root", root, "packages"); code != 1 {
		t.Error("packages named on the command line are checked")
	}
}

func TestCheckCoversAProjectItsVendorDirContains(t *testing.T) {
	for _, vendorDir := range []string{".", ".."} {
		root := writeProject(t, map[string]string{
			"composer.json": `{"config": {"vendor-dir": "` + vendorDir + `"}}`,
			"src/own.php":   "<?php\nfunction run() { return $missing; }\n",
		})
		if code, out, _ := check(t, "--root", root); code != 1 || !strings.Contains(out, "undefined-variable") {
			t.Errorf("vendor-dir %s: exit %d, output %q, want the project's finding", vendorDir, code, out)
		}
	}
}
