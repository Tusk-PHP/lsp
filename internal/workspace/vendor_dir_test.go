package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// vendorDirProject is a project that keeps its one package in vendorDir,
// relative to its root.
func vendorDirProject(vendorDir string) map[string]string {
	return map[string]string{
		"composer.json":                        `{"config": {"vendor-dir": "` + vendorDir + `"}, "autoload": {"psr-4": {"App\\": "src/"}}}`,
		"src/Own.php":                          "<?php\nnamespace App;\nclass Own {}\n",
		vendorDir + "/composer/installed.json": `{"packages": [{"name": "acme/lib", "install-path": "../acme/lib", "autoload": {"psr-4": {"Acme\\": "src/"}}}]}`,
		vendorDir + "/acme/lib/src/Widget.php": "<?php\nnamespace Acme;\nclass Widget {}\n",
		vendorDir + "/acme/lib/tests/Test.php": "<?php\nnamespace Acme\\Tests;\nclass WidgetTest {}\n",
	}
}

func TestPackagesInAConfiguredVendorDirAreVendorCode(t *testing.T) {
	for _, vendorDir := range []string{"packages", "lib/packages", "../packages"} {
		t.Run(vendorDir, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "app")
			writeFiles(t, root, vendorDirProject(vendorDir))
			ws := New(Options{RootPath: root, Framework: "none", Config: config.DefaultConfig()})
			if got := ws.IndexWorkspace().Count; got != 1 {
				t.Errorf("the project has %d files, want its own 1", got)
			}
			ws.IndexComposerDependencies()
			uri := symbols.PathToURI(filepath.Join(root, vendorDir, "acme/lib/src/Widget.php"))
			if widget := ws.Index.Lookup(`Acme\Widget`); widget == nil || widget.Source != symbols.SourceVendor || !ws.IsVendorFile(uri) || !ws.Index.InVendorDir(uri) {
				t.Errorf("the package's class is vendor code: %+v", widget)
			}
			if ws.Index.Lookup(`Acme\Tests\WidgetTest`) != nil {
				t.Error("a package's file Composer doesn't load stays out")
			}

			installed := vendorDir + "/composer/installed.json"
			writeFiles(t, root, map[string]string{
				installed:                           `{"packages": [{"name": "acme/extra", "install-path": "../acme/extra", "autoload": {"psr-4": {"Extra\\": ""}}}]}`,
				vendorDir + "/acme/extra/Thing.php": "<?php\nnamespace Extra;\nclass Thing {}\n",
			})
			if out := refreshPaths(t, ws, root, installed); !out.Vendor {
				t.Fatalf("a Composer change indexes the packages again: %+v", out)
			}
			if ws.Index.Lookup(`Extra\Thing`) == nil || ws.Index.Lookup(`Acme\Widget`) != nil {
				t.Error("the packages added and removed are followed")
			}
		})
	}
}

// Taking vendor out of excludePaths is how a project asks for its packages
// to be walked as its own code, wherever they are.
func TestAConfiguredVendorDirIsWalkedWhenVendorIsNotExcluded(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, vendorDirProject("packages"))
	cfg := config.DefaultConfig()
	cfg.ExcludePaths = nil
	ws := New(Options{RootPath: root, Framework: "none", Config: cfg})
	if got := ws.IndexWorkspace().Count; got != 3 {
		t.Errorf("the project has %d files, want the package's 2 as well", got)
	}
}

