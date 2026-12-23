package workspace

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A WordPress workspace reads the hooks of its own files and its Composer
// packages, the ones read back from the vendor cache included, and follows
// their edits.
func TestWordPressWorkspaceIndexesHooks(t *testing.T) {
	const fired = "vendor/acme/lib/src/Fires.php"
	root := vendorCacheProject(t, map[string]string{
		"wp-includes/post.php": "<?php\ndo_action( 'save_post', 1 );\n",
		"inc/helpers.php":      "<?php\nadd_action( 'save_post', 'x' );\n",
		fired:                  "<?php\nnamespace Acme;\ndo_action( 'acme_ready' );\n",
	})
	cacheDir := t.TempDir()
	for _, run := range []string{"parsed", "read back from the cache"} {
		ws := indexVendorWithCache(t, root, cacheDir, "wordpress")
		ws.IndexWorkspace()
		if n := len(ws.WordPressHooks.Calls("save_post")); n != 2 {
			t.Errorf("%s: %d calls name save_post, want 2", run, n)
		}
		if _, ok := ws.WordPressHooks.Fired("acme_ready"); !ok {
			t.Errorf("%s: the package's hook is unknown", run)
		}
	}

	ws := indexVendorWithCache(t, root, cacheDir, "wordpress")
	refresh := func(name, source string) {
		t.Helper()
		writeFiles(t, root, map[string]string{name: source})
		if _, err := ws.Refresh(Refresh{Paths: []string{filepath.Join(root, name)}, Config: func() (*config.Config, error) { return config.DefaultConfig(), nil }}); err != nil {
			t.Fatal(err)
		}
	}
	refresh(fired, "<?php\nnamespace Acme;\ndo_action( 'acme_started' );\n")
	if _, ok := ws.WordPressHooks.Fired("acme_ready"); ok {
		t.Error("the package's old hook is still known")
	}
	if _, ok := ws.WordPressHooks.Fired("acme_started"); !ok {
		t.Error("the package's new hook is unknown")
	}

	uri := symbols.PathToURI(filepath.Join(root, "plugin.php"))
	ws.IndexFile(uri, "<?php\ndo_action( 'typed' );\n")
	if _, ok := ws.WordPressHooks.Fired("typed"); !ok {
		t.Error("a hook just typed is unknown")
	}
	ws.RemoveFile(uri)
	if _, ok := ws.WordPressHooks.Fired("typed"); ok {
		t.Error("a removed file's hook is still known")
	}

	if other := New(Options{RootPath: t.TempDir(), Framework: "laravel"}); other.WordPressHooks != nil {
		t.Error("a Laravel workspace indexes WordPress hooks")
	}
}
