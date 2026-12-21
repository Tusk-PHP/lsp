package workspace

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func drupalHookNames(ws *Bootstrapped, hook string) []string {
	decl, ok := ws.DrupalHooks.Declaration(hook)
	if !ok {
		return nil
	}
	var out []string
	for _, impl := range ws.DrupalHooks.Implementations(decl) {
		out = append(out, impl.Symbol)
	}
	return out
}

// A Drupal site's hooks are found when it is built and kept current as its
// files are edited and removed.
func TestDrupalHooksFollowTheWorkspace(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"core/lib/Drupal.php":             "<?php\nclass Drupal {}\n",
		"core/core.api.php":               "<?php\nfunction hook_cron() {}\n",
		"modules/shop/shop.info.yml":      "name: Shop\ntype: module\ncore_version_requirement: ^11\n",
		"modules/shop/shop.module":        "<?php\nfunction shop_cron() {}\n",
		"modules/shop/src/Hook/Hooks.php": "<?php\nnamespace Drupal\\shop\\Hook;\nuse Drupal\\Core\\Hook\\Attribute\\Hook;\nclass Hooks {\n    #[Hook('cron')]\n    public function cron(): void {}\n}\n",
	})
	cfg := config.DefaultConfig()
	cfg.DatabaseEnabled = boolPtr(false)
	ws, err := Build(context.Background(), Options{RootPath: root, Framework: "drupal", Config: cfg, BuiltinProfile: symbols.DefaultBuiltinProfile()})
	if err != nil {
		t.Fatal(err)
	}
	if got := drupalHookNames(ws, "cron"); len(got) != 2 {
		t.Fatalf("implementations of hook_cron after the build = %v", got)
	}

	module := symbols.PathToURI(filepath.Join(root, "modules/shop/shop.module"))
	ws.IndexFile(module, "<?php\nfunction shop_helper() {}\n")
	if got := drupalHookNames(ws, "cron"); len(got) != 1 || got[0] != `Drupal\shop\Hook\Hooks::cron` {
		t.Errorf("after shop_cron() was removed from shop.module = %v", got)
	}
	ws.RemoveFile(symbols.PathToURI(filepath.Join(root, "modules/shop/src/Hook/Hooks.php")))
	if got := drupalHookNames(ws, "cron"); len(got) != 0 {
		t.Errorf("after Hooks.php was removed = %v", got)
	}
}

// Outside Drupal there are no hooks to find.
func TestNoDrupalHooksOutsideDrupal(t *testing.T) {
	ws := New(Options{RootPath: t.TempDir(), Framework: "laravel"})
	if ws.DrupalHooks != nil {
		t.Fatal("a Laravel workspace has Drupal hooks")
	}
	ws.ScanDrupalHooks()
	if ws.DrupalHooks != nil {
		t.Error("scanning made Drupal hooks")
	}
}
