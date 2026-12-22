package analyzer

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestTwigDefinition(t *testing.T) {
	root := t.TempDir()
	template := filepath.Join(root, "templates", "show.html.twig")
	if err := os.MkdirAll(filepath.Dir(template), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(template, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/symfony.php", `<?php
namespace Symfony\Bundle\FrameworkBundle\Controller { abstract class AbstractController { function render($view, array $parameters = []) {} } }
namespace Symfony\Bridge\Twig { class AppVariable {} }
`)
	src := `<?php
class Product { public string $sku;
    public function getName(): string {}
}
class C extends \Symfony\Bundle\FrameworkBundle\Controller\AbstractController {
    function show(Product $product) {
        $this->render('show.html.twig', ['product' => $product]);
        $this->render('show.html.twig', ['product' => $product]);
    }
}
`
	uri := symbols.PathToURI(filepath.Join(root, "src", "C.php"))
	idx.IndexFile(uri, src)
	data := frameworksymfony.NewTwigData()
	data.IndexFile(uri, src)
	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, root, "symfony"))
	define := func(twig string) string {
		var out []string
		for _, loc := range a.FindTwigDefinition(symbols.PathToURI(template), twig, protocol.Position{Character: strings.Index(twig, " }}")}) {
			out = append(out, fmt.Sprintf("%s:%d", loc.URI[strings.LastIndex(loc.URI, "/")+1:], loc.Range.Start.Line+1))
		}
		return strings.Join(out, " ")
	}
	if got := define("{{ product }}"); got != "" {
		t.Errorf("without a Symfony project: %s", got)
	}
	a.SetTwigTypes(&frameworksymfony.TwigTypes{Data: data, Templates: frameworksymfony.NewTemplates(root, idx), Index: idx})
	for twig, want := range map[string]string{
		"{{ product }}":                            "C.php:7 C.php:8",
		"{{ product.sku }}":                        "C.php:2",
		"{{ product.name }}":                       "C.php:3",
		"{{ app }}":                                "symfony.php:3",
		"{% for i in [product] %}{{ i }}":          "show.html.twig:1",
		"{% for i in [product] %}{{ loop }}":       "",
		"{% for i in [product] %}{{ loop.index }}": "",
		"{{ missing }}":                            "",
	} {
		if got := define(twig); got != want {
			t.Errorf("%s: got %q, want %q", twig, got, want)
		}
	}
}
