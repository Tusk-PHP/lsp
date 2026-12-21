package workspace

import (
	"strconv"
	"testing"
)

// Vendor files are committed in batches of vendorCommitBatch: every file of
// a pass that spans several batches and ends partway through one is in the
// index once the pass returns, whether it was parsed or read back from the
// vendor cache, and so is the project's own autoload file indexed with them.
func TestVendorFilesCommittedInBatchesAreAllIndexed(t *testing.T) {
	n := 2*vendorCommitBatch + 7
	files := map[string]string{
		"composer.json": `{"name": "app/app", "autoload": {"files": ["helpers.php"]}}`,
		"helpers.php":   "<?php\nfunction app_helper() {}\n",
	}
	for i := range n {
		name := "Widget" + strconv.Itoa(i)
		files["vendor/acme/lib/src/"+name+".php"] = "<?php\nnamespace Acme;\nclass " + name + " {}\n"
	}
	root := vendorCacheProject(t, files)
	cacheDir := t.TempDir()

	for _, run := range []string{"parsed", "read from the cache"} {
		ws := indexVendorWithCache(t, root, cacheDir, "none")
		missing := 0
		for i := range n {
			if ws.Index.Lookup("Acme\\Widget"+strconv.Itoa(i)) == nil {
				missing++
			}
		}
		if missing > 0 {
			t.Errorf("%s: %d of %d widgets are not indexed", run, missing, n)
		}
		if ws.Index.Lookup("Acme\\Widget") == nil {
			t.Errorf("%s: the package's own Widget is not indexed", run)
		}
		if ws.Index.Lookup("app_helper") == nil {
			t.Errorf("%s: the project's autoload file is not indexed", run)
		}
		last := ws.Index.Lookup("Acme\\Widget" + strconv.Itoa(n-1))
		if last != nil && !ws.IsVendorFile(last.URI) {
			t.Errorf("%s: %s is not recorded as a vendor file", run, last.URI)
		}
	}
}
