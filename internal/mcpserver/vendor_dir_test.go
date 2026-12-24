package mcpserver

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPackagesInAConfiguredVendorDirAreTreatedAsVendor(t *testing.T) {
	files := map[string]string{
		"composer.json":                    `{"config": {"vendor-dir": "packages"}}`,
		"src/Own.php":                      "<?php\nclass Own {}\n",
		"packages/composer/installed.json": `{"packages": [{"name": "acme/lib", "install-path": "../acme/lib", "autoload": {"psr-4": {"Acme\\": ""}}}]}`,
		"packages/acme/lib/Lib.php":        "<?php\nnamespace Acme;\nclass Lib {}\n",
	}
	svc := newProjectSvc(t, files)
	if svc.isPathReadable(filepath.Join(svc.RootPath, "packages", "acme", "lib", "Lib.php")) {
		t.Error("the default denyPaths' vendor covers the configured vendor-dir")
	}
	if !svc.isPathReadable(filepath.Join(svc.RootPath, "packages-own.php")) {
		t.Error("a path that only starts the same is readable")
	}

	// With vendor readable, its files are still not the project's to check.
	files[".tusk-php.json"] = `{"ai": {"denyPaths": ["secret"]}}`
	svc = newProjectSvc(t, files)
	if !svc.isPathReadable(filepath.Join(svc.RootPath, "packages", "acme", "lib", "Lib.php")) {
		t.Error("packages are readable once denyPaths leaves vendor out")
	}
	targets, err := svc.diagnosticTargets("")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(targets, "src/Own.php") || slices.ContainsFunc(targets, func(p string) bool { return strings.HasPrefix(p, "packages/") }) {
		t.Errorf("project diagnostics cover %v, want the project's own files", targets)
	}
}

func TestAVendorDirThatIsTheProjectLeavesItsFilesReadable(t *testing.T) {
	svc := newProjectSvc(t, map[string]string{
		"composer.json": `{"config": {"vendor-dir": "."}}`,
		"src/Own.php":   "<?php\nclass Own {}\n",
	})
	if !svc.isPathReadable(filepath.Join(svc.RootPath, "src", "Own.php")) {
		t.Error("the project's own file is denied")
	}
	if targets, err := svc.diagnosticTargets(""); err != nil || !slices.Contains(targets, "src/Own.php") {
		t.Errorf("project diagnostics cover %v, %v", targets, err)
	}
}
