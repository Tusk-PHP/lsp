package workspace

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const (
	drushInstalled = `{"packages": [
		{"name": "drush/drush", "install-path": "../drush/drush", "autoload": {"psr-4": {"Drush\\": "src/"}}},
		{"name": "acme/lib", "install-path": "../acme/lib", "autoload": {"psr-4": {"Acme\\": "src/"}}}
	]}`
	drushRemoved = `{"packages": [{"name": "acme/lib", "install-path": "../acme/lib", "autoload": {"psr-4": {"Acme\\": "src/"}}}]}`
	drushOutput  = "<?php\nfunction dt($string, $args = []): string {}\n"
)

// drushSite is a Drupal site with Drush and another package, each with an
// includes/*.inc nothing autoloads, installed in vendorDir, relative to the
// site's root.
func drushSite(t *testing.T, vendorDir string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "site")
	files := map[string]string{
		"composer.json":                                `{"name": "app/app", "config": {"vendor-dir": "` + vendorDir + `"}}`,
		"web/core/lib/Drupal.php":                      "<?php\nclass Drupal {}\n",
		vendorDir + "/composer/installed.json":         drushInstalled,
		vendorDir + "/drush/drush/src/Drush.php":       "<?php\nnamespace Drush;\nclass Drush {}\n",
		vendorDir + "/drush/drush/includes/output.inc": drushOutput,
		vendorDir + "/acme/lib/includes/helpers.inc":   "<?php\nfunction acme_helper() {}\n",
	}
	writeFiles(t, root, files)
	for name := range files {
		age(t, filepath.Join(root, name))
	}
	return root
}