func TestChangingVendorDirFollowsThePackages(t *testing.T) {
	ws, root := newRefreshWorkspace(t, nil, vendorDirProject("vendor"))
	if ws.Index.Lookup(`Acme\Widget`) == nil {
		t.Fatal("the package is indexed from vendor/")
	}

	// composer.json is saved first: the packages stay known until Composer
	// has moved them.
	writeFiles(t, root, map[string]string{"composer.json": vendorDirProject("packages")["composer.json"]})
	if out := refreshPaths(t, ws, root, "composer.json"); out.Vendor || ws.Index.Lookup(`Acme\Widget`) == nil {
		t.Errorf("nothing is installed in the new folder yet: %+v", out)
	}
	if err := os.Rename(filepath.Join(root, "vendor"), filepath.Join(root, "packages")); err != nil {
		t.Fatal(err)
	}
	refreshPaths(t, ws, root, "packages/composer/installed.json")
	want := symbols.PathToURI(filepath.Join(root, "packages/acme/lib/src/Widget.php"))
	if widget := ws.Index.Lookup(`Acme\Widget`); widget == nil || widget.URI != want {
		t.Errorf("the package is indexed from the new folder: %+v", widget)
	}

	// Going back to a folder that is already installed needs no Composer run.
	writeFiles(t, root, vendorDirProject("vendor"))
	if out := refreshPaths(t, ws, root, "composer.json"); !out.Vendor {
		t.Errorf("the packages are read from the folder composer.json names now: %+v", out)
	}
	want = symbols.PathToURI(filepath.Join(root, "vendor/acme/lib/src/Widget.php"))
	if widget := ws.Index.Lookup(`Acme\Widget`); widget == nil || widget.URI != want {
		t.Errorf("the package is indexed from vendor/ again: %+v", widget)
	}
}

// A folder walked as project code leaves the index once composer.json names
// it as where the packages are.
func TestAFolderThatBecomesTheVendorDirLeavesTheProject(t *testing.T) {
	files := vendorDirProject("packages")
	manifest := files["composer.json"]
	files["composer.json"] = `{"name": "app/app"}`
	ws, root := newRefreshWorkspace(t, nil, files)
	if ws.Index.Lookup(`Acme\Tests\WidgetTest`) == nil {
		t.Fatal("packages/ is project code at first")
	}
	writeFiles(t, root, map[string]string{"composer.json": manifest})
	refreshPaths(t, ws, root, "composer.json")
	if ws.Index.Lookup(`Acme\Tests\WidgetTest`) != nil {
		t.Error("a package's file Composer doesn't load leaves the index")
	}
	if widget := ws.Index.Lookup(`Acme\Widget`); widget == nil || widget.Source != symbols.SourceVendor {
		t.Errorf("the package's class is vendor code now: %+v", widget)
	}
}

func TestSymfonyCommandsOfAnEditedPackageFileStayOut(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, vendorDirProject("packages"))
	ws := New(Options{RootPath: root, Framework: "symfony", Config: config.DefaultConfig()})
	const command = "<?php\nnamespace X;\nuse Symfony\\Component\\Console\\Attribute\\AsCommand;\n#[AsCommand(name: '%')]\nclass Make {}\n"
	ws.UpdateFile(symbols.PathToURI(filepath.Join(root, "packages/acme/lib/src/Make.php")), command)
	if got := ws.SymfonyCommands.Names(); len(got) != 0 {
		t.Errorf("a package's commands are listed as the project's: %v", got)
	}
	ws.UpdateFile(symbols.PathToURI(filepath.Join(root, "src/Make.php")), command)
	if got := ws.SymfonyCommands.Names(); len(got) != 1 {
		t.Errorf("the project's command is listed: %v", got)
	}
}

// With the packages in the project's root or above it, the project's files
// are walked and stay its own.
func TestAVendorDirThatContainsTheProjectLeavesItsFilesItsOwn(t *testing.T) {
	for _, vendorDir := range []string{".", ".."} {
		t.Run(vendorDir, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "app")
			writeFiles(t, root, vendorDirProject(vendorDir))
			ws := New(Options{RootPath: root, Framework: "none", Config: config.DefaultConfig()})
			ws.IndexWorkspace()
			ws.IndexComposerDependencies()
			own := ws.Index.Lookup(`App\Own`)
			if own == nil || own.Source != symbols.SourceProject || ws.Index.InVendorDir(own.URI) {
				t.Errorf("the project's class is its own: %+v", own)
			}
			if widget := ws.Index.Lookup(`Acme\Widget`); widget == nil || widget.Source != symbols.SourceVendor {
				t.Errorf("the package's class is vendor code: %+v", widget)
			}
		})
	}
}
