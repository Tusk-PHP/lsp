package workspace

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/config"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// vendorCacheProject is a project with one Composer package, whose files are
// dated an hour ago so the cache trusts their times.
func vendorCacheProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	all := map[string]string{
		"composer.json":                  `{"name": "app/app"}`,
		"composer.lock":                  `{"packages": [{"name": "acme/lib", "version": "1.0.0"}]}`,
		"vendor/composer/installed.json": `{"packages": [{"name": "acme/lib", "install-path": "../acme/lib", "autoload": {"psr-4": {"Acme\\": "src/"}}}]}`,
		"vendor/acme/lib/src/Widget.php": "<?php\nnamespace Acme;\nclass Widget { public function spin(): int { return 1; } }\n",
	}
	for name, content := range files {
		all[name] = content
	}
	writeFiles(t, root, all)
	for name := range all {
		age(t, filepath.Join(root, name))
	}
	return root
}

// age dates path an hour ago.
func age(t *testing.T, path string) {
	t.Helper()
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
}

// rewriteKeepingStamp replaces a file's text with text of the same size and
// puts its modification time back, so that only its contents tell it apart.
func rewriteKeepingStamp(t *testing.T, path, from, to string) {
	t.Helper()
	if len(from) != len(to) {
		t.Fatalf("%q and %q differ in size", from, to)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), from, to, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
}

func indexVendorWithCache(t *testing.T, root, cacheDir, framework string) *Bootstrapped {
	t.Helper()
	ws := New(Options{RootPath: root, Framework: framework, Config: config.DefaultConfig(), Logger: log.New(io.Discard, "", 0),
		BuiltinProfile: symbols.BuiltinProfile{PHPVersion: "8.3"}, VendorCacheDir: cacheDir})
	ws.IndexComposerDependencies()
	return ws
}

func cacheFiles(t *testing.T, dir string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	return matches
}

func TestVendorCacheReadsBackFilesThatHaveNotChanged(t *testing.T) {
	root, cacheDir := vendorCacheProject(t, nil), t.TempDir()
	first := indexVendorWithCache(t, root, cacheDir, "none")
	if first.Index.Lookup(`Acme\Widget::spin`) == nil {
		t.Fatal("the first run indexes the package")
	}
	files := cacheFiles(t, cacheDir)
	if len(files) != 1 {
		t.Fatalf("one cache file per workspace, got %v", files)
	}
	written, err := os.Stat(files[0])
	if err != nil {
		t.Fatal(err)
	}

	// Same size, same time: only a run that reads the cache still sees spin.
	rewriteKeepingStamp(t, filepath.Join(root, "vendor/acme/lib/src/Widget.php"), "spin", "turn")
	second := indexVendorWithCache(t, root, cacheDir, "none")
	if second.Index.Lookup(`Acme\Widget::spin`) == nil || second.Index.Lookup(`Acme\Widget::turn`) != nil {
		t.Error("a file whose size and time haven't changed is read back from the cache")
	}
	if !second.Index.MayMention(symbols.PathToURI(filepath.Join(root, "vendor/acme/lib/src/Widget.php")), "spin") {
		t.Error("a file read back keeps its word filter")
	}
	again, err := os.Stat(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(written, again) {
		t.Error("a cache that holds every file as it is isn't written again")
	}
}

func TestVendorCacheParsesAFileThatChanged(t *testing.T) {
	root, cacheDir := vendorCacheProject(t, nil), t.TempDir()
	indexVendorWithCache(t, root, cacheDir, "none")

	widget := filepath.Join(root, "vendor/acme/lib/src/Widget.php")
	writeFiles(t, root, map[string]string{"vendor/acme/lib/src/Widget.php": "<?php\nnamespace Acme;\nclass Widget { public function whirl(): int { return 1; } }\n"})
	age(t, widget)
	second := indexVendorWithCache(t, root, cacheDir, "none")
	if second.Index.Lookup(`Acme\Widget::whirl`) == nil || second.Index.Lookup(`Acme\Widget::spin`) != nil {
		t.Error("a file that changed since it was cached is parsed again")
	}
	// The cache was written again with the new text.
	rewriteKeepingStamp(t, widget, "whirl", "twirl")
	third := indexVendorWithCache(t, root, cacheDir, "none")
	if third.Index.Lookup(`Acme\Widget::whirl`) == nil {
		t.Error("the cache holds the file as it was parsed last")
	}
}

func TestVendorCacheStartsOverWhenComposerChanges(t *testing.T) {
	for _, state := range []string{"composer.lock", "vendor/composer/installed.json"} {
		t.Run(state, func(t *testing.T) {
			root, cacheDir := vendorCacheProject(t, nil), t.TempDir()
			indexVendorWithCache(t, root, cacheDir, "none")

			rewriteKeepingStamp(t, filepath.Join(root, "vendor/acme/lib/src/Widget.php"), "spin", "turn")
			path := filepath.Join(root, state)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
				t.Fatal(err)
			}
			second := indexVendorWithCache(t, root, cacheDir, "none")
			if second.Index.Lookup(`Acme\Widget::turn`) == nil {
				t.Errorf("a change to %s parses every package file again", state)
			}
		})
	}
}