func buildDrupal(t *testing.T, root, framework, cacheDir string) *Bootstrapped {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.DatabaseEnabled = boolPtr(false)
	ws, err := Build(context.Background(), Options{RootPath: root, Framework: framework, Config: cfg,
		BuiltinProfile: symbols.DefaultBuiltinProfile(), VendorCacheDir: cacheDir})
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

// checkDT checks that dt() is known as vendor code, from the site's Drush.
func checkDT(t *testing.T, ws *Bootstrapped, root, vendorDir string) {
	t.Helper()
	uri := symbols.PathToURI(filepath.Join(root, vendorDir, "drush/drush/includes/output.inc"))
	dt := ws.Index.Lookup("dt")
	if dt == nil {
		t.Fatal("dt() is unknown")
	}
	if dt.Kind != symbols.KindFunction || dt.Source != symbols.SourceVendor || dt.URI != uri {
		t.Errorf("dt() = kind %v, source %v, in %s, want a vendor function in %s", dt.Kind, dt.Source, dt.URI, uri)
	}
	if !ws.IsVendorFile(uri) {
		t.Error("output.inc is one of the Composer dependencies' files")
	}
}

func TestDrushIncludesAreIndexedAsVendorCode(t *testing.T) {
	root := drushSite(t, "vendor")
	ws := buildDrupal(t, root, "drupal", "")
	checkDT(t, ws, root, "vendor")
	if ws.Index.Lookup("acme_helper") != nil {
		t.Error("another package's .inc files stay out of the index")
	}
}

func TestDrushIncludesAreFoundInTheConfiguredVendorDir(t *testing.T) {
	for _, vendorDir := range []string{"lib/packages", "../packages"} {
		t.Run(vendorDir, func(t *testing.T) {
			root := drushSite(t, vendorDir)
			checkDT(t, buildDrupal(t, root, "drupal", ""), root, vendorDir)
		})
	}
}

func TestDrushIncludesAreOnlyReadInADrupalProject(t *testing.T) {
	ws := buildDrupal(t, drushSite(t, "vendor"), "none", "")
	if ws.Index.Lookup("dt") != nil {
		t.Error("outside Drupal Drush's .inc files aren't read")
	}
}

func TestDrushIncludesComeBackFromTheVendorCache(t *testing.T) {
	root, cacheDir := drushSite(t, "vendor"), t.TempDir()
	buildDrupal(t, root, "drupal", cacheDir)
	output := filepath.Join(root, "vendor/drush/drush/includes/output.inc")

	ws := buildDrupal(t, root, "drupal", cacheDir)
	checkDT(t, ws, root, "vendor")

	// An updated Drush isn't answered from the cache.
	writeFiles(t, root, map[string]string{"vendor/drush/drush/includes/output.inc": drushOutput + "function drush_new() {}\n"})
	age(t, output)
	if ws = buildDrupal(t, root, "drupal", cacheDir); ws.Index.Lookup("drush_new") == nil {
		t.Error("a file that changed is parsed again")
	}

	if err := os.RemoveAll(filepath.Join(root, "vendor/drush")); err != nil {
		t.Fatal(err)
	}
	if ws = buildDrupal(t, root, "drupal", cacheDir); ws.Index.Lookup("dt") != nil {
		t.Error("the cache doesn't bring back a Drush that was removed")
	}
}

func TestDrushIncludesFollowComposer(t *testing.T) {
	for _, vendorDir := range []string{"vendor", "../packages"} {
		t.Run(vendorDir, func(t *testing.T) {
			root := drushSite(t, vendorDir)
			drush, aside := filepath.Join(root, vendorDir, "drush"), filepath.Join(t.TempDir(), "drush")
			if err := os.Rename(drush, aside); err != nil {
				t.Fatal(err)
			}
			installed := vendorDir + "/composer/installed.json"
			writeFiles(t, root, map[string]string{installed: drushRemoved})
			ws := buildDrupal(t, root, "drupal", "")
			if ws.Index.Lookup("dt") != nil {
				t.Fatal("dt() is known without Drush")
			}

			if err := os.Rename(aside, drush); err != nil {
				t.Fatal(err)
			}
			writeFiles(t, root, map[string]string{installed: drushInstalled})
			refreshPaths(t, ws, root, installed)
			checkDT(t, ws, root, vendorDir)

			writeFiles(t, root, map[string]string{vendorDir + "/drush/drush/includes/output.inc": drushOutput + "function drush_new() {}\n"})
			refreshPaths(t, ws, root, installed)
			if ws.Index.Lookup("drush_new") == nil {
				t.Error("a function an updated Drush adds is known")
			}

			if err := os.RemoveAll(drush); err != nil {
				t.Fatal(err)
			}
			writeFiles(t, root, map[string]string{installed: drushRemoved})
			refreshPaths(t, ws, root, installed)
			if ws.Index.Lookup("dt") != nil {
				t.Error("dt() leaves the index with Drush")
			}
		})
	}
}

// Composer moves its packages when vendor-dir changes, and the client then
// reports composer.json and the new installed.json together.
func TestAChangedVendorDirIsFollowed(t *testing.T) {
	root := drushSite(t, "vendor")
	ws := buildDrupal(t, root, "drupal", "")
	if err := os.Rename(filepath.Join(root, "vendor"), filepath.Join(root, "packages")); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, root, map[string]string{"composer.json": `{"name": "app/app", "config": {"vendor-dir": "packages"}}`})
	if out := refreshPaths(t, ws, root, "composer.json", "packages/composer/installed.json"); !out.Vendor {
		t.Fatalf("the packages are indexed again: %+v", out)
	}
	checkDT(t, ws, root, "packages")
}

func TestComposerStateIsWatchedInTheConfiguredVendorDir(t *testing.T) {
	for vendorDir, watched := range map[string]string{
		"vendor":      "**/vendor/composer/installed.json",
		"lib/vendor":  "**/lib/vendor/composer/installed.json",
		"../packages": "", // no glob reaches outside the folder
	} {
		root := drushSite(t, vendorDir)
		ws := New(Options{RootPath: root, Framework: "drupal"})
		if want := filepath.Join(root, vendorDir, "composer", "installed.json"); !slices.Contains(ws.VendorStatePaths(), want) || ws.InstalledPackagesPath() != want {
			t.Errorf("vendor state files = %v, installed packages in %s, want %s", ws.VendorStatePaths(), ws.InstalledPackagesPath(), want)
		}
		var got string
		for _, glob := range ws.WatchGlobs() {
			if strings.HasSuffix(glob, "installed.json") {
				got = glob
			}
		}
		if got != watched {
			t.Errorf("vendor-dir %s: watches %q, want %q", vendorDir, got, watched)
		}
	}
}
