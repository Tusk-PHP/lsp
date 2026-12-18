package workspace

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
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
