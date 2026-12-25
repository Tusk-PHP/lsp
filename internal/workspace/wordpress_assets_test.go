package workspace

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A WordPress workspace reads the handles its own files and its Composer
// packages register, the ones read back from the vendor cache included, and
// follows their edits.
func TestWordPressWorkspaceIndexesAssets(t *testing.T) {
	const packaged = "vendor/acme/lib/src/Assets.php"
	root := vendorCacheProject(t, map[string]string{
		"wp-includes/script-loader.php": "<?php\n$scripts->add( 'utils', 'u.js' );\n",
		packaged:                        "<?php\nnamespace Acme;\nwp_register_script( 'acme', 'a.js' );\n",
	})
	knows := func(ws *Bootstrapped, handle string) bool {
		_, ok := ws.WordPressAssets.Find("", wordpress.AssetArg{Kind: wordpress.Script, Handle: handle})
		return ok
	}
	cacheDir := t.TempDir()
	for _, run := range []string{"parsed", "read back from the cache"} {
		ws := indexVendorWithCache(t, root, cacheDir, "wordpress")
		ws.IndexWorkspace()
		if !knows(ws, "utils") || !knows(ws, "acme") {
			t.Errorf("%s: knows core's %v and the package's %v", run, knows(ws, "utils"), knows(ws, "acme"))
		}
	}

	ws := indexVendorWithCache(t, root, cacheDir, "wordpress")
	writeFiles(t, root, map[string]string{packaged: "<?php\nnamespace Acme;\nwp_register_script( 'acme-2', 'a.js' );\n"})
	if _, err := ws.Refresh(Refresh{Paths: []string{filepath.Join(root, packaged)}, Config: func() (*config.Config, error) { return config.DefaultConfig(), nil }}); err != nil {
		t.Fatal(err)
	}
	if knows(ws, "acme") || !knows(ws, "acme-2") {
		t.Error("the package's edit isn't followed")
	}

	uri := symbols.PathToURI(filepath.Join(root, "plugin.php"))
	ws.IndexFile(uri, "<?php\nwp_register_script( 'typed', 't.js' );\n")
	if !knows(ws, "typed") {
		t.Error("a handle just typed is unknown")
	}
	ws.RemoveFile(uri)
	if knows(ws, "typed") {
		t.Error("a removed file's handle is still known")
	}

	if other := New(Options{RootPath: t.TempDir(), Framework: "laravel"}); other.WordPressAssets != nil {
		t.Error("a Laravel workspace indexes WordPress assets")
	}
}
