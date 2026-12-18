package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTheServerKeepsTheVendorIndexInItsCacheDirectory(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	past := time.Now().Add(-time.Hour)
	write := func(name, content string) {
		t.Helper()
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
	for name, content := range map[string]string{
		".tusk-php.json":                 plainProjectConfig,
		"composer.json":                  `{"name": "app/app"}`,
		"vendor/composer/installed.json": `{"packages": [{"name": "acme/lib", "install-path": "../acme/lib", "autoload": {"psr-4": {"Acme\\": "src/"}}}]}`,
		"vendor/acme/lib/src/Widget.php": "<?php\nnamespace Acme;\nclass Widget {}\n",
	} {
		write(name, content)
	}
	open := func() *Service {
		t.Helper()
		svc, err := New(context.Background(), Options{RootPath: root, VendorCacheDir: cacheDir})
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}
	if open().runtime().Workspace.Index.Lookup(`Acme\Widget`) == nil {
		t.Fatal("the vendor class is indexed")
	}
	if files, _ := filepath.Glob(filepath.Join(cacheDir, "*.cache")); len(files) != 1 {
		t.Fatalf("the vendor index is kept in the cache directory, found %v", files)
	}

	// The same size and modification time with other text: only a server that
	// reads the file back from the cache still knows Widget.
	write("vendor/acme/lib/src/Widget.php", "<?php\nnamespace Acme;\nclass Gadget {}\n")
	svc := open()
	if svc.runtime().Workspace.Index.Lookup(`Acme\Widget`) == nil {
		t.Errorf("a restart reads the unchanged vendor file back from the cache")
	}
	if _, err := svc.Reindex(context.Background()); err != nil {
		t.Fatal(err)
	}
	if svc.runtime().Workspace.Index.Lookup(`Acme\Widget`) == nil {
		t.Errorf("tusk_reindex reads the unchanged vendor file back from the cache")
	}
}
