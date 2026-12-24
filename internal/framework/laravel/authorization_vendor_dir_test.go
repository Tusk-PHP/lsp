package laravel

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

func TestAuthorizationReadsTheConfiguredVendorDir(t *testing.T) {
	root := t.TempDir()
	vendor := filepath.Join(root, "packages")
	writeFile(t, filepath.Join(root, "composer.json"), `{"config": {"vendor-dir": "packages"}}`)
	writeFile(t, filepath.Join(vendor, "composer", "installed.json"), `{"packages": []}`)
	writeFile(t, filepath.Join(vendor, "laravel/framework/src/Illuminate/Foundation/Configuration/Middleware.php"),
		"<?php\nclass Middleware {\n    protected function defaultAliases() { return ['auth' => Auth::class]; }\n    public function getMiddlewareGroups() { return ['web' => []]; }\n}\n")
	grammarOf := func(string) phpparser.GrammarRange { return phpparser.OnlyGrammar(token.Latest) }

	if got := readFrameworkAuth(root, grammarOf); len(got.middleware) != 2 || !got.defaults {
		t.Errorf("the framework's middleware = %+v", got)
	}
	if open := readPackageProviders(root, composer.GetAutoloadPaths(root), grammarOf); open.abilities || open.middleware {
		t.Errorf("the installed packages are known: %+v", open)
	}

	idx := symbols.NewIndex()
	idx.SetVendorDir(symbols.NewVendorDir(root, vendor))
	auth := NewAuthorization(root, idx, grammarOf)
	if rel, ok := auth.projectPath(symbols.PathToURI(filepath.Join(vendor, "acme", "Provider.php"))); ok {
		t.Errorf("a package's file is the project's %s", rel)
	}
	if rel, ok := auth.projectPath(symbols.PathToURI(filepath.Join(root, "packages-own", "Provider.php"))); !ok || rel != "packages-own/Provider.php" {
		t.Errorf("a project file = %q, %v", rel, ok)
	}
}
