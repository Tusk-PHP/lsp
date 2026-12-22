package lsp

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const (
	twigController = `<?php
namespace App\Controller;
use App\Entity\Product;
class ProductController extends \Symfony\Bundle\FrameworkBundle\Controller\AbstractController {
    public function show(Product $product) {
        return $this->render('product/show.html.twig', ['product' => $product, 'related' => $product->getRelated()]);
    }
}
`
	twigProduct = `<?php
namespace App\Entity;
class Product {
    public function getName(): string {}
    public function getPrice(): float {}
    /** @return Product[] */
    public function getRelated(): array {}
}
`
	twigTemplate = "<p>é 😀 {{ product.name }}</p>\n{% for item in related %}{{ item. }}{% endfor %}\n"
)

func openTwig(t *testing.T, composer string) (*lspHarness, string, string) {
	t.Helper()
	h, root := startWatchedProject(t, map[string]string{
		"composer.json":                        composer,
		"src/Controller/ProductController.php": twigController,
		"src/Entity/Product.php":               twigProduct,
		"src/AbstractController.php":           "<?php\nnamespace Symfony\\Bundle\\FrameworkBundle\\Controller;\nabstract class AbstractController { protected function render(string $view, array $parameters = []) {} }\n",
		"templates/product/show.html.twig":     twigTemplate,
	}, map[string]interface{}{}, nil)
	<-h.server.mainFolder().indexed
	uri := symbols.PathToURI(filepath.Join(root, "templates", "product", "show.html.twig"))
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri, "languageId": "twig", "version": 1, "text": twigTemplate},
	})
	return h, uri, root
}

func TestTwigThroughTheServer(t *testing.T) {
	t.Parallel()
	h, uri, root := openTwig(t, `{"require": {"symfony/framework-bundle": "^7.0"}}`)
	at := func(line, character int) map[string]interface{} {
		return map[string]interface{}{"line": line, "character": character}
	}
	ask := func(method string, pos map[string]interface{}) string {
		t.Helper()
		return yamlRequest(t, h, method, uri, pos)
	}
	// é is one UTF-16 unit and 😀 two, so product starts at 11.
	product, name := at(0, 13), at(0, 21)
	if got := ask("textDocument/completion", product); !strings.Contains(got, `"label":"product"`) || !strings.Contains(got, `"label":"related"`) ||
		!strings.Contains(got, `"range":{"end":{"character":18,"line":0},"start":{"character":11,"line":0}}`) {
		t.Errorf("variables: %s", got)
	}
	if got := ask("textDocument/completion", at(1, 33)); !strings.Contains(got, `"label":"price"`) {
		t.Errorf("a loop variable's members: %s", got)
	}
	if got := ask("textDocument/hover", name); !strings.Contains(got, "Product::getName") {
		t.Errorf("hover: %s", got)
	}
	if got := ask("textDocument/definition", name); !strings.Contains(got, symbols.PathToURI(filepath.Join(root, "src", "Entity", "Product.php"))) {
		t.Errorf("a getter's definition: %s", got)
	}
	if got := ask("textDocument/definition", product); !strings.Contains(got, "ProductController.php") || !strings.Contains(got, `"line":5`) {
		t.Errorf("a variable's definition: %s", got)
	}
	if got := ask("textDocument/completion", at(0, 1)); strings.Contains(got, `"label"`) || !strings.Contains(got, `[]`) {
		t.Errorf("outside a tag: %s", got)
	}
	// Every other request gets an empty result, never PHP analysis.
	for _, method := range []string{"textDocument/documentSymbol", "textDocument/foldingRange", "textDocument/references", "textDocument/semanticTokens/full", "textDocument/codeAction", "textDocument/rename"} {
		resp := h.readResponse(h.send(method, map[string]interface{}{
			"textDocument": map[string]interface{}{"uri": uri}, "position": name, "newName": "x",
			"range":   map[string]interface{}{"start": name, "end": name},
			"context": map[string]interface{}{"diagnostics": []interface{}{}, "includeDeclaration": true},
		}))
		if resp["error"] != nil || resp["result"] != nil {
			t.Errorf("%s on Twig: %s", method, responseText(resp))
		}
	}
	resp := h.readResponse(h.send("textDocument/hover", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri}, "position": "not a position",
	}))
	if errObj, _ := resp["error"].(map[string]interface{}); errObj == nil || errObj["code"] != float64(codeInvalidParams) {
		t.Errorf("invalid params: %s", responseText(resp))
	}

	// What the unsaved PHP passes is what the template gets.
	controller := symbols.PathToURI(filepath.Join(root, "src", "Controller", "ProductController.php"))
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": controller, "languageId": "php", "version": 1, "text": strings.Replace(twigController, "'related'", "'similar'", 1)},
	})
	if got := ask("textDocument/completion", product); !strings.Contains(got, `"label":"similar"`) || strings.Contains(got, `"label":"related"`) {
		t.Errorf("after editing the controller: %s", got)
	}
}

func TestTwigOutsideSymfonyAnswersNothing(t *testing.T) {
	t.Parallel()
	h, uri, _ := openTwig(t, `{"require": {"laravel/framework": "^11.0"}}`)
	for _, method := range []string{"textDocument/completion", "textDocument/hover", "textDocument/definition"} {
		if got := yamlRequest(t, h, method, uri, map[string]interface{}{"line": 0, "character": 13}); strings.Contains(got, "product") {
			t.Errorf("%s outside Symfony: %s", method, got)
		}
	}
}

// A template with PHP in it is still not PHP.
func TestTwigIsNeverCheckedAsPHP(t *testing.T) {
	t.Parallel()
	h, uri, _ := openTwig(t, `{"require": {"symfony/framework-bundle": "^7.0"}}`)
	h.notify("textDocument/didChange", map[string]interface{}{
		"textDocument":   map[string]interface{}{"uri": uri, "version": 2},
		"contentChanges": []interface{}{map[string]interface{}{"text": "<?php\nclass FromTwig {}\nundefined_function($x);\n"}},
	})
	h.server.republishOpenDocuments(h.server.mainFolder())
	yamlRequest(t, h, "textDocument/hover", uri, map[string]interface{}{"line": 0, "character": 0})
	if h.server.mainFolder().index().Lookup("FromTwig") != nil {
		t.Error("a template was indexed as PHP")
	}
	for {
		select {
		case note := <-h.notes:
			if note["method"] == "textDocument/publishDiagnostics" && strings.Contains(responseText(note), uri) {
				t.Fatalf("diagnostics published for Twig: %s", responseText(note))
			}
		default:
			return
		}
	}
}