func TestVendorCacheFallsBackWhenItIsCorrupt(t *testing.T) {
	for name, damage := range map[string]func([]byte) []byte{
		"truncated": func(b []byte) []byte { return b[:len(b)/2] },
		"empty":     func([]byte) []byte { return nil },
		"payload":   func(b []byte) []byte { b[len(b)/3] ^= 0xff; return b },
		"older build": func(b []byte) []byte {
			return append([]byte("tusk-php vendor cache 0\n"), b[len("tusk-php vendor cache 0\n"):]...)
		},
	} {
		t.Run(name, func(t *testing.T) {
			root, cacheDir := vendorCacheProject(t, nil), t.TempDir()
			indexVendorWithCache(t, root, cacheDir, "none")
			files := cacheFiles(t, cacheDir)
			data, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(files[0], damage(data), 0o600); err != nil {
				t.Fatal(err)
			}

			rewriteKeepingStamp(t, filepath.Join(root, "vendor/acme/lib/src/Widget.php"), "spin", "turn")
			second := indexVendorWithCache(t, root, cacheDir, "none")
			if second.Index.Lookup(`Acme\Widget::turn`) == nil {
				t.Error("a cache that doesn't read back cleanly is parsed over")
			}
			third := indexVendorWithCache(t, root, cacheDir, "none")
			if third.Index.Lookup(`Acme\Widget::turn`) == nil {
				t.Error("the damaged cache is written again")
			}
		})
	}
}

func TestVendorCacheDropsPackagesComposerRemoved(t *testing.T) {
	root, cacheDir := vendorCacheProject(t, map[string]string{
		"vendor/acme/lib/src/Gear.php": "<?php\nnamespace Acme;\nclass Gear {}\n",
	}), t.TempDir()
	indexVendorWithCache(t, root, cacheDir, "none")
	if err := os.Remove(filepath.Join(root, "vendor/acme/lib/src/Gear.php")); err != nil {
		t.Fatal(err)
	}
	second := indexVendorWithCache(t, root, cacheDir, "none")
	if second.Index.Lookup(`Acme\Gear`) != nil || second.Index.Lookup(`Acme\Widget`) == nil {
		t.Error("a file no longer installed isn't read back")
	}
}

func TestVendorCacheKeepsLaravelValidationRules(t *testing.T) {
	root, cacheDir := vendorCacheProject(t, map[string]string{
		"vendor/acme/lib/src/Rules.php": "<?php\nnamespace Acme;\nuse Illuminate\\Support\\Facades\\Validator;\nValidator::extend('acme_rule', fn () => true);\n",
	}), t.TempDir()
	indexVendorWithCache(t, root, cacheDir, "laravel")
	ws := indexVendorWithCache(t, root, cacheDir, "laravel")
	rules := frameworklaravel.NewValidationRules(ws.Index, ws.ValidationExtensions, ws.ValidationHelpers, func(string) string { return "" })
	if _, ok := rules.Lookup("acme_rule"); !ok {
		t.Error("a package file read back from the cache still registers its validation rule")
	}
}

func TestVendorCacheIsSkippedWithoutADirectory(t *testing.T) {
	root := vendorCacheProject(t, nil)
	ws := indexVendorWithCache(t, root, "", "none")
	if ws.Index.Lookup(`Acme\Widget`) == nil {
		t.Error("indexing without a cache directory works as before")
	}
}

func TestVendorCacheLogsWhatItCannotWrite(t *testing.T) {
	root := vendorCacheProject(t, nil)
	taken := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(taken, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var logged strings.Builder
	ws := New(Options{RootPath: root, Framework: "none", Config: config.DefaultConfig(), Logger: log.New(&logged, "", 0),
		BuiltinProfile: symbols.BuiltinProfile{PHPVersion: "8.3"}, VendorCacheDir: taken})
	ws.IndexComposerDependencies()
	if ws.Index.Lookup(`Acme\Widget`) == nil {
		t.Error("the packages are indexed when the cache can't be written")
	}
	if !strings.Contains(logged.String(), "vendor cache:") {
		t.Errorf("the failure is logged, got %q", logged.String())
	}
}
