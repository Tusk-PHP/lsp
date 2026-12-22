package workspace

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestIndexWorkspaceSkipsTheDefaultVarCache(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"src/Kernel.php":              "<?php\nnamespace App;\nclass Kernel {}\n",
		"var/cache/dev/Container.php": "<?php\nnamespace ContainerAbc;\nclass Container {}\n",
		"src/var/cache/Kept.php":      "<?php\nnamespace App;\nclass Kept {}\n",
	})
	ws := New(Options{RootPath: root, Config: config.DefaultConfig()})

	if count := ws.IndexWorkspace().Count; count != 2 {
		t.Errorf("indexed %d files, want 2", count)
	}
	if ws.Index.Lookup(`ContainerAbc\Container`) != nil {
		t.Error("var/cache at the root is excluded by the default excludePaths")
	}
	if ws.Index.Lookup(`App\Kept`) == nil {
		t.Error("an entry with a slash matches from the root only, so src/var/cache is indexed")
	}
	if ws.walkerReaches(filepath.Join(root, "var", "cache", "dev", "Container.php")) {
		t.Error("the class loader treats var/cache as excluded too")
	}
}

func TestIndexWorkspaceIndexesARootNamedLikeAnExcludedDirectory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "storage")
	writeFiles(t, root, map[string]string{"src/Thing.php": "<?php\nclass Thing {}\n"})
	ws := New(Options{RootPath: root, Config: config.DefaultConfig()})

	if count := ws.IndexWorkspace().Count; count != 1 {
		t.Errorf("indexed %d files, want 1: excludePaths match below the root, not the root itself", count)
	}
}

func TestCoversTheFilesTheWalkReachesAndTheDependencies(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"src/Kernel.php":                "<?php\nclass Kernel {}\n",
		"vendor/acme/lib/src/Lib.php":   "<?php\nnamespace Acme;\nclass Lib {}\n",
		"vendor/acme/lib/other/Not.php": "<?php\nclass Not {}\n",
		"vendor/composer/installed.json": `{"packages": [{"name": "acme/lib", "version": "1.0.0", "install-path": "../acme/lib",
			"autoload": {"psr-4": {"Acme\\": "src/"}}}]}`,
	})
	ws := New(Options{RootPath: root, Config: config.DefaultConfig()})
	ws.IndexComposerDependencies()

	for name, want := range map[string]bool{
		"src/Kernel.php":                 true,
		"src/New.php":                    true,
		"config/services.yaml":           true,
		"vendor/acme/lib/src/Lib.php":    true,
		"vendor/acme/lib/other/Not.php":  false,
		"var/cache/dev/Container.php":    false,
		"../elsewhere/src/Unrelated.php": false,
	} {
		if got := ws.Covers(symbols.PathToURI(filepath.Join(root, name))); got != want {
			t.Errorf("Covers(%s) = %v, want %v", name, got, want)
		}
	}
	if ws.Covers("untitled:Untitled-1") {
		t.Error("a document that is no file is in no project")
	}
}
