package workspace

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestTheClassComposerLoadsWins(t *testing.T) {
	root := filepath.Join(t.TempDir(), "tests", "app")
	write := func(name, content string) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	manifest := write("composer.json", `{"autoload": {"psr-4": {"App\\": "app/"}}}`)
	write("app/User.php", "<?php namespace App; class User {}")
	write("next/User.php", "<?php namespace App; class User {}")
	write("app/Plain.php", "<?php class Plain {}")
	write("stubs/Plain.php", "<?php class Plain {}")
	write("vendor/composer/installed.json", `{"packages": [{"name": "acme/lib", "install-path": "../acme/lib", "autoload": {"psr-4": {"Acme\\": "src/"}}}]}`)
	write("vendor/acme/lib/src/Tool.php", "<?php namespace Acme; class Tool {}")
	write("zz/Tool.php", "<?php namespace Acme; class Tool {}")

	ws, err := Build(context.Background(), Options{RootPath: root})
	if err != nil {
		t.Fatal(err)
	}
	want := func(fqn, name string) {
		t.Helper()
		if sym := ws.Index.Lookup(fqn); sym == nil || sym.URI != symbols.PathToURI(filepath.Join(root, name)) {
			t.Errorf("%s is %v, want the one in %s", fqn, sym, name)
		}
	}
	want(`App\User`, "app/User.php")
	want("Plain", "app/Plain.php")
	want(`Acme\Tool`, "vendor/acme/lib/src/Tool.php")

	write("composer.json", `{"autoload": {"psr-4": {"App\\": "next/"}}}`)
	if _, err := ws.Refresh(Refresh{
		Paths:      []string{manifest},
		Config:     func() (*config.Config, error) { return config.DefaultConfig(), nil },
		EditorOwns: func(string) bool { return false },
	}); err != nil {
		t.Fatal(err)
	}
	want(`App\User`, "next/User.php")
}
