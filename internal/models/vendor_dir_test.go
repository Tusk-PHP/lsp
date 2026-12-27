package models

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/resolve"
)

func TestVendorConfigsAreFoundInTheConfiguredVendorDir(t *testing.T) {
	dir, idx := setupTestProject(t)
	config := filepath.Join(dir, "packages", "laravel", "sanctum", "config")
	if err := os.MkdirAll(config, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		filepath.Join(config, "sanctum.php"): "<?php\nreturn ['guard' => ['web']];\n",
		filepath.Join(dir, "composer.json"):  `{"config": {"vendor-dir": "packages"}}`,
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files := NewFrameworkArrayResolver(idx, dir, "laravel").ListConfigFiles()
	if !slices.ContainsFunc(files, func(f resolve.ShapeEntry) bool { return f.Key == "sanctum" }) {
		t.Errorf("config files = %v, want the package's sanctum among them", files)
	}
}
