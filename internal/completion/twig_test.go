package completion

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestTwigCompletions(t *testing.T) {
	root := t.TempDir()
	template := filepath.Join(root, "templates", "show.html.twig")
	if err := os.MkdirAll(filepath.Dir(template), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(template, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/AbstractController.php", "<?php\nnamespace Symfony\\Bundle\\FrameworkBundle\\Controller;\nabstract class AbstractController { function render($view, array $parameters = []) {} }\n")
	src := `<?php
class Product {
    public string $sku;
    /** The name. */
    public function getName(): string {}
    public function priceIn(string $currency): int {}
}
class C extends \Symfony\Bundle\FrameworkBundle\Controller\AbstractController {
    function show(Product $product, $x) { $this->render('show.html.twig', ['product' => $product, 'x' => $x]); }
}
`
	uri := symbols.PathToURI(filepath.Join(root, "src", "C.php"))
	idx.IndexFile(uri, src)
	data := frameworksymfony.NewTwigData()
	data.IndexFile(uri, src)
	p := NewProvider(idx, container.NewContainerAnalyzer(idx, root, "symfony"), "symfony")
	complete := func(twig string) string {
		var out []string
		for _, it := range p.GetTwigCompletions(symbols.PathToURI(template), twig, protocol.Position{Character: strings.Index(twig, " }}")}) {
			out = append(out, strings.TrimSpace(it.Label+" "+it.Detail)+" -> "+it.TextEdit.NewText)
			if (it.InsertTextFormat == 2) != strings.Contains(it.TextEdit.NewText, "$0") {
				t.Errorf("%s: a snippet is %v", it.Label, it.InsertTextFormat)
			}
		}
		return strings.Join(out, "\n")
	}
	if got := complete("{{ pro }}"); got != "" {
		t.Errorf("without a Symfony project: %s", got)
	}
	p.SetTwigTypes(&frameworksymfony.TwigTypes{Data: data, Templates: frameworksymfony.NewTemplates(root, idx), Index: idx})
	if got, want := complete("{{ pro }}"), "product Product -> product\nx -> x\napp Symfony\\Bridge\\Twig\\AppVariable -> app"; got != want {
		t.Errorf("variables:\n%s\nwant\n%s", got, want)
	}
	got := complete("{{ product.n }}")
	for _, want := range []string{"sku Product::$sku: string -> sku", "name Product::getName(): string -> name", "priceIn Product::priceIn(string $currency): int -> priceIn($0)"} {
		if !strings.Contains(got, want) {
			t.Errorf("members:\n%s\nwant %s", got, want)
		}
	}
	if got := complete("{{ x. }}"); got != "" {
		t.Errorf("members of an unknown type: %s", got)
	}
}
