package mcpserver

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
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
	var logged strings.Builder
	open := func() *Service {
		t.Helper()
		svc, err := New(context.Background(), Options{RootPath: root, VendorCacheDir: cacheDir,
			Logger: slog.New(slog.NewTextHandler(&logged, nil))})
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}
	// readBack is how many vendor files the last indexing read back from the
	// cache.
	readBack := func() string {
		t.Helper()
		matches := regexp.MustCompile(`\((\d+) read back from the cache\)`).FindAllStringSubmatch(logged.String(), -1)
		if len(matches) == 0 {
			t.Fatalf("no vendor indexing logged: %q", logged.String())
		}
		return matches[len(matches)-1][1]
	}
	if open().runtime().Workspace.Index.Lookup(`Acme\Widget`) == nil || readBack() != "0" {
		t.Fatal("the first start parses the vendor class")
	}
	if files, _ := filepath.Glob(filepath.Join(cacheDir, "*.cache")); len(files) != 1 {
		t.Fatalf("the vendor index is kept in the cache directory, found %v", files)
	}

	svc := open()
	if svc.runtime().Workspace.Index.Lookup(`Acme\Widget`) == nil || readBack() != "1" {
		t.Errorf("a restart reads the unchanged vendor file back from the cache")
	}
	if _, err := svc.Reindex(context.Background()); err != nil {
		t.Fatal(err)
	}
	if svc.runtime().Workspace.Index.Lookup(`Acme\Widget`) == nil || readBack() != "1" {
		t.Errorf("tusk_reindex reads the unchanged vendor file back from the cache")
	}
}
