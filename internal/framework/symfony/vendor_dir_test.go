package symfony

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Packages in a vendor folder of another name are no more the project's than
// those in vendor/: their commands, attribute routes and composer.json files
// aren't its own, while its bundles' routes are found there.
func TestPackagesInAConfiguredVendorDirAreNotTheProjects(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"composer.json":               `{"config": {"vendor-dir": "packages"}}`,
		"config/bundles.php":          "<?php\nreturn [Acme\\AcmeBundle::class => ['all' => true]];\n",
		"config/routes/acme.yaml":     "acme:\n    resource: '@AcmeBundle/routes.yaml'\n",
		"packages/acme/composer.json": "{}",
		"packages/acme/routes.yaml":   "acme_home:\n    path: /\n",
	}
	classes := map[string]string{
		"src/Kernel.php":               "<?php\nnamespace App;\nclass Kernel {}\n",
		"packages/acme/AcmeBundle.php": "<?php\nnamespace Acme;\nclass AcmeBundle {}\n",
		"packages/acme/Make.php":       "<?php\nnamespace Acme;\nuse Symfony\\Component\\Console\\Attribute\\AsCommand;\n#[AsCommand(name: 'acme:make')]\nclass Make {}\n",
		"packages/acme/Page.php":       "<?php\nnamespace Acme;\nuse Symfony\\Component\\Routing\\Attribute\\Route;\nclass Page {\n    #[Route('/page', name: 'acme_page')]\n    public function show() {}\n}\n",
	}
	idx := symbols.NewIndex()
	idx.SetVendorDir(symbols.NewVendorDir(root, filepath.Join(root, "packages")))
	for rel, content := range files {
		mustWriteFile(t, filepath.Join(root, rel), content)
	}
	for rel, content := range classes {
		mustWriteFile(t, filepath.Join(root, rel), content)
		idx.IndexFileWithSource(symbols.PathToURI(filepath.Join(root, rel)), content, symbols.SourceVendor)
	}
	if DiscoverCommands(idx).Find("acme:make") != nil {
		t.Error("a package's command is listed as the project's")
	}
	if roots := discoverSymfonyRoots(idx); len(roots) != 1 || roots[0] != root {
		t.Errorf("roots = %v, want %s only", roots, root)
	}
	bundles := NewBundleCatalog()
	bundles.Scan(root, idx)
	if FindRoute(idx, bundles, "acme_page") != nil {
		t.Error("a package's attribute route that no config imports is listed")
	}
	if FindRoute(idx, bundles, "acme_home") == nil {
		t.Error("the bundle's imported route is missing")
	}
	if len(bundles.data.routes) != 1 {
		t.Errorf("routes recorded from the vendor folder = %v", bundles.data.routes)
	}
}

// Only what is read from the packages is kept from the scan: the app's own
// route files are read again when they change.
func TestAppRoutesAreNotKeptAsBundleRoutesWhenThePackagesAreInTheRoot(t *testing.T) {
	root := t.TempDir()
	const class = "<?php\nnamespace Acme;\nclass AcmeBundle {}\n"
	for rel, content := range map[string]string{
		"composer.json":          `{"config": {"vendor-dir": "."}}`,
		"config/bundles.php":     "<?php\nreturn [Acme\\AcmeBundle::class => ['all' => true]];\n",
		"config/routes/own.yaml": "own_home:\n    path: /\n",
		"acme/AcmeBundle.php":    class,
	} {
		mustWriteFile(t, filepath.Join(root, rel), content)
	}
	idx := symbols.NewIndex()
	idx.IndexFileWithSource(symbols.PathToURI(filepath.Join(root, "acme/AcmeBundle.php")), class, symbols.SourceVendor)
	bundles := NewBundleCatalog()
	bundles.Scan(root, idx)
	if len(bundles.data.dirs) == 0 {
		t.Fatal("the bundle isn't found")
	}
	if len(bundles.data.routes) != 0 {
		t.Errorf("the app's routes are kept as a bundle's: %v", bundles.data.routes)
	}
}
