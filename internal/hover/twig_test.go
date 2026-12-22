package hover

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

func TestTwigHover(t *testing.T) {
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
class Product { /** The product's name. */ public function getName(): string {} }
class Brand { /** The brand's name. */ public string $name; }
class C extends \Symfony\Bundle\FrameworkBundle\Controller\AbstractController {
    function show(Product $product, Brand $brand, $x) {
        $this->render('show.html.twig', ['product' => $product, 'x' => $x, 'many' => 1]);
        $this->render('show.html.twig', ['either' => $product, 'many' => 1]);
        $this->render('show.html.twig', ['either' => $brand, 'many' => 1]);
` + strings.Repeat("        $this->render('show.html.twig', ['many' => 1]);\n", 4) + `    }
}
`
	uri := symbols.PathToURI(filepath.Join(root, "src", "C.php"))
	idx.IndexFile(uri, src)
	data := frameworksymfony.NewTwigData()
	data.IndexFile(uri, src)
	p := NewProvider(idx, container.NewContainerAnalyzer(idx, root, "symfony"), "symfony")
	hover := func(twig string) string {
		h := p.GetTwigHover(symbols.PathToURI(template), twig, protocol.Position{Character: strings.Index(twig, " }}")})
		if h == nil {
			return ""
		}
		return h.Contents.Value
	}
	if got := hover("{{ product }}"); got != "" {
		t.Errorf("without a Symfony project: %s", got)
	}
	p.SetTwigTypes(&frameworksymfony.TwigTypes{Data: data, Templates: frameworksymfony.NewTemplates(root, idx), Index: idx})
	for twig, want := range map[string][]string{
		"{{ product }}":      {"product: Product", "Gets its value from:", "- `src/C.php:6`"},
		"{{ x }}":            {"x: mixed"},
		"{{ many }}":         {"many: int", "`src/C.php:6`", "`src/C.php:10`", "- and 2 more"},
		"{{ app }}":          {`app: Symfony\Bridge\Twig\AppVariable`},
		"{{ product.name }}": {"Product::getName", "The product's name."},
		"{{ either.name }}":  {"The product's name.", "\n---\n", "The brand's name."},
	} {
		got := hover(twig)
		for _, part := range want {
			if !strings.Contains(got, part) {
				t.Errorf("%s: want %q in\n%s", twig, part, got)
			}
		}
	}
	for _, twig := range []string{"{{ missing }}", "{{ x.name }}", "{{ product.missing }}"} {
		if got := hover(twig); got != "" {
			t.Errorf("%s: %s", twig, got)
		}
	}
	if got := hover("{{ app }}"); strings.Contains(got, "Gets its value") {
		t.Errorf("app comes from Symfony itself: %s", got)
	}
}
