package lsp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestTheServerKeepsTheVendorIndexInItsCacheDirectory(t *testing.T) {
	t.Parallel()
	root, cacheDir := t.TempDir(), t.TempDir()
	past := time.Now().Add(-time.Hour)
	for name, content := range map[string]string{
		"composer.json":                  `{"name": "app/app"}`,
		"vendor/composer/installed.json": `{"packages": [{"name": "acme/lib", "install-path": "../acme/lib", "autoload": {"psr-4": {"Acme\\": "src/"}}}]}`,
		"vendor/acme/lib/src/Widget.php": "<?php\nnamespace Acme;\nclass Widget {}\n",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, past, past); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t)
	t.Cleanup(h.close)
	h.server.SetVendorCacheDir(cacheDir)
	h.readResponse(h.send("initialize", map[string]interface{}{"rootUri": symbols.PathToURI(root), "processId": nil, "capabilities": map[string]interface{}{}}))
	h.notify("initialized", map[string]interface{}{})
	deadline := time.Now().Add(10 * time.Second)
	for !h.server.mainFolder().index().Ready() {
		if time.Now().After(deadline) {
			t.Fatal("the workspace is indexed")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if files, _ := filepath.Glob(filepath.Join(cacheDir, "*.cache")); len(files) != 1 {
		t.Errorf("the vendor index is kept in the cache directory, found %v", files)
	}
}
