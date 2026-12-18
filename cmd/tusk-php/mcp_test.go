//go:build !wasm

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMCPDumpKeepsTheVendorIndexInTheCacheDirectory(t *testing.T) {
	root := writeProject(t, map[string]string{
		".tusk-php.json":                 `{"framework": "none", "databaseEnabled": false}`,
		"composer.json":                  `{"name": "app/app"}`,
		"vendor/composer/installed.json": `{"packages": [{"name": "acme/lib", "install-path": "../acme/lib", "autoload": {"psr-4": {"Acme\\": "src/"}}}]}`,
		"vendor/acme/lib/src/Widget.php": "<?php\nnamespace Acme;\nclass Widget {}\n",
	})
	// The cache trusts only files whose time is old enough to tell a later
	// change apart.
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(root, "vendor/acme/lib/src/Widget.php"), past, past); err != nil {
		t.Fatal(err)
	}
	cacheDir, outDir := t.TempDir(), t.TempDir()
	runMCPDump([]string{"--root", root, "--cache-dir", cacheDir, "--out", outDir})
	if files, _ := filepath.Glob(filepath.Join(cacheDir, "*.cache")); len(files) != 1 {
		t.Errorf("mcp dump --cache-dir keeps the vendor index there, found %v", files)
	}
	if entries, err := os.ReadDir(outDir); err != nil || len(entries) == 0 {
		t.Errorf("mcp dump writes the context pack: %v, %v", entries, err)
	}
}

func TestMCPVersionAcceptsACacheDirectory(t *testing.T) {
	stdout := os.Stdout
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer devNull.Close()
	os.Stdout = devNull
	defer func() { os.Stdout = stdout }()
	runMCP([]string{"--cache-dir", t.TempDir(), "--version"})
}
