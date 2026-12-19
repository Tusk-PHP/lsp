package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// An app's own bundle registers a service in its Resources/config: get() of
// its id is typed, and the id goes to the registration.
var symfonyBundleApp = map[string]string{
	".tusk-php.json":          `{"framework":"symfony"}`,
	"config/bundles.php":      "<?php\nreturn [\n    App\\Shop\\ShopBundle::class => ['all' => true],\n];\n",
	"src/Shop/ShopBundle.php": "<?php\nnamespace App\\Shop;\nclass ShopBundle {}\n",
	"src/Shop/Resources/config/services.php": `<?php
return static function ($container) {
    $container->services()->set('shop.form_factory', 'App\Shop\FormFactory');
};
`,
	"src/Shop/FormFactory.php": "<?php\nnamespace App\\Shop;\nclass FormFactory {\n    public function create(): Form { return new Form(); }\n}\nclass Form {\n    public function handleRequest(): void {}\n}\n",
	"src/Shop/Controller.php": `<?php
namespace App\Shop;
class Controller {
    private $container;
    public function show(): void {
        $form = $this->container->get('shop.form_factory')->create();
        $form->handleRequest();
    }
}
`,
}

func TestSymfonyBundleServices(t *testing.T) {
	root := t.TempDir()
	for name, content := range symfonyBundleApp {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	uri := symbols.PathToURI(filepath.Join(root, "src/Shop/Controller.php"))
	src := symfonyBundleApp["src/Shop/Controller.php"]

	if h := s.Hover().GetHover(uri, src, positionOf(t, src, "$form->handleRequest", 1)); h == nil || !strings.Contains(h.Contents.Value, "Form") {
		t.Errorf("hover of $form = %v, want it typed Form", h)
	}
	loc := s.Analyzer().FindDefinition(uri, src, positionOf(t, src, "'shop.form_factory'", 3))
	if want := symbols.PathToURI(filepath.Join(root, "src/Shop/Resources/config/services.php")); loc == nil || loc.URI != want || loc.Range.Start.Line != 2 {
		t.Errorf("definition of the id = %v, want line 2 of the bundle's services.php", loc)
	}
}

// The same bundle configured in XML, as Symfony 7.3 bundles and Shopware
// plugins are.
func TestSymfonyBundleXMLServices(t *testing.T) {
	files := map[string]string{}
	for name, content := range symfonyBundleApp {
		if name != "src/Shop/Resources/config/services.php" {
			files[name] = content
		}
	}
	files["src/Shop/Resources/config/services.xml"] = `<?xml version="1.0" ?>
<container xmlns="http://symfony.com/schema/dic/services">
    <services>
        <service id="shop.form_factory" class="App\Shop\FormFactory"/>
    </services>
</container>
`
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	uri := symbols.PathToURI(filepath.Join(root, "src/Shop/Controller.php"))
	src := files["src/Shop/Controller.php"]
	if h := s.Hover().GetHover(uri, src, positionOf(t, src, "$form->handleRequest", 1)); h == nil || !strings.Contains(h.Contents.Value, "Form") {
		t.Errorf("hover of $form = %v, want it typed Form", h)
	}
	loc := s.Analyzer().FindDefinition(uri, src, positionOf(t, src, "'shop.form_factory'", 3))
	if want := symbols.PathToURI(filepath.Join(root, "src/Shop/Resources/config/services.xml")); loc == nil || loc.URI != want || loc.Range.Start.Line != 3 {
		t.Errorf("definition of the id = %v, want line 3 of the bundle's services.xml", loc)
	}
}
